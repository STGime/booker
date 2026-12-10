package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Scheduled jobs for a server that isn't always running (Scaleway
// Serverless Containers scale to zero): a CRON trigger POSTs
// {"job": "...", "secret": "..."} to "/". Without CronSecret there is no
// such endpoint.
//
// Jobs:
//
//	daily-backups  each venue's nightly backup (once per day, after
//	               CronBackupHour venue time; call it hourly)
//	emails         due reminders and retries of failed emails, then the
//	               housekeeping (call it every 15 minutes)
func (a *API) cron(w http.ResponseWriter, r *http.Request) {
	if a.cfg.CronSecret == "" {
		writeJSON(w, 404, apiError{Code: "not_found", Message: "not found"})
		return
	}
	var in struct {
		Job    string `json:"job"`
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil ||
		subtle.ConstantTimeCompare([]byte(in.Secret), []byte(a.cfg.CronSecret)) != 1 {
		writeJSON(w, 401, apiError{Code: "unauthorized", Message: "unauthorized"})
		return
	}
	switch in.Job {
	case "daily-backups":
		// finish even if the trigger gives up waiting
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 14*time.Minute)
		defer cancel()
		errs := a.svc.DailyBackups(ctx, a.cfg.CronBackupHour)
		msgs := make([]string, len(errs))
		for i, err := range errs {
			msgs[i] = err.Error()
			slog.Error("backup", "err", err)
		}
		status := 200
		if len(errs) > 0 {
			status = 500
		}
		writeJSON(w, status, map[string]any{"job": in.Job, "errors": msgs})
	case "emails":
		if a.cfg.Notifier == nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
			defer cancel()
			msgs := []string{}
			for _, err := range a.Housekeeping(ctx) {
				msgs = append(msgs, err.Error())
			}
			writeJSON(w, 200, map[string]any{"job": in.Job, "errors": msgs})
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
		defer cancel()
		errs := append(a.cfg.Notifier.Retry(ctx), a.Housekeeping(ctx)...)
		msgs := make([]string, len(errs))
		for i, err := range errs {
			msgs[i] = err.Error()
			slog.Error("emails job", "err", err)
		}
		status := 200
		if len(errs) > 0 {
			status = 500
		}
		writeJSON(w, status, map[string]any{"job": in.Job, "errors": msgs})
	default:
		writeJSON(w, 400, apiError{Code: "invalid_request", Message: "unknown job"})
	}
}

// Housekeeping: deletes waiting-list sign-ups never confirmed and frees the
// demo venue of bookings older than an hour. Run with the emails job (or a
// loop in the process when there is no cron).
func (a *API) Housekeeping(ctx context.Context) (errs []error) {
	// failed webhook deliveries, last and on their own time budget
	defer func() { errs = append(errs, a.cfg.Webhooks.Retry(context.WithoutCancel(ctx))...) }()
	errs = append(errs, a.transfers(ctx)...)
	errs = append(errs, a.missingInvoices(ctx)...)
	if a.cfg.Waitlist != nil {
		if n, err := a.cfg.Waitlist.Purge(ctx); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			slog.Info("waitlist: purged unconfirmed", "n", n)
		}
	}
	// questions from the demo are kept for a year
	if qs, err := a.svc.Store.Questions(ctx); err == nil {
		for _, q := range qs {
			if a.svc.Now().Sub(q.CreatedAt) > 365*24*time.Hour {
				_ = a.svc.Store.DeleteQuestion(ctx, q.ID)
			}
		}
	}
	if n, err := a.svc.PurgeSandboxes(ctx); err != nil {
		errs = append(errs, err)
	} else if n > 0 {
		slog.Info("demo: ended sessions cleared", "n", n)
	}
	if n, err := a.svc.Store.PurgeClaims(ctx, a.svc.Now()); err != nil {
		errs = append(errs, err)
	} else if n > 0 {
		slog.Info("robot check: purged used answers", "n", n)
	}
	if a.cfg.DemoVenue != "" {
		if _, err := a.svc.ResetDemo(ctx, a.cfg.DemoVenue); err != nil {
			errs = append(errs, err)
		}
	}
	a.heartbeat(ctx, "housekeeping")
	return errs
}
