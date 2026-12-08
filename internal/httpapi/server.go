package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"sitewise/bench"
	"sitewise/internal/auth"
	"sitewise/internal/correspondence"
	"sitewise/internal/events"
	"sitewise/internal/files"
	"sitewise/internal/identity"
	"sitewise/internal/intake"
	"sitewise/internal/invoices"
	"sitewise/internal/jev"
	"sitewise/internal/knowledge"
	"sitewise/internal/llm"
	"sitewise/internal/oidc"
	"sitewise/internal/profile"
	"sitewise/internal/programread"
	"sitewise/internal/proposals"
	"sitewise/internal/store"
	"sitewise/internal/tender"
)

const (
	// defaultFilingTimeout bounds one foreground filing after the upload
	// request has returned. The Jev call inside it has its own 1.2 s deadline.
	defaultFilingTimeout = 15 * time.Second
	// defaultFilingSlots caps concurrent foreground filings. Jev admission
	// still enforces its own interactive reserve.
	defaultFilingSlots = 16
)

// Options is the process wiring for one server.
type Options struct {
	ProposalOCR    func(context.Context, string, identity.Text) (identity.Text, error)
	OCR            func(context.Context, string) (identity.Text, error)
	Store          *store.Store
	Blobs          *files.Store
	Jev            intake.Asker
	Catalog        intake.Catalog
	Thresholds     intake.Thresholds
	Static         fs.FS
	PublicOrigin   string
	SecureCookie   bool
	MaxUploadBytes int64
	Log            *log.Logger
	FilingTimeout  time.Duration
	// Observe receives per-path filing latency; nil records nothing.
	Observe intake.Observer
	// DevLogin mounts GET /dev/login, which signs a visitor in as the local
	// owner. serve enables it only on a loopback address outside production.
	DevLogin bool
	// ResetMail sends password reset links. Nil sends none.
	ResetMail auth.ResetMailer
	// Billing switches on paid plans and limits; nil is off (development).
	Billing *Billing
	// Parties switches on people from outside the host organisation
	// (Deps.Parties).
	Parties bool
	// SignIn is the providers people may sign in with (Deps.SignIn).
	SignIn map[string]*oidc.Provider
	// Admins names SiteWise's own administrators (Deps.Admins).
	Admins []string
	// Chat switches the chat strip on: the model, its id and the prompt.
	// Nil leaves chat off; every screen works the same without it.
	Chat *Chat
	// Knowledge and ProfileThresholds serve the project profile. Nil
	// knowledge disables the profile routes (404).
	Knowledge         *knowledge.Catalog
	ProfileThresholds profile.Thresholds
	// ProfileReading decides which documents the profile reads.
	ProfileReading    profile.ReadPolicy
	ProposalShowCount int
	// InvoiceThresholds band Jev's invoice answers (data/invoice). The zero
	// value applies none: every Jev answer stays blank for review.
	InvoiceThresholds invoices.Thresholds
	// ClaimThresholds band a progress claim's claim-1 answers (data/claim).
	// The zero value is no calibration: every claim pick stays blank.
	ClaimThresholds invoices.Thresholds
	// InvoiceJev answers invoice questions; nil uses Jev. The bench sets a
	// latency model here because its recordings hold filing calls only.
	InvoiceJev invoices.Asker
	// ProposalThresholds band Jev's proposal answers (data/proposal); the
	// zero value applies none. ProposalJev answers them; nil uses Jev.
	ProposalThresholds proposals.Thresholds
	ProposalJev        proposals.Asker
	// ProgramThresholds band Jev's program_row answers (data/program); the
	// zero value applies none. ProgramJev answers them; nil uses Jev.
	ProgramThresholds programread.Thresholds
	ProgramJev        programread.Asker
	// ProgramReviewDelay is the program review's debounce; zero is the
	// default 2 seconds. Tests shorten it.
	ProgramReviewDelay time.Duration
	// TenderLLM is the model that lists a tender's prices; nil switches the
	// tender pass off for every org. TenderModel is its pinned id and
	// TenderRender makes page images (nil: a paged tender fails to read).
	TenderLLM   llm.Asker
	TenderModel string
	// Models is the list an org's owner picks its models from; nil means
	// there is no choice and every org runs on TenderModel and Chat.Name.
	Models       *llm.Catalogue
	TenderRender tender.Renderer
	// TenderOCR reads the pages of a tender that have no text layer, up to
	// the pages the pass may send; nil falls back to ProposalOCR.
	TenderOCR func(context.Context, string, identity.Text) (identity.Text, error)
	// TenderSkipJevPrices stops asking Jev the fee and total questions for a
	// submission the tender pass will read (an org with the switch on and a
	// package known). Off by default: the old reading stays as a fallback.
	TenderSkipJevPrices bool
	// TenderTimeout bounds one pass; zero is 150 seconds.
	TenderTimeout time.Duration
	// Work switches work runs on (work_runner.go); nil is off. It needs
	// Chat: a run is a chat turn in the background.
	Work *Work
	// Mail switches email intake on (NewMailIn); nil is off.
	Mail *MailIn
	// MailSender sends mail out and MailFrom is the address it leaves from
	// (SITEWISE_SMTP_*, SITEWISE_MAIL_FROM). Either blank sends nothing:
	// Send answers that sending is not set up.
	MailSender correspondence.Sender
	MailFrom   string
	// MailRetryDelay replaces the outbox's backoff between tries; zero is
	// the default (5 s, 30 s, 2 min, 10 min). Tests shorten it.
	MailRetryDelay time.Duration
	// MailGlobalPerDay caps every paid org's sends together in a day
	// (SITEWISE_MAIL_SEND_DAILY_CAP), MailFreeGlobalPerDay every free org's
	// (SITEWISE_MAIL_SEND_FREE_DAILY_CAP); zero is the store's default.
	MailGlobalPerDay, MailFreeGlobalPerDay int
	// MailSendOn is SITEWISE_MAIL_SEND: sending needs it as well as SMTP.
	MailSendOn bool
	// NoticeThresholds band Jev's notice pick on an email body
	// (data/mail); the zero value is no cut-off and no pick is shown.
	NoticeThresholds correspondence.NoticeThresholds
}

// Server is the API under /api, the event stream, and the embedded SPA.
type Server struct {
	handler   http.Handler
	store     *store.Store
	filer     *filer
	invoices  *invoiceReader
	proposals *proposalReader
	imports   *programImporter
	// proposalPrograms reads each read proposal's R7 programme.
	proposalPrograms *proposalProgramReader
	// tenders runs the tender pass; nil when the server has no model key.
	tenders   *tenderReader
	review    *programReviewer
	closing   chan struct{}
	closeOnce sync.Once
	// outbox sends queued mail; nil when no sender is configured.
	outbox *Outbox
	// work runs background model work; nil when off.
	work *workRunner
}

// New composes the upload, filing and event path. Nothing here starts a
// goroutine until a filing is started or resumed.
func New(opts Options) (*Server, error) {
	if opts.Store == nil || opts.Blobs == nil || opts.Jev == nil || opts.Static == nil {
		return nil, errors.New("server is not configured")
	}
	if opts.PublicOrigin == "" {
		return nil, errors.New("public origin is required for origin checks")
	}
	if opts.Log == nil {
		opts.Log = log.New(io.Discard, "", 0)
	}
	if opts.FilingTimeout <= 0 {
		opts.FilingTimeout = defaultFilingTimeout
	}
	if opts.Knowledge != nil {
		opts.Store = opts.Store.WithProfile(profileBuild(Deps{Knowledge: opts.Knowledge, ProfileThresholds: opts.ProfileThresholds, ProfileReading: opts.ProfileReading}))
	}
	svc, err := intake.NewService(opts.Store, opts.Jev, opts.Catalog, opts.Thresholds)
	if err != nil {
		return nil, err
	}
	svc.SetNoticeThresholds(opts.NoticeThresholds)
	budgets, err := bench.Budgets()
	if err != nil {
		return nil, err
	}
	speed := newRecorder()
	svc.Observe(func(path string, d time.Duration) {
		speed.Observe(path, d)
		if opts.Observe != nil {
			opts.Observe(path, d)
		}
	})
	checker := &healthChecker{ping: opts.Store.Ping, now: time.Now}
	// A client that reports its own state feeds health; any other Asker
	// leaves Jev reported as unknown, never as healthy.
	if s, ok := opts.Jev.(interface{ Status() jev.Status }); ok {
		checker.jev = s.Status
	}
	broker := events.NewBroker(opts.Store)
	runner := intake.NewRunner(opts.Blobs, opts.Store, svc)
	runner.OCR = opts.OCR
	f := &filer{
		observe: speed.Observe,
		run:     runner.Run,
		expand:  runner.ExpandDrawing,
		expansionFailed: func(orgID, documentID string) {
			_ = opts.Store.ReviewDrawingExpansion(context.Background(), orgID, documentID, "Sheet processing stopped. The original is retained. You can retry processing.")
		},
		splitSlots: make(chan struct{}, 1),
		broker:     broker,
		log:        opts.Log,
		timeout:    opts.FilingTimeout,
		slots:      make(chan struct{}, defaultFilingSlots),
		inflight:   map[string]struct{}{},
	}
	if opts.OCR != nil {
		f.isOCR = func(ctx context.Context, orgID, documentID string) bool {
			doc, err := opts.Store.GetDocument(ctx, orgID, documentID)
			return err == nil && strings.HasPrefix(doc.Reason, "ocr_")
		}
	}
	reader := &invoiceReader{
		store:      opts.Store,
		blobs:      opts.Blobs,
		ask:        opts.Jev,
		thresholds: opts.InvoiceThresholds,
		broker:     broker,
		log:        opts.Log,
		observe:    speed.Observe,
		timeout:    opts.FilingTimeout,
		slots:      make(chan struct{}, defaultFilingSlots),
		now:        time.Now,
		inflight:   map[string]struct{}{},
	}
	if opts.InvoiceJev != nil {
		reader.ask = opts.InvoiceJev
	}
	if reader.thresholds.QuestionVersion == "" {
		reader.thresholds.QuestionVersion = invoices.QuestionVersion
	}
	reader.claims = opts.ClaimThresholds
	if reader.claims.QuestionVersion == "" {
		reader.claims.QuestionVersion = invoices.ClaimQuestionVersion
	}
	preader := &proposalReader{
		ocr:        opts.ProposalOCR,
		store:      opts.Store,
		blobs:      opts.Blobs,
		ask:        opts.Jev,
		thresholds: opts.ProposalThresholds,
		broker:     broker,
		log:        opts.Log,
		observe:    speed.Observe,
		timeout:    30 * time.Second,
		slots:      make(chan struct{}, 8),
		now:        time.Now,
		inflight:   map[string]struct{}{},
	}
	if opts.ProposalJev != nil {
		preader.ask = opts.ProposalJev
	}
	if preader.thresholds.QuestionVersion == "" {
		preader.thresholds.QuestionVersion = proposals.QuestionVersion
	}
	preader.disciplines = map[string]string{}
	for _, d := range opts.Catalog.Disciplines {
		preader.disciplines[d.ID] = d.Label
	}
	// A tender dropped on a row for a trade only the trades list holds
	// still names its package.
	for _, t := range procurementTrades(Deps{Catalog: opts.Catalog, Knowledge: opts.Knowledge}) {
		preader.disciplines[t.ID] = t.Label
	}
	importer := &programImporter{
		store:      opts.Store,
		blobs:      opts.Blobs,
		ask:        opts.Jev,
		thresholds: opts.ProgramThresholds,
		broker:     broker,
		log:        opts.Log,
		observe:    speed.Observe,
		timeout:    30 * time.Second,
		slots:      make(chan struct{}, 8),
		now:        time.Now,
		inflight:   map[string]struct{}{},
	}
	if opts.ProgramJev != nil {
		importer.ask = opts.ProgramJev
	}
	if importer.thresholds.QuestionVersion == "" {
		importer.thresholds.QuestionVersion = programread.QuestionVersion
	}
	// Reading B runs after the proposal read commits, as its own job with
	// its own question version; the proposal read is unchanged.
	stages := &proposalProgramReader{
		store:      opts.Store,
		blobs:      opts.Blobs,
		ask:        importer.ask,
		thresholds: importer.thresholds,
		broker:     broker,
		log:        opts.Log,
		timeout:    30 * time.Second,
		slots:      make(chan struct{}, 8),
		now:        time.Now,
		inflight:   map[string]struct{}{},
	}
	// A nil list in an interface would not compare equal to nil.
	var models modelList
	if opts.Models != nil {
		models = opts.Models
	}
	var tenders *tenderReader
	if opts.TenderLLM != nil {
		tenders = &tenderReader{store: opts.Store, blobs: opts.Blobs, ask: opts.TenderLLM, render: opts.TenderRender, model: opts.TenderModel, models: models, ocr: opts.ProposalOCR,
			broker: broker, log: opts.Log, observe: speed.Observe, timeout: opts.TenderTimeout, slots: make(chan struct{}, 2), now: time.Now, inflight: map[string]struct{}{}}
		if tenders.timeout <= 0 {
			tenders.timeout = 150 * time.Second
		}
		if opts.TenderOCR != nil {
			tenders.ocr = opts.TenderOCR
		}
		preader.skipPrices = opts.TenderSkipJevPrices
	}
	preader.after = func(orgID, submissionID string, began time.Time) {
		stages.Queue(orgID, submissionID)
		tenders.Queue(orgID, submissionID, began)
	}
	// Both readers return at once; filing itself is unchanged.
	runner.AfterFile = func(orgID, documentID string, text identity.Text) {
		preader.Filed(orgID, documentID, text)
		importer.Filed(orgID, documentID, text)
	}
	closing := make(chan struct{})
	outbox := NewOutbox(opts.Store, opts.Blobs, opts.MailSender, opts.MailFrom, opts.MailSendOn, broker, opts.Log)
	// Temporary files a post left when the process last stopped.
	if opts.Mail != nil {
		if n := RemoveMailTemps(); n > 0 {
			opts.Log.Printf("mail: removed %d temporary files left by an earlier run", n)
		}
	}
	if outbox != nil {
		outbox.GlobalPerDay, outbox.FreeGlobalPerDay = opts.MailGlobalPerDay, opts.MailFreeGlobalPerDay
		if opts.MailRetryDelay > 0 {
			outbox.backoff = []time.Duration{opts.MailRetryDelay}
		}
		go outbox.Loop(closing)
	}
	// Bytes mail stored and no part named (a crash between a put and its
	// record, a sheet whose send was never recorded) go after an hour.
	if opts.Mail != nil || outbox != nil {
		go func() {
			t := time.NewTicker(10 * time.Minute)
			defer t.Stop()
			for {
				select {
				case <-closing:
					return
				case <-t.C:
					sweepStagedBlobs(context.Background(), opts.Store, opts.Blobs, opts.Log.Printf)
				}
			}
		}()
	}
	var work *workRunner
	if opts.Work != nil && opts.Chat != nil {
		// A playbook that does not load leaves work runs off, as a chat
		// prompt that does not load leaves chat off; every screen still works.
		if work, err = newWorkRunner(*opts.Work, opts.Store, broker, opts.Log, speed.Observe); err != nil {
			opts.Log.Printf("work runs: off: %v", err)
			work = nil
		}
	}
	var review *programReviewer
	if opts.Knowledge != nil {
		review = newProgramReviewer(opts.Store, opts.Knowledge, broker, opts.Log, opts.ProgramReviewDelay)
	}
	api := Handler(Deps{
		Store:           opts.Store,
		Blobs:           opts.Blobs,
		PublicOrigin:    opts.PublicOrigin,
		Log:             opts.Log,
		SecureCookie:    opts.SecureCookie,
		MaxUploadBytes:  opts.MaxUploadBytes,
		Uploader:        intake.NewUploader(opts.Blobs, opts.Store),
		Service:         svc,
		Catalog:         opts.Catalog,
		Broker:          broker,
		Filer:           f,
		InvoiceReader:   reader,
		ProposalReader:  preader,
		TenderReader:    tenders,
		Models:          models,
		ProgramImporter: importer,
		ProgramReview:   review,
		Closing:         closing,
		Health:          checker,
		Speed:           speed,
		Budgets:         budgets,

		Knowledge:         opts.Knowledge,
		ProfileThresholds: opts.ProfileThresholds,
		ProfileReading:    opts.ProfileReading,
		ProposalShowCount: opts.ProposalShowCount,
		ResetMail:         opts.ResetMail,
		Billing:           opts.Billing,
		Parties:           opts.Parties,
		SignIn:            opts.SignIn,
		Admins:            opts.Admins,
		Chat:              opts.Chat,
		Work:              work,
		Mail:              opts.Mail,
		Outbox:            outbox,
	})
	mux := http.NewServeMux()
	mux.Handle("/healthz", &publicHealth{checker: checker, backlog: opts.Store.Backlog, log: opts.Log, observe: speed.Observe})
	mux.Handle("/api/", http.StripPrefix("/api", noStore(api)))
	app := spa(opts.Static)
	if opts.DevLogin {
		mux.Handle("GET /dev/login", noStore(devLogin(opts.Store, opts.SecureCookie, opts.Log)))
		// tools/dev.ps1 starts serve in the repo root, so "." is the source tree.
		mux.Handle("GET /dev/build", noStore(devBuild(".", time.Now(), calibrationNotes(importer.thresholds))))
		app = localAppSession(app, opts.Store, opts.SecureCookie, opts.Log)
	}
	mux.Handle("/", app)
	return &Server{handler: secureHeaders(mux), store: opts.Store, filer: f, invoices: reader, proposals: preader, imports: importer, proposalPrograms: stages, tenders: tenders, review: review, closing: closing, outbox: outbox, work: work}, nil
}

// CloseStreams ends open event streams. Clients reconnect from their cursor.
func (s *Server) CloseStreams() {
	s.closeOnce.Do(func() { close(s.closing) })
}

// ServeHTTP serves the whole application.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// WakeEvents delivers background transactions already committed to the log.
func (s *Server) WakeEvents(orgID string) {
	s.filer.broker.Wake(orgID)
}

// Resume restarts filings that were stored but not filed when the process
// last stopped. Each keeps its own org.
func (s *Server) Resume(ctx context.Context) (int, error) {
	pending, err := s.store.PendingIntake(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range pending {
		s.filer.start(p.OrgID, p.DocumentID, false)
	}
	expansions, err := s.store.PendingDrawingExpansions(ctx)
	if err != nil {
		return len(pending), err
	}
	for _, p := range expansions {
		s.filer.startExpansion(p.OrgID, p.DocumentID)
	}
	unread, err := s.store.PendingInvoiceReads(ctx)
	if err != nil {
		return len(pending) + len(expansions), err
	}
	for _, p := range unread {
		s.invoices.Start(p.OrgID, p.InvoiceID, time.Time{}, false)
	}
	reading, err := s.store.PendingSubmissionReads(ctx)
	if err != nil {
		return len(pending) + len(expansions) + len(unread), err
	}
	for _, p := range reading {
		s.proposals.Start(p.OrgID, p.SubmissionID, time.Time{}, false)
	}
	if s.tenders != nil {
		passes, err := s.store.PendingTenderReads(ctx)
		if err != nil {
			return len(pending) + len(expansions) + len(unread) + len(reading), err
		}
		for _, p := range passes {
			s.tenders.Start(p.OrgID, p.SubmissionID, time.Time{})
		}
	}
	// Mail queued when the process stopped is sent now, once each.
	if s.outbox != nil {
		s.outbox.Sweep(ctx, time.Time{})
	}
	// Work runs a restart left behind are put back once their lease has
	// passed (RunWork keeps sweeping); queued ones start now.
	// With background work off, nothing will ever run what is queued or
	// was running: each ends failed, so its screen stops saying it works
	// and its subject is free to ask for again.
	if s.work != nil {
		s.work.sweep(ctx)
		s.work.pump()
	} else if ended, err := s.store.EndWorkRuns(ctx, time.Now(), workOffNote); err != nil {
		return len(pending) + len(expansions) + len(unread) + len(reading), err
	} else {
		for _, run := range ended {
			s.filer.broker.Wake(run.OrgID)
		}
	}
	programs, err := s.store.PendingProposalPrograms(ctx)
	if err != nil {
		return len(pending) + len(expansions) + len(unread) + len(reading), err
	}
	for _, p := range programs {
		s.proposalPrograms.Start(p.OrgID, p.SubmissionID, false)
	}
	imports, err := s.store.PendingProgramImports(ctx)
	if err != nil {
		return len(pending) + len(expansions) + len(unread) + len(reading), err
	}
	for _, ref := range imports {
		// A filing that finished while the process was down never ran the
		// hook; claim it now. A claimed read restarts as it was.
		if refs, err := s.store.ClaimProgramImport(ctx, ref.OrgID, ref.ImportID); err == nil && len(refs) > 0 {
			ref = refs[0]
		}
		s.imports.Start(store.ProgramImportRef{OrgID: ref.OrgID, ImportID: ref.ImportID}, false)
	}
	return len(pending) + len(expansions) + len(unread) + len(reading) + len(imports), nil
}

// Wait blocks until started filings finish or ctx ends. Program reviews not
// yet started are dropped (opening the program runs them again).
func (s *Server) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.filer.wg.Wait()
		s.invoices.wg.Wait()
		s.proposals.wg.Wait()
		s.imports.wg.Wait()
		s.proposalPrograms.wg.Wait()
		if s.tenders != nil {
			s.tenders.wg.Wait()
		}
		if s.outbox != nil {
			s.outbox.wg.Wait()
		}
		if s.work != nil {
			// A run cut off here stays running, so the next start puts it
			// back (work_runner.go).
			s.work.shutdown()
			s.work.wg.Wait()
		}
		s.review.Stop()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// filer runs foreground filings outside the upload request, so a closed tab
// does not abort a filing whose bytes are already stored.
type filer struct {
	isOCR func(context.Context, string, string) bool
	// observe records whole_intake for filings started by an upload or retry.
	observe         func(string, time.Duration)
	run             func(ctx context.Context, orgID, documentID string) error
	expand          func(ctx context.Context, orgID, documentID string) error
	splitSlots      chan struct{}
	expansionFailed func(orgID, documentID string)
	broker          *events.Broker
	log             *log.Logger
	timeout         time.Duration
	slots           chan struct{}
	wg              sync.WaitGroup

	mu       sync.Mutex
	inflight map[string]struct{}
}

// Start files the document unless a filing for it is already running. A
// failure is written as an event so the client can offer a retry.
func (f *filer) Start(orgID, documentID string) {
	f.start(orgID, documentID, true)
}

// start times the filing from here to its event being written when timed.
// Resumed filings are not timed: their clock would start at process restart.
// This is the server's share of whole_intake; the bench's client-side figure
// also includes the final upload byte and SSE delivery.
func (f *filer) start(orgID, documentID string, timed bool) {
	began := time.Now()
	key := orgID + "/" + documentID
	f.mu.Lock()
	if _, busy := f.inflight[key]; busy {
		f.mu.Unlock()
		return
	}
	f.inflight[key] = struct{}{}
	f.mu.Unlock()
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		defer func() {
			f.mu.Lock()
			delete(f.inflight, key)
			f.mu.Unlock()
		}()
		f.slots <- struct{}{}
		defer func() { <-f.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
		err := f.run(ctx, orgID, documentID)
		cancel()
		if err != nil {
			f.log.Printf("filing stopped org=%s document=%s: %v", orgID, documentID, err)
			payload, _ := json.Marshal(map[string]string{"document_id": documentID, "status": store.StatusPending})
			if _, err := f.broker.Commit(context.Background(), orgID, "filing_failed", documentID, string(payload)); err != nil {
				f.log.Printf("filing_failed event not written org=%s: %v", orgID, err)
			}
		}
		f.broker.Wake(orgID)
		if err == nil {
			f.startExpansion(orgID, documentID)
		}
		if timed && f.observe != nil {
			elapsed := time.Since(began)
			// A queue handoff is not a completed filing. OCR has its own gate;
			// do not make whole_intake look faster by counting queued scans.
			if f.isOCR == nil || !f.isOCR(context.Background(), orgID, documentID) {
				f.observe(pathWholeIntake, elapsed)
			}
		}
	}()
}

// Expansion never occupies a foreground filing slot while waiting for later sheets.
func (f *filer) startExpansion(orgID, documentID string) {
	if f.expand == nil {
		return
	}
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		f.splitSlots <- struct{}{}
		defer func() { <-f.splitSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := f.expand(ctx, orgID, documentID); err != nil {
			f.log.Printf("drawing expansion stopped org=%s document=%s: %v", orgID, documentID, err)
			if f.expansionFailed != nil {
				f.expansionFailed(orgID, documentID)
			}
		}
		f.broker.Wake(orgID)
	}()
}

// spa serves built files, and index.html for client routes. Hashed assets
// are immutable; index.html is revalidated so a deploy is picked up.
func spa(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(static, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
		}
		index, err := fs.ReadFile(static, "index.html")
		if err != nil {
			http.Error(w, "web build missing: run npm --prefix web run build", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// secureHeaders keeps the page to its own origin. The SPA uses no external
// scripts, fonts or frames.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
