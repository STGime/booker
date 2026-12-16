// Command api runs the booking HTTP API.
//
// Environment:
//
//	PORT                 listen port (default 8080)
//	STORE                memory | eurobase (default memory)
//	EUROBASE_PROJECT     Eurobase project name (STORE=eurobase)
//	EUROBASE_API_KEY     Eurobase secret key eb_sk_… (STORE=eurobase)
//	EUROBASE_PREFIX      table prefix (default bk_)
//	ADMIN_TOKEN          bearer token for /v1/admin (admin disabled if empty)
//	ALLOWED_ORIGINS      comma-separated CORS origins, * for any (default *)
//	SEED_FIXTURE         1 = store the Schwarzlicht-Insel demo venue if missing
//	SEED_BOOKINGS        n = fill the coming week and the three before it (n rounds, up to 5) of DEMO_VENUE (or the fixture) with sample bookings
//	                     (memory store only; for local development and product screenshots)
//	BACKFILL_GUEST_KEYS  venue ids: set guest keys on bookings written before them
//	BACKUPS              1 = daily venue backups into the storage (default with STORE=eurobase)
//	BACKUP_HOUR          venue-local hour after which the daily backup runs (default 3)
//	QUESTIONS_TO         where "Ask us!" questions (demo and website) are emailed (optional; they are listed in the platform area)
//	DEMO_ACCESS          1 (default) = confirmed waiting-list addresses get a demo login (needs DEMO_VENUE, APP_URL)
//	ROBOT_KEY            key for the robot check (default: derived from EUROBASE_API_KEY and PROXY_SECRET)
//	CRON_SECRET          enables scheduled jobs by HTTP (POST / {"job","secret"}), for
//	                     servers that scale to zero; then set BACKUPS=0
//	SIMULATE_PAYMENTS    1 = enable the dev payment endpoint
//	RESEND_API_KEY       send booking emails through Resend (else they are only logged)
//	WEBHOOKS_ALLOW_PRIVATE  1 = webhooks may use http:// and local addresses (development only)
//	MAIL_FROM            sending address (default reservations@ the brand domain)
//	MAIL_DAILY_LIMIT     emails per venue and 24 hours (default 500)
//	WIDGET_SCRIPT        where venues' booking pages (/book/<venue>) load the widget (default /widget.js)
//	MOLLIE_CLIENT_ID     with MOLLIE_CLIENT_SECRET: Mollie Connect (venues' own accounts for guests' deposits; test mode unless ENVIRONMENT=prod)
//	APP_URL              the admin app's address, for buttons in platform emails
//	REQUIRE_DPA          1 = no bookings until an admin accepted the data processing agreement (default: on when ENVIRONMENT is set)
//	TESTING_ONLY         1 = the public testing phase: only superusers create venues, no paywall, no billing, no plan limits
//	                     (default: 1 on ENVIRONMENT=prod, else 0)
//	MOLLIE_API_KEY       the venues' subscriptions (test_… or live_…; empty: the paywall asks to write to support)
//	VAT_ENABLED          1 = charge VAT on the subscriptions (the tiers' prices are net); off: no VAT (not registered)
//	VAT_ID               the company's VAT number (needed with VAT_ENABLED)
//	VAT_RATE             the Estonian VAT rate in percent (default 24)
//	PUBLIC_URL           where the API is reached from outside, for images in emails (default: APP_URL's origin)
//	SITE_URL             the marketing site (waiting-list confirmation links; default https://<brand domain>)
//	WAITLIST             0 = close the waiting list (default open)
//	DEMO_VENUE           id of the venue in the site's live widget (stored if missing; bookings there go away after an hour)
//	DEMO_VENUE_NAME      its name (default "Demo Bowling & Minigolf")
//	FAL_AI_KEY           free-text search in the widget via fal.ai
//	SCALEWAY_LLM_KEY          … or via Scaleway Generative APIs (EU); LLM_PROVIDER=fal|scaleway
//	LLM_MODEL            model id (default Mistral Small 3.2)
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/STGime/booker/internal/connect"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/pow"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
	"github.com/STGime/booker/internal/webhook"
	"github.com/STGime/booker/packages/brand"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var st store.Store
	switch env("STORE", "memory") {
	case "eurobase":
		eb := store.NewEurobase(os.Getenv("EUROBASE_PROJECT"), os.Getenv("EUROBASE_API_KEY"), env("EUROBASE_PREFIX", "bk_"))
		if eb.Key == "" || os.Getenv("EUROBASE_PROJECT") == "" {
			log.Error("EUROBASE_PROJECT and EUROBASE_API_KEY are required for STORE=eurobase")
			os.Exit(1)
		}
		if err := eb.Migrate(ctx); err != nil {
			log.Error("migrate", "err", err)
			os.Exit(1)
		}
		st = eb
	default:
		st = store.NewMemory()
	}
	svc := booking.New(st)
	svc.Background = func(f func()) { go f() }
	if env("SEED_FIXTURE", "") == "1" {
		if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
			log.Error("seed", "err", err)
			os.Exit(1)
		}
	}
	// Our own daily venue backups into the storage (until venues have a
	// database with pg_dump). On by default with the Eurobase store.
	hour, err := strconv.Atoi(env("BACKUP_HOUR", "3"))
	if err != nil || hour < 0 || hour > 23 {
		log.Warn("BACKUP_HOUR must be 0-23, using 3", "value", os.Getenv("BACKUP_HOUR"))
		hour = 3
	}
	if env("BACKUPS", map[bool]string{true: "1", false: "0"}[env("STORE", "memory") == "eurobase"]) == "1" {
		go func() {
			for {
				for _, err := range svc.DailyBackups(context.Background(), hour) {
					log.Error("backup", "err", err)
				}
				time.Sleep(10 * time.Minute)
			}
		}()
		log.Info("daily backups on", "hour", hour, "keep_days", booking.BackupKeepDays)
	}
	// BACKFILL_GUEST_KEYS=venue-a,venue-b: give older bookings their guest key
	for _, id := range strings.Split(env("BACKFILL_GUEST_KEYS", ""), ",") {
		if id = strings.TrimSpace(id); id != "" {
			n, err := svc.BackfillGuestKeys(ctx, id)
			log.Info("guest keys backfilled", "venue", id, "bookings", n, "err", err)
		}
	}
	// French: switched off until LANG_FR=1 (the website, admin app and widget
	// are built with the same setting).
	engine.SetFrench(os.Getenv("LANG_FR") == "1")
	log.Info("languages", "offered", engine.Langs)
	testing := env("TESTING_ONLY", map[bool]string{true: "1", false: "0"}[os.Getenv("ENVIRONMENT") == "prod"]) == "1"
	if testing {
		log.Info("testing phase: only superusers create venues, no paywall, no billing")
	}
	// no bookings before the data processing agreement is accepted: on in
	// every deployment (ENVIRONMENT set), off for a local run
	requireDPA := env("REQUIRE_DPA", map[bool]string{true: "1", false: "0"}[os.Getenv("ENVIRONMENT") != ""]) == "1"
	cfg := httpapi.Config{
		TestingOnly:      testing,
		RequireDPA:       requireDPA,
		AdminToken:       os.Getenv("ADMIN_TOKEN"),
		AllowedOrigins:   origins(env("ALLOWED_ORIGINS", "*")),
		SimulatePayments: env("SIMULATE_PAYMENTS", "") == "1",
		Superusers:       origins(env("SUPERUSERS", "")),
		CronSecret:       os.Getenv("CRON_SECRET"),
		CronBackupHour:   hour,
		ProxySecret:      os.Getenv("PROXY_SECRET"),
	}
	// Sign-in for venue staff: Eurobase Auth of the same project (AUTH=0
	// turns it off; with STORE=memory set AUTH=eurobase to use it).
	if a := env("AUTH", map[bool]string{true: "eurobase", false: "0"}[env("STORE", "memory") == "eurobase"]); a == "eurobase" {
		project, key := os.Getenv("EUROBASE_PROJECT"), os.Getenv("EUROBASE_API_KEY")
		if project == "" || key == "" || os.Getenv("EUROBASE_PROJECT_ID") == "" {
			log.Error("AUTH=eurobase needs EUROBASE_PROJECT, EUROBASE_API_KEY and EUROBASE_PROJECT_ID (the token audience)")
			os.Exit(1)
		}
		base := env("EUROBASE_URL", "https://"+project+".eurobase.app")
		cfg.Auth = &auth.Eurobase{BaseURL: base, SecretKey: key, ProjectID: os.Getenv("EUROBASE_PROJECT_ID")}
		cfg.AuthURL, cfg.AuthPublicKey = base, os.Getenv("EUROBASE_PUBLIC_KEY")
		log.Info("sign-in with Eurobase Auth", "url", base, "superusers", len(cfg.Superusers), "public_key_set", cfg.AuthPublicKey != "")
	}
	// Booking emails through Resend (RESEND_API_KEY); without a key they
	// are only logged. MAIL_FROM: the sending address on a domain verified
	// in Resend; the display name is the venue's.
	var sender notify.Sender = notify.LogSender{}
	if k := os.Getenv("RESEND_API_KEY"); k != "" {
		sender = &notify.Resend{APIKey: k}
	}
	limit, _ := strconv.Atoi(env("MAIL_DAILY_LIMIT", "0"))
	cfg.Notifier = &notify.Notifier{Svc: svc, Sender: sender, From: env("MAIL_FROM", "reservations@"+brand.Get().Domain), DailyLimit: limit,
		AppURL: os.Getenv("APP_URL"), PublicURL: publicURL()}
	log.Info("email", "provider", map[bool]string{true: "resend", false: "log only"}[os.Getenv("RESEND_API_KEY") != ""], "from", cfg.Notifier.From)
	// Webhooks to venues' endpoints (WEBHOOKS_ALLOW_PRIVATE=1: also http://
	// and local addresses, for development only).
	cfg.Webhooks = &webhook.Service{Store: st, Now: svc.Now, AllowPrivate: os.Getenv("WEBHOOKS_ALLOW_PRIVATE") == "1"}
	if cfg.Webhooks.AllowPrivate {
		log.Warn("WEBHOOKS_ALLOW_PRIVATE=1: webhooks may reach local and private addresses; never use this outside development")
	}
	// The marketing site's waiting list (double opt-in) and live demo.
	if env("WAITLIST", "1") == "1" {
		cfg.Waitlist = &waitlist.Service{Store: st, Sender: sender, SiteURL: env("SITE_URL", "https://"+brand.Get().Domain),
			From: notify.FromHeader(brand.Get().MailFromName, cfg.Notifier.From)}
	}
	if cfg.DemoVenue = os.Getenv("DEMO_VENUE"); cfg.DemoVenue != "" {
		if err := httpapi.SeedDemo(ctx, svc, cfg.DemoVenue, env("DEMO_VENUE_NAME", "Demo Bowling & Minigolf")); err != nil {
			log.Error("demo venue", "err", err)
			os.Exit(1)
		}
	}
	if n, _ := strconv.Atoi(env("SEED_BOOKINGS", "0")); n > 0 && env("STORE", "memory") == "memory" {
		// the three weeks before too (as if booked then), so guests have visits
		venue, real := env("DEMO_VENUE", fixture.Schwarzlicht().ID), svc.Now
		for w := 3; w >= 0; w-- {
			svc.Now = func() time.Time { return real().AddDate(0, 0, -7*w) }
			for range min(n, 5) {
				svc.FillSampleWeek(ctx, venue)
			}
		}
		svc.Now = real
	}
	// Trying the app: confirmed waiting-list addresses get a password for
	// their own copy of the demo venue (DEMO_ACCESS=0 turns it off).
	if cfg.Waitlist != nil && cfg.DemoVenue != "" && env("DEMO_ACCESS", "1") == "1" && os.Getenv("APP_URL") != "" {
		cfg.Waitlist.Demo, cfg.Waitlist.AppURL = true, os.Getenv("APP_URL")
		cfg.QuestionsTo = os.Getenv("QUESTIONS_TO")
		log.Info("demo access for the waiting list", "app", cfg.Waitlist.AppURL)
	}
	// The free-text search in the widget: the model only reads the text
	// (email addresses and phone numbers removed first, see
	// assistant.Redact) and the venue's offers and opening days; times and
	// prices come from the engine. Mistral via fal.ai (also in production,
	// no personal data is sent) or via Scaleway Generative APIs (EU).
	switch provider := env("LLM_PROVIDER", map[bool]string{true: "scaleway", false: "fal"}[os.Getenv("SCALEWAY_LLM_KEY") != ""]); {
	case provider == "scaleway" && os.Getenv("SCALEWAY_LLM_KEY") != "":
		cfg.Assistant = &assistant.Assistant{Svc: svc, LLM: &assistant.Scaleway{Key: os.Getenv("SCALEWAY_LLM_KEY"), URL: os.Getenv("LLM_URL"), Model: env("LLM_MODEL", "mistral-small-3.2-24b-instruct-2506")}}
	case provider == "fal" && os.Getenv("FAL_AI_KEY") != "":
		cfg.Assistant = &assistant.Assistant{Svc: svc, LLM: &assistant.Fal{Key: os.Getenv("FAL_AI_KEY"), URL: os.Getenv("LLM_URL"), Model: env("LLM_MODEL", "mistralai/mistral-small-3.2-24b-instruct")}}
	}
	log.Info("assistant", "on", cfg.Assistant != nil, "model", env("LLM_MODEL", "default"))
	// The robot check in front of it needs one secret on all instances:
	// ROBOT_KEY, else derived from the secrets every instance has. Used
	// answers are kept in the store, so each works once on any instance.
	if k := os.Getenv("ROBOT_KEY") + "\x00" + os.Getenv("EUROBASE_API_KEY") + "\x00" + os.Getenv("PROXY_SECRET"); k != "\x00\x00" {
		// demo sessions are signed with a key from the same secrets
		ses := sha256.Sum256([]byte("booker demo session\x00" + k))
		cfg.SessionKey = ses[:]
		sum := sha256.Sum256([]byte("booker robot check\x00" + k))
		cfg.Robot = &pow.Issuer{Secret: hex.EncodeToString(sum[:]), Claim: st.ClaimOnce}
	} else if env("STORE", "memory") != "memory" {
		log.Warn("robot check: no ROBOT_KEY, EUROBASE_API_KEY or PROXY_SECRET; a random key works on one instance only")
	}
	// The venues' subscriptions (Mollie calls back at PUBLIC_URL/v1/billing/mollie).
	if os.Getenv("MOLLIE_API_KEY") != "" && cfg.TestingOnly {
		log.Info("billing off: the testing phase (TESTING_ONLY)")
		os.Unsetenv("MOLLIE_API_KEY")
	}
	if k := os.Getenv("MOLLIE_API_KEY"); k != "" && (publicURL() == "" || os.Getenv("APP_URL") == "") {
		log.Error("billing off: MOLLIE_API_KEY needs APP_URL (and PUBLIC_URL unless the API is on APP_URL's host)")
	} else if k != "" {
		mode := mollie.EnvTest
		if strings.HasPrefix(k, "live_") {
			mode = mollie.EnvLive
		}
		if mode == mollie.EnvLive && os.Getenv("ENVIRONMENT") != "prod" {
			log.Error("a live Mollie key outside production (ENVIRONMENT=prod): refusing to start")
			os.Exit(1)
		}
		tax, err := taxConfig()
		if err != nil {
			log.Error("VAT: " + err.Error())
			os.Exit(1)
		}
		cfg.Billing = &billing.Service{Svc: svc, Mollie: mollie.NewClient(mollie.Config{APIKey: k, Env: mode}),
			WebhookURL: strings.TrimRight(publicURL(), "/") + "/v1/billing/mollie", ReturnURL: os.Getenv("APP_URL"), Tax: tax}
		log.Info("billing: Mollie", "mode", mode, "webhook", cfg.Billing.WebhookURL, "vat", tax.Enabled, "vat_rate_bp", tax.RateBP)
	}
	// Mollie Connect: venues connect their own Mollie account for guests'
	// deposits (test mode outside production)
	if id, sec := os.Getenv("MOLLIE_CLIENT_ID"), os.Getenv("MOLLIE_CLIENT_SECRET"); id != "" && sec != "" {
		if publicURL() == "" || os.Getenv("APP_URL") == "" {
			log.Error("Mollie Connect off: needs APP_URL (and PUBLIC_URL unless the API is on APP_URL's host)")
		} else {
			cfg.Connect = &connect.Service{Store: st, OAuth: &mollie.OAuth{ClientID: id, ClientSecret: sec},
				RedirectURI: publicURL() + "/v1/mollie/connect/callback", Testmode: os.Getenv("ENVIRONMENT") != "prod"}
			log.Info("Mollie Connect on", "callback", cfg.Connect.RedirectURI, "testmode", cfg.Connect.Testmode)
		}
	}
	cfg.AppURL, cfg.PublicURL = os.Getenv("APP_URL"), publicURL()
	cfg.IndexPages, cfg.WidgetScript = os.Getenv("ENVIRONMENT") == "prod", os.Getenv("WIDGET_SCRIPT")
	api := httpapi.New(svc, cfg)
	if b := cfg.Billing; b != nil {
		// VAT switched on or off (or its rate changed): the running
		// subscriptions' next charges follow
		go func() {
			for _, err := range b.SyncPrices(context.Background()) {
				log.Error("billing: subscription amount", "err", err)
			}
		}()
	}
	// Reminders, retries and housekeeping: the "emails" cron job on
	// serverless hosting, else a loop in this process.
	if cfg.CronSecret == "" {
		go func() {
			for {
				time.Sleep(5 * time.Minute)
				for _, err := range append(cfg.Notifier.Retry(context.Background()), api.Housekeeping(context.Background())...) {
					log.Error("emails", "err", err)
				}
			}
		}()
	}
	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: api, ReadTimeout: 5 * time.Minute, // uploads of up to 20 MB on slow lines
		ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "product", brand.Get().Name, "addr", srv.Addr, "store", env("STORE", "memory"))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("server", "err", err)
		os.Exit(1)
	}
	// let background email sends finish (each has its own timeout)
	api.WaitEmails()
}

func origins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// publicURL: the API's address from outside (images in emails). The API is
// served on the same host as the admin app (/v1/), so APP_URL's origin.
func publicURL() string {
	if u := os.Getenv("PUBLIC_URL"); u != "" {
		return strings.TrimSuffix(u, "/")
	}
	u, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// taxConfig: VAT on the subscriptions (VAT_ENABLED, VAT_ID, VAT_RATE).
func taxConfig() (billing.TaxConfig, error) {
	c := billing.TaxConfig{Enabled: os.Getenv("VAT_ENABLED") == "1", SellerVATID: billing.NormVATID(os.Getenv("VAT_ID")), RateBP: 2400}
	if r := os.Getenv("VAT_RATE"); r != "" {
		f, err := strconv.ParseFloat(r, 64)
		if err != nil || f <= 0 || f >= 100 {
			return c, fmt.Errorf("VAT_RATE %q: a percentage, e.g. 24", r)
		}
		c.RateBP = int(math.Round(f * 100))
	}
	if c.Enabled && (!billing.ValidVATID(c.SellerVATID) || !strings.HasPrefix(c.SellerVATID, "EE")) {
		return c, fmt.Errorf("VAT_ENABLED needs VAT_ID, the company's Estonian VAT number (EE…)")
	}
	return c, nil
}
