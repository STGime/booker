// Package httpapi exposes the booking service over HTTP: public endpoints for
// the widget and guest manage links, and token-protected admin endpoints.
package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/connect"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/pow"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
	"github.com/STGime/booker/internal/webhook"
	"github.com/STGime/booker/packages/brand"
)

// Config for the API server.
type Config struct {
	// Billing: the venues' subscriptions through Mollie (nil or without
	// a key: payments not set up; the paywall then says so).
	Billing        *billing.Service
	AdminToken     string
	AllowedOrigins []string // "*" allows any origin (widget on any site)
	// IndexPages: search engines may list the venues' booking pages
	// (production only).
	IndexPages bool
	// WidgetScript: where booking pages load the widget from (default
	// "/widget.js", served next to the API by the web container).
	WidgetScript string
	// Connect: venues' own Mollie accounts for guests' deposits (nil: off).
	Connect *connect.Service
	// AppURL: the admin app (where Mollie Connect returns to); PublicURL:
	// where the API is reached from outside (Mollie's webhooks).
	AppURL, PublicURL string
	// SimulatePayments enables POST /v1/bookings/{id}/pay for development
	// until the Mollie integration lands.
	SimulatePayments bool
	// Pusher sends push notifications (nil: Web Push with the platform's
	// VAPID keys).
	Pusher Pusher
	// BookingsPerMinute per client IP (0 = 20).
	BookingsPerMinute int
	// Auth checks signed-in venue staff (Eurobase Auth); nil = only the
	// admin token works.
	Auth Authenticator
	// Superusers: emails (confirmed accounts) that may open every venue
	// and the platform area.
	Superusers []string
	// AuthURL and AuthPublicKey: where the admin app signs in (Eurobase
	// project URL and its public key), served at /v1/auth/config.
	AuthURL, AuthPublicKey string
	// CronSecret enables POST / for scheduled jobs (see cron.go);
	// CronBackupHour: venue-local hour after which the daily backup runs.
	CronSecret     string
	CronBackupHour int
	// ProxySecret: requests carrying it in X-Proxy-Secret (our own nginx)
	// are trusted for the client address in X-Client-IP, for rate limits.
	ProxySecret string
	// Notifier sends booking emails; nil sends none.
	Notifier *notify.Notifier
	// Webhooks reports booking events to venues' endpoints; nil = off.
	Webhooks *webhook.Service
	// Assistant answers free-text questions in the widget; nil = off.
	Assistant *assistant.Assistant
	// Waitlist runs the marketing site's waiting list; nil = closed.
	Waitlist *waitlist.Service
	// DemoVenue: the venue the marketing site shows in its live widget.
	// Its bookings are cancelled again an hour after they were made (the
	// emails job); it is on trial, so it sends no emails.
	DemoVenue string
	// TestingOnly: the public testing phase (production until launch):
	// only superusers create venues, nothing is ever paywalled or billed;
	// the public gets the demo and the waiting list.
	TestingOnly bool
	// RequireDPA: venues take bookings only once an admin accepted the
	// data processing agreement (the website's demo and demo sessions
	// excepted). On in every deployment; off in tests.
	RequireDPA bool
	// QuestionsTo: where "Ask us!" questions are emailed ("" = only kept
	// for the platform area).
	QuestionsTo string
	// SessionKey signs demo sessions (demo.go); the same on every instance.
	// nil = a random one (fine for one instance).
	SessionKey []byte
	// Robot: the proof-of-work check (ALTCHA) in front of the assistant.
	// Its secret must be the same on every instance; nil makes one with a
	// random secret (fine for one instance).
	Robot *pow.Issuer
}

// API is the HTTP handler.
type API struct {
	started    time.Time // this process (overdue housekeeping)
	svc        *booking.Service
	cfg        Config
	push       pushKeys
	mux        *http.ServeMux
	lim        *limiter
	quoteLim   *limiter
	roles      roleCache
	mollieLim  *limiter
	access     accessCache
	mails      sync.WaitGroup
	askLim     *limiter
	askDay     *limiter
	askTrial   *limiter
	askAll     *limiter
	msgLim     *limiter // inbox messages per venue and day
	findIP     *limiter // Find my booking: per client address and hour
	findAddr   *limiter // Find my booking: per venue and address and day
	grants     grantCache
	imgLim     *limiter // email images per client address
	imgUp      *limiter // email image uploads per venue
	demoIP     *limiter // demo sign-ins per client address
	demoMail   *limiter // demo sign-ins per address
	questLim   *limiter // questions per demo session
	sessionKey []byte
	askIP      *limiter // questions per client address and day (per instance, like all limiters here)
	transferIP *limiter // bank transfers chosen per client address and day
	chLim      *limiter // challenges per client address
	// the waiting list: sign-ups and confirmations per address, emails per hour
	wlJoin, wlConfirm, wlWide, wlMails *limiter
	siteQWide, siteQAddr, siteQAll     *limiter // "Ask us!" on the website
	keyLim                             *limiter // per API key
	badKey                             *limiter // failed API key lookups per client address
}

// New builds the handler.
func New(svc *booking.Service, cfg Config) *API {
	if cfg.BookingsPerMinute == 0 {
		cfg.BookingsPerMinute = 20
	}
	a := &API{started: time.Now(), svc: svc, cfg: cfg, mux: http.NewServeMux(), lim: newLimiter(cfg.BookingsPerMinute, time.Minute),
		quoteLim: newLimiter(240, time.Minute), keyLim: newLimiter(600, time.Minute), badKey: newLimiter(20, time.Minute),
		askLim: newLimiter(10, time.Minute), askDay: newLimiter(500, 24*time.Hour),
		askTrial: newLimiter(50, 24*time.Hour), askAll: newLimiter(5000, 24*time.Hour), msgLim: newLimiter(30, 24*time.Hour), findIP: newLimiter(10, time.Hour), findAddr: newLimiter(3, 24*time.Hour),
		askIP: newLimiter(30, 24*time.Hour), transferIP: newLimiter(5, 24*time.Hour), imgLim: newLimiter(300, time.Minute), imgUp: newLimiter(EmailImagesPerHour, time.Hour), demoIP: newLimiter(20, 10*time.Minute), demoMail: newLimiter(10, time.Hour), questLim: newLimiter(QuestionsPerHour, time.Hour), chLim: newLimiter(30, time.Minute), mollieLim: newLimiter(120, time.Minute),
		wlJoin: newLimiter(5, 10*time.Minute), wlConfirm: newLimiter(20, 10*time.Minute), wlWide: newLimiter(30, time.Hour), wlMails: newLimiter(300, time.Hour),
		siteQWide: newLimiter(10, time.Hour), siteQAddr: newLimiter(5, 24*time.Hour), siteQAll: newLimiter(60, time.Hour)}
	a.sessionKey = a.cfg.SessionKey
	if len(a.sessionKey) == 0 {
		a.sessionKey = make([]byte, 32)
		_, _ = rand.Read(a.sessionKey)
	}
	if a.cfg.Robot == nil {
		key := make([]byte, 32)
		_, _ = rand.Read(key)
		a.cfg.Robot = &pow.Issuer{Secret: hex.EncodeToString(key)}
	}
	if a.cfg.Robot.Claim == nil {
		a.cfg.Robot.Claim = svc.Store.ClaimOnce // used answers, shared by all instances
	}
	// online payment of deposits: only simulated so far (guests' deposits
	// go to the venue's own Mollie account once that is connected); without
	// it they are paid by bank transfer or on site
	if !cfg.SimulatePayments && svc.OnlinePayments == nil {
		// connected, and in the plan (Pro): a venue that moves to Basic
		// takes deposits by transfer or on site again
		svc.OnlinePayments = func(id string) bool {
			ctx := context.Background()
			return cfg.Connect.Connected(ctx, id) && svc.NeedFeature(ctx, id, booking.FeaturePayments) == nil
		}
	}
	if cfg.RequireDPA {
		svc.DPAExempt = func(id string) bool { return id != "" && id == cfg.DemoVenue || store.IsSandbox(id) }
	}
	// plan features: the website's demo, demo sessions and the testing
	// phase get everything (like the paywall, accessOf)
	full := svc.FullFeatures
	svc.FullFeatures = func(id string) bool {
		return cfg.TestingOnly || id != "" && id == cfg.DemoVenue || store.IsSandbox(id) || full != nil && full(id)
	}
	if w := cfg.Webhooks; w != nil && w.Allowed == nil {
		w.Allowed = func(ctx context.Context, venueID string) bool {
			return svc.NeedFeature(ctx, venueID, booking.FeatureWebhooks) == nil
		}
	}
	if b := a.cfg.Billing; b != nil {
		b.Changed = a.access.forget
		b.Notify = a.billingNotify
		b.Paid = a.invoicePaid
	}
	if w := cfg.Waitlist; w != nil {
		// the overall email budget, and sending after the answer
		w.Gate = func() bool { return a.wlMails.allow("all") }
		w.Go = func(f func()) {
			a.mails.Add(1)
			go func() {
				defer a.mails.Done()
				f()
			}()
		}
	}
	m := idMux{a.mux}
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "product": brand.Get().Name})
	})
	m.HandleFunc("GET /v1/openapi.json", a.openapi)
	a.cpRoutes(m) // CentralPlanner-shaped /api/… (cpcompat.go)
	m.HandleFunc("GET /v1/venues/{venue}", a.venue)
	m.HandleFunc("GET /book/{venue}", a.bookingPage)
	m.HandleFunc("GET /v1/venues/{venue}/pictures/{pic}", a.picture)
	m.HandleFunc("GET /v1/venues/{venue}/availability", a.open(a.availability))
	m.HandleFunc("GET /v1/venues/{venue}/availability/range", a.open(a.availabilityRange))
	m.HandleFunc("GET /v1/docs", a.docs)
	m.HandleFunc("GET /v1/docs/{file}", a.docsAsset)
	m.HandleFunc("GET /v1/admin/venues/{venue}/bookings", a.view(a.listBookings))
	m.HandleFunc("GET /v1/admin/venues/{venue}/bookings/export", a.person(a.bookingsExport))
	m.HandleFunc("POST /v1/admin/venues/{venue}/bookings/import", a.person(a.importBookings))
	m.HandleFunc("GET /v1/admin/venues/{venue}/billing", a.person(a.billingView))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/checkout", a.person(a.billingCheckout))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/pay-now", a.person(a.billingPayNow))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/billing/details", a.person(a.billingDetails))
	m.HandleFunc("GET /v1/admin/venues/{venue}/messages", a.person(a.venueInbox))
	m.HandleFunc("POST /v1/admin/venues/{venue}/messages", a.person(a.venueStartThread))
	m.HandleFunc("GET /v1/admin/venues/{venue}/messages/{thread}", a.person(a.venueReadThread))
	m.HandleFunc("POST /v1/admin/venues/{venue}/messages/{thread}", a.person(a.venueReply))
	m.HandleFunc("GET /v1/admin/venues/{venue}/access-log", a.person(a.accessLog))
	m.HandleFunc("GET /v1/admin/venues/{venue}/dpa", a.person(a.dpaView))
	m.HandleFunc("POST /v1/admin/venues/{venue}/dpa", a.person(a.dpaAccept))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/payment-method", a.person(a.billingMethod))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/cancel", a.person(a.billingCancel))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/tier", a.person(a.billingTier))
	m.HandleFunc("POST /v1/admin/venues/{venue}/billing/resume", a.person(a.billingResume))
	m.HandleFunc("POST /v1/billing/mollie", a.mollieWebhook)
	m.HandleFunc("GET /v1/admin/venues/{venue}/billing/invoices/{number}", a.person(a.invoicePDF))
	m.HandleFunc("GET /v1/venues/{venue}/suggest", a.open(a.suggest))
	m.HandleFunc("POST /v1/venues/{venue}/bookings", a.limited(a.open(a.createBooking)))
	m.HandleFunc("POST /v1/venues/{venue}/quote", a.limitedBy(a.quoteLim, a.open(a.quote)))
	m.HandleFunc("GET /v1/venues/{venue}/challenge", a.limitedBy(a.chLim, a.open(a.challenge)))
	m.HandleFunc("POST /v1/venues/{venue}/ask", a.limitedBy(a.askLim, a.open(a.ask)))
	m.HandleFunc("POST /v1/venues/{venue}/find-booking", a.open(a.findBooking))
	m.HandleFunc("GET /v1/bookings/{id}", a.getBooking)
	m.HandleFunc("POST /v1/bookings/{id}/cancel", a.cancelBooking)
	m.HandleFunc("PATCH /v1/bookings/{id}", a.limited(a.open(a.changeBooking)))
	m.HandleFunc("POST /v1/bookings/{id}/pay", a.payDeposit)
	m.HandleFunc("POST /v1/mollie/deposits", a.mollieDeposit)
	m.HandleFunc("GET /v1/mollie/connect/callback", a.mollieCallback)
	m.HandleFunc("GET /v1/admin/venues/{venue}/mollie", a.person(a.mollieStatus))
	m.HandleFunc("POST /v1/admin/venues/{venue}/mollie/connect", a.person(a.mollieConnect))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/mollie", a.person(a.mollieDisconnect))
	m.HandleFunc("POST /v1/bookings/{id}/transfer", a.limitedBy(a.transferIP, a.chooseTransfer))
	m.HandleFunc("GET /v1/newsletter/{id}", a.limited(a.newsletterPage))
	m.HandleFunc("POST /v1/newsletter/{id}", a.limited(a.newsletterPage))

	m.HandleFunc("POST /{$}", a.cron)
	m.HandleFunc("POST /v1/waitlist", a.limitedBy(a.wlJoin, a.joinWaitlist))
	m.HandleFunc("POST /v1/waitlist/confirm", a.limitedBy(a.wlConfirm, a.confirmWaitlist))
	m.HandleFunc("GET /v1/platform/waitlist", a.super(a.platformWaitlist))
	m.HandleFunc("DELETE /v1/platform/waitlist/{id}", a.super(a.deleteWaitlist))
	m.HandleFunc("GET /v1/auth/config", a.authConfig)
	m.HandleFunc("GET /v1/me", a.signedIn(a.me))
	m.HandleFunc("POST /v1/demo/login", a.limitedBy(a.demoIP, a.demoLogin))
	m.HandleFunc("POST /v1/demo/logout", a.demoLogout)
	m.HandleFunc("POST /v1/demo/question", a.signedIn(a.demoQuestion))
	m.HandleFunc("POST /v1/questions", a.siteQuestion)
	m.HandleFunc("GET /v1/platform/questions", a.super(a.platformQuestions))
	m.HandleFunc("POST /v1/platform/questions/{id}/answered", a.super(a.answerQuestion))
	m.HandleFunc("DELETE /v1/platform/questions/{id}", a.super(a.deleteQuestion))
	m.HandleFunc("POST /v1/me/venues", a.signedIn(a.createVenue))
	m.HandleFunc("GET /v1/admin/venues/{venue}/members", a.person(a.members))
	m.HandleFunc("GET /v1/admin/venues/{venue}/api-keys", a.person(a.apiKeys))
	m.HandleFunc("GET /v1/admin/venues/{venue}/webhooks", a.person(a.listWebhooks))
	m.HandleFunc("POST /v1/admin/venues/{venue}/webhooks", a.person(a.createWebhook))
	m.HandleFunc("PATCH /v1/admin/venues/{venue}/webhooks/{id}", a.person(a.updateWebhook))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/webhooks/{id}", a.person(a.deleteWebhook))
	m.HandleFunc("POST /v1/admin/venues/{venue}/webhooks/{id}/secret", a.person(a.rotateWebhook))
	m.HandleFunc("POST /v1/admin/venues/{venue}/webhooks/{id}/test", a.person(a.testWebhook))
	m.HandleFunc("GET /v1/admin/venues/{venue}/webhooks/{id}/deliveries", a.person(a.webhookDeliveries))
	m.HandleFunc("POST /v1/admin/venues/{venue}/api-keys", a.person(a.createAPIKey))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/api-keys/{id}", a.person(a.revokeAPIKey))
	m.HandleFunc("POST /v1/admin/venues/{venue}/members", a.person(a.addMember))
	m.HandleFunc("PATCH /v1/admin/venues/{venue}/members/{user}", a.person(a.changeMember))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/members/{user}", a.person(a.removeMember))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/invites/{id}", a.person(a.withdrawInvite))

	m.HandleFunc("GET /v1/admin/venues/{venue}/day", a.view(a.day))
	m.HandleFunc("GET /v1/admin/venues/{venue}/load", a.view(a.dayLoads))
	m.HandleFunc("GET /v1/admin/venues/{venue}/check", a.view(a.quickCheck))
	m.HandleFunc("POST /v1/admin/venues/{venue}/pictures", a.admin(a.addPicture))
	m.HandleFunc("GET /v1/admin/venues/{venue}/config", a.view(a.getConfig))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/config", a.admin(a.putConfig))
	m.HandleFunc("POST /v1/admin/venues/{venue}/config/validate", a.admin(a.validateConfig))
	m.HandleFunc("POST /v1/admin/venues/{venue}/bookings", a.book(a.staffBooking))
	m.HandleFunc("POST /v1/admin/venues/{venue}/series", a.book(a.bookSeries))
	m.HandleFunc("GET /v1/admin/venues/{venue}/backups", a.person(a.backups))
	m.HandleFunc("POST /v1/admin/venues/{venue}/backups", a.person(a.createBackup))
	m.HandleFunc("GET /v1/admin/venues/{venue}/backups/{name}", a.person(a.downloadBackup))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/backups/{name}", a.person(a.deleteBackup))
	m.HandleFunc("POST /v1/admin/venues/{venue}/backups/{name}/restore", a.person(a.restoreStoredBackup))
	m.HandleFunc("POST /v1/admin/venues/{venue}/restore", a.person(a.restoreUploadedBackup))
	m.HandleFunc("GET /v1/admin/venues/{venue}/guests", a.book(a.guests))
	m.HandleFunc("GET /v1/admin/venues/{venue}/guests/{key}", a.book(a.guest))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/guests/{key}/note", a.book(a.guestNote))
	m.HandleFunc("POST /v1/admin/venues/{venue}/guests", a.book(a.createGuest))
	m.HandleFunc("POST /v1/admin/venues/{venue}/guests/import", a.person(a.importGuests))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/guests/{key}/profile", a.book(a.guestProfile))
	m.HandleFunc("POST /v1/admin/venues/{venue}/guests/{key}/merge", a.book(a.mergeGuest))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/guests/{key}/tags", a.book(a.guestTags))
	m.HandleFunc("POST /v1/admin/venues/{venue}/guests/{key}/newsletter/withdraw", a.book(a.withdrawNewsletter))
	m.HandleFunc("POST /v1/admin/venues/{venue}/guests/{key}/newsletter/resend", a.bookPerson(a.resendNewsletter))
	m.HandleFunc("GET /v1/admin/venues/{venue}/newsletter/subscribers", a.person(a.newsletterSubscribers))
	m.HandleFunc("GET /v1/admin/venues/{venue}/guest-tags", a.book(a.venueTags))
	m.HandleFunc("GET /v1/admin/venues/{venue}/guests/{key}/export", a.person(a.guestExport))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/guests/{key}", a.person(a.forgetGuest))
	m.HandleFunc("POST /v1/admin/bookings/{id}/restore", a.book(a.restore))
	m.HandleFunc("GET /v1/admin/bookings/{id}/attachments", a.view(a.attachments))
	m.HandleFunc("POST /v1/admin/bookings/{id}/attachments", a.book(a.addAttachment))
	m.HandleFunc("GET /v1/admin/bookings/{id}/attachments/{att}", a.view(a.downloadAttachment))
	m.HandleFunc("DELETE /v1/admin/bookings/{id}/attachments/{att}", a.book(a.deleteAttachment))
	m.HandleFunc("POST /v1/admin/venues/{venue}/blocks", a.book(a.addBlock))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/blocks/{id}", a.book(a.removeBlock))
	m.HandleFunc("POST /v1/admin/venues/{venue}/slot-discounts", a.admin(a.addSlotDiscount))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/slot-discounts/{id}", a.admin(a.removeSlotDiscount))
	m.HandleFunc("POST /v1/admin/bookings/{id}/cancel", a.book(a.adminCancel))
	m.HandleFunc("POST /v1/admin/bookings/{id}/confirm", a.book(a.adminConfirm))
	m.HandleFunc("POST /v1/admin/bookings/{id}/transfer-received", a.book(a.transferReceived))
	m.HandleFunc("GET /v1/admin/bookings/{id}/history", a.view(a.bookingHistory))
	m.HandleFunc("GET /v1/push/key", a.pushKey)
	m.HandleFunc("POST /v1/admin/venues/{venue}/push", a.viewPerson(a.pushSubscribe))
	m.HandleFunc("DELETE /v1/admin/venues/{venue}/push", a.viewPerson(a.pushUnsubscribe))
	m.HandleFunc("POST /v1/admin/bookings/{id}/decline", a.book(a.adminDecline))
	m.HandleFunc("POST /v1/admin/bookings/{id}/stage", a.book(a.adminStage))
	m.HandleFunc("PUT /v1/admin/bookings/{id}/fields", a.book(a.adminFields))
	m.HandleFunc("POST /v1/admin/bookings/{id}/change", a.book(a.adminChange))
	m.HandleFunc("GET /v1/platform/venues", a.super(a.platformVenues))
	m.HandleFunc("GET /v1/platform/overview", a.super(a.platformOverview))
	m.HandleFunc("POST /v1/platform/venues/{venue}/access", a.super(a.grantAccess))
	m.HandleFunc("GET /v1/platform/inbox", a.super(a.platformInbox))
	m.HandleFunc("POST /v1/platform/inbox", a.super(a.platformStartThread))
	m.HandleFunc("GET /v1/platform/inbox/{thread}", a.super(a.platformReadThread))
	m.HandleFunc("POST /v1/platform/inbox/{thread}", a.super(a.platformReply))
	m.HandleFunc("PUT /v1/platform/inbox/{thread}", a.super(a.platformThreadStatus))
	m.HandleFunc("GET /v1/platform/saved-replies", a.super(a.savedReplies))
	m.HandleFunc("PUT /v1/platform/saved-replies", a.super(a.putSavedReplies))
	m.HandleFunc("POST /v1/platform/attention/snooze", a.super(a.platformSnooze))
	m.HandleFunc("PUT /v1/platform/venues/{venue}/plan", a.super(a.setPlan))
	m.HandleFunc("GET /v1/platform/users", a.super(a.platformUsers))
	m.HandleFunc("POST /v1/platform/users/{user}/suspend", a.super(a.suspendUser))
	m.HandleFunc("POST /v1/platform/messages", a.super(a.platformMessage))
	m.HandleFunc("GET /v1/platform/emails", a.super(a.platformEmails))
	m.HandleFunc("PUT /v1/platform/emails", a.super(a.putPlatformEmails))
	m.HandleFunc("POST /v1/platform/emails/preview", a.super(a.platformPreview))
	m.HandleFunc("POST /v1/platform/emails/test", a.super(a.platformTest))
	m.HandleFunc("GET /v1/admin/venues/{venue}/emails/defaults", a.book(a.emailDefaults))
	m.HandleFunc("POST /v1/admin/venues/{venue}/emails/preview", a.admin(a.emailPreview))
	m.HandleFunc("PUT /v1/admin/venues/{venue}/email-image", a.admin(a.uploadEmailImage))
	m.HandleFunc("GET /v1/venues/{venue}/email-image/{name}", a.limitedBy(a.imgLim, a.emailImage))
	m.HandleFunc("POST /v1/admin/venues/{venue}/emails/test", a.person(a.emailTest))
	m.HandleFunc("GET /v1/admin/bookings/{id}/emails", a.view(a.bookingEmails))
	m.HandleFunc("POST /v1/admin/bookings/{id}/emails", a.book(a.resendEmail))
	return a
}

type idMux struct{ *http.ServeMux }

func (m idMux) HandleFunc(pattern string, h http.HandlerFunc) {
	m.ServeMux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if validIDs(w, r) {
			h(w, r)
		}
	})
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.cors(w, r)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !uploadRoute(r) { // file uploads set their own, larger limit
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}
	a.mux.ServeHTTP(w, r)
}

// uploadRoute: the admin routes that take files.
func uploadRoute(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/admin/"), "/")
	return strings.HasPrefix(r.URL.Path, "/v1/admin/") &&
		(len(p) == 3 && (p[0] == "bookings" && p[2] == "attachments" || p[0] == "venues" && (p[2] == "restore" || p[2] == "pictures")) ||
			len(p) == 4 && p[0] == "venues" && (p[2] == "guests" || p[2] == "bookings") && p[3] == "import")
}

var idRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// validIDs rejects path ids that are not plain identifiers before they reach
// storage filters.
func validIDs(w http.ResponseWriter, r *http.Request) bool {
	for _, k := range []string{"venue", "id", "user"} {
		if v := r.PathValue(k); v != "" && !idRe.MatchString(v) {
			writeJSON(w, 404, apiError{Code: "not_found", Message: "not found"})
			return false
		}
	}
	return true
}

func (a *API) cors(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return
	}
	for _, o := range a.cfg.AllowedOrigins {
		if o == "*" || strings.EqualFold(o, origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Manage-Token, X-Api-Key")
			w.Header().Set("Access-Control-Max-Age", "600")
			return
		}
	}
}

// ---- errors ----

type apiError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// statusOf maps the service's error codes (booking.ErrorCode) to HTTP.
var statusOf = map[string]int{
	"rate_limited": 429, "plan_required": 403, "dpa_required": 403,
	"not_found": 404, "unknown_offer": 404, "unavailable": 409, "in_past": 409, "block_overlap": 409,
	"invalid_guests": 400, "invalid_duration": 400, "invalid_date": 400, "invalid_selection": 400, "invalid_seating": 400, "invalid_fields": 400,
	"invalid_request": 400, "forbidden": 403, "future_bookings": 409, "transfers_outstanding": 409, "file_type": 415, "invalid_backup": 400, "wrong_state": 409, "busy": 409, "too_late": 409, "not_online": 409,
	"last_owner": 409, "too_many_venues": 409, "guest_exists": 409, "no_account": 404, "unauthorized": 401, "account_suspended": 403, "email_not_confirmed": 403,
}

func fail(w http.ResponseWriter, err error) {
	code := booking.ErrorCode(err)
	status, ok := statusOf[code]
	if !ok {
		status, code = http.StatusInternalServerError, "internal"
	}
	var pe *booking.PlanError
	if errors.As(err, &pe) {
		writeJSON(w, 403, apiError{Code: code, Message: err.Error(), Details: map[string]any{"feature": pe.Feature, "tier": pe.Tier, "limit": pe.Limit}})
		return
	}
	var ce *engine.ConfigError
	if errors.As(err, &ce) {
		writeJSON(w, 400, apiError{Code: "invalid_config", Message: ce.Error(), Details: ce})
		return
	}
	msg := err.Error()
	if status == 500 {
		slog.Error("request failed", "err", err)
		msg = "internal error"
	}
	writeJSON(w, status, apiError{Code: code, Message: msg})
}

func bad(w http.ResponseWriter, msg string) {
	writeJSON(w, 400, apiError{Code: "invalid_request", Message: msg})
}

// ---- middleware ----

func (a *API) limited(h http.HandlerFunc) http.HandlerFunc { return a.limitedBy(a.lim, h) }

// clientIP: the address rate limits count per. Behind our nginx every
// request comes from the proxy, which passes the guest's address with
// the shared secret; any other caller is counted by its own address.
func (a *API) clientIP(r *http.Request) string {
	if a.cfg.ProxySecret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Proxy-Secret")), []byte(a.cfg.ProxySecret)) == 1 {
		if ip := strings.TrimSpace(r.Header.Get("X-Client-IP")); net.ParseIP(ip) != nil {
			return limitKey(ip)
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return limitKey(ip)
}

// limitKey: one key per IPv4 address, per /64 for IPv6 (one connection
// usually has a whole /64).
func limitKey(ip string) string {
	p := net.ParseIP(ip)
	if p == nil || p.To4() != nil {
		return ip
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func (a *API) limitedBy(lim *limiter, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(a.clientIP(r)) {
			writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many requests"})
			return
		}
		h(w, r)
	}
}

type limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(n int, window time.Duration) *limiter {
	return &limiter{n: n, window: window, hits: map[string][]time.Time{}}
}

// used: key's hits in the current window, and the limit.
func (l *limiter) used(key string) (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, cut := 0, time.Now().Add(-l.window)
	for _, t := range l.hits[key] {
		if t.After(cut) {
			n++
		}
	}
	return n, l.n
}

// full: whether key is at its limit, without counting a hit.
func (l *limiter) full(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.hits[key] {
		if time.Since(t) < l.window {
			n++
		}
	}
	return n >= l.n
}

// undo takes back key's latest hit (a reserved try that turned out fine).
func (l *limiter) undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h := l.hits[key]; len(h) > 0 {
		l.hits[key] = h[:len(h)-1]
	}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			h = append(h, t)
		}
	}
	if len(h) >= l.n {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

// ---- public ----

// PublicVenue is what the widget needs to render.
type PublicVenue struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	TimeZone    string                `json:"timeZone"`
	DefaultLang string                `json:"defaultLang"`
	TimeFormat  string                `json:"timeFormat"`
	Offers      []engine.Offer        `json:"offers"`
	Types       []engine.ResourceType `json:"resourceTypes"`
	// Fields: the booking fields asked online.
	Fields      []engine.Field `json:"fields,omitempty"`
	Theme       engine.Theme   `json:"theme"`
	Contact     engine.Contact `json:"contact"`
	Description engine.I18n    `json:"description,omitempty"`
	// Assistant: the widget may offer the free-text search.
	Assistant bool `json:"assistant"`
	// Newsletter: the consent text by language when the widget offers the
	// venue's newsletter; absent otherwise.
	Newsletter engine.I18n `json:"newsletter,omitempty"`
	// Paused: the venue takes no online bookings right now (its plan).
	Paused bool `json:"paused,omitempty"`
	// FindBooking: guests can have their manage links emailed again (the
	// venue's emails have a manage page).
	FindBooking bool `json:"findBooking,omitempty"`
	// PayLater: deposits can't be paid online here: they are paid by bank
	// transfer (or on site), so the widget doesn't say "pay now".
	PayLater bool `json:"payLater,omitempty"`
}

func (a *API) venue(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	v := e.Venue()
	acc, err := a.accessOf(r.Context(), v.ID)
	if err != nil {
		fail(w, err)
		return
	}
	dpa, err := a.svc.DPAOK(r.Context(), v.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, PublicVenue{Paused: !acc.Open() || !dpa, FindBooking: v.ManagePage(a.cfg.PublicURL) != "", ID: v.ID, Name: v.Name, TimeZone: v.TimeZone, DefaultLang: v.DefaultLang, TimeFormat: timeFormat(v.TimeFormat), Offers: publicOffers(v.Offers), Types: publicTypes(v.ResourceTypes), Fields: onlineFields(v.Fields), Theme: v.Theme, Contact: v.Contact,
		PayLater: a.svc.OnlinePayments != nil && !a.svc.OnlinePayments(v.ID), Description: v.Description, Assistant: a.cfg.Assistant != nil && !v.AssistantOff && a.svc.NeedFeature(r.Context(), v.ID, booking.FeatureAI) == nil, Newsletter: a.newsletterOffer(v)})
}

// newsletterOffer: the consent texts if the widget offers the newsletter
// (only when confirmation emails can link back here).
func (a *API) newsletterOffer(v engine.Venue) engine.I18n {
	if !v.NewsletterOn() || a.cfg.Notifier == nil || a.cfg.Notifier.PublicURL == "" {
		return nil
	}
	out := engine.I18n{}
	for _, l := range engine.Langs {
		out[l] = v.NewsletterText(l)
	}
	return out
}

func parseQuery(r *http.Request) (engine.Query, error) {
	qs := r.URL.Query()
	guests, err1 := strconv.Atoi(qs.Get("guests"))
	dur, err2 := strconv.Atoi(qs.Get("duration"))
	if err1 != nil || err2 != nil {
		return engine.Query{}, errors.New("guests and duration must be numbers")
	}
	return engine.Query{OfferID: qs.Get("offer"), Guests: guests, Date: qs.Get("date"), Duration: engine.Minutes(dur), Channel: engine.Online, Seating: qs.Get("seating")}, nil
}

// Slot is one bookable start for the widget (allocations stay internal).
type Slot struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Price   int64     `json:"price"`
	Deposit int64     `json:"deposit"`
}

func slots(opts []engine.Option) []Slot {
	out := make([]Slot, 0, len(opts))
	for _, o := range opts {
		out = append(out, Slot{o.Start, o.End, o.Price, o.Deposit})
	}
	return out
}

func (a *API) availability(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		bad(w, err.Error())
		return
	}
	// ?booking=<id> with the guest's X-Manage-Token: the times that booking
	// can move to, its own slot included.
	exclude := ""
	if id := r.URL.Query().Get("booking"); id != "" {
		b, err := a.svc.GetByToken(r.Context(), id, r.Header.Get("X-Manage-Token"))
		if err != nil || b.VenueID != r.PathValue("venue") || b.OfferID != q.OfferID {
			fail(w, booking.ErrForbidden)
			return
		}
		exclude = b.ID
	}
	opts, err := a.svc.AvailabilityFor(r.Context(), r.PathValue("venue"), q, exclude)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"slots": slots(opts)})
}

// availabilityRange: the bookable starts of each date from..to (≤14 days).
func (a *API) availabilityRange(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		bad(w, err.Error())
		return
	}
	if !a.quoteLim.allow(a.clientIP(r)) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many requests"})
		return
	}
	days, err := a.svc.AvailabilityRange(r.Context(), r.PathValue("venue"), q, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		fail(w, err)
		return
	}
	type day struct {
		Date  string `json:"date"`
		Slots []Slot `json:"slots"`
	}
	out := []day{}
	for _, d := range days {
		out = append(out, day{d.Date, slots(d.Options)})
	}
	writeJSON(w, 200, map[string]any{"days": out})
}

// listBookings: the venue's bookings by start, a page at a time.
// from/to: dates (YYYY-MM-DD, to included) or RFC 3339 times; default
// today and 30 days on.
func (a *API) listBookings(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	qs := r.URL.Query()
	// a booking reference (from an email or the guest on the phone): its
	// bookings, any date and status
	if ref := qs.Get("ref"); ref != "" {
		bs, err := a.svc.FindByReference(r.Context(), r.PathValue("venue"), ref)
		if err != nil {
			fail(w, err)
			return
		}
		page := booking.BookingPage{Bookings: []store.Booking{}}
		for _, b := range bs {
			page.Bookings = append(page.Bookings, staffView(b))
		}
		writeJSON(w, 200, page)
		return
	}
	parse := func(s string, end bool) (time.Time, bool) {
		if d, err := time.ParseInLocation("2006-01-02", s, e.Location()); err == nil {
			if end {
				d = d.AddDate(0, 0, 1)
			}
			return d, true
		}
		t, err := time.Parse(time.RFC3339, strings.ReplaceAll(s, " ", "+"))
		return t, err == nil
	}
	now := a.svc.Now().In(e.Location())
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, e.Location())
	to := from.AddDate(0, 0, 30)
	if s := qs.Get("from"); s != "" {
		t, ok := parse(s, false)
		if !ok {
			bad(w, "from is a date (YYYY-MM-DD) or an RFC 3339 time")
			return
		}
		from, to = t, t.AddDate(0, 0, 30)
	}
	if s := qs.Get("to"); s != "" {
		t, ok := parse(s, true)
		if !ok {
			bad(w, "to is a date (YYYY-MM-DD) or an RFC 3339 time")
			return
		}
		to = t
	}
	limit := 0
	if s := qs.Get("limit"); s != "" {
		if limit, err = strconv.Atoi(s); err != nil || limit < 1 {
			bad(w, "limit is 1 to 500")
			return
		}
	}
	page, err := a.svc.ListBookings(r.Context(), r.PathValue("venue"), from, to, qs.Get("status"), limit, qs.Get("cursor"))
	if err != nil {
		fail(w, err)
		return
	}
	for i, b := range page.Bookings {
		page.Bookings[i] = staffView(b)
	}
	writeJSON(w, 200, page)
}

func (a *API) suggest(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		bad(w, err.Error())
		return
	}
	// An unencoded "+01:00" arrives as " 01:00".
	start, err := time.Parse(time.RFC3339, strings.ReplaceAll(r.URL.Query().Get("start"), " ", "+"))
	if err != nil {
		bad(w, "start must be RFC 3339")
		return
	}
	opts, err := a.svc.Suggest(r.Context(), r.PathValue("venue"), q, start, 5)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"slots": slots(opts)})
}

// GuestBooking is the guest's view of a booking.
type GuestBooking struct {
	ID          string           `json:"id"`
	VenueID     string           `json:"venueId"`
	OfferID     string           `json:"offerId"`
	Status      store.Status     `json:"status"`
	Guests      int              `json:"guests"`
	Start       time.Time        `json:"start"`
	End         time.Time        `json:"end"`
	Duration    engine.Minutes   `json:"duration"`
	Name        string           `json:"name"`
	Email       string           `json:"email"`
	Lang        string           `json:"lang"`
	Price       int64            `json:"price"`
	Deposit     int64            `json:"deposit"`
	Lines       []engine.Line    `json:"lines"`
	Selection   engine.Selection `json:"selection"`
	HoldExpires *time.Time       `json:"holdExpires,omitempty"`
	RefundDue   int64            `json:"refundDue,omitempty"`
	// Date: the business date (a 00:30 start can belong to the day before).
	Date string `json:"date"`
	// Until when the guest can change or cancel online; absent when the
	// venue doesn't allow it online at all.
	ChangeDeadline *time.Time `json:"changeDeadline,omitempty"`
	CancelDeadline *time.Time `json:"cancelDeadline,omitempty"`
	// Fixed: parts the guest can't change online (time, duration, guests).
	Fixed       []string `json:"fixed,omitempty"`
	ManageToken string   `json:"manageToken,omitempty"`
	// Transfer: the bank transfer the guest can choose (or chose) for the
	// deposit; absent when not offered.
	Transfer *booking.TransferInfo `json:"transfer,omitempty"`
}

func (a *API) guestView(ctx context.Context, b store.Booking, withToken bool) GuestBooking {
	g := guestView(b, withToken)
	if e, err := a.svc.Engine(ctx, b.VenueID); err == nil {
		if o, ok := e.Offer(b.OfferID); ok && b.Status != store.Cancelled {
			if o.Policy.GuestChanges() {
				ch := o.Policy.GuestChangeDeadline(b.Start, b.PaymentID != "" && b.Deposit > 0)
				g.ChangeDeadline, g.Fixed = &ch, o.Policy.Fixed
			}
			if !o.Policy.NoCancel {
				cn := o.Policy.CancelDeadline(b.Start)
				g.CancelDeadline = &cn
			}
		}
	}
	g.Transfer = a.svc.Transfer(ctx, b)
	return g
}

func guestView(b store.Booking, withToken bool) GuestBooking {
	g := GuestBooking{RefundDue: b.RefundDue, Date: b.Date, ID: b.ID, VenueID: b.VenueID, OfferID: b.OfferID, Status: b.Status, Guests: b.Guests,
		Start: b.Start, End: b.End, Duration: b.Duration, Name: b.Name, Email: b.Email, Lang: b.Lang,
		Price: b.Price, Deposit: b.Deposit, Lines: b.Lines, Selection: b.Selection, HoldExpires: b.HoldExpires}
	if withToken {
		g.ManageToken = b.ManageToken
	}
	return g
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func (a *API) createBooking(w http.ResponseWriter, r *http.Request) {
	var req booking.Request
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	req.Channel = engine.Online
	b, err := a.svc.Book(r.Context(), r.PathValue("venue"), req)
	if errors.Is(err, engine.ErrUnavailable) {
		// Offer alternatives right away so the widget can show them.
		alts, _ := a.svc.Suggest(r.Context(), r.PathValue("venue"),
			engine.Query{OfferID: req.OfferID, Guests: req.Guests, Date: req.Date, Duration: req.Duration, Channel: engine.Online, Seating: req.Seating}, req.Start, 5)
		writeJSON(w, 409, apiError{Code: "unavailable", Message: "slot no longer available", Details: map[string]any{"alternatives": slots(alts)}})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Booked, b, engine.Online, "", true)
	writeJSON(w, 201, a.guestView(r.Context(), b, true))
}

type quoteRequest struct {
	OfferID   string           `json:"offer"`
	Guests    int              `json:"guests"`
	Duration  engine.Minutes   `json:"duration"`
	Selection engine.Selection `json:"selection"`
	// Date and Start (optional): the chosen time, for its price by time
	Date  string    `json:"date"`
	Start time.Time `json:"start"`
}

func (a *API) quote(w http.ResponseWriter, r *http.Request) {
	var req quoteRequest
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	q, err := a.svc.QuoteAt(r.Context(), r.PathValue("venue"), req.OfferID, req.Guests, req.Duration, req.Selection, req.Date, req.Start)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, q)
}

func (a *API) guestBooking(r *http.Request) (store.Booking, error) {
	// header only: tokens in URLs end up in logs and Referer headers
	return a.svc.GetByToken(r.Context(), r.PathValue("id"), r.Header.Get("X-Manage-Token"))
}

func (a *API) getBooking(w http.ResponseWriter, r *http.Request) {
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden // don't reveal which ids exist
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, a.guestView(r.Context(), b, false))
}

func (a *API) cancelBooking(w http.ResponseWriter, r *http.Request) {
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden
	}
	if err != nil {
		fail(w, err)
		return
	}
	b, before, err := a.svc.CancelReport(r.Context(), b.ID, engine.Online)
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Cancelled, b, engine.Online, before, true)
	writeJSON(w, 200, a.guestView(r.Context(), b, false))
}

func (a *API) changeBooking(w http.ResponseWriter, r *http.Request) {
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden
	}
	if err != nil {
		fail(w, err)
		return
	}
	var req booking.ChangeRequest
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	req.Channel, req.Resources = engine.Online, nil // guests can't pick lanes
	before := b.Status
	b, err = a.svc.Change(r.Context(), b.ID, req)
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Changed, b, engine.Online, before, true)
	writeJSON(w, 200, a.guestView(r.Context(), b, false))
}

func (a *API) adminChange(w http.ResponseWriter, r *http.Request) {
	var req booking.ChangeRequest
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	req.Channel = engine.Staff
	if following(r) {
		res, err := a.svc.ChangeSeries(r.Context(), r.PathValue("id"), req)
		if err != nil {
			fail(w, err)
			return
		}
		a.notifySeries(r, notify.SeriesChanged, res, "")
		writeJSON(w, 200, res)
		return
	}
	b, err := a.svc.Change(r.Context(), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Changed, b, engine.Staff, "", emailGuest(r))
	writeJSON(w, 200, staffView(b))
}

func (a *API) simulatePay(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.SimulatePayments {
		writeJSON(w, 404, apiError{Code: "not_found", Message: "payments are handled by the payment provider"})
		return
	}
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden
	}
	if err != nil {
		fail(w, err)
		return
	}
	before := b.Status
	b, err = a.svc.ConfirmPayment(r.Context(), b.ID, "simulated")
	if err != nil {
		fail(w, err)
		return
	}
	if before == store.PendingPayment {
		a.notify(r.Context(), notify.Paid, b, engine.Online, before, true)
	}
	writeJSON(w, 200, a.guestView(r.Context(), b, false))
}

// ---- admin ----

func (a *API) day(w http.ResponseWriter, r *http.Request) {
	d, err := a.svc.DayView(r.Context(), r.PathValue("venue"), r.URL.Query().Get("date"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (a *API) getConfig(w http.ResponseWriter, r *http.Request) {
	v, err := a.svc.Store.GetVenue(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (a *API) decodeVenue(w http.ResponseWriter, r *http.Request) (engine.Venue, bool) {
	var v engine.Venue
	if err := decode(r, &v); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return v, false
	}
	if v.ID != r.PathValue("venue") {
		bad(w, "venue id in body must match the URL")
		return v, false
	}
	return v, true
}

func (a *API) validateConfig(w http.ResponseWriter, r *http.Request) {
	v, ok := a.decodeVenue(w, r)
	if !ok {
		return
	}
	err := a.svc.ValidateVenue(v)
	var ce *engine.ConfigError
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]any{"valid": true})
	case errors.As(err, &ce):
		writeJSON(w, 200, map[string]any{"valid": false, "error": ce})
	default:
		fail(w, err)
	}
}

func (a *API) putConfig(w http.ResponseWriter, r *http.Request) {
	v, ok := a.decodeVenue(w, r)
	if !ok {
		return
	}
	if who(r).Key != nil { // guest emails link there, with the guest's token: people only
		cur, err := a.svc.Engine(r.Context(), r.PathValue("venue"))
		if err != nil {
			fail(w, err)
			return
		}
		if cur.Venue().Emails.ManageURL != v.Emails.ManageURL {
			writeJSON(w, 403, apiError{Code: "forbidden", Message: "the manage link address can only be changed by a signed-in admin"})
			return
		}
	}
	orphans, err := a.svc.UpdateVenue(r.Context(), v, r.URL.Query().Get("force") == "1")
	if errors.Is(err, booking.ErrConfigConflict) {
		writeJSON(w, 409, apiError{Code: "config_conflict", Message: err.Error(), Details: map[string]any{"orphans": orphans}})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (a *API) staffBooking(w http.ResponseWriter, r *http.Request) {
	var req booking.Request
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	req.Channel = engine.Staff
	b, err := a.svc.Book(r.Context(), r.PathValue("venue"), req)
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Booked, b, engine.Staff, "", emailGuest(r))
	writeJSON(w, 201, staffView(b))
}

func (a *API) addBlock(w http.ResponseWriter, r *http.Request) {
	var req booking.BlockRequest
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	bl, conflicts, err := a.svc.AddBlock(r.Context(), r.PathValue("venue"), req)
	if errors.Is(err, booking.ErrBlockOverlap) {
		writeJSON(w, 409, apiError{Code: "block_overlap", Message: err.Error(), Details: map[string]any{"conflicts": conflicts}})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"block": bl, "conflicts": conflicts})
}

// addSlotDiscount: a discount on one date's start window (day plan).
func (a *API) addSlotDiscount(w http.ResponseWriter, r *http.Request) {
	var req engine.SlotDiscount
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	sd, err := a.svc.AddSlotDiscount(r.Context(), r.PathValue("venue"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"discount": sd})
}

func (a *API) removeSlotDiscount(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.RemoveSlotDiscount(r.Context(), r.PathValue("venue"), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(204)
}

func (a *API) removeBlock(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.RemoveBlock(r.Context(), r.PathValue("venue"), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// following: ?scope=following applies to this date and every later date
// of its series.
func following(r *http.Request) bool { return r.URL.Query().Get("scope") == "following" }

func (a *API) bookSeries(w http.ResponseWriter, r *http.Request) {
	var req booking.SeriesRequest
	if err := decode(r, &req); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	res, err := a.svc.BookSeries(r.Context(), r.PathValue("venue"), req)
	if err != nil {
		fail(w, err)
		return
	}
	if !req.DryRun {
		// one fixed id per series: a retried request sends nothing more
		a.notifySeries(r, notify.SeriesBooked, res, "ser-"+r.PathValue("venue")+"-"+res.SeriesID)
	}
	status := 201
	if req.DryRun {
		status = 200
	}
	writeJSON(w, status, res)
}

func (a *API) adminCancel(w http.ResponseWriter, r *http.Request) {
	if following(r) {
		res, err := a.svc.CancelSeries(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		if res.Changed() > 0 {
			a.notifySeries(r, notify.SeriesCancelled, res, "")
		}
		writeJSON(w, 200, res)
		return
	}
	b, before, err := a.svc.CancelReport(r.Context(), r.PathValue("id"), engine.Staff)
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Cancelled, b, engine.Staff, before, emailGuest(r))
	writeJSON(w, 200, staffView(b))
}

// adminDecline turns a request down; the guest gets the declined email.
func (a *API) adminDecline(w http.ResponseWriter, r *http.Request) {
	b, before, err := a.svc.DeclineReport(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Cancelled, b, engine.Staff, before, emailGuest(r))
	writeJSON(w, 200, staffView(b))
}

// adminStage records a no-show (stage "no_show"; "" clears it).
func (a *API) adminStage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stage string `json:"stage"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	b, err := a.svc.SetStage(r.Context(), r.PathValue("id"), in.Stage)
	if err != nil {
		fail(w, err)
		return
	}
	a.fireHooks(r.Context(), b.VenueID, webhook.Changed, b.ID)
	if b.Stage == store.StageNoShow {
		a.audit(r.Context(), AuditNoShow, actor(r.Context(), engine.Staff), b)
	} else {
		a.audit(r.Context(), AuditNoShowUndone, actor(r.Context(), engine.Staff), b)
	}
	writeJSON(w, 200, staffView(b))
}

func (a *API) adminFields(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fields map[string]string `json:"fields"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	b, err := a.svc.SetBookingFields(r.Context(), r.PathValue("id"), in.Fields)
	if err != nil {
		fail(w, err)
		return
	}
	a.fireHooks(r.Context(), b.VenueID, webhook.Changed, b.ID)
	a.audit(r.Context(), AuditFields, actor(r.Context(), engine.Staff), b)
	writeJSON(w, 200, staffView(b))
}

func (a *API) adminConfirm(w http.ResponseWriter, r *http.Request) {
	b, err := a.svc.ConfirmRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	a.notify(r.Context(), notify.Accepted, b, engine.Staff, store.Requested, emailGuest(r))
	writeJSON(w, 200, staffView(b))
}

// Seed stores a venue if it does not exist yet.
func Seed(ctx context.Context, svc *booking.Service, v engine.Venue) error {
	if _, err := svc.Store.GetVenue(ctx, v.ID); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := svc.SetVenue(ctx, v); err != nil {
		return err
	}
	// the demo venue is a full account (emails on)
	_, err := svc.SetPlan(ctx, v.ID, store.PlanPaid, nil)
	return err
}

// SeedDemo stores the marketing site's demo venue (the pilot fixture under
// another id and name) if it does not exist yet. It stays on trial: no
// emails go out for bookings made there.
func SeedDemo(ctx context.Context, svc *booking.Service, id, name string) error {
	if _, err := svc.Store.GetVenue(ctx, id); err == nil {
		return svc.DemoSafe(ctx, id) // never adopt a real venue
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	v := fixture.Schwarzlicht()
	v.ID, v.Name = id, name
	for i := range v.Offers { // nobody pays anything on the demo
		v.Offers[i].Price.Deposit = 0
	}
	return svc.SetVenue(ctx, v)
}

// timeFormat defaults to 24-hour time (Europe).
func timeFormat(f string) string {
	if f == "12h" {
		return "12h"
	}
	return "24h"
}

func (a *API) guests(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	// paging: cursor is where the next page starts (as nextCursor gave it).
	// order=key: by guest key, with the last key as cursor, so pages stay
	// stable while bookings change; the default order (next/last visit) can
	// shift between pages.
	byKey := r.URL.Query().Get("order") == "key"
	switch o := r.URL.Query().Get("order"); o {
	case "", "key", "visit":
	default:
		bad(w, "order is visit or key")
		return
	}
	c := r.URL.Query().Get("cursor")
	off := 0
	if c != "" && !byKey {
		var err error
		if off, err = strconv.Atoi(c); err != nil || off < 0 {
			bad(w, "bad cursor")
			return
		}
	}
	gs, err := a.svc.Guests(r.Context(), r.PathValue("venue"), r.URL.Query().Get("q"), 0, r.URL.Query().Get("tag"))
	if err != nil {
		fail(w, err)
		return
	}
	total := len(gs)
	if byKey {
		sort.Slice(gs, func(i, j int) bool { return gs[i].Key < gs[j].Key })
		off = sort.Search(len(gs), func(i int) bool { return c == "" || gs[i].Key > c })
	}
	gs = gs[min(off, total):]
	next := ""
	if len(gs) > limit {
		gs = gs[:limit]
		if next = strconv.Itoa(off + limit); byKey {
			next = gs[limit-1].Key
		}
	}
	if gs == nil {
		gs = []booking.Guest{}
	}
	writeJSON(w, 200, map[string]any{"guests": gs, "total": total, "nextCursor": next})
}

func (a *API) guest(w http.ResponseWriter, r *http.Request) {
	g, bs, err := a.svc.GuestDetail(r.Context(), r.PathValue("venue"), r.PathValue("key"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"guest": g, "bookings": bs})
}

func (a *API) guestNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note string `json:"note"`
	}
	if err := decode(r, &body); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if err := a.svc.SetGuestNote(r.Context(), r.PathValue("venue"), r.PathValue("key"), body.Note); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createGuest adds a guest by hand; 409 guest_exists (with details.key)
// when the email or phone number belongs to a known guest.
func (a *API) createGuest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Profile store.GuestProfile `json:"profile"`
		Note    string             `json:"note"`
	}
	if err := decode(r, &body); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	g, err := a.svc.CreateGuest(r.Context(), r.PathValue("venue"), body.Profile, body.Note)
	if err != nil {
		failGuest(w, err)
		return
	}
	writeJSON(w, 201, g)
}

// guestProfile stores a guest's record (salutation, company, address …).
func (a *API) guestProfile(w http.ResponseWriter, r *http.Request) {
	var p store.GuestProfile
	if err := decode(r, &p); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	g, err := a.svc.SetGuestProfile(r.Context(), r.PathValue("venue"), r.PathValue("key"), p)
	if err != nil {
		failGuest(w, err)
		return
	}
	writeJSON(w, 200, g)
}

// failGuest: like fail, with the known guest's key for guest_exists.
func failGuest(w http.ResponseWriter, err error) {
	var ex booking.GuestExistsError
	if errors.As(err, &ex) {
		writeJSON(w, 409, apiError{Code: "guest_exists", Message: err.Error(), Details: map[string]string{"key": ex.Key}})
		return
	}
	fail(w, err)
}

// guestTags sets a guest's tags.
func (a *API) guestTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tags *[]string `json:"tags"`
	}
	if err := decode(r, &body); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if body.Tags == nil {
		bad(w, "tags is required ([] removes all)")
		return
	}
	g, err := a.svc.SetGuestTags(r.Context(), r.PathValue("venue"), r.PathValue("key"), *body.Tags)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, g)
}

// venueTags lists the venue's guest tags, most used first.
func (a *API) venueTags(w http.ResponseWriter, r *http.Request) {
	ts, err := a.svc.GuestTags(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"tags": ts})
}

// mergeGuest makes the guest {from} part of {key}.
func (a *API) mergeGuest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
	}
	if err := decode(r, &body); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	g, err := a.svc.MergeGuests(r.Context(), r.PathValue("venue"), r.PathValue("key"), body.From)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, g)
}

func (a *API) guestExport(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("format") == "xlsx" {
		// for sending to the guest: an Excel file in their language
		data, name, err := a.svc.ExportGuestXLSX(r.Context(), r.PathValue("venue"), r.PathValue("key"), r.URL.Query().Get("lang"))
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="guest-export.xlsx"; filename*=UTF-8''`+url.PathEscape(name))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	ex, err := a.svc.ExportGuest(r.Context(), r.PathValue("venue"), r.PathValue("key"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="guest-`+r.PathValue("key")+`.json"`)
	writeJSON(w, 200, ex)
}

// bookingsExport: all bookings (or a period) as an Excel file.
func (a *API) bookingsExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data, name, err := a.svc.ExportBookingsXLSX(r.Context(), r.PathValue("venue"), q.Get("from"), q.Get("to"), q.Get("cancelled") == "1", q.Get("lang"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="bookings.xlsx"; filename*=UTF-8''`+url.PathEscape(name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (a *API) forgetGuest(w http.ResponseWriter, r *http.Request) {
	n, err := a.svc.ForgetGuest(r.Context(), r.PathValue("venue"), r.PathValue("key"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"anonymised": n})
}

func (a *API) restore(w http.ResponseWriter, r *http.Request) {
	b, err := a.svc.Restore(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, staffView(b))
}

//go:embed openapi.json
var openapiTemplate []byte

// openapiSpec is the API description (generated by scripts/gen-openapi.py)
// with the product name from the brand file, JSON-escaped.
var openapiSpec = sync.OnceValue(func() []byte {
	name, _ := json.Marshal(brand.Get().Name)
	return bytes.Replace(openapiTemplate, []byte(`"{{PRODUCT_NAME}} API"`), append(name[:len(name)-1:len(name)-1], []byte(` API"`)...), 1)
})

func (a *API) openapi(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(openapiSpec())
}

// staffView: a booking as staff screens get it (the guest's manage token
// is their secret, never shown to staff).
func staffView(b store.Booking) store.Booking {
	b.ManageToken = ""
	return b
}

func (a *API) attachments(w http.ResponseWriter, r *http.Request) {
	as, err := a.svc.BookingAttachments(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	if as == nil {
		as = []store.Attachment{}
	}
	writeJSON(w, 200, map[string]any{"attachments": as})
}

// readUpload reads one file sent as multipart/form-data field "file", at
// most max bytes; on failure it has answered and ok is false.
func readUpload(w http.ResponseWriter, r *http.Request, max int64) (data []byte, filename string, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, max+1<<20)
	tooLarge := func() {
		writeJSON(w, 413, apiError{Code: "invalid_request", Message: fmt.Sprintf("files can be at most %d MB", max>>20)})
	}
	// parts beyond 1 MB go to a temp file instead of memory
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			tooLarge()
			return nil, "", false
		}
		bad(w, "send the file as multipart/form-data field \"file\"")
		return nil, "", false
	}
	defer r.MultipartForm.RemoveAll()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			tooLarge()
			return nil, "", false
		}
		bad(w, "send the file as multipart/form-data field \"file\"")
		return nil, "", false
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		bad(w, "could not read the file")
		return nil, "", false
	}
	return data, hdr.Filename, true
}

// addAttachment takes one file as multipart/form-data field "file".
func (a *API) addAttachment(w http.ResponseWriter, r *http.Request) {
	data, name, ok := readUpload(w, r, booking.MaxAttachmentSize)
	if !ok {
		return
	}
	at, err := a.svc.AddAttachment(r.Context(), r.PathValue("id"), name, data)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, at)
}

// addPicture: a logo or offer photo for the widget (multipart field "file");
// answers its id for the settings.
func (a *API) addPicture(w http.ResponseWriter, r *http.Request) {
	data, _, ok := readUpload(w, r, booking.MaxPictureUpload)
	if !ok {
		return
	}
	id, err := a.svc.AddPicture(r.Context(), r.PathValue("venue"), data)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": id})
}

// picture: a venue's picture for the widget. Ids never change content, so
// browsers and proxies may keep it for a year.
func (a *API) picture(w http.ResponseWriter, r *http.Request) {
	data, ct, err := a.svc.Picture(r.Context(), r.PathValue("venue"), r.PathValue("pic"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	_, _ = w.Write(data)
}

func (a *API) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	at, data, err := a.svc.AttachmentFile(r.Context(), r.PathValue("id"), r.PathValue("att"))
	if err != nil {
		fail(w, err)
		return
	}
	// always a download, never rendered in the admin's origin
	w.Header().Set("Content-Type", at.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": at.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data)
}

func (a *API) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.DeleteAttachment(r.Context(), r.PathValue("id"), r.PathValue("att")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) backups(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Backups(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"backups": list, "keepDays": booking.BackupKeepDays})
}

func (a *API) createBackup(w http.ResponseWriter, r *http.Request) {
	info, err := a.svc.CreateBackup(r.Context(), r.PathValue("venue"), "manual")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, info)
}

func (a *API) downloadBackup(w http.ResponseWriter, r *http.Request) {
	data, err := a.svc.BackupFile(r.Context(), r.PathValue("venue"), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": r.PathValue("venue") + "-" + r.PathValue("name")}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data)
}

func (a *API) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.DeleteBackup(r.Context(), r.PathValue("venue"), r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) restoreStoredBackup(w http.ResponseWriter, r *http.Request) {
	data, err := a.svc.BackupFile(r.Context(), r.PathValue("venue"), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	a.restoreBackup(w, r, data)
}

// restoreUploadedBackup takes a backup file (multipart field "file"), e.g.
// one downloaded earlier.
func (a *API) restoreUploadedBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, booking.MaxBackupSize+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, 413, apiError{Code: "invalid_request", Message: fmt.Sprintf("backups can be at most %d MB", booking.MaxBackupSize>>20)})
			return
		}
		bad(w, "send the backup as multipart/form-data field \"file\"")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, booking.MaxBackupSize+1))
	if err != nil {
		bad(w, "could not read the file")
		return
	}
	a.restoreBackup(w, r, data)
}

func (a *API) restoreBackup(w http.ResponseWriter, r *http.Request, data []byte) {
	safety, err := a.svc.RestoreBackup(r.Context(), r.PathValue("venue"), data)
	if err != nil {
		if safety.Name != "" { // started: the venue may be half restored
			slog.Error("restore failed", "venue", r.PathValue("venue"), "safety", safety.Name, "err", err)
			writeJSON(w, 500, apiError{Code: "internal", Message: "restore stopped halfway; run it again, or restore " + safety.Name + " to go back",
				Details: map[string]any{"safetyBackup": safety.Name}})
			return
		}
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"restored": true, "safetyBackup": safety})
}

// publicTypes: resource types as guests may see them (without the team's
// notes on what is switched off online).
// publicOffers: the offers guests see. An offer that is off online with
// no end date is left out; one off until a date stays (it is bookable
// after), without the team's note.
func publicOffers(os []engine.Offer) []engine.Offer {
	out := []engine.Offer{}
	for _, o := range os {
		if o.OnlineOff != nil {
			if o.OnlineOff.Until == "" {
				continue
			}
			o.OnlineOff = &engine.OnlineOff{Until: o.OnlineOff.Until}
		}
		out = append(out, o)
	}
	return out
}

func publicTypes(ts []engine.ResourceType) []engine.ResourceType {
	out := make([]engine.ResourceType, len(ts))
	for i, t := range ts {
		t.OnlineOff = nil
		out[i] = t
	}
	return out
}

// onlineFields: the booking fields guests answer in the widget (the
// others are the team's).
func onlineFields(fs []engine.Field) []engine.Field {
	var out []engine.Field
	for _, f := range fs {
		if f.For == engine.ForBooking && f.Online {
			out = append(out, f)
		}
	}
	return out
}

// dayLoads: how full each date is (the day plan's week strip).
// CheckSlot is one possible booking in a quick check: when, and which
// resources (lanes, tables…) it would take.
type CheckSlot struct {
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Price     int64     `json:"price"`
	Deposit   int64     `json:"deposit"`
	Resources []string  `json:"resources"`
}

func checkSlot(o engine.Option) CheckSlot {
	rs := []string{}
	for _, al := range o.Allocations {
		if !slices.Contains(rs, al.ResourceID) {
			rs = append(rs, al.ResourceID)
		}
	}
	return CheckSlot{o.Start, o.End, o.Price, o.Deposit, rs}
}

// quickCheck: does a party fit at a time (staff rules)? With the nearest
// other times that day and the same time on the next days.
func (a *API) quickCheck(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		bad(w, err.Error())
		return
	}
	hh, mm, ok := strings.Cut(r.URL.Query().Get("start"), ":")
	h, err1 := strconv.Atoi(hh)
	m, err2 := strconv.Atoi(mm)
	if !ok || err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 || len(mm) != 2 {
		bad(w, "start is a time of day (HH:MM)")
		return
	}
	if rs := r.URL.Query().Get("resources"); rs != "" {
		q.Exact = strings.Split(rs, ",")
	}
	res, err := a.svc.Check(r.Context(), r.PathValue("venue"), q, engine.Minutes(h*60+m))
	if err != nil {
		fail(w, err)
		return
	}
	list := func(os []engine.Option) []CheckSlot {
		out := make([]CheckSlot, 0, len(os))
		for _, o := range os {
			out = append(out, checkSlot(o))
		}
		return out
	}
	body := map[string]any{"fits": res.Fits, "open": res.Open, "past": res.Past, "sameDay": list(res.SameDay), "otherDays": list(res.OtherDays), "starts": res.Starts}
	if res.Option != nil {
		body["option"] = checkSlot(*res.Option)
	}
	writeJSON(w, 200, body)
}

func (a *API) dayLoads(w http.ResponseWriter, r *http.Request) {
	ds, err := a.svc.DayLoads(r.Context(), r.PathValue("venue"), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"days": ds})
}
