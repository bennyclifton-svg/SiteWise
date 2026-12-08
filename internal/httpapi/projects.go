package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"sitewise/internal/auth"
	"sitewise/internal/events"
	"sitewise/internal/files"
	"sitewise/internal/intake"
	"sitewise/internal/knowledge"
	"sitewise/internal/latency"
	"sitewise/internal/oidc"
	"sitewise/internal/profile"
	"sitewise/internal/store"
)

// Deps is the HTTP wiring. Store and PublicOrigin serve sessions and
// projects; the intake fields serve uploads, corrections and events.
type Deps struct {
	Store          *store.Store
	Blobs          *files.Store
	PublicOrigin   string
	Log            *log.Logger
	MaxBodyBytes   int64
	SecureCookie   bool
	MaxUploadBytes int64
	Uploader       *intake.Uploader
	Service        *intake.Service
	Catalog        intake.Catalog
	Broker         *events.Broker
	Filer          Filer
	// InvoiceReader reads an uploaded invoice outside the request. Nil
	// leaves new invoices waiting to be read when the server resumes.
	InvoiceReader InvoiceReader
	// ProposalReader reads a proposal dropped on a package row whose bytes
	// were already filed. Nil leaves it to the filing hook.
	ProposalReader ProposalReader
	// TenderReader runs the tender pass. Nil means this server has no model
	// key: no tender page leaves it and tenders are read the old way.
	TenderReader *tenderReader
	// Models is the list an owner picks the org's models from; nil when the
	// server offers no choice.
	Models modelList
	// ProgramReview runs the program's ask-first review after its inputs
	// change. Nil runs no review.
	ProgramReview *programReviewer
	// ProgramImporter reads a program file dropped on Program whose bytes
	// were already filed. Nil leaves it to the filing hook.
	ProgramImporter ProgramImporter
	// Closing ends event streams when the server shuts down.
	Closing <-chan struct{}
	streams *sessionStreams
	// Health and Speed serve the owner-only status views. Budgets are what
	// the speed view judges against.
	Health  *healthChecker
	Speed   *recorder
	Budgets latency.Budgets
	// Knowledge and ProfileThresholds serve the project profile.
	Knowledge         *knowledge.Catalog
	ProfileThresholds profile.Thresholds
	// ProfileReading decides which documents the profile reads. The zero
	// policy applies no kind filter.
	ProfileReading    profile.ReadPolicy
	ProposalShowCount int
	ReportBuild       string
	// ResetMail sends password reset links. Nil sends none.
	ResetMail auth.ResetMailer
	// AccountMail sends email confirmation and team invites. Nil uses
	// ResetMail when it can, else sends none.
	AccountMail auth.AccountMailer
	// Billing switches on paid plans and limits; nil is off.
	Billing *Billing
	// Parties switches on people from outside the host organisation: items
	// addressed to outside addresses, their emailed links and the /party
	// routes (SITEWISE_PARTIES=1). Off, those routes answer 404.
	Parties bool
	// Admins are the lower-case addresses of SiteWise's own administrators
	// (SITEWISE_ADMIN_EMAILS). Empty, every /admin route answers 404.
	Admins []string
	// Chat is the chat strip's model and prompt; nil is off for every org.
	// Only chat.go and chat_tools.go use it.
	Chat *Chat
	// Work runs background model work on a project (work_runner.go); nil
	// is off and POST /runs answers that it is not set up.
	Work *workRunner
	// Mail switches email intake on; nil is off (mail.go).
	Mail *MailIn
	// Outbox sends queued mail (transmittals.go); nil is no sender
	// configured, and nothing is ever queued.
	Outbox *Outbox
	// SignIn is the providers people may sign in with (Google, Microsoft),
	// by name; empty shows no button and every /auth route answers 404.
	SignIn   map[string]*oidc.Provider
	limits   *authLimits
	welcomes *welcomes
}

// InvoiceReader starts reading an invoice that outlives the upload request.
type InvoiceReader interface {
	Start(orgID, invoiceID string, began time.Time, recheck bool)
}

// Filer starts a foreground filing that outlives the upload request.
type Filer interface {
	Start(orgID, documentID string)
}

// Handler serves session consumption and project routes.
func Handler(deps Deps) http.Handler {
	deps.streams = newSessionStreams()
	deps.limits = newAuthLimits()
	deps.welcomes = newWelcomes()
	if deps.ReportBuild == "" {
		deps.ReportBuild = reportBuildVersion()
	}
	if deps.Knowledge != nil {
		deps.Store = deps.Store.WithProfile(profileBuild(deps))
	}
	if deps.MaxBodyBytes <= 0 {
		deps.MaxBodyBytes = 1 << 20
	}
	if deps.Log == nil {
		deps.Log = log.New(io.Discard, "", 0)
	}
	if deps.MaxUploadBytes <= 0 {
		deps.MaxUploadBytes = 200 << 20
	}
	if deps.Mail != nil && deps.Mail.slots == nil {
		deps.Mail.slots = make(chan struct{}, mailSlots)
	}
	if deps.AccountMail == nil {
		if m, ok := deps.ResetMail.(auth.AccountMailer); ok {
			deps.AccountMail = m
		}
	}
	if deps.Work != nil {
		// The runner's operations go through these same Deps.
		deps.Work.bind(deps)
	}
	mux := http.NewServeMux()
	routes := apiRoutes()
	for pattern, h := range routes {
		h = reviewHook(pattern, h)
		path, timed := routePaths[pattern]
		if !timed || deps.Speed == nil {
			mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { h(w, r, deps) })
			continue
		}
		alt, hasAlt := queryPaths[pattern]
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			var as string
			h(w, r.WithContext(context.WithValue(r.Context(), speedPathKey{}, &as)), deps)
			p := path
			if hasAlt && r.URL.Query().Get(alt.param) != "" {
				p = alt.path
			}
			if as != "" {
				p = as
			}
			deps.Speed.Observe(p, time.Since(start))
		})
	}
	return mux
}

// apiRoutes is every API route. It is a function so the operations
// coverage test can walk the same table the server serves.
func apiRoutes() map[string]func(http.ResponseWriter, *http.Request, Deps) {
	routes := map[string]func(http.ResponseWriter, *http.Request, Deps){
		"POST /projects/{id}/specifications/cells":                         writeSpecification,
		"POST /projects/{id}/specifications/types/{type}/link":             writeSpecification,
		"POST /projects/{id}/specifications/update":                        writeSpecification,
		"POST /projects/{id}/specifications/coverage":                      writeSpecification,
		"POST /projects/{id}/specifications/types/{type}/adopt":            writeSpecification,
		"POST /projects/{id}/specifications/imports":                       writeSpecification,
		"GET /projects/{id}/specifications":                                getSpecifications,
		"POST /projects/{id}/specifications/types":                         writeSpecification,
		"PUT /projects/{id}/specifications/types/{type}":                   writeSpecification,
		"POST /projects/{id}/specifications/applications":                  writeSpecification,
		"PUT /projects/{id}/specifications/applications/{application}":     writeSpecification,
		"POST /projects/{id}/specifications/assertions":                    writeSpecification,
		"POST /projects/{id}/specifications/assertions/{assertion}/review": writeSpecification,
		"POST /projects/{id}/specifications/relationships":                 writeSpecification,
		"GET /projects/{id}/specifications/issues":                         getSpecificationIssues,
		"POST /projects/{id}/specifications/issues":                        writeSpecification,
		"GET /projects/{id}/specifications/export":                         exportSpecification,
		"GET /projects/{id}/specifications/issues/{issue}/export":          exportSpecification,
		"DELETE /projects/{id}/cost-plan/items/{item}":                     deleteCostItem,
		"GET /projects/{id}/procurement/board":                             getProcurementBoard,
		"GET /projects/{id}/procurement/packages/{pkg}/prices":             getPriceTable,
		"GET /projects/{id}/procurement/packages/{pkg}/prices/export":      exportPriceTable,
		"POST /projects/{id}/procurement/packages/{pkg}/submissions":       uploadSubmission,
		"POST /projects/{id}/procurement/packages/{pkg}/documents":         linkProposalDocument,
		"POST /projects/{id}/procurement/packages/{pkg}/firms":             postFirmSubmission,
		"POST /projects/{id}/procurement/packages/{pkg}/award/preview":     postAwardPreview,
		"POST /projects/{id}/procurement/packages/{pkg}/award":             postAward,
		"DELETE /projects/{id}/procurement/packages/{pkg}/award":           deleteAward,
		"PUT /projects/{id}/submissions/{sub}/cells/{key}":                 putSubmissionCell,
		"PUT /projects/{id}/procurement/packages/{pkg}/comparison-row":     putComparisonRow,
		"POST /projects/{id}/submissions/{sub}/alignment":                  postSubmissionAlignment,
		"PUT /projects/{id}/submissions/{sub}/appointment-row":             putAppointmentRow,
		"PATCH /projects/{id}/submissions/{sub}":                           patchSubmission,
		"POST /projects/{id}/submissions/{sub}/tender-read":                postTenderRead,
		"POST /projects/{id}/procurement/packages/{pkg}/tender/ops":        postTenderOps,
		"POST /projects/{id}/changes/{change}/undo":                        postChangeUndo,
		"GET /projects/{id}/submissions/{sub}/file":                        downloadSubmission,
		"GET /firms": getFirms,
		"GET /projects/{id}/procurement/packages/{pkg}/report":                          getProcurementReport,
		"PUT /projects/{id}/procurement/packages/{pkg}/report":                          putRecommendation,
		"PUT /projects/{id}/procurement/packages/{pkg}/submissions/{sub}/ratings/{key}": putResponseRating,
		"POST /projects/{id}/procurement/packages/{pkg}/invitations":                    postInvitation,
		"DELETE /projects/{id}/procurement/packages/{pkg}/invitations/{firm}":           deleteInvitation,
		"PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}":              putInvitation,
		"GET /reports/{r}/response-form":                                                getResponseForm,
		"POST /projects/{id}/invoices":                                                  uploadInvoice,
		"GET /projects/{id}/invoices":                                                   getInvoices,
		"GET /projects/{id}/invoices/export":                                            exportInvoices,
		"PATCH /projects/{id}/invoices/{inv}":                                           patchInvoice,
		"PUT /projects/{id}/invoices/{inv}/allocations":                                 putInvoiceAllocations,
		"GET /projects/{id}/invoices/{inv}/file":                                        downloadInvoice,
		"POST /projects/{id}/variations":                                                postVariation,
		"PATCH /projects/{id}/variations/{v}":                                           patchVariation,
		"PUT /projects/{id}/invoices/{inv}/claim-lines":                                 putClaimLines,
		"POST /projects/{id}/contracts/{pkg}/breakdown":                                 postBreakdown,
		"PATCH /projects/{id}/contracts/{pkg}/breakdown/{line}":                         patchBreakdown,
		"POST /projects/{id}/invoices/{inv}/schedule":                                   postPaymentSchedule,
		"PATCH /projects/{id}/procurement/packages/{pkg}/award":                         patchAwardPeriods,
		"GET /projects/{id}/delivery/dependencies":                                      getDeliveryDependencies,
		"POST /projects/{id}/delivery/dependencies":                                     writeDeliveryDependency,
		"DELETE /projects/{id}/delivery/dependencies":                                   writeDeliveryDependency,
		"POST /reports/{r}/issue":                                                       issueReport,
		"GET /reports/{r}/versions/{version}/file":                                      downloadReport,
		"POST /projects/{id}/works/{wi}/split":                                          postWorkSplit,
		"POST /projects/{id}/works/{wi}/retire":                                         postWorkRetire,
		"GET /projects/{id}/cost-plan":                                                  getCostPlan,
		"PUT /projects/{id}/cost-plan":                                                  putCostSettings,
		"GET /projects/{id}/cost-plan/totals":                                           getCostTotals,
		"PUT /projects/{id}/cost-plan/order":                                            putCostOrder,
		"POST /projects/{id}/cost-plan/items":                                           postCostItem,
		"PATCH /projects/{id}/cost-plan/items/{item}":                                   patchCostItem,
		"POST /projects/{id}/cost-plan/items/bulk":                                      postCostBulk,
		"PUT /projects/{id}/cost-plan/items/{item}/values/{metric}":                     putCostValue,
		"POST /projects/{id}/cost-plan/items/{item}/subdivide":                          postCostSubdivision,
		"POST /projects/{id}/cost-plan/suggestions/accept":                              postCostSuggestion,
		"POST /projects/{id}/cost-plan/prepare":                                         prepareCostPlan,
		"POST /projects/{id}/cost-plan/suggestions/{key}/accept":                        postCostSuggestion,
		"POST /projects/{id}/cost-plan/suggestions/{key}/dismiss":                       dismissCostSuggestion,
		"DELETE /projects/{id}/cost-plan/suggestions/{key}/dismiss":                     dismissCostSuggestion,
		"POST /projects/{id}/cost-plan/baseline":                                        postCostBaseline,
		"PUT /projects/{id}/cost-plan/links":                                            putScopeCostLink,
		"GET /projects/{id}/cost-plan/items/{item}/benchmarks":                          getCostBenchmarks,
		"POST /projects/{id}/cost-plan/items/{item}/benchmarks":                         postCostBenchmark,
		"POST /session":                                      consumeSession,
		"POST /projects":                                     createProject,
		"DELETE /projects/{id}":                              deleteProject,
		"GET /projects/{id}":                                 getProject,
		"PATCH /projects/{id}":                               renameProject,
		"PUT /projects/{id}/archived":                        putProjectArchived,
		"GET /session":                                       checkSession,
		"DELETE /session":                                    endSession,
		"GET /projects":                                      listProjects,
		"GET /projects/{id}/documents":                       listDocuments,
		"POST /projects/{id}/files":                          uploadFile,
		"GET /documents/{id}":                                getDocument,
		"GET /documents/{id}/file":                           downloadDocument,
		"POST /documents/{id}/filing":                        retryFiling,
		"POST /documents/{id}/split":                         splitDrawingSet,
		"POST /documents/{id}/details/reprocess":             reprocessDetails,
		"GET /documents/{id}/visual-review":                  visualIdentity,
		"POST /documents/{id}/visual-review":                 visualIdentity,
		"PUT /documents/{id}/fields/{field}":                 correctField,
		"GET /catalog":                                       getCatalog,
		"GET /events":                                        streamEvents,
		"GET /health":                                        getHealth,
		"GET /speed":                                         getSpeed,
		"GET /projects/{id}/profile":                         getProfile,
		"GET /projects/{id}/works":                           getWorks,
		"GET /projects/{id}/gaps":                            getGaps,
		"POST /projects/{id}/reports":                        postReport,
		"GET /projects/{id}/reports":                         getReports,
		"GET /reports/{r}":                                   getReport,
		"POST /reports/{r}/draft":                            refreshReport,
		"PUT /reports/{r}/edits/{target}":                    editReport,
		"DELETE /reports/{r}/edits/{target}":                 resetReportEdit,
		"PUT /reports/{r}/settings/{key}":                    putReportSetting,
		"DELETE /reports/{r}/settings/{key}":                 deleteReportSetting,
		"POST /reports/{r}/settings":                         postReportSettings,
		"POST /reports/{r}/settings/keep":                    postKeepDrafted,
		"POST /reports/{r}/settings/clear":                   postClearDrafted,
		"GET /reports/{r}/export":                            getReportExport,
		"PUT /reports/{r}/facts/{fact}":                      putReportFact,
		"GET /rfp/disciplines":                               getRFPDisciplines,
		"GET /projects/{id}/delivery":                        getDelivery,
		"POST /projects/{id}/delivery":                       postDelivery,
		"PATCH /projects/{id}/delivery/{item}":               patchDelivery,
		"PUT /projects/{id}/delivery/settings":               putDeliverySettings,
		"POST /projects/{id}/delivery/{item}/messages":       postItemMessage,
		"POST /projects/{id}/delivery/{item}/approve":        postItemApproval,
		"POST /projects/{id}/delivery/{item}/variation":      postItemVariation,
		"GET /projects/{id}/delivery/{item}/export":          getDeliveryExport,
		"POST /projects/{id}/delivery/imports":               postDeliveryImport,
		"GET /projects/{id}/packages":                        getPackages,
		"PATCH /projects/{id}/packages/{pkg}":                patchPackage,
		"POST /projects/{id}/packages/{pkg}/stages":          postPackageStage,
		"PATCH /projects/{id}/packages/{pkg}/stages/{stage}": patchPackageStage,
		"POST /projects/{id}/packages":                       postPackage,
		"POST /projects/{id}/procurement/rows":               postProcurementRow,
		"POST /projects/{id}/procurement/create":             postProcurementCreate,
		"POST /projects/{id}/procurement/dismiss":            postProcurementDismiss,
		"POST /projects/{id}/procurement/adopt":              postProcurementAdopt,
		"POST /projects/{id}/packages/proposed/accept":       acceptProposedPackage,
		"POST /projects/{id}/packages/combine":               postPackageCombine,
		"POST /projects/{id}/packages/{pkg}/uncombine":       postPackageUncombine,
		"POST /projects/{id}/packages/{pkg}/ungroup":         postPackageUngroup,
		"GET /projects/{id}/packages/{pkg}/scope":            getPackageScope,
		"POST /projects/{id}/packages/{pkg}/scope":           postPackageScope,
		"PATCH /projects/{id}/packages/{pkg}/scope/{scope}":  patchPackageScope,
		"POST /projects/{id}/works":                          postWork,
		"PATCH /projects/{id}/works/{wi}":                    patchWork,
		"POST /projects/{id}/proposals/{key}/accept":         acceptProposal,
		"GET /projects/{id}/proposals":                       getProposals,
		"DELETE /projects/{id}/proposals/{key}/decision":     undoProposalDecision,
		"POST /projects/{id}/proposals/{key}/dismiss":        dismissProposal,
		"GET /projects/{id}/profile/sources":                 getProfileSources,
		"GET /projects/{id}/profile/progress":                getProfileProgress,
		"GET /projects/{id}/profile/finds":                   getProfileFinds,
		"GET /projects/{id}/profile/next":                    getProfileNext,
		"PUT /projects/{id}/profile/{key}":                   putProfileValue,
		"POST /projects/{id}/profile/accommodation":          postAccommodation,
		"PUT /projects/{id}/profile/scope":                   setScope,
		"POST /projects/{id}/profile/read":                   requestProfileRead,
		"PUT /projects/{id}/documents/profile-read":          setProfileReading,
		"POST /projects/{id}/documents/delete":               deleteDocuments,
		"POST /projects/{id}/parts":                          createPart,
		"PATCH /projects/{id}/parts/{part}":                  updatePart,
		"GET /projects/{id}/site":                            getProjectSite,
		"PATCH /sites/{site}":                                patchSite,
		"GET /projects/{id}/planning":                        getPlanning,
		"PUT /projects/{id}/planning/{key}":                  putPlanning,
		"DELETE /projects/{id}/planning/{key}":               deletePlanning,
		"GET /projects/{id}/program":                         getProgram,
		"POST /projects/{id}/program/prepare":                postProgramPrepare,
		"POST /projects/{id}/program/ops":                    postProgramOps,
		"POST /projects/{id}/program/undo":                   postProgramUndo,
		"POST /projects/{id}/program/redo":                   postProgramUndo,
		"POST /projects/{id}/program/accept":                 postProgramAccept,
		"POST /projects/{id}/program/question":               postProgramQuestion,
		"GET /projects/{id}/program/changes":                 getProgramChanges,
		"POST /projects/{id}/program/changes/decide":         postProgramDecide,
		"POST /projects/{id}/program/update":                 postProgramUpdate,
		"GET /projects/{id}/program/export":                  getProgramExport,
		"POST /projects/{id}/program/import":                 postProgramImport,
		"POST /projects/{id}/program/readings/dismiss":       postProgramReadingsDismiss,
		"POST /projects/{id}/program/hold-points/release":    postProgramHoldRelease,
		"GET /projects/{id}/packages/{pkg}/stage-sync":       getPackageStageSync,
		"POST /projects/{id}/packages/{pkg}/stage-sync":      postPackageStageSync,
		"GET /reports/{r}/stage-sync":                        getReportStageSync,
		"POST /reports/{r}/stage-sync":                       postReportStageSync,
	}
	for pattern, h := range accountRoutes {
		routes[pattern] = h
	}
	for pattern, h := range billingRoutes {
		routes[pattern] = h
	}
	for pattern, h := range signInRoutes {
		routes[pattern] = h
	}
	for pattern, h := range adminRoutes {
		routes[pattern] = h
	}
	for pattern, h := range chatRoutes() {
		routes[pattern] = h
	}
	// Guest links: the share routes are the PM's; the guest routes are the
	// only ones that admit a link, and admit nothing else.
	for pattern, h := range shareRoutes {
		routes[pattern] = h
	}
	for pattern, h := range partyRoutes {
		routes[pattern] = h
	}
	for pattern, h := range guestRoutes {
		routes[pattern] = h
	}
	// Email intake: the one webhook and the project's mail.
	for pattern, h := range mailRoutes {
		routes[pattern] = h
	}
	for pattern, h := range reportRowRoutes {
		routes[pattern] = h
	}
	for pattern, h := range transmittalRoutes {
		routes[pattern] = h
	}
	// Comments on documents.
	for pattern, h := range markRoutes {
		routes[pattern] = h
	}
	// The tender period: the sheet, the closing, Release and decline.
	for pattern, h := range tenderRoutes {
		routes[pattern] = h
	}
	// Work runs: queue, list, stop, the standing notes and the switch.
	for pattern, h := range workRoutes() {
		routes[pattern] = h
	}
	return routes
}

// routePaths names the budget path each timed route reports to the speed
// view. Failed requests are timed too. Uploads are not: their duration is
// the client's network.
// queryPaths times a route on another budget row when a query parameter
// is present: the register read with a System filter computes the
// also-open line (delivery_system_read).
var queryPaths = map[string]struct{ param, path string }{
	"GET /projects/{id}/delivery": {"system", pathDeliverySystemRead},
}

var routePaths = map[string]string{
	"DELETE /session":                                                  "project_invite_auth",
	"POST /projects/{id}/specifications/cells":                         "specification_write",
	"POST /projects/{id}/specifications/types/{type}/link":             "specification_write",
	"POST /projects/{id}/specifications/update":                        "specification_write",
	"POST /projects/{id}/specifications/coverage":                      "specification_write",
	"POST /projects/{id}/specifications/types/{type}/adopt":            "specification_write",
	"POST /projects/{id}/specifications/imports":                       "specification_write",
	"GET /projects/{id}/specifications":                                "specification_read",
	"POST /projects/{id}/specifications/types":                         "specification_write",
	"PUT /projects/{id}/specifications/types/{type}":                   "specification_write",
	"POST /projects/{id}/specifications/applications":                  "specification_write",
	"PUT /projects/{id}/specifications/applications/{application}":     "specification_write",
	"POST /projects/{id}/specifications/assertions":                    "specification_write",
	"POST /projects/{id}/specifications/assertions/{assertion}/review": "specification_write",
	"POST /projects/{id}/specifications/relationships":                 "specification_write",
	"GET /projects/{id}/specifications/issues":                         "specification_read",
	"POST /projects/{id}/specifications/issues":                        "specification_issue",
	"GET /projects/{id}/specifications/export":                         "specification_export",
	"GET /projects/{id}/specifications/issues/{issue}/export":          "specification_export",
	"DELETE /projects/{id}/cost-plan/items/{item}":                     "costs_delete",
	"GET /projects/{id}/procurement/board":                             pathPriceTable,
	"GET /projects/{id}/procurement/packages/{pkg}/report":             pathProcurementReport,
	"GET /projects/{id}/procurement/packages/{pkg}/prices":             pathPriceTable,
	"PUT /projects/{id}/submissions/{sub}/cells/{key}":                 pathSubmissionWrite,
	"PUT /projects/{id}/procurement/packages/{pkg}/comparison-row":     pathSubmissionWrite,
	"POST /projects/{id}/submissions/{sub}/alignment":                  pathSubmissionWrite,
	"PUT /projects/{id}/submissions/{sub}/appointment-row":             pathSubmissionWrite,
	"PATCH /projects/{id}/submissions/{sub}":                           pathSubmissionWrite,
	"POST /projects/{id}/submissions/{sub}/tender-read":                pathSubmissionWrite,
	"POST /projects/{id}/procurement/packages/{pkg}/tender/ops":        pathTenderEdit,
	"POST /projects/{id}/changes/{change}/undo":                        pathChangeUndo,
	"POST /projects/{id}/ops":                                          "ops_apply",
	"POST /projects/{id}/procurement/packages/{pkg}/documents":         pathSubmissionWrite,
	"POST /projects/{id}/procurement/packages/{pkg}/firms":             pathSubmissionWrite,
	"POST /projects/{id}/procurement/packages/{pkg}/award":             pathAwardWrite,
	"DELETE /projects/{id}/procurement/packages/{pkg}/award":           pathAwardWrite,
	"GET /projects/{id}/invoices":                                      pathInvoicesRead,
	"GET /projects/{id}/invoices/export":                               pathInvoiceExport,
	"PATCH /projects/{id}/invoices/{inv}":                              pathInvoiceWrite,
	"PUT /projects/{id}/invoices/{inv}/allocations":                    pathInvoiceWrite,
	"POST /projects/{id}/variations":                                   pathVariationWrite,
	"PATCH /projects/{id}/variations/{v}":                              pathVariationWrite,
	"PUT /projects/{id}/invoices/{inv}/claim-lines":                    pathClaimAssess,
	"POST /projects/{id}/invoices/{inv}/schedule":                      pathPaymentScheduleIssue,
	"PATCH /projects/{id}/procurement/packages/{pkg}/award":            pathVariationWrite,
	"GET /projects/{id}/delivery/dependencies":                         pathDeliveryRead,
	"POST /projects/{id}/delivery/dependencies":                        pathDeliveryWrite,
	"DELETE /projects/{id}/delivery/dependencies":                      pathDeliveryWrite,
	"POST /reports/{r}/issue":                                          pathReportIssue,
	"GET /reports/{r}/versions/{version}/file":                         pathReportExport,
	"POST /projects/{id}/works/{wi}/split":                             pathWorksWrite,
	"POST /projects/{id}/works/{wi}/retire":                            pathWorksWrite,
	"GET /projects/{id}/cost-plan":                                     pathCostsRead,
	"PUT /projects/{id}/cost-plan":                                     pathCostsWrite,
	"GET /projects/{id}/cost-plan/totals":                              pathCostsRead,
	"PUT /projects/{id}/cost-plan/order":                               pathCostsWrite,
	"POST /projects/{id}/cost-plan/items":                              pathCostsWrite,
	"PATCH /projects/{id}/cost-plan/items/{item}":                      pathCostsWrite,
	"POST /projects/{id}/cost-plan/items/bulk":                         "costs_bulk",
	"PUT /projects/{id}/cost-plan/items/{item}/values/{metric}":        pathCostsWrite,
	"POST /projects/{id}/cost-plan/items/{item}/subdivide":             pathCostsWrite,
	"POST /projects/{id}/cost-plan/suggestions/accept":                 "costs_accept_all",
	"POST /projects/{id}/cost-plan/prepare":                            "costs_prepare",
	"POST /projects/{id}/cost-plan/suggestions/{key}/accept":           pathCostsWrite,
	"POST /projects/{id}/cost-plan/suggestions/{key}/dismiss":          pathCostsWrite,
	"DELETE /projects/{id}/cost-plan/suggestions/{key}/dismiss":        pathCostsWrite,
	"POST /projects/{id}/cost-plan/baseline":                           "costs_freeze",
	"PUT /projects/{id}/cost-plan/links":                               pathCostsWrite,
	"GET /projects/{id}/cost-plan/items/{item}/benchmarks":             pathCostsRead,
	"POST /projects/{id}/cost-plan/items/{item}/benchmarks":            pathCostsWrite,
	"GET /projects/{id}/packages":                                      pathPackagesRead,
	"POST /projects/{id}/packages":                                     pathPackagesWrite,
	"POST /projects/{id}/procurement/rows":                             pathPackagesWrite,
	"POST /projects/{id}/procurement/create":                           pathReportWrite,
	"POST /projects/{id}/procurement/dismiss":                          pathPackagesWrite,
	"POST /projects/{id}/procurement/adopt":                            pathPackagesWrite,
	"POST /projects/{id}/packages/proposed/accept":                     pathPackagesWrite,
	"POST /projects/{id}/packages/combine":                             pathPackagesWrite,
	"POST /projects/{id}/packages/{pkg}/uncombine":                     pathPackagesWrite,
	"POST /projects/{id}/packages/{pkg}/ungroup":                       pathPackagesWrite,
	"PATCH /projects/{id}/packages/{pkg}":                              pathPackagesWrite,
	"POST /projects/{id}/packages/{pkg}/stages":                        pathPackagesWrite,
	"PATCH /projects/{id}/packages/{pkg}/stages/{stage}":               pathPackagesWrite,
	"GET /projects/{id}/packages/{pkg}/scope":                          pathPackageScopeRead,
	"POST /projects/{id}/packages/{pkg}/scope":                         pathPackageScopeWrite,
	"PATCH /projects/{id}/packages/{pkg}/scope/{scope}":                pathPackageScopeWrite,
	"GET /projects/{id}/works":                                         pathWorksRead,
	"GET /projects/{id}/gaps":                                          pathGapCheck,
	"POST /projects/{id}/reports":                                      pathReportWrite,
	"GET /projects/{id}/reports":                                       pathReportRead,
	"GET /reports/{r}":                                                 pathReportRead,
	"POST /reports/{r}/draft":                                          pathReportAssemble,
	"PUT /reports/{r}/edits/{target}":                                  pathReportWrite,
	"DELETE /reports/{r}/edits/{target}":                               pathReportWrite,
	"PUT /reports/{r}/settings/{key}":                                  pathReportSetting,
	"DELETE /reports/{r}/settings/{key}":                               pathReportSetting,
	"POST /reports/{r}/settings/keep":                                  pathReportSetting,
	"POST /reports/{r}/settings/clear":                                 pathReportSetting,
	"PUT /reports/{r}/facts/{fact}":                                    pathReportFact,
	"GET /rfp/disciplines":                                             pathReportRead,
	"GET /projects/{id}/delivery":                                      pathDeliveryRead,
	"POST /projects/{id}/delivery":                                     pathDeliveryWrite,
	"PATCH /projects/{id}/delivery/{item}":                             pathDeliveryWrite,
	"PUT /projects/{id}/delivery/settings":                             pathDeliveryWrite,
	"POST /projects/{id}/delivery/{item}/messages":                     pathDeliveryWrite,
	"POST /projects/{id}/delivery/{item}/approve":                      pathDeliveryWrite,
	"POST /projects/{id}/delivery/{item}/variation":                    pathDeliveryWrite,
	"GET /projects/{id}/delivery/{item}/export":                        pathReportExport,
	"POST /projects/{id}/delivery/imports":                             pathDeliveryImport,
	"POST /projects/{id}/works":                                        pathWorksWrite,
	"PATCH /projects/{id}/works/{wi}":                                  pathWorksWrite,
	"PATCH /projects/{id}":                                             pathProfileEdit,
	"PUT /projects/{id}/archived":                                      pathProfileEdit,
	"POST /session":                                                    pathInviteAuth,
	"POST /projects":                                                   pathInviteAuth,
	"GET /projects":                                                    pathDocumentList,
	"GET /projects/{id}/documents":                                     pathDocumentList,
	"PUT /documents/{id}/fields/{field}":                               pathFieldCorrection,
	"GET /health":                                                      pathHealthSpeed,
	"GET /speed":                                                       pathHealthSpeed,
	"GET /projects/{id}/profile":                                       pathProfileRead,
	"GET /projects/{id}/profile/sources":                               pathProfileRead,
	"GET /projects/{id}/profile/progress":                              pathProfileRead,
	"GET /projects/{id}/profile/finds":                                 pathProfileRead,
	"GET /projects/{id}/profile/next":                                  pathPackagesRead,
	"PUT /projects/{id}/profile/{key}":                                 pathProfileEdit,
	"PUT /projects/{id}/profile/scope":                                 pathProfileEdit,
	"POST /projects/{id}/profile/accommodation":                        "accommodation_edit",
	"POST /projects/{id}/profile/read":                                 pathProfileEdit,
	"PUT /projects/{id}/documents/profile-read":                        pathProfileEdit,
	"POST /projects/{id}/documents/delete":                             pathDocumentDelete,
	"DELETE /projects/{id}":                                            pathProjectDelete,
	"POST /projects/{id}/parts":                                        pathProfileEdit,
	"PATCH /projects/{id}/parts/{part}":                                pathProfileEdit,
	"GET /projects/{id}/site":                                          pathProfileRead,
	"PATCH /sites/{site}":                                              pathProfileEdit,
	"GET /projects/{id}/program":                                       pathProgramRead,
	"POST /projects/{id}/program/prepare":                              pathProgramGenerate,
	"POST /projects/{id}/program/ops":                                  pathProgramWrite,
	"POST /projects/{id}/program/undo":                                 pathProgramWrite,
	"POST /projects/{id}/program/redo":                                 pathProgramWrite,
	"POST /projects/{id}/program/accept":                               pathProgramWrite,
	"POST /projects/{id}/program/question":                             pathProgramWrite,
	"GET /projects/{id}/program/changes":                               pathProgramRead,
	"POST /projects/{id}/program/changes/decide":                       pathProgramWrite,
	"POST /projects/{id}/program/update":                               pathProgramGenerate,
	"GET /projects/{id}/program/export":                                pathProgramExport,
	"POST /projects/{id}/program/readings/dismiss":                     pathProgramWrite,
	"POST /projects/{id}/program/hold-points/release":                  pathProgramWrite,
	"GET /projects/{id}/packages/{pkg}/stage-sync":                     pathPackagesRead,
	"POST /projects/{id}/packages/{pkg}/stage-sync":                    pathStageSyncWrite,
	"GET /reports/{r}/stage-sync":                                      pathReportRead,
	"POST /reports/{r}/stage-sync":                                     pathStageSyncWrite,
	// Invited firms on a Procurement row.
	"POST /projects/{id}/procurement/packages/{pkg}/invitations":          pathSubmissionWrite,
	"DELETE /projects/{id}/procurement/packages/{pkg}/invitations/{firm}": pathSubmissionWrite,
	"PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}":    pathSubmissionWrite,
	// A planning write rebuilds the profile in code, so it is a profile edit.
	"GET /projects/{id}/planning":          pathProfileRead,
	"PUT /projects/{id}/planning/{key}":    pathProfileEdit,
	"DELETE /projects/{id}/planning/{key}": pathProfileEdit,
}

func consumeSession(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	session, err := deps.Store.ConsumeInvite(r.Context(), auth.HashToken(body.Token), time.Now())
	if err != nil {
		deps.Log.Printf("invite rejected")
		http.Error(w, "invite rejected", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    session.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func createProject(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	session, ok := memberSession(w, r, deps)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if body.Name == "" {
		http.Error(w, "name required", http.StatusBadRequest)
		return
	}
	if !projectAllowed(w, r, deps, session) {
		return
	}
	id := newProjectID()
	if err := deps.Store.CreateProject(r.Context(), session.OrgID, id, body.Name); err != nil {
		http.Error(w, "create failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
}

// deleteProject removes the project and everything that belongs to it.
// Stored bytes go afterwards, and only when no org still references them.
// A blob that cannot be removed stays on disk and the deletion still stands.
func deleteProject(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	session, ok := memberSession(w, r, deps)
	if !ok {
		return
	}
	projectID := r.PathValue("id")
	if !uuidPattern.MatchString(projectID) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	res, err := deps.Store.DeleteProject(r.Context(), session.OrgID, projectID)
	if errors.Is(err, store.ErrProjectHasParties) {
		http.Error(w, "Another organisation holds a record on this project, so it cannot be deleted. Archive it instead: they keep what was addressed to them.", http.StatusConflict)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		deps.Log.Printf("delete project: %v", err)
		http.Error(w, "delete failed", http.StatusInternalServerError)
		return
	}
	for _, sum := range res.Unreferenced {
		if deps.Blobs == nil {
			break
		}
		if _, err := deps.Blobs.Remove(sum, blobMinAge, func() (bool, error) {
			return deps.Store.BlobReferenced(r.Context(), sum)
		}); err != nil {
			deps.Log.Printf("delete project: stored file kept: %v", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func getProject(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := memberSession(w, r, deps)
	if !ok {
		return
	}
	project, err := deps.Store.GetProject(r.Context(), session.OrgID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(project)
}

func memberSession(w http.ResponseWriter, r *http.Request, deps Deps) (store.Session, bool) {
	// A work run's forwarded operation acts as its actor, who must still be
	// a working member (work_actor.go). Only the runner can put the actor
	// in a request's context.
	if a, ok := workActorOf(r.Context()); ok {
		return memberCheck(w, r, deps, store.Session{OrgID: a.org, UserID: a.user})
	}
	cookie, err := r.Cookie(auth.SessionCookie)
	if err != nil || cookie.Value == "" {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return store.Session{}, false
	}
	session, expires, err := deps.Store.LookupSession(r.Context(), cookie.Value)
	if err != nil || !expires.After(time.Now()) {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return store.Session{}, false
	}
	return memberCheck(w, r, deps, session)
}

// memberCheck refuses a session whose user is no longer a working member.
func memberCheck(w http.ResponseWriter, r *http.Request, deps Deps, session store.Session) (store.Session, bool) {
	member, err := deps.Store.Member(r.Context(), session.OrgID, session.UserID)
	if err != nil {
		http.Error(w, "membership failed", http.StatusInternalServerError)
		return store.Session{}, false
	}
	if !member {
		http.Error(w, "forbidden", http.StatusForbidden)
		return store.Session{}, false
	}
	return session, true
}

func originOK(r *http.Request, publicOrigin string) bool {
	// A work run's call never left the process, so it has no origin to
	// forge; its actor is checked as a member all the same.
	if _, run := workActorOf(r.Context()); run {
		return true
	}
	return r.Header.Get("Origin") == publicOrigin
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, dest any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dest)
}

func newProjectID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
