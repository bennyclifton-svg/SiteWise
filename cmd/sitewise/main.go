package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"sitewise/internal/auth"
	"sitewise/internal/billing"
	"sitewise/internal/chatpick"
	"sitewise/internal/config"
	"sitewise/internal/correspondence"
	"sitewise/internal/files"
	"sitewise/internal/httpapi"
	"sitewise/internal/identity"
	"sitewise/internal/intake"
	"sitewise/internal/invoices"
	"sitewise/internal/jev"
	"sitewise/internal/jobs"
	"sitewise/internal/knowledge"
	"sitewise/internal/latency"
	"sitewise/internal/llm"
	"sitewise/internal/oidc"
	"sitewise/internal/profile"
	"sitewise/internal/programread"
	feeproposals "sitewise/internal/proposals"
	"sitewise/internal/store"
	"sitewise/internal/tender"
	"sitewise/internal/workpick"
	"sitewise/internal/works"
	"sitewise/web"
)

// jevProbeInterval matches the staleness limit in httpapi health: four
// missed probes make Jev unreachable.
const jevProbeInterval = 30 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stderr, os.Stdout))
}

func run(args []string, getenv func(string) string, stderr, stdout io.Writer) int {
	if len(args) > 0 && args[0] == "gate" {
		return latency.RunGate(args[1:], stderr)
	}
	if len(args) > 0 && args[0] == "bootstrap" {
		return runBootstrap(args[1:], getenv, stderr, stdout)
	}
	if len(args) > 0 && args[0] == "set-password" {
		return runSetPassword(args[1:], getenv, os.Stdin, stderr, stdout)
	}
	if len(args) > 0 && args[0] == "set-plan" {
		return runSetPlan(args[1:], getenv, stderr, stdout)
	}
	if len(args) > 0 && args[0] == "serve" {
		return runServe(args[1:], getenv, stderr, stdout)
	}
	if len(args) > 0 && args[0] == "restore-check" {
		return runRestoreCheck(args[1:], getenv, stderr, stdout)
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "sitewise ready model=%s\n", cfg.JevModel)
	return 0
}

// runServe starts the API, event stream and embedded SPA. PDFium and the Jev
// connection are warmed before the listener opens so the first filing is not
// the one that pays for them.
func runServe(args []string, getenv func(string) string, stderr, stdout io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	data := fs.String("data", "data/intake", "intake vocabulary and thresholds directory")
	maxUpload := fs.Int64("max-upload", 200<<20, "largest accepted upload in bytes")
	devLogin := fs.Bool("dev-login", false, "serve GET /dev/login, which signs in as the local owner; loopback only, never in production")
	knowledgeDir := fs.String("knowledge", "knowledge", "building knowledge directory")
	profileThresholds := fs.String("profile-thresholds", "data/profile/thresholds.json", "project profile thresholds")
	profileReading := fs.String("profile-reading", "data/profile/reading.json", "document kinds the project profile reads automatically")
	proposalPolicy := fs.String("proposal-policy", "data/profile/proposals.json", "proposal visibility policy")
	invoiceData := fs.String("invoice-data", "data/invoice", "invoice question thresholds directory")
	claimData := fs.String("claim-data", "data/claim", "progress claim (claim-1) question thresholds directory")
	proposalData := fs.String("proposal-data", "data/proposal", "fee proposal question thresholds directory")
	programData := fs.String("program-data", "data/program", "program file reading thresholds directory")
	registerData := fs.String("register-data", "data/register", "register reply-match thresholds directory")
	mailData := fs.String("mail-data", "data/mail", "email notice-pick thresholds directory")
	chatData := fs.String("chat-data", "data/chat", "chat read-ahead pick (chatpick) thresholds directory")
	workData := fs.String("work-data", "data/work", "work run pick (workpick) thresholds directory")
	provisional := fs.Bool("profile-provisional", false, "apply provisional profile thresholds the owner has not approved yet")
	backlog := fs.Bool("background-backlog", true, "resume profile reading queued before this start; text extraction always resumes")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if *devLogin {
		if err := devLoginAllowed(cfg.Env, *addr); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 2
		}
	}
	signIn, err := signInProviders(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	origin := cfg.PublicOrigin
	if origin == "" {
		origin = localOrigin(*addr)
	}
	logger := log.New(stderr, "", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	blobs, err := files.Open(cfg.FileDir, *maxUpload)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	cat, err := intake.LoadCatalog(*data)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	thresholds, err := intake.LoadThresholds(*data)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	building, err := knowledge.Load(*knowledgeDir)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	profileTh, minNoul := loadProfileThresholds(*profileThresholds, *provisional, logger)
	reading, err := profile.LoadReadPolicy(*profileReading)
	if err != nil {
		fmt.Fprintln(stderr, "profile reading policy: "+err.Error())
		return 1
	}
	proposals, err := works.LoadProposalPolicy(*proposalPolicy)
	if err != nil {
		fmt.Fprintln(stderr, "proposal policy: "+err.Error())
		return 1
	}
	proposalTh, err := feeproposals.LoadThresholds(*proposalData)
	if err != nil {
		fmt.Fprintln(stderr, "proposal thresholds: "+err.Error())
		return 1
	}
	programTh, err := programread.LoadThresholds(*programData)
	if err != nil {
		fmt.Fprintln(stderr, "program thresholds: "+err.Error())
		return 1
	}
	registerTh, err := jobs.LoadRegisterThresholds(*registerData)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	noticeTh, err := correspondence.LoadNoticeThresholds(*mailData)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	chatPickTh, err := chatpick.Load(*chatData)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	workPickTh, err := workpick.Load(*workData)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	invoiceTh, err := invoices.LoadThresholds(*invoiceData)
	if err != nil {
		fmt.Fprintln(stderr, "invoice thresholds: "+err.Error())
		return 1
	}
	claimTh, err := invoices.LoadClaimThresholds(*claimData)
	if err != nil {
		fmt.Fprintln(stderr, "claim thresholds: "+err.Error())
		return 1
	}
	client, err := jev.New(jev.Options{APIKey: cfg.JevAPIKey, Model: cfg.JevModel, Logger: slog.New(slog.NewJSONHandler(stderr, nil)), CompressRequests: true})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if err := identity.Warm(ctx); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if err := client.Warm(ctx); err != nil {
		logger.Printf("jev warm-up failed; filings will show grey until it answers: %v", err)
	}
	// Health judges Jev reachability from this probe, never from a call made
	// for it. It also keeps the pooled connection warm between filings.
	go client.Probe(ctx, jevProbeInterval)
	ocrExecutable := getenv("SITEWISE_TESSERACT")
	if ocrExecutable == "" {
		ocrExecutable = "tesseract"
	}
	ocrPython := getenv("SITEWISE_OCR_PYTHON")
	if ocrPython == "" {
		ocrPython = "python"
	}
	ocr, ocrErr := identity.NewOCR(ocrExecutable, getenv("SITEWISE_TESSDATA"), ocrPython)
	ocrExtract := func(ctx context.Context, path string) (identity.Text, error) {
		if ocrErr != nil {
			return identity.Text{}, identity.ErrOCRUnavailable
		}
		return ocr.Extract(ctx, path)
	}
	if ocrErr != nil {
		logger.Printf("OCR unavailable: %v; text PDFs still file normally", ocrErr)
	}
	// The tender pass: one model, behind each org's own switch. With no key
	// it is off for every org and tenders are read as before.
	var tenderLLM llm.Asker
	var tenderRender tender.Renderer
	var chat *httpapi.Chat
	var work *httpapi.Work
	var models *llm.Catalogue
	if model := llm.New(llm.Options{APIKey: cfg.TenderKey, OpenRouterKey: cfg.OpenRouterKey, Logger: slog.New(slog.NewJSONHandler(stderr, nil))}); model.On() {
		tenderLLM = model
		if models = model.Models(); models != nil {
			logger.Printf("model calls go through OpenRouter; each organisation's owner picks its models on the Account page")
			// Read the list now, so no request waits on it and a model that
			// must reason is known before its first call.
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if list, err := models.Models(ctx); err != nil {
					logger.Printf("model list: not read yet: %v", err)
				} else {
					logger.Printf("model list: %d models", len(list))
				}
			}()
		}
		if ocrErr != nil {
			logger.Printf("tender pass: page images need the OCR helper's Python (pypdfium2, Pillow); until it is installed PDF tenders are not read by the model")
		} else {
			tenderRender = func(ctx context.Context, path string, pages []int) (map[int]string, error) {
				images, err := ocr.Pages(ctx, path, pages)
				if err != nil {
					return nil, err
				}
				out := make(map[int]string, len(images))
				for _, img := range images {
					out[img.Page] = img.JPEG
				}
				return out, nil
			}
		}
		logger.Printf("tender pass: on, model %s", cfg.TenderModel)
		// Chat shares the client (and so its slots and breaker) and sits
		// behind the same org switch.
		prompt, err := httpapi.LoadChatPrompt(filepath.Join(*knowledgeDir, "chat"))
		if err != nil {
			logger.Printf("chat: off, the prompt could not be read: %v", err)
		} else {
			chat = &httpapi.Chat{Model: model, On: model.On, Name: cfg.ChatModel, Prompt: prompt, Think: cfg.ChatThinking}
			if chat.Synonyms, chat.SystemTerms, err = httpapi.LoadChatWords(*knowledgeDir); err != nil {
				logger.Printf("chat: search vocabulary not loaded: %v", err)
			}
			logger.Printf("chat: on, model %s", cfg.ChatModel)
			// Jev's pick of what a question reads ahead: on only with a
			// cut-off and for the orgs named, "*" for every org.
			switch orgs := strings.TrimSpace(getenv("SITEWISE_CHAT_PICK_ORGS")); {
			case !chatPickTh.On():
				logger.Printf("chat pick: off, no cut-off in %s", *chatData)
			case orgs == "":
				logger.Printf("chat pick: off, SITEWISE_CHAT_PICK_ORGS names no organisation")
			default:
				chat.Pick = &httpapi.ChatPick{Ask: client, Thresholds: chatPickTh}
				if orgs != "*" {
					chat.Pick.Orgs = map[string]bool{}
					for _, id := range strings.Split(orgs, ",") {
						chat.Pick.Orgs[strings.TrimSpace(id)] = true
					}
				}
				logger.Printf("chat pick: on (%s), cut-off %.2f, at most %d places, organisations %s", chatpick.Version, chatPickTh.Cutoff, chatPickTh.Cap, orgs)
			}
			// Background work runs: the same key on a client of their own,
			// so a long run never holds chat's slots or trips its breaker
			// (docs/plans/2026-12-08-work-runs.md).
			workModel := llm.New(llm.Options{APIKey: cfg.TenderKey, OpenRouterKey: cfg.OpenRouterKey, Logger: slog.New(slog.NewJSONHandler(stderr, nil))})
			work = &httpapi.Work{Model: workModel, On: workModel.On, Name: cfg.WorkModel, CapUSD: cfg.WorkCapUSD,
				Jev: client, Thresholds: workPickTh, Playbooks: filepath.Join(*knowledgeDir, "playbooks")}
			logger.Printf("work runs: on, model %s, cap US$%.2f a month per organisation (an estimate)", cfg.WorkModel, cfg.WorkCapUSD)
		}
	}
	srv, err := httpapi.New(httpapi.Options{
		TenderLLM:            tenderLLM,
		Models:               models,
		Chat:                 chat,
		Work:                 work,
		Mail:                 httpapi.NewMailIn(cfg.MailInDomain, cfg.MailgunSigningKey),
		NoticeThresholds:     noticeTh,
		MailSender:           mailSender(cfg),
		MailFrom:             cfg.MailFrom,
		MailGlobalPerDay:     cfg.MailSendDailyCap,
		MailFreeGlobalPerDay: cfg.MailSendFreeDailyCap,
		MailSendOn:           cfg.MailSend,
		TenderSkipJevPrices:  cfg.TenderSkipJevPrices,
		TenderModel:          cfg.TenderModel,
		TenderRender:         tenderRender,
		TenderOCR: func(ctx context.Context, path string, text identity.Text) (identity.Text, error) {
			if ocrErr != nil {
				return text, identity.ErrOCRUnavailable
			}
			return ocr.ReadMissing(ctx, path, text, tender.MaxImagePages)
		},
		ProposalOCR: func(ctx context.Context, path string, text identity.Text) (identity.Text, error) {
			if ocrErr != nil {
				text.Incomplete = true
				return text, identity.ErrOCRUnavailable
			}
			return ocr.ReadMissingPages(ctx, path, text)
		},
		OCR:          ocrExtract,
		Store:        st,
		Blobs:        blobs,
		Jev:          client,
		Catalog:      cat,
		Thresholds:   thresholds,
		Static:       web.Dist(),
		PublicOrigin: origin,
		SecureCookie: cfg.Env == "production",
		DevLogin:     *devLogin,
		ResetMail:    resetMail(cfg, *devLogin, logger),
		Billing:      billingFrom(cfg.Stripe),
		// People from outside the host organisation: off unless the
		// server says so (docs/plans/2026-12-02-correspondence-remaining-slices.md).
		Parties: strings.TrimSpace(getenv("SITEWISE_PARTIES")) == "1",
		// Sign in with Google or Microsoft: a button for each provider whose
		// client id and secret are set.
		SignIn: signIn,
		// SiteWise's own administrators, by sign-in address; none is off.
		Admins:         httpapi.AdminEmails(getenv("SITEWISE_ADMIN_EMAILS")),
		MaxUploadBytes: *maxUpload,
		Log:            logger,

		Knowledge:          building,
		ProfileThresholds:  profileTh,
		ProfileReading:     reading,
		ProposalShowCount:  proposals.ShowCount,
		InvoiceThresholds:  invoiceTh,
		ClaimThresholds:    claimTh,
		ProposalThresholds: proposalTh,
		ProgramThresholds:  programTh,
	})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	// Passages, labels, evidence and the project profile run in the
	// background; filing keeps its slots and the interactive Jev reserve.
	worker := &jobs.Worker{Store: st, Ask: client, Catalog: building, Source: jobs.FullSource(st, blobs),
		MinNoul: minNoul, Profile: profileTh, Reading: reading, ProgramThresholds: programTh, RegisterThresholds: registerTh}
	ocrService, err := intake.NewService(st, client, cat, thresholds)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ocrRunner := intake.NewRunner(blobs, st, ocrService)
	ocrRunner.OCR = ocrExtract
	ocrRunner.Wake = srv.WakeEvents
	ocrRunner.AfterFile = srv.ProposalFiled
	worker.OCR = ocrRunner.RunOCR
	worker.AfterEvidence = srv.ProfileRead
	visual := &intake.VisualReader{Store: st, Blobs: blobs, Ask: client, Render: ocr.Visual}
	worker.Visual = visual.Run
	if !*backlog {
		worker.Since = time.Now()
		logger.Printf("background: old profile reading stays queued; text extraction always resumes")
	}
	go jobs.RunBackground(ctx, worker, 2*time.Second, logger.Printf)
	go srv.RunInvoiceRechecks(ctx, 10*time.Second)
	go srv.RunProposalRechecks(ctx, 15*time.Second)
	go srv.RunTenderRetries(ctx, 15*time.Second)
	go srv.RunProgramImportRechecks(ctx, 15*time.Second)
	go srv.RunProposalProgramRechecks(ctx, 15*time.Second)
	go srv.RunWork(ctx, 30*time.Second)
	if n, err := srv.Resume(ctx); err != nil {
		logger.Printf("resume failed: %v", err)
	} else if n > 0 {
		logger.Printf("resumed %d filings", n)
	}
	return listen(ctx, &http.Server{Addr: *addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}, srv, logger, stdout, cfg.JevModel)
}

// loadProfileThresholds applies profile floors only when the owner approved
// them or the operator asked for provisional ones. Otherwise readings are
// stored and nothing is applied, and the log says so.
func loadProfileThresholds(path string, provisional bool, logger *log.Logger) (profile.Thresholds, float64) {
	th, err := profile.LoadThresholds(path)
	if err != nil {
		logger.Printf("profile thresholds not loaded (%v); profile readings are stored but not applied", err)
		return profile.Thresholds{Amber: map[string]float64{}, Green: map[string]*float64{}}, 0
	}
	if !th.Approved && !provisional {
		logger.Printf("profile thresholds %s are not owner-approved; run with -profile-provisional to apply them", th.Version)
		return profile.Thresholds{Version: th.Version, Amber: map[string]float64{}, Green: map[string]*float64{}}, 0
	}
	return th, th.LabelMinNoul
}

func listen(ctx context.Context, hs *http.Server, srv *httpapi.Server, logger *log.Logger, stdout io.Writer, model string) int {
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	fmt.Fprintf(stdout, "sitewise listening addr=%s model=%s\n", hs.Addr, model)
	select {
	case err := <-errc:
		logger.Printf("listen: %v", err)
		return 1
	case <-ctx.Done():
	}
	// A graceful stop can wait on in-flight reading; say so, and let a second
	// Ctrl-C end it at once. Unfinished filings resume on the next start.
	fmt.Fprintln(stdout, "stopping: finishing in-flight work (up to 20s); press Ctrl-C again to stop now")
	force := make(chan os.Signal, 1)
	signal.Notify(force, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-force
		fmt.Fprintln(stdout, "stopped now; unfinished filings resume on next start")
		os.Exit(1)
	}()
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Event streams never go idle on their own; end them so Shutdown can.
	hs.RegisterOnShutdown(srv.CloseStreams)
	if err := hs.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		logger.Printf("shutdown: %v", err)
	}
	if err := srv.Wait(shutdown); err != nil {
		logger.Printf("filings still running at shutdown resume on next start: %v", err)
	}
	return 0
}

// devLoginAllowed keeps the sign-in shortcut to this machine: it is refused in
// production and on any address another machine could reach.
func devLoginAllowed(env, addr string) error {
	if env == "production" {
		return errors.New("-dev-login is not allowed in production")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-dev-login: %w", err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("-dev-login needs a loopback address such as 127.0.0.1, not %q", addr)
}

// localOrigin is the development origin when none is configured. Production
// config requires SITEWISE_PUBLIC_ORIGIN.
// signInProviders builds Google and Microsoft sign-in from
// SITEWISE_{GOOGLE,MICROSOFT}_CLIENT_ID and _SECRET. A provider with neither
// set is off; one with only one of the two set stops the server, so a
// half-made setting is never mistaken for "off".
func signInProviders(getenv func(string) string) (map[string]*oidc.Provider, error) {
	out := map[string]*oidc.Provider{}
	for _, name := range []string{oidc.Google, oidc.Microsoft} {
		prefix := "SITEWISE_" + strings.ToUpper(name) + "_CLIENT_"
		id, secret := strings.TrimSpace(getenv(prefix+"ID")), strings.TrimSpace(getenv(prefix+"SECRET"))
		if id == "" && secret == "" {
			continue
		}
		p, err := oidc.New(name, id, secret)
		if err != nil {
			return nil, fmt.Errorf("%v: set both %sID and %sSECRET, or neither", err, prefix, prefix)
		}
		out[name] = p
	}
	return out, nil
}

func localOrigin(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func runBootstrap(args []string, getenv func(string) string, stderr, stdout io.Writer) int {
	fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	org := fs.String("org", "", "organisation name")
	email := fs.String("email", "", "admin email")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *org == "" || *email == "" {
		fmt.Fprintln(stderr, "bootstrap requires -org and -email")
		return 2
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	var mail auth.Mailer = &auth.Sink{}
	if cfg.Env == "production" {
		mail = smtpMail(cfg)
	}
	raw, _, err := auth.Bootstrap(ctx, st, mail, *org, *email, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	fmt.Fprintln(stdout, raw)
	return 0
}

// mailSender is the one send path's relay:
// the same SMTP settings as account mail. Without them nothing is sent and
// Send says so.
func mailSender(cfg config.Config) correspondence.Sender {
	if cfg.SMTPAddr == "" || cfg.MailFrom == "" {
		return nil
	}
	return correspondence.SMTP{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Password: cfg.SMTPPassword}
}

func smtpMail(cfg config.Config) auth.SMTP {
	return auth.SMTP{Addr: cfg.SMTPAddr, From: cfg.MailFrom, User: cfg.SMTPUser, Password: cfg.SMTPPassword}
}

// resetMail picks how password reset links leave the server. Production
// always has SMTP (config refuses to start without it). Local dev without
// SMTP prints the link to the log, and only behind -dev-login.
func resetMail(cfg config.Config, devLogin bool, logger *log.Logger) auth.ResetMailer {
	if cfg.SMTPAddr != "" && cfg.MailFrom != "" {
		return smtpMail(cfg)
	}
	if devLogin {
		return auth.DevResetMail{Log: logger}
	}
	return nil
}

// billingFrom turns on paid plans and limits when Stripe is configured.
// Config already refuses production without it.
func billingFrom(s config.Stripe) *httpapi.Billing {
	if !s.Enabled() {
		return nil
	}
	return &httpapi.Billing{
		Stripe:        billing.Client{Key: s.SecretKey, HTTP: &http.Client{Timeout: 10 * time.Second}},
		WebhookSecret: s.WebhookSecret,
		TaxRateID:     s.TaxRateID,
		Prices:        s.Prices,
	}
}

// runSetPlan is the operator's override for a comped or test org. A later
// Stripe event for that org replaces it.
func runSetPlan(args []string, getenv func(string) string, stderr, stdout io.Writer) int {
	fs := flag.NewFlagSet("set-plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	org := fs.String("org", "", "org id")
	plan := fs.String("plan", "", "free, starter or team")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *org == "" || (*plan != billing.Free && !billing.Paid(*plan)) {
		fmt.Fprintln(stderr, "set-plan requires -org <id> and -plan free|starter|team")
		return 2
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if err := st.SetPlan(ctx, *org, *plan); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	fmt.Fprintln(stdout, "plan set:", *org, *plan)
	return 0
}

// runSetPassword gives an existing user a password, for accounts made by
// invite before sign-up existed. The password is read from stdin so it never
// lands in shell history.
func runSetPassword(args []string, getenv func(string) string, stdin io.Reader, stderr, stdout io.Writer) int {
	fs := flag.NewFlagSet("set-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	email := fs.String("email", "", "the user's email")
	org := fs.String("org", "", "org id, when the email is in more than one org")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	normal, err := auth.NormalEmail(*email)
	if err != nil {
		fmt.Fprintln(stderr, "set-password requires a valid -email")
		return 2
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(stderr, "set-password reads the new password from stdin")
		return 2
	}
	hash, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	switch err := st.SetPassword(ctx, *org, normal, hash); {
	case errors.Is(err, store.ErrNotFound):
		fmt.Fprintln(stderr, "no single user has that email; pass -org to choose one")
		return 1
	case errors.Is(err, store.ErrEmailTaken):
		fmt.Fprintln(stderr, "another account already signs in with that email")
		return 1
	case err != nil:
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	fmt.Fprintln(stdout, "password set for", normal)
	return 0
}
