package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webpush"
	"github.com/STGime/booker/packages/brand"
)

// Pusher sends one push notification (webpush.Sender; tests fake it).
type Pusher interface {
	Send(ctx context.Context, sub webpush.Subscription, payload []byte, ttl time.Duration) error
}

// MaxPushSubs: devices per venue that get push notifications.
const MaxPushSubs = 200

// vapidSetting: the platform setting holding the VAPID private key.
const vapidSetting = "vapid-key"

// pushKeys loads (once) or creates the platform's VAPID keys; creation is
// claimed so two instances never make different keys.
type pushKeys struct {
	mu   sync.Mutex
	keys *webpush.Keys
}

func (a *API) vapid(ctx context.Context) (*webpush.Keys, error) {
	a.push.mu.Lock()
	defer a.push.mu.Unlock()
	if a.push.keys != nil {
		return a.push.keys, nil
	}
	st := a.svc.Store
	for try := 0; try < 10; try++ {
		raw, err := st.GetSetting(ctx, vapidSetting)
		if err == nil {
			var v struct {
				Key []byte `json:"key"`
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, fmt.Errorf("vapid key: unreadable setting")
			}
			k, err := webpush.KeysFrom(v.Key)
			if err != nil {
				return nil, err
			}
			a.push.keys = k
			return k, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		won, err := st.ClaimOnce(ctx, "make-"+vapidSetting, a.svc.Now().Add(time.Minute))
		if err != nil {
			return nil, err
		}
		if won {
			k, err := webpush.NewKeys()
			if err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(map[string][]byte{"key": k.Private()})
			if err := st.PutSetting(ctx, vapidSetting, raw); err != nil {
				return nil, err
			}
			a.push.keys = k
			return k, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return nil, errors.New("vapid key: not created in time")
}

// pusher: the configured one, or Web Push with the platform's keys.
func (a *API) pusher(ctx context.Context) (Pusher, error) {
	if a.cfg.Pusher != nil {
		return a.cfg.Pusher, nil
	}
	k, err := a.vapid(ctx)
	if err != nil {
		return nil, err
	}
	return &webpush.Sender{Keys: k, Subject: "mailto:" + brand.Get().SupportEmail}, nil
}

// pushKey: the public key browsers subscribe with.
func (a *API) pushKey(w http.ResponseWriter, r *http.Request) {
	k, err := a.vapid(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, 200, map[string]string{"publicKey": k.PublicKey()})
}

// pushSubscribe: this device gets the venue's notifications (signed-in
// team members, not API keys).
func (a *API) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
		P256dh   string `json:"p256dh"`
		Auth     string `json:"auth"`
		Lang     string `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	p := who(r)
	if p.UserID == "" {
		writeJSON(w, 400, apiError{Code: "invalid_request", Message: "notifications are for signed-in team members"})
		return
	}
	if !webpush.AllowedEndpoint(in.Endpoint) || len(in.P256dh) < 80 || len(in.P256dh) > 100 || len(in.Auth) < 16 || len(in.Auth) > 30 {
		bad(w, "not a push subscription from a supported browser")
		return
	}
	if _, err := webpush.Encrypt(webpush.Subscription{P256dh: in.P256dh, Auth: in.Auth}, []byte("x")); err != nil {
		bad(w, "the subscription's keys are not valid")
		return
	}
	venueID := r.PathValue("venue")
	if p.Super { // notifications go to the venue's team only
		ms, err := a.svc.Store.VenueMembers(r.Context(), venueID)
		if err != nil {
			fail(w, err)
			return
		}
		member := false
		for _, m := range ms {
			member = member || m.UserID == p.UserID
		}
		if !member {
			writeJSON(w, 400, apiError{Code: "invalid_request", Message: "notifications are for the venue's team members"})
			return
		}
	}
	subs, err := a.svc.Store.PushSubs(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	id := store.PushSubID(venueID, in.Endpoint)
	known := false
	for _, s := range subs {
		known = known || s.ID == id
	}
	if !known && len(subs) >= MaxPushSubs {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many devices get notifications for this venue"})
		return
	}
	in.Lang = engine.NormLang(in.Lang)
	sub := store.PushSub{ID: id, VenueID: venueID, UserID: p.UserID, Endpoint: in.Endpoint, P256dh: in.P256dh, Auth: in.Auth, Lang: in.Lang, CreatedAt: a.svc.Now().UTC()}
	if err := a.svc.Store.PutPushSub(r.Context(), sub); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"subscribed": true})
}

// pushUnsubscribe: this device gets no more notifications for the venue.
func (a *API) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if err := a.svc.Store.DeletePushSub(r.Context(), store.PushSubID(r.PathValue("venue"), in.Endpoint)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pushTeam tells the venue's subscribed team members about an event (in
// the background; devices that are gone or of people no longer in the
// team are removed).
func (a *API) pushTeam(ctx context.Context, kind string, b store.Booking) {
	if kind == "" {
		return
	}
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := a.sendPushes(c, kind, b); err != nil {
			slog.Warn("push", "venue", b.VenueID, "booking", b.ID, "err", err)
		}
	}()
}

func (a *API) sendPushes(ctx context.Context, kind string, b store.Booking) error {
	subs, err := a.svc.Store.PushSubs(ctx, b.VenueID)
	if err != nil || len(subs) == 0 {
		return err
	}
	ms, err := a.svc.Store.VenueMembers(ctx, b.VenueID)
	if err != nil {
		return err
	}
	member := map[string]bool{}
	for _, m := range ms {
		member[m.UserID] = true
	}
	e, err := a.svc.Engine(ctx, b.VenueID)
	if err != nil {
		return err
	}
	ps, err := a.pusher(ctx)
	if err != nil {
		return err
	}
	for _, s := range subs {
		if !member[s.UserID] {
			_ = a.svc.Store.DeletePushSub(ctx, s.ID) // left the team
			continue
		}
		title, body := notify.PushText(e.Venue(), e.Location(), b, kind, s.Lang)
		payload, _ := json.Marshal(map[string]string{"title": title, "body": body, "tag": b.ID, "url": "/app/#day", "venue": b.VenueID, "date": b.Date})
		err := ps.Send(ctx, webpush.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, payload, 12*time.Hour)
		if errors.Is(err, webpush.ErrGone) {
			_ = a.svc.Store.DeletePushSub(ctx, s.ID)
			continue
		}
		if err != nil { // the endpoint is a device token: log its host only
			host := ""
			if u, perr := url.Parse(s.Endpoint); perr == nil {
				host = u.Host
			}
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err // without the URL
			}
			slog.Warn("push", "venue", b.VenueID, "service", host, "err", err)
		}
	}
	return nil
}
