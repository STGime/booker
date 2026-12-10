package booking

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Newsletter consent (double opt-in): a guest ticks the box in the widget
// (Request.Newsletter), which records a pending consent on their guest
// record and sends them an email with a link; only the link confirms it.
// The link carries NewsletterToken, derived from the booking's manage
// token (so the manage token itself never appears in a URL the server
// sees). Staff can see and withdraw a consent but never give one.

// Newsletter actions on the guest's page.
const (
	NewsletterConfirm     = "confirm"
	NewsletterUnsubscribe = "unsubscribe"
)

// ErrNewsletterLink: the link is wrong, or no longer fits the consent (a
// newer email was sent, or the guest's data was deleted).
var ErrNewsletterLink = fmt.Errorf("%w: newsletter link not valid", store.ErrNotFound)

// NewsletterToken is the secret in the booking's newsletter link ("" if
// the booking has no manage token, e.g. after its data was deleted).
func NewsletterToken(b store.Booking) string {
	if b.ManageToken == "" {
		return ""
	}
	h := sha256.Sum256([]byte("newsletter\x00" + b.ID + "\x00" + b.ManageToken))
	return hex.EncodeToString(h[:16])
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
		Text: v.NewsletterText(b.Lang), AskedAt: s.Now().UTC()}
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
	return c != nil && c.Status == store.ConsentPending && c.BookingID == b.ID && NewsletterToken(b) != "", nil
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
	want := NewsletterToken(b)
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
		return store.Booking{}, "", ErrNewsletterLink
	}
	_, c, err := s.consentOf(ctx, b)
	if err != nil {
		return b, "", err
	}
	if c == nil {
		return b, "", nil
	}
	return b, c.Status, nil
}

// NewsletterAction confirms or withdraws the consent from the guest's
// link. Confirming needs the pending consent this booking asked for (or
// one already confirmed: then nothing changes); withdrawing works with any
// of the guest's links. Returns the consent's new state.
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
	n, c, err := s.consentOf(ctx, b)
	if err != nil {
		return b, "", err
	}
	now := s.Now().UTC()
	switch {
	case c == nil:
		return b, "", ErrNewsletterLink
	case action == NewsletterConfirm && c.Status == store.ConsentConfirmed:
		return b, c.Status, nil
	case action == NewsletterConfirm && (c.Status != store.ConsentPending || c.BookingID != b.ID):
		return b, c.Status, ErrNewsletterLink
	case action == NewsletterConfirm:
		c.Status, c.ConfirmedAt = store.ConsentConfirmed, &now
	case c.Status == store.ConsentUnsubscribed:
		return b, c.Status, nil
	default:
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
		if c == nil || c.Status != store.ConsentConfirmed || c.ConfirmedAt == nil {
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
