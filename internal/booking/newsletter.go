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
	return s.nlKeyFor(ctx, true)
}

// existingKey: the key if there is one (nil if none was ever made: then no
// link or proof exists either). Reads never create it.
func (s *Service) existingKey(ctx context.Context) ([]byte, error) {
	return s.nlKeyFor(ctx, false)
}

func (s *Service) nlKeyFor(ctx context.Context, create bool) ([]byte, error) {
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
		if !create {
			return nil, nil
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
		Text: v.NewsletterText(b.Lang), Nonce: newID() + newID(), AskedAt: s.Now().UTC().Truncate(time.Microsecond)}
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
	now := s.Now().UTC().Truncate(time.Microsecond) // survives any timestamp column
	switch {
	case action == NewsletterConfirm && c.Status == store.ConsentConfirmed:
		return b, c.Status, nil
	case action == NewsletterConfirm && c.Status != store.ConsentPending:
		return b, c.Status, ErrNewsletterLink // withdrawn: only a new request subscribes again
	case action == NewsletterConfirm:
		key, err := s.newsletterKey(ctx)
		if err != nil {
			return b, "", err
		}
		c.Status, c.ConfirmedAt = store.ConsentConfirmed, &now
		c.Proof = s.consentProof(ctx, key, b.VenueID, c)
	case c.Status == store.ConsentUnsubscribed:
		return b, c.Status, nil
	default:
		if err := s.optOut(ctx, b.VenueID, c.Email, now); err != nil {
			return b, "", err
		}
		c.Status, c.UnsubscribedAt, c.Proof = store.ConsentUnsubscribed, &now, ""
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
		now := s.Now().UTC().Truncate(time.Microsecond)
		if err := s.optOut(ctx, venueID, c.Email, now); err != nil {
			return Guest{}, err
		}
		c.Status, c.UnsubscribedAt, c.Proof = store.ConsentUnsubscribed, &now, ""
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
	// Source: "centralplanner" when taken over from there, else empty
	// (confirmed by the link in our email).
	Source string `json:"source,omitempty"`
}

// NewsletterSubscribers lists the venue's confirmed subscribers (for the
// venue's newsletter tool), newest first.
func (s *Service) NewsletterSubscribers(ctx context.Context, venueID string) ([]Subscriber, error) {
	ns, _, err := s.guestNotes(ctx, venueID)
	if err != nil {
		return nil, err
	}
	gone, err := s.optOuts(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := []Subscriber{}
	for k, n := range ns {
		c := n.Profile.NewsletterConsent()
		if ok, err := s.ConsentValid(ctx, venueID, c); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		if h, err := s.optOutHash(ctx, venueID, c.Email); err != nil {
			return nil, err
		} else if at, withdrawn := gone[h]; withdrawn && !at.Before(*c.ConfirmedAt) {
			continue // withdrawn after (a restore can't have undone that yet)
		}
		name := c.Name
		if n.Profile.Name != "" {
			name = n.Profile.Name
		}
		out = append(out, Subscriber{Key: k, Name: name, Email: c.Email, Lang: c.Lang, ConfirmedAt: *c.ConfirmedAt, Source: c.Source})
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

// optOutHash: what the opt-out log keeps of an address, a MAC under the
// server's key per venue (no link across venues, no lookup of guessed
// addresses without the key).
func (s *Service) optOutHash(ctx context.Context, venueID, email string) (string, error) {
	key, err := s.newsletterKey(ctx)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("optout\x00" + venueID + "\x00" + strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(m.Sum(nil)[:16]), nil
}

// optOut records a withdrawal outside the venue's data (and its backups),
// so no restore can undo it. It is written before the consent changes.
func (s *Service) optOut(ctx context.Context, venueID, email string, at time.Time) error {
	if strings.TrimSpace(email) == "" {
		return nil
	}
	h, err := s.optOutHash(ctx, venueID, email)
	if err != nil {
		return err
	}
	return s.Store.PutOptOut(ctx, store.OptOut{VenueID: venueID, EmailHash: h, CreatedAt: at.UTC()})
}

// optOuts: the venue's logged withdrawals by address hash.
func (s *Service) optOuts(ctx context.Context, venueID string) (map[string]time.Time, error) {
	outs, err := s.Store.OptOuts(ctx, venueID)
	if err != nil {
		return nil, err
	}
	gone := map[string]time.Time{}
	for _, o := range outs {
		gone[o.EmailHash] = o.CreatedAt
	}
	return gone, nil
}

// consentProof: a MAC under the server's newsletter key over what the
// guest confirmed (venue, address, booking, nonce, times, text, source).
// Only a real confirmation (the link from the email) or a subscription a
// venue admin took over from CentralPlanner (Source set, Text naming the
// contact) makes one, so a confirmed consent typed into a backup is
// recognised. Name, language and the guest
// record it sits on are not covered (they don't change who agreed).
func (s *Service) consentProof(ctx context.Context, key []byte, venueID string, c *store.Consent) string {
	text := sha256.Sum256([]byte(c.Text))
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "consent\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d\x00%x", venueID, strings.ToLower(c.Email), c.BookingID, c.Nonce,
		c.AskedAt.Truncate(time.Microsecond).UnixMicro(), c.ConfirmedAt.Truncate(time.Microsecond).UnixMicro(), text)
	if c.Source != "" { // taken over from another system (older proofs have none)
		fmt.Fprintf(m, "\x00source\x00%s", c.Source)
	}
	return hex.EncodeToString(m.Sum(nil))
}

// ConsentValid reports whether a consent is confirmed (and never
// withdrawn) and carries its proof. An error means it can't tell now.
func (s *Service) ConsentValid(ctx context.Context, venueID string, c *store.Consent) (bool, error) {
	if c == nil || c.Status != store.ConsentConfirmed || c.Proof == "" || c.ConfirmedAt == nil || c.UnsubscribedAt != nil {
		return false, nil
	}
	key, err := s.existingKey(ctx)
	if err != nil || key == nil {
		return false, err
	}
	return hmac.Equal([]byte(s.consentProof(ctx, key, venueID, c)), []byte(c.Proof)), nil
}

// keepWithdrawals: after a restore, consents withdrawn since (by the
// opt-out log) stay withdrawn. Only times the proof covers count (a
// pending consent: when it was asked; a confirmed one: when it was
// confirmed), so an edited backup can't make a consent look newer.
// Confirmed consents without a valid proof are left as they are; the
// subscriber export ignores them.
func (s *Service) keepWithdrawals(ctx context.Context, venueID string) error {
	gone, err := s.optOuts(ctx, venueID)
	if err != nil || len(gone) == 0 {
		return err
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
		since := c.AskedAt
		if c.Status == store.ConsentConfirmed && c.ConfirmedAt != nil {
			since = *c.ConfirmedAt
		}
		h, err := s.optOutHash(ctx, venueID, c.Email)
		if err != nil {
			return err
		}
		at, ok := gone[h]
		if !ok || at.Before(since) {
			continue
		}
		c.Status, c.UnsubscribedAt, c.Proof = store.ConsentUnsubscribed, &at, ""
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

// ErrOptedOut: the address unsubscribed from the venue's newsletter here;
// only the guest can subscribe it again.
var ErrOptedOut = fmt.Errorf("%w: this address unsubscribed from the newsletter here; only the guest can subscribe again", ErrInvalid)

// SubscribeByAPI records a newsletter subscription that the venue's own
// integration reports as confirmed (CentralPlanner's API sets
// newsletter "subscribed" the same way). Source "api", the text names the
// key; a guest with a consent here keeps theirs (given, asked or
// withdrawn), and an address that unsubscribed here is refused.
func (s *Service) SubscribeByAPI(ctx context.Context, venueID, key, keyName string) (Guest, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	g, _, err := s.GuestDetail(ctx, venueID, key)
	if err != nil {
		return Guest{}, err
	}
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Guest{}, err
	}
	if c := n.Profile.NewsletterConsent(); c != nil && c.Status == store.ConsentUnsubscribed {
		return Guest{}, ErrOptedOut
	} else if c != nil {
		return g, nil // given or asked here: that stands
	}
	if g.Email == "" {
		return Guest{}, fmt.Errorf("%w: a newsletter subscription needs an email address", ErrInvalid)
	}
	out, err := s.optOutCheck(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	if gone, err := out(g.Email); err != nil {
		return Guest{}, err
	} else if gone {
		return Guest{}, ErrOptedOut
	}
	nlKey, err := s.newsletterKey(ctx)
	if err != nil {
		return Guest{}, err
	}
	now := s.Now().UTC().Truncate(time.Microsecond)
	c := &store.Consent{Status: store.ConsentConfirmed, Email: g.Email, Name: g.Name, Source: "api",
		Text:  fmt.Sprintf("Newsletter subscription reported as confirmed by the venue's integration (API key %q).", keyName),
		Nonce: newID(), AskedAt: now, ConfirmedAt: &now}
	c.Proof = s.consentProof(ctx, nlKey, venueID, c)
	p := store.GuestProfile{}
	if n.Profile != nil {
		p = n.Profile.Clone()
	}
	p.Newsletter = c
	n.VenueID, n.Key, n.Profile, n.UpdatedAt = venueID, key, &p, s.Now()
	if err := s.Store.PutGuestNote(ctx, n); err != nil {
		return Guest{}, err
	}
	s.guestsChanged(venueID)
	g, _, err = s.GuestDetail(ctx, venueID, key)
	return g, err
}
