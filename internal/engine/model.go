// Package engine is the pure, deterministic availability engine. It has no I/O:
// callers pass the venue configuration and the current occupancy, and get back
// bookable options with concrete resource allocations.
package engine

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Minutes is a duration or a time of day in whole minutes.
type Minutes int

// Window is a time-of-day range in minutes since midnight. End may exceed
// 24*60 for venues that are open past midnight.
type Window struct {
	From Minutes `json:"from"`
	To   Minutes `json:"to"`
}

// SlotRule says when a resource type may start and in which units it is sold.
type SlotRule struct {
	// StartEvery: allowed start times are multiples of this many minutes after
	// midnight (60 = full hours only, 15 = quarter hours).
	StartEvery Minutes `json:"startEvery"`
	// Unit: durations must be multiples of this.
	Unit Minutes `json:"unit"`
}

// ResourceType is a kind of bookable thing, e.g. bowling lane, party table,
// minigolf course.
type ResourceType struct {
	ID   string   `json:"id"`
	Name I18n     `json:"name"`
	Rule SlotRule `json:"rule"`
	// Pool types (minigolf, laser) are shared by several groups at once and
	// sold per person up to a resource's capacity. Non-pool resources are
	// exclusive: one booking at a time.
	Pool bool `json:"pool"`
	// Combos lists which resources (tables) may be pushed together, e.g.
	// [["t3","t4"],["t4","t5","t6"]]. With combos, tables booked by seats are
	// combined only within one group; without, any tables may be combined and
	// neighbours in the venue's order are preferred.
	Combos [][]string `json:"combos,omitempty"`
	// OnlineOff takes the whole type out of online booking (staff can still
	// book it), e.g. the terrace when it rains.
	OnlineOff *OnlineOff `json:"onlineOff,omitempty"`
	// Color (#rrggbb, optional) shows the type's bookings in the day plan;
	// a package is shown in the colours of all its types.
	Color string `json:"color,omitempty"`
}

// OnlineOff: not bookable online, open-ended or until and including a date
// (YYYY-MM-DD, venue time); Note says why, for the team.
type OnlineOff struct {
	Until string `json:"until,omitempty"`
	Note  string `json:"note,omitempty"`
}

// MaxOffNote: the longest note on an OnlineOff.
const MaxOffNote = 200

// On reports whether it applies on the business date (YYYY-MM-DD).
func (o *OnlineOff) On(date string) bool {
	return o != nil && (o.Until == "" || date <= o.Until)
}

func (o *OnlineOff) validate(what string) error {
	if o == nil {
		return nil
	}
	if o.Until != "" {
		if d, err := time.Parse("2006-01-02", o.Until); err != nil || d.Format("2006-01-02") != o.Until {
			return cfgErr("online_off_date", A{"what": what, "date": o.Until})
		}
	}
	if len([]rune(o.Note)) > MaxOffNote {
		return cfgErr("online_off_note", A{"what": what, "max": MaxOffNote})
	}
	return nil
}

// MaxComboSize: the most tables one combination group may hold;
// MaxCombos: the most groups per type.
const (
	MaxComboSize = 12
	MaxCombos    = 50
)

// Resource is a concrete unit (Lane 3) or a capacity pool (Minigolf course).
type Resource struct {
	ID     string `json:"id"`
	TypeID string `json:"typeId"`
	Name   string `json:"name"`
	// Capacity in persons for pool resources; ignored (1) for exclusive ones.
	Capacity int `json:"capacity"`
	// Seats of an exclusive resource (tables): offers that take tables "by
	// seats" pick tables with enough seats for the party, pushing
	// neighbouring tables together when one is not enough.
	Seats int `json:"seats,omitempty"`
	// Sort decides allocation preference (lower first).
	Sort int `json:"sort"`
	// OnlineOff takes this unit out of online booking (a broken lane).
	OnlineOff *OnlineOff `json:"onlineOff,omitempty"`
}

// Quantity says how many resources a requirement needs.
type Quantity struct {
	// Fixed number of resources (used when PerGuests is 0).
	Fixed int `json:"fixed,omitempty"`
	// PerGuests: one resource per this many guests, rounded up (6 = one lane
	// per 6 guests).
	PerGuests int `json:"perGuests,omitempty"`
	// Max caps the derived number (0 = no cap).
	Max int `json:"max,omitempty"`
	// BySeats: as many resources as the party needs by their Seats (tables).
	BySeats bool `json:"bySeats,omitempty"`
}

// Resolve returns the number of resources needed for a party size.
func (q Quantity) Resolve(guests int) int {
	n := q.Fixed
	if q.PerGuests > 0 {
		n = (guests + q.PerGuests - 1) / q.PerGuests
	}
	if n < 1 {
		n = 1
	}
	if q.Max > 0 && n > q.Max {
		n = q.Max
	}
	return n
}

// Requirement is one resource need of an offer.
type Requirement struct {
	TypeID string `json:"typeId"`
	// Count applies to exclusive types. Pool types always take one resource
	// and consume `guests` of its capacity.
	Count Quantity `json:"count"`
	// Offset from the booking start (e.g. minigolf one hour after bowling).
	Offset Minutes `json:"offset,omitempty"`
	// Duration of this requirement; 0 means the booking's duration.
	Duration Minutes `json:"duration,omitempty"`
	// Alternatives: other resource types that can serve this part instead
	// (terrace tables next to tables inside). They share the type's start
	// grid, unit and kind (shared or not); the guest may choose one.
	Alternatives []string `json:"alternatives,omitempty"`
}

// MaxAlternatives: the most alternative types per part.
const MaxAlternatives = 5

// typeIDs: the part's type and its alternatives.
func (rq Requirement) typeIDs() []string {
	return append([]string{rq.TypeID}, rq.Alternatives...)
}

// Offer is what a guest books: a package of resource requirements.
type Offer struct {
	ID          string `json:"id"`
	Name        I18n   `json:"name"`
	Description I18n   `json:"description,omitempty"`
	// Picture: a photo shown in the widget (an uploaded picture's id).
	Picture      string        `json:"picture,omitempty"`
	Requirements []Requirement `json:"requirements"`
	// Durations the guest may choose, in minutes (e.g. 60, 120).
	Durations []Minutes `json:"durations"`
	MinGuests int       `json:"minGuests"`
	MaxGuests int       `json:"maxGuests"`
	// LeadTime: earliest online start relative to now.
	LeadTime Minutes `json:"leadTime,omitempty"`
	Price    Price   `json:"price"`
	// AddOns the guest can order with the booking (snacks, drinks, shoes).
	AddOns []AddOn `json:"addOns,omitempty"`
	// Policy: until when guests may change or cancel, and deposit refunds.
	Policy Policy `json:"policy,omitempty"`
	// RequestOnly: online bookings need staff confirmation.
	RequestOnly bool `json:"requestOnly,omitempty"`
	// OnlineOff takes the offer out of online booking (open-ended or until
	// a date); staff can still book it.
	OnlineOff *OnlineOff `json:"onlineOff,omitempty"`
	// TimePrices: price changes by start time (the first that matches).
	TimePrices []TimePrice `json:"timePrices,omitempty"`
}

// Price of an offer. Amounts in euro cents.
type Price struct {
	PerPerson  int64 `json:"perPerson"`
	PerBooking int64 `json:"perBooking"`
	// PerUnit is charged for each booked resource of UnitType (e.g. €30
	// per lane, however many play on it). UnitType must be a non-pool
	// resource type the offer books.
	PerUnit  int64  `json:"perUnit,omitempty"`
	UnitType string `json:"unitType,omitempty"`
	// PerHour multiplies PerPerson, PerBooking and PerUnit by the booked hours.
	PerHour bool `json:"perHour,omitempty"`
	// Deposit charged online at booking (goes to the venue's Mollie account).
	Deposit int64 `json:"deposit,omitempty"`
	// Transfer: guests may also pay the deposit by bank transfer to the
	// venue's account (Venue.Transfer).
	Transfer bool `json:"transfer,omitempty"`
	// Categories: optional guest categories with their own price per person
	// (e.g. kids, adults). When set, they replace PerPerson and the guest
	// tells how many guests are in each category.
	Categories []PriceCategory `json:"categories,omitempty"`
}

// Needs reports whether the offer books resources of this type.
func (o Offer) Needs(typeID string) bool {
	for _, r := range o.Requirements {
		if r.TypeID == typeID {
			return true
		}
	}
	return false
}

// Policy says whether and until when guests may change or cancel a booking
// themselves, what they may change, and whether the deposit is refunded.
// Durations are before the start; 0 means "until the start". Staff can
// always change and cancel.
type Policy struct {
	// NoChange / NoCancel: guests can't change / cancel online at all.
	NoChange bool `json:"noChange,omitempty"`
	NoCancel bool `json:"noCancel,omitempty"`
	// Fixed: parts of the booking guests can't change online
	// (FixedParts: time, duration, guests).
	Fixed       []string `json:"fixed,omitempty"`
	ChangeUntil Minutes  `json:"changeUntil,omitempty"`
	CancelUntil Minutes  `json:"cancelUntil,omitempty"`
	// RefundUntil: the deposit is refunded when the guest cancels at least
	// this long before the start.
	RefundUntil Minutes `json:"refundUntil,omitempty"`
	// NoRefund: deposits are never refunded on guest cancellation.
	NoRefund bool `json:"noRefund,omitempty"`
}

// FixedParts are the parts of a booking a Policy can keep guests from
// changing: the date and time, the duration, and the number of guests
// (with their price categories).
var FixedParts = []string{"time", "duration", "guests"}

// IsFixed reports whether guests can't change this part online.
func (p Policy) IsFixed(part string) bool { return slices.Contains(p.Fixed, part) }

// GuestChanges reports whether guests may change anything online at all.
func (p Policy) GuestChanges() bool {
	if p.NoChange {
		return false
	}
	for _, f := range FixedParts {
		if !p.IsFixed(f) {
			return true
		}
	}
	return false
}

func deadline(start time.Time, before Minutes) time.Time {
	return start.Add(-time.Duration(before) * time.Minute)
}

// ChangeDeadline is the last moment a guest may change the booking.
func (p Policy) ChangeDeadline(start time.Time) time.Time { return deadline(start, p.ChangeUntil) }

// CancelDeadline is the last moment a guest may cancel.
func (p Policy) CancelDeadline(start time.Time) time.Time { return deadline(start, p.CancelUntil) }

// GuestChangeDeadline is the last moment a guest may change the booking
// online. It is never later than the cancel deadline, nor (with a paid,
// refundable deposit) the refund deadline: otherwise moving the booking to a
// later date would win back a cancellation or refund that had already lapsed.
func (p Policy) GuestChangeDeadline(start time.Time, depositPaid bool) time.Time {
	d := p.ChangeDeadline(start)
	if p.NoCancel { // nothing to win back by moving the booking
		return d
	}
	if c := p.CancelDeadline(start); c.Before(d) {
		d = c
	}
	if depositPaid && !p.NoRefund {
		if r := deadline(start, p.RefundUntil); r.Before(d) {
			d = r
		}
	}
	return d
}

// CanChange reports whether a guest may change the booking at now.
func (p Policy) CanChange(start, now time.Time, depositPaid bool) bool {
	return p.GuestChanges() && now.Before(p.GuestChangeDeadline(start, depositPaid))
}

// CanCancel reports whether a guest may cancel at now.
func (p Policy) CanCancel(start, now time.Time) bool {
	return !p.NoCancel && now.Before(p.CancelDeadline(start))
}

// Refunds reports whether a guest cancelling at now gets the deposit back.
func (p Policy) Refunds(start, now time.Time) bool {
	return !p.NoRefund && !p.NoCancel && now.Before(deadline(start, p.RefundUntil))
}

// PriceCategory is a kind of guest with its own price (kids, adults).
type PriceCategory struct {
	ID        string `json:"id"`
	Name      I18n   `json:"name"`
	PerPerson int64  `json:"perPerson"`
}

// AddOn is something extra the guest orders (snacks, drinks).
type AddOn struct {
	ID    string `json:"id"`
	Name  I18n   `json:"name"`
	Price int64  `json:"price"`
	// PerPerson add-ons are for the whole party: choosing them orders one per
	// guest. Otherwise the guest picks a quantity.
	PerPerson bool `json:"perPerson,omitempty"`
	// Max quantity per booking (0 = no limit). Ignored for per-person add-ons.
	Max int `json:"max,omitempty"`
}

// I18n maps a language code (one of Langs) to text.
type I18n map[string]string

// Get returns the text in lang, falling back to English, then any.
func (t I18n) Get(lang string) string {
	if s, ok := t[lang]; ok && s != "" {
		return s
	}
	if s, ok := t["en"]; ok {
		return s
	}
	for _, s := range t {
		return s
	}
	return ""
}

// Venue is a tenant's full configuration.
type Venue struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	TimeZone    string `json:"timeZone"`
	DefaultLang string `json:"defaultLang"`
	// TimeFormat for guests and staff: "24h" (default, also when empty) or "12h".
	TimeFormat    string         `json:"timeFormat,omitempty"`
	ResourceTypes []ResourceType `json:"resourceTypes"`
	Resources     []Resource     `json:"resources"`
	Offers        []Offer        `json:"offers"`
	// Fields: the venue's own fields on bookings and guests.
	Fields []Field `json:"fields,omitempty"`
	// Newsletter: the widget offers the venue's newsletter (double opt-in).
	Newsletter *Newsletter `json:"newsletter,omitempty"`
	// Transfer: the account for deposits paid by bank transfer, and the
	// rules while one is outstanding.
	Transfer *BankTransfer `json:"transfer,omitempty"`
	// Hours per weekday (time.Sunday = 0).
	Hours map[time.Weekday][]Window `json:"hours"`
	// Exceptions override Hours for a date ("2026-12-24"); empty = closed.
	Exceptions map[string][]Window `json:"exceptions,omitempty"`
	// OnlineBlackouts: windows per weekday in which online bookings may not
	// start (staff can still book).
	OnlineBlackouts map[time.Weekday][]Window `json:"onlineBlackouts,omitempty"`
	// Theme: how the booking widget looks on the venue's site (CSS on the
	// page can still override each value).
	Theme Theme `json:"theme"`
	// Emails: reply address, staff recipients, reminder time and the
	// venue's own email texts.
	Emails EmailSettings `json:"emails,omitempty"`
	// Contact: the venue's address and contact details (emails, calendar
	// invitations, the widget).
	Contact Contact `json:"contact,omitempty"`
	// MaxGuestsAtOnce: how many guests the venue may hold at the same time
	// (fire safety, permit). Not enforced: staff see a warning when bookings
	// go over it, since not every reservation turns up. 0 = no limit.
	MaxGuestsAtOnce int `json:"maxGuestsAtOnce,omitempty"`
	// Industry: what kind of venue this is (bowling, party, restaurant,
	// other), chosen at signup; Description: a line about the venue for
	// guests, shown in the widget. Both optional.
	Industry    string `json:"industry,omitempty"`
	Description I18n   `json:"description,omitempty"`
	// AssistantOff hides the free-text search ("birthday on Saturday for
	// 9 kids") in the widget.
	AssistantOff bool `json:"assistantOff,omitempty"`
	// AssistantMax: how many offers the free-text search shows at most
	// (1–6; 0 = all it found, at most 6), so the widget stays short.
	AssistantMax int `json:"assistantMax,omitempty"`
	// SlotDiscounts: price changes for one date's start window (a gap in the
	// day plan); they win over the offers' own time prices.
	SlotDiscounts []SlotDiscount `json:"slotDiscounts,omitempty"`
	// GuestTags: tags the venue keeps for its guests even while no guest
	// has them (made in the API; tags in use are listed from the guests).
	GuestTags []string `json:"guestTags,omitempty"`
	// BookingPage: the venue's own booking page on the platform, for
	// venues without a website of their own.
	BookingPage *BookingPage `json:"bookingPage,omitempty"`
}

// BookingPage: a page at <platform>/book/<venue> with the booking widget in
// the venue's look, its contact details and, since the page is the venue's
// own web presence, its legal notice and privacy notice (plain text).
type BookingPage struct {
	On      bool   `json:"on,omitempty"`
	Imprint string `json:"imprint,omitempty"`
	Privacy string `json:"privacy,omitempty"`
}

// Lengths of the booking page's texts.
const (
	MaxImprint = 3000
	MaxPrivacy = 20000
)

// BookingPagePath: where a venue's booking page is, below the platform's
// address.
func BookingPagePath(venueID string) string { return "/book/" + url.PathEscape(venueID) }

// BookingPageOn: the venue's booking page is switched on.
func (v Venue) BookingPageOn() bool { return v.BookingPage != nil && v.BookingPage.On }

// ManagePage: the page where guests change or cancel their bookings (the
// links in emails): the venue's own page with the widget if it set one,
// else its booking page on the platform (base: the platform's address)
// while that is on, else "".
func (v Venue) ManagePage(base string) string {
	if v.Emails.ManageURL != "" {
		return v.Emails.ManageURL
	}
	if v.BookingPageOn() && base != "" {
		return strings.TrimSuffix(base, "/") + BookingPagePath(v.ID)
	}
	return ""
}

func (p *BookingPage) validate() error {
	if p == nil {
		return nil
	}
	if len([]rune(p.Imprint)) > MaxImprint {
		return cfgErr("booking_page_imprint", A{"max": MaxImprint})
	}
	if len([]rune(p.Privacy)) > MaxPrivacy {
		return cfgErr("booking_page_privacy", A{"max": MaxPrivacy})
	}
	return nil
}

// Contact details of a venue. All optional.
type Contact struct {
	Street  string `json:"street,omitempty"`
	Zip     string `json:"zip,omitempty"`
	City    string `json:"city,omitempty"`
	Country string `json:"country,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Email   string `json:"email,omitempty"`
	Website string `json:"website,omitempty"`
}

// Address returns the address on one line ("Street 1, 12345 City").
func (c Contact) Address() string {
	var parts []string
	if c.Street != "" {
		parts = append(parts, c.Street)
	}
	if city := strings.TrimSpace(c.Zip + " " + c.City); city != "" {
		parts = append(parts, city)
	}
	if c.Country != "" {
		parts = append(parts, c.Country)
	}
	return strings.Join(parts, ", ")
}

func (c Contact) validate() error {
	for _, f := range []string{c.Street, c.Zip, c.City, c.Country, c.Phone, c.Email, c.Website} {
		if len([]rune(f)) > 200 || strings.ContainsAny(f, "\r\n<>") {
			return cfgErr("contact", A{})
		}
	}
	if c.Email != "" && !ValidEmail(c.Email) {
		return cfgErr("email_address", A{"address": c.Email})
	}
	if c.Website != "" {
		u, err := url.Parse(c.Website)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return cfgErr("website", A{"url": c.Website})
		}
	}
	return nil
}

// Theme for the booking widget. Empty fields use the widget defaults.
type Theme struct {
	Mode       string `json:"mode,omitempty"` // "light" (default) or "dark"
	Primary    string `json:"primary,omitempty"`
	OnPrimary  string `json:"onPrimary,omitempty"`
	Background string `json:"background,omitempty"`
	Text       string `json:"text,omitempty"`
	Surface    string `json:"surface,omitempty"`
	Line       string `json:"line,omitempty"`
	// Radius of corners in px (0–24); nil = default.
	Radius *int `json:"radius,omitempty"`
	// Font: one of ThemeFonts; "inherit" uses the venue site's font.
	Font string `json:"font,omitempty"`
	// Logo: shown in the widget's header (an uploaded picture's id).
	Logo string `json:"logo,omitempty"`
	// Texts: the venue's own wording for some widget texts, per language
	// (WidgetTexts; a language left out keeps the widget's default).
	Texts map[string]I18n `json:"texts,omitempty"`
}

// WidgetTexts: the widget texts a venue may word itself, and how long each
// may be. title: the heading; chooseOffer: the question above the offers;
// book: the booking button; note: a line above the button (new); doneTitle:
// the heading after booking; thanks: a line after booking (new).
var WidgetTexts = map[string]int{"title": 60, "chooseOffer": 120, "book": 40, "note": 300, "doneTitle": 80, "thanks": 300}

// ThemeFonts are the font choices (no web fonts loaded: system stacks only).
var ThemeFonts = []string{"system", "inherit", "serif", "rounded", "mono"}

func (t Theme) validate() error {
	if t.Mode != "" && t.Mode != "light" && t.Mode != "dark" {
		return cfgErr("theme_mode", A{"mode": t.Mode})
	}
	for _, c := range []string{t.Primary, t.OnPrimary, t.Background, t.Text, t.Surface, t.Line} {
		if c != "" && !hexColor(c) {
			return cfgErr("theme_color", A{"color": c})
		}
	}
	if t.Radius != nil && (*t.Radius < 0 || *t.Radius > 24) {
		return cfgErr("theme_radius", A{"radius": *t.Radius})
	}
	if t.Font != "" && !slices.Contains(ThemeFonts, t.Font) {
		return cfgErr("theme_font", A{"font": t.Font})
	}
	if t.Logo != "" && !PictureID(t.Logo) {
		return cfgErr("picture", A{"id": t.Logo})
	}
	for key, byLang := range t.Texts {
		max, ok := WidgetTexts[key]
		if !ok {
			return cfgErr("widget_text", A{"key": key})
		}
		for l, text := range byLang {
			if !KnownLang(l) {
				return cfgErr("widget_text", A{"key": key, "lang": l})
			}
			if n := utf8.RuneCountInString(text); n > max || strings.ContainsAny(text, "\x00<>") {
				return cfgErr("widget_text_long", A{"key": key, "lang": l, "max": max})
			}
		}
	}
	return nil
}

// PictureID: the id of an uploaded picture (20 hex characters and .jpg or
// .png, as booking.AddPicture gives them); nothing else can be a picture.
func PictureID(id string) bool {
	base, ext, ok := strings.Cut(id, ".")
	if !ok || (ext != "jpg" && ext != "png") || len(base) != 20 {
		return false
	}
	for _, r := range base {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// PictureIDs: every picture the config uses (logo, offer photos).
func (v Venue) PictureIDs() []string {
	var out []string
	if v.Theme.Logo != "" {
		out = append(out, v.Theme.Logo)
	}
	for _, o := range v.Offers {
		if o.Picture != "" {
			out = append(out, o.Picture)
		}
	}
	return out
}

// hexColor: "#rrggbb" only, so the value is safe to put into CSS.
func hexColor(c string) bool {
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for _, r := range c[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

// Allocation is a booking's (or block's) claim on a resource.
type Allocation struct {
	ResourceID string    `json:"resourceId"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	// Units: persons for pool resources; for exclusive resources any value
	// > 0 occupies the whole resource.
	Units int `json:"units"`
}

// Overlaps reports whether a and the range [s, e) intersect.
func (a Allocation) Overlaps(s, e time.Time) bool {
	return a.Start.Before(e) && s.Before(a.End)
}

// A holds the parameters of a configuration error.
type A map[string]any

// ConfigError is a validation error with a stable code and parameters, so
// user interfaces can show it translated (admin i18n key "cfg_<code>").
type ConfigError struct {
	Code string `json:"code"`
	Args A      `json:"args"`
}

func (e *ConfigError) Error() string {
	keys := make([]string, 0, len(e.Args))
	for k := range e.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%v", k, e.Args[k])
	}
	return "invalid configuration: " + e.Code + " (" + strings.Join(parts, ", ") + ")"
}

// ConfigErrorCodes lists every code Validate can return.
var ConfigErrorCodes = []string{"time_zone", "assistant_max", "time_format", "invalid_window", "exception_date", "type_rule", "type_color", "transfer_holder", "transfer_bank", "transfer_iban", "transfer_bic", "transfer_days", "transfer_remind", "transfer_on_missed", "transfer_no_account", "transfer_no_deposit", "duplicate_type",
	"duplicate_resource", "resource_unknown_type", "pool_capacity", "duplicate_offer", "no_durations", "bad_duration",
	"guest_range", "no_requirements", "requirement_unknown_type", "no_resources_of_type", "negative_offset",
	"pool_too_small", "too_few_resources", "count_max_too_low", "duration_unit", "offsets_never_align",
	"negative_price", "time_price", "duplicate_time_price", "slot_discount", "unit_type", "category_id", "duplicate_category", "addon_id", "duplicate_addon", "price_too_high", "negative_policy", "policy_fixed",
	"theme_mode", "theme_color", "theme_radius", "theme_font", "widget_text", "widget_text_long", "picture",
	"email_address", "email_look", "manage_url", "reminder_hours", "email_kind", "email_template",
	"thank_you_hours", "summary_hour", "review_url", "contact", "website",
	"seats_missing", "seats_too_few", "max_guests_at_once", "seats_range", "seats_pool", "count_mixed", "combo_invalid", "combo_table", "seats_too_few_combo", "industry", "description", "newsletter_text", "booking_page_imprint", "booking_page_privacy"}

func cfgErr(code string, args A) error { return &ConfigError{Code: code, Args: args} }

// Validate checks a venue configuration for mistakes an admin can make,
// including configurations that would silently never be bookable.
func (v *Venue) Validate() error {
	if _, err := time.LoadLocation(v.TimeZone); err != nil {
		return cfgErr("time_zone", A{"zone": v.TimeZone})
	}
	if err := v.Theme.validate(); err != nil {
		return err
	}
	if err := v.validateSlotDiscounts(); err != nil {
		return err
	}
	if v.AssistantMax < 0 || v.AssistantMax > 6 {
		return cfgErr("assistant_max", A{"max": "6"})
	}
	if err := v.Emails.validate(); err != nil {
		return err
	}
	if err := v.Contact.validate(); err != nil {
		return err
	}
	if err := v.BookingPage.validate(); err != nil {
		return err
	}
	if v.MaxGuestsAtOnce < 0 || v.MaxGuestsAtOnce > 100000 {
		return cfgErr("max_guests_at_once", A{"max": v.MaxGuestsAtOnce})
	}
	if v.Industry != "" && !Industries[v.Industry] {
		return cfgErr("industry", A{"industry": v.Industry})
	}
	for _, d := range v.Description {
		if len([]rune(d)) > MaxDescription {
			return cfgErr("description", A{"max": MaxDescription})
		}
	}
	if err := v.validateFields(); err != nil {
		return err
	}
	if err := v.validateGuestTags(); err != nil {
		return err
	}
	if err := v.Newsletter.validate(); err != nil {
		return err
	}
	if err := v.validateTransfer(); err != nil {
		return err
	}
	if v.TimeFormat != "" && v.TimeFormat != "24h" && v.TimeFormat != "12h" {
		return cfgErr("time_format", A{"format": v.TimeFormat})
	}
	checkWindows := func(kind string, day any, ws []Window) error {
		for _, w := range ws {
			if w.From < 0 || w.To <= w.From || w.To > 48*60 || w.From%5 != 0 || w.To%5 != 0 {
				return cfgErr("invalid_window", A{"kind": kind, "day": day, "from": w.From, "to": w.To})
			}
		}
		return nil
	}
	for d, ws := range v.Hours {
		if err := checkWindows("hours", int(d), ws); err != nil {
			return err
		}
	}
	for d, ws := range v.Exceptions {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return cfgErr("exception_date", A{"date": d})
		}
		if err := checkWindows("exception", d, ws); err != nil {
			return err
		}
	}
	for d, ws := range v.OnlineBlackouts {
		if err := checkWindows("blackout", int(d), ws); err != nil {
			return err
		}
	}
	types := map[string]ResourceType{}
	for _, t := range v.ResourceTypes {
		if t.Rule.StartEvery <= 0 || t.Rule.Unit <= 0 || t.Rule.StartEvery%5 != 0 {
			return cfgErr("type_rule", A{"type": t.ID})
		}
		if t.Color != "" && !hexColor(t.Color) {
			return cfgErr("type_color", A{"type": t.ID})
		}
		if _, dup := types[t.ID]; dup {
			return cfgErr("duplicate_type", A{"type": t.ID})
		}
		if err := t.OnlineOff.validate(t.ID); err != nil {
			return err
		}
		types[t.ID] = t
	}
	counts := map[string]int{}
	seats := map[string]int{}       // total seats per type
	seatless := map[string]string{} // a resource without seats, per type
	maxCap := map[string]int{}
	ids := map[string]bool{}
	for _, r := range v.Resources {
		if ids[r.ID] {
			return cfgErr("duplicate_resource", A{"resource": r.ID})
		}
		ids[r.ID] = true
		t, ok := types[r.TypeID]
		if !ok {
			return cfgErr("resource_unknown_type", A{"resource": r.ID, "type": r.TypeID})
		}
		if err := r.OnlineOff.validate(r.ID); err != nil {
			return err
		}
		if t.Pool && r.Capacity <= 0 {
			return cfgErr("pool_capacity", A{"resource": r.ID})
		}
		if r.Seats < 0 || r.Seats > MaxGuests {
			return cfgErr("seats_range", A{"resource": r.ID, "max": MaxGuests})
		}
		counts[r.TypeID]++
		seats[r.TypeID] += r.Seats
		if r.Seats == 0 {
			seatless[r.TypeID] = r.ID
		}
		if r.Capacity > maxCap[r.TypeID] {
			maxCap[r.TypeID] = r.Capacity
		}
	}
	// the most guests one set of tables can seat: all tables, or with
	// combos the biggest single table or group
	reach := map[string]int{}
	for _, t := range v.ResourceTypes {
		reach[t.ID] = seats[t.ID]
		if len(t.Combos) == 0 {
			continue
		}
		if t.Pool || len(t.Combos) > MaxCombos {
			return cfgErr("combo_invalid", A{"type": t.ID, "max": MaxCombos})
		}
		best := 0
		for _, r := range v.Resources {
			if r.TypeID == t.ID {
				best = max(best, r.Seats)
			}
		}
		for _, g := range t.Combos {
			if len(g) < 2 || len(g) > MaxComboSize {
				return cfgErr("combo_invalid", A{"type": t.ID, "max": MaxCombos})
			}
			in, sum := map[string]bool{}, 0
			for _, id := range g {
				r, ok := v.resource(id)
				if !ok || r.TypeID != t.ID || in[id] {
					return cfgErr("combo_table", A{"type": t.ID, "resource": id})
				}
				in[id] = true
				sum += r.Seats
			}
			best = max(best, sum)
		}
		reach[t.ID] = best
	}
	offerIDs := map[string]bool{}
	for _, o := range v.Offers {
		if offerIDs[o.ID] {
			return cfgErr("duplicate_offer", A{"offer": o.ID})
		}
		offerIDs[o.ID] = true
		if err := o.OnlineOff.validate(o.ID); err != nil {
			return err
		}
		if o.Picture != "" && !PictureID(o.Picture) {
			return cfgErr("picture", A{"offer": o.ID, "id": o.Picture})
		}
		if len(o.Durations) == 0 {
			return cfgErr("no_durations", A{"offer": o.ID})
		}
		for _, d := range o.Durations {
			if d <= 0 {
				return cfgErr("bad_duration", A{"offer": o.ID})
			}
		}
		if o.Policy.ChangeUntil < 0 || o.Policy.CancelUntil < 0 || o.Policy.RefundUntil < 0 {
			return cfgErr("negative_policy", A{"offer": o.ID})
		}
		for _, f := range o.Policy.Fixed {
			if !slices.Contains(FixedParts, f) {
				return cfgErr("policy_fixed", A{"offer": o.ID})
			}
		}
		if err := validatePrices(o); err != nil {
			return err
		}
		if o.MinGuests < 1 || o.MaxGuests < o.MinGuests || o.MaxGuests > MaxGuests {
			return cfgErr("guest_range", A{"offer": o.ID, "min": o.MinGuests, "max": o.MaxGuests})
		}
		if len(o.Requirements) == 0 {
			return cfgErr("no_requirements", A{"offer": o.ID})
		}
		if o.Price.PerUnit > 0 || o.Price.UnitType != "" {
			ok := false
			for _, rq := range o.Requirements {
				if rq.TypeID == o.Price.UnitType && !types[rq.TypeID].Pool {
					ok = true
				}
			}
			if !ok {
				return cfgErr("unit_type", A{"offer": o.ID, "type": o.Price.UnitType})
			}
		}
		var parts []Requirement // each part, and each alternative as its own part
		for _, rq := range o.Requirements {
			parts = append(parts, rq)
			if len(rq.Alternatives) == 0 {
				continue
			}
			if len(rq.Alternatives) > MaxAlternatives {
				return cfgErr("alternatives_max", A{"offer": o.ID, "max": MaxAlternatives})
			}
			main, ok := types[rq.TypeID]
			if !ok {
				return cfgErr("requirement_unknown_type", A{"offer": o.ID, "type": rq.TypeID})
			}
			seen := map[string]bool{rq.TypeID: true}
			for _, id := range rq.Alternatives {
				alt, ok := types[id]
				if !ok {
					return cfgErr("requirement_unknown_type", A{"offer": o.ID, "type": id})
				}
				if seen[id] {
					return cfgErr("alternative_twice", A{"offer": o.ID, "type": id})
				}
				seen[id] = true
				if alt.Pool != main.Pool || alt.Rule != main.Rule {
					return cfgErr("alternative_rule", A{"offer": o.ID, "type": id, "main": main.ID})
				}
				p := rq
				p.TypeID, p.Alternatives = id, nil
				parts = append(parts, p)
			}
		}
		for _, rq := range parts {
			t, ok := types[rq.TypeID]
			if !ok {
				return cfgErr("requirement_unknown_type", A{"offer": o.ID, "type": rq.TypeID})
			}
			// a kind of table with none yet (an area just made in the
			// CentralPlanner-compatible API) is fine: nothing is free
			if counts[rq.TypeID] == 0 && t.Pool {
				return cfgErr("no_resources_of_type", A{"offer": o.ID, "type": rq.TypeID})
			}
			if rq.Offset < 0 || rq.Duration < 0 {
				return cfgErr("negative_offset", A{"offer": o.ID})
			}
			if t.Pool && maxCap[rq.TypeID] < o.MaxGuests {
				return cfgErr("pool_too_small", A{"offer": o.ID, "type": t.ID, "capacity": maxCap[rq.TypeID], "max": o.MaxGuests})
			}
			if rq.Count.BySeats && (rq.Count.Fixed != 0 || rq.Count.PerGuests != 0 || rq.Count.Max != 0) {
				return cfgErr("count_mixed", A{"offer": o.ID, "type": t.ID})
			}
			if rq.Count.BySeats && t.Pool {
				return cfgErr("seats_pool", A{"offer": o.ID, "type": t.ID})
			}
			if rq.Count.BySeats {
				if seatless[rq.TypeID] != "" {
					return cfgErr("seats_missing", A{"offer": o.ID, "type": t.ID, "resource": seatless[rq.TypeID]})
				}
				if reach[rq.TypeID] < o.MaxGuests && len(t.Combos) > 0 {
					return cfgErr("seats_too_few_combo", A{"offer": o.ID, "type": t.ID, "seats": reach[rq.TypeID], "max": o.MaxGuests})
				}
				if reach[rq.TypeID] < o.MaxGuests && counts[rq.TypeID] > 0 {
					return cfgErr("seats_too_few", A{"offer": o.ID, "type": t.ID, "seats": reach[rq.TypeID], "max": o.MaxGuests})
				}
			} else if !t.Pool && rq.Count.Resolve(o.MaxGuests) > counts[rq.TypeID] {
				return cfgErr("too_few_resources", A{"offer": o.ID, "type": t.ID, "max": o.MaxGuests, "needed": rq.Count.Resolve(o.MaxGuests), "have": counts[rq.TypeID]})
			}
			if !t.Pool && rq.Count.PerGuests > 0 && rq.Count.Max > 0 && rq.Count.Max*rq.Count.PerGuests < o.MaxGuests {
				return cfgErr("count_max_too_low", A{"offer": o.ID, "type": t.ID, "count": rq.Count.Max, "max": o.MaxGuests})
			}
			for _, d := range o.Durations {
				rd := rq.Duration
				if rd == 0 {
					rd = d
				}
				if rd%t.Rule.Unit != 0 {
					return cfgErr("duration_unit", A{"offer": o.ID, "duration": rd, "type": t.ID, "unit": t.Rule.Unit})
				}
			}
		}
		if !jointlyAligned(o, types) {
			return cfgErr("offsets_never_align", A{"offer": o.ID})
		}
	}
	return nil
}

// jointlyAligned: some start s on the 5-minute grid puts every requirement on
// its type's start grid at the same time.
func jointlyAligned(o Offer, types map[string]ResourceType) bool {
	for s := Minutes(0); s < 24*60; s += 5 {
		ok := true
		for _, rq := range o.Requirements {
			if (s+rq.Offset)%types[rq.TypeID].Rule.StartEvery != 0 {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (v Venue) resource(id string) (Resource, bool) {
	for _, r := range v.Resources {
		if r.ID == id {
			return r, true
		}
	}
	return Resource{}, false
}

// Industries a venue can say it is; MaxDescription: characters per language.
var Industries = map[string]bool{"bowling": true, "party": true, "restaurant": true, "other": true}

const MaxDescription = 300
