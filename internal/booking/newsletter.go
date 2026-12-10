package booking

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Newsletter consent (double opt-in): a guest ticks the box in the widget
// (Request.Newsletter), which records a pending consent on their guest
// record and sends them an email with a link; only the link confirms it.
// The link carries NewsletterToken: an HMAC, under a platform key nobody
// but the server sees, of the booking and a nonce kept with the consent.
// So neither the guest who books (who knows the booking's manage token)
// nor staff (who see the consent and backups) can build the link: only
// the email's recipient has it. Staff can see and withdraw a consent but
// never give one.

// Newsletter actions on the guest's page.
const (
	NewsletterConfirm     = "confirm"
	NewsletterUnsubscribe = "unsubscribe"
)

// ErrNewsletterLink: the link is wrong, or no longer fits the consent (a
// newer email was sent, or the guest's data was deleted).
var ErrNewsletterLink = fmt.Errorf("%w: newsletter link not valid", store.ErrNotFound)

// newsletterKeySetting: the platform setting holding the link key.
const newsletterKeySetting = "newsletter-link-key"

// newsletterKey loads (once) or creates the platform's link key. Creation
// is claimed so two instances never make different keys.
func (s *Service) newsletterKey(ctx context.Context) ([]byte, error) {
	s.nlMu.Lock()
	defer s.nlMu.Unlock()
	if s.nlKey != nil {
		return s.nlKey, nil
	}
	for try := 0; try < 10; try++ {
		raw, err := s.Store.GetSetting(ctx, newsletterKeySetting)
		if err == nil {
			var v struct {
				Key []byte `json:"key"`
			}
			if err := json.Unmarshal(raw, &v); err != nil || len(v.Key) < 32 {
				return nil, fmt.Errorf("newsletter key: unreadable setting")
			}
			s.nlKey = v.Key
			return s.nlKey, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		won, err := s.Store.ClaimOnce(ctx, "make-"+newsletterKeySetting, s.Now().Add(time.Minute))
		if err != nil {
			return nil, err
		}
		if won {
			key := make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(map[string][]byte{"key": key})
			if err := s.Store.PutSetting(ctx, newsletterKeySetting, raw); err != nil {
				return nil, err
			}
			s.nlKey = key
			return key, nil
		}
		select { // another instance is making it
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("newsletter key: not created in time")
}

func (s *Service) linkToken(ctx context.Context, bookingID, nonce string) (string, error) {
	key, err := s.newsletterKey(ctx)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("newsletter\x00" + bookingID + "\x00" + nonce))
	return hex.EncodeToString(m.Sum(nil)[:16]), nil
}

// NewsletterToken is the secret of the link in the booking's confirmation
// email: "" unless the guest's consent was asked with this booking.
func (s *Service) NewsletterToken(ctx context.Context, b store.Booking) (string, error) {
	_, c, err := s.consentOf(ctx, b)
	if err != nil || c == nil || c.BookingID != b.ID || c.Nonce == "" {
		return "", err
	}
	return s.linkToken(ctx, b.ID, c.Nonce)
}

// askNewsletter records the guest's wish from an online booking: a
// pending consent (nothing to do if they are already subscribed). The
// caller holds the venue's lock and write lease.
func (s *Service) askNewsletter(ctx context.Context, e *engine.Engine, b store.Booking) error {
	v := e.Venue()
	if !v.NewsletterOn() || !engine.ValidEmail(b.Email) {
		return nil
	}
	n, err := s.Store.GetGuestNote(ctx, b.VenueID, b.GuestKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	p := store.GuestProfile{}
	if n.Profile != nil {
		p = *n.Profile
	}
	if c := p.Newsletter; c != nil && c.Status == store.ConsentConfirmed {
		return nil
	}
	p.Newsletter = &store.Consent{Status: store.ConsentPending, Email: b.Email, Name: b.Name, BookingID: b.ID, Lang: b.Lang,
		Text: v.NewsletterText(b.Lang), Nonce: newID() + newID(), AskedAt: s.Now().UTC()}
	n.VenueID, n.Key, n.Profile, n.UpdatedAt = b.VenueID, b.GuestKey, &p, s.Now()
	return s.Store.PutGuestNote(ctx, n)
}

// consentOf: the booking's guest's record and consent (nil if none).
func (s *Service) consentOf(ctx context.Context, b store.Booking) (store.GuestNote, *store.Consent, error) {
	key := s.resolveGuest(ctx, b.VenueID, b.GuestKey)
	n, err := s.Store.GetGuestNote(ctx, b.VenueID, key)
	if errors.Is(err, store.ErrNotFound) {
		return store.GuestNote{VenueID: b.VenueID, Key: key}, nil, nil
	}
	if err != nil || n.Profile == nil {
		return n, nil, err
	}
	return n, n.Profile.Newsletter, nil
}

// NewsletterPending reports whether the booking's confirmation email is
// still due: the consent asked with this booking waits for confirmation.
func (s *Service) NewsletterPending(ctx context.Context, b store.Booking) (bool, error) {
	_, c, err := s.consentOf(ctx, b)
	if err != nil {
		return false, err
	}
	return c != nil && c.Status == store.ConsentPending && c.BookingID == b.ID && c.Nonce != "", nil
}

// NewsletterLink checks a newsletter link and returns its booking and the
// consent's state, changing nothing (the page shows a button first: mail
// scanners open links too).
func (s *Service) NewsletterLink(ctx context.Context, bookingID, token string) (store.Booking, string, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if errors.Is(err, store.ErrNotFound) {
		return b, "", ErrNewsletterLink
	}
	if err != nil {
		return b, "", err
	}
	_, c, err := s.checkLink(ctx, b, token)
	if err != nil {
		return store.Booking{}, "", err
	}
	return b, c.Status, nil
}

// checkLink: the booking's guest's record and consent if token is the
// link of the consent asked with this booking.
func (s *Service) checkLink(ctx context.Context, b store.Booking, token string) (store.GuestNote, *store.Consent, error) {
	n, c, err := s.consentOf(ctx, b)
	if err != nil {
		return n, nil, err
	}
	if c == nil || c.BookingID != b.ID || c.Nonce == "" {
		return n, nil, ErrNewsletterLink
	}
	want, err := s.linkToken(ctx, b.ID, c.Nonce)
	if err != nil {
		return n, nil, err
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
		return n, nil, ErrNewsletterLink
	}
	return n, c, nil
}

// NewsletterAction confirms or withdraws the consent from the guest's
// link (the link of the email sent for this consent). Returns the
// consent's new state.
func (s *Service) NewsletterAction(ctx context.Context, bookingID, token, action string) (store.Booking, string, error) {
	if action != NewsletterConfirm && action != NewsletterUnsubscribe {
		return store.Booking{}, "", fmt.Errorf("%w: unknown action", ErrInvalid)
	}
	b, _, err := s.NewsletterLink(ctx, bookingID, token)
	if err != nil {
		return b, "", err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return b, "", err
	}
	defer endWrite()
	unlock := s.lock(b.VenueID)
	defer unlock()
	n, c, err := s.checkLink(ctx, b, token) // again, under the lock
	if err != nil {
		return b, "", err
	}
	now := s.Now().UTC()
	switch {
	case action == NewsletterConfirm && c.Status == store.ConsentConfirmed:
		return b, c.Status, nil
	case action == NewsletterConfirm && c.Status != store.ConsentPending:
		return b, c.Status, ErrNewsletterLink // withdrawn: only a new request subscribes again
	case action == NewsletterConfirm:
		c.Status, c.ConfirmedAt = store.ConsentConfirmed, &now
		if c.Proof, err = s.consentProof(ctx, b.VenueID, c); err != nil {
			return b, "", err
		}
	case c.Status == store.ConsentUnsubscribed:
		return b, c.Status, nil
	default:
		if err := s.optOut(ctx, b.VenueID, c.Email, now); err != nil {
			return b, "", err
		}
		c.Status, c.UnsubscribedAt = store.ConsentUnsubscribed, &now
	}
	n.UpdatedAt = s.Now()
	if err := s.Store.PutGuestNote(ctx, n); err != nil {
		return b, "", err
	}
	s.guestsChanged(b.VenueID)
	slog.Info("newsletter", "venue", b.VenueID, "action", action)
	return b, c.Status, nil
}

// WithdrawNewsletter: staff record that the guest no longer wants the
// newsletter (asked by phone, say). Staff can't subscribe anyone.
func (s *Service) WithdrawNewsletter(ctx context.Context, venueID, key string) (Guest, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if err != nil {
		return Guest{}, err
	}
	if c := n.Profile.NewsletterConsent(); c != nil && c.Status != store.ConsentUnsubscribed {
		now := s.Now().UTC()
		if err := s.optOut(ctx, venueID, c.Email, now); err != nil {
			return Guest{}, err
		}
		c.Status, c.UnsubscribedAt = store.ConsentUnsubscribed, &now
		n.UpdatedAt = s.Now()
		if err := s.Store.PutGuestNote(ctx, n); err != nil {
			return Guest{}, err
		}
		s.guestsChanged(venueID)
	}
	g, _, err := s.GuestDetail(ctx, venueID, key)
	return g, err
}

// Subscriber is a guest who confirmed the newsletter.
type Subscriber struct {
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Email       string    `json:"email"`
	Lang        string    `json:"lang"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

// NewsletterSubscribers lists the venue's confirmed subscribers (for the
// venue's newsletter tool), newest first.
func (s *Service) NewsletterSubscribers(ctx context.Context, venueID string) ([]Subscriber, error) {
	ns, _, err := s.guestNotes(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := []Subscriber{}
	for k, n := range ns {
		c := n.Profile.NewsletterConsent()
		if !s.ConsentValid(ctx, venueID, c) {
			continue
		}
		name := c.Name
		if n.Profile.Name != "" {
			name = n.Profile.Name
		}
		out = append(out, Subscriber{Key: k, Name: name, Email: c.Email, Lang: c.Lang, ConfirmedAt: *c.ConfirmedAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ConfirmedAt.Equal(out[j].ConfirmedAt) {
			return out[i].ConfirmedAt.After(out[j].ConfirmedAt)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// latestConsent: the consent as stored right now (read just before a
// staff write of the record, so a guest's confirmation or withdrawal on
// another instance in between is not overwritten); have if it can't be read.
func (s *Service) latestConsent(ctx context.Context, venueID, key string, have *store.Consent) *store.Consent {
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if errors.Is(err, store.ErrNotFound) {
		return have
	}
	if err != nil {
		return have
	}
	return n.Profile.NewsletterConsent()
}

// newerConsent picks the consent that stands when two records become one
// (a merge): a guest's decision (confirmed, unsubscribed) beats a mere
// request, and of two decisions the later one wins.
func newerConsent(a, b *store.Consent) *store.Consent {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case (a.Status == store.ConsentPending) != (b.Status == store.ConsentPending):
		if a.Status == store.ConsentPending {
			return b
		}
		return a
	case consentTime(b).After(consentTime(a)):
		return b
	}
	return a
}

// consentTime: when the consent last changed.
func consentTime(c *store.Consent) time.Time {
	t := c.AskedAt
	for _, x := range []*time.Time{c.ConfirmedAt, c.UnsubscribedAt} {
		if x != nil && x.After(t) {
			t = *x
		}
	}
	return t
}

// optOut records a withdrawal outside the venue's data (and its backups),
// so no restore can undo it.
func (s *Service) optOut(ctx context.Context, venueID, email string, at time.Time) error {
	if strings.TrimSpace(email) == "" {
		return nil
	}
	return s.Store.PutOptOut(ctx, store.OptOut{VenueID: venueID, EmailHash: store.OptOutHash(email), CreatedAt: at.UTC()})
}

// consentProof: a MAC under the server's newsletter key over what the
// guest confirmed. Only a real confirmation (the link from the email) can
// make one, so a confirmed consent typed into a backup is recognised.
func (s *Service) consentProof(ctx context.Context, venueID string, c *store.Consent) (string, error) {
	key, err := s.newsletterKey(ctx)
	if err != nil {
		return "", err
	}
	if c.ConfirmedAt == nil {
		return "", nil
	}
	text := sha256.Sum256([]byte(c.Text))
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "consent\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d\x00%x", venueID, strings.ToLower(c.Email), c.BookingID, c.Nonce,
		c.AskedAt.UnixNano(), c.ConfirmedAt.UnixNano(), text)
	return hex.EncodeToString(m.Sum(nil)), nil
}

// ConsentValid reports whether a confirmed consent carries its proof.
func (s *Service) ConsentValid(ctx context.Context, venueID string, c *store.Consent) bool {
	if c == nil || c.Status != store.ConsentConfirmed || c.Proof == "" {
		return false
	}
	want, err := s.consentProof(ctx, venueID, c)
	return err == nil && hmac.Equal([]byte(want), []byte(c.Proof))
}

// keepWithdrawals: after a restore, consents withdrawn since (by the
// opt-out log) stay withdrawn, and confirmed consents without a valid
// proof (typed into a backup) are dropped.
func (s *Service) keepWithdrawals(ctx context.Context, venueID string) error {
	outs, err := s.Store.OptOuts(ctx, venueID)
	if err != nil {
		return err
	}
	gone := map[string]time.Time{}
	for _, o := range outs {
		gone[o.EmailHash] = o.CreatedAt
	}
	ns, err := s.Store.GuestNotes(ctx, venueID)
	if err != nil {
		return err
	}
	for _, n := range ns {
		c := n.Profile.NewsletterConsent()
		if c == nil || c.Status == store.ConsentUnsubscribed {
			continue
		}
		switch at, ok := gone[store.OptOutHash(c.Email)]; {
		case ok && !at.Before(consentTime(c)):
			c.Status, c.UnsubscribedAt = store.ConsentUnsubscribed, &at
		case c.Status == store.ConsentConfirmed && !s.ConsentValid(ctx, venueID, c):
			slog.Warn("newsletter: restored consent without proof dropped", "venue", venueID)
			n.Profile.Newsletter = nil
		default:
			continue
		}
		if err := s.Store.PutGuestNote(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

// ErrNotPending: there is no unconfirmed newsletter request to remind of.
var ErrNotPending = fmt.Errorf("%w: no unconfirmed newsletter request", ErrWrongState)

// NewsletterResendBooking: the booking whose confirmation email a guest's
// pending consent waits for (staff send it again with it).
func (s *Service) NewsletterResendBooking(ctx context.Context, venueID, key string) (store.Booking, error) {
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if errors.Is(err, store.ErrNotFound) {
		return store.Booking{}, ErrNotPending
	}
	if err != nil {
		return store.Booking{}, err
	}
	c := n.Profile.NewsletterConsent()
	if c == nil || c.Status != store.ConsentPending || c.Nonce == "" {
		return store.Booking{}, ErrNotPending
	}
	b, err := s.Store.GetBooking(ctx, c.BookingID)
	if errors.Is(err, store.ErrNotFound) || err == nil && b.VenueID != venueID {
		return store.Booking{}, ErrNotPending
	}
	return b, err
}
