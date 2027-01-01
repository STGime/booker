package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Eurobase stores data in a Eurobase project through its REST API.
//
// The REST API enforces primary keys (duplicate insert → 409, ErrConflict)
// but has no transactions and no exclusion constraints, so time overlaps are
// detected by the booking service's verify-after-write.
type Eurobase struct {
	BaseURL string // https://<project>.eurobase.app
	Key     string // secret key eb_sk_…
	// Prefix for table names, e.g. "bk_" → bk_venues, bk_bookings …
	Prefix string
	HTTP   *http.Client
}

// NewEurobase returns a store for a project.
func NewEurobase(project, key, prefix string) *Eurobase {
	return &Eurobase{
		BaseURL: "https://" + project + ".eurobase.app",
		Key:     key, Prefix: prefix,
		HTTP: &http.Client{Timeout: 15 * time.Second},
	}
}

// APIError is a non-2xx response.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("eurobase: HTTP %d: %s", e.Status, e.Body) }

func (e *APIError) Is(target error) bool {
	return target == ErrConflict && e.Status == http.StatusConflict ||
		target == ErrNotFound && e.Status == http.StatusNotFound
}

func (s *Eurobase) do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	u := s.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", s.Key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if res.StatusCode/100 != 2 {
		return &APIError{res.StatusCode, strings.TrimSpace(string(data))}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (s *Eurobase) t(name string) string { return s.Prefix + name }

type col struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Primary  bool   `json:"primary_key,omitempty"`
	Nullable bool   `json:"nullable,omitempty"`
	// Added marks a column introduced after the table's first version; it
	// must be nullable so it can be added to existing tables.
	Added bool `json:"-"`
}

// Schema lists the tables this store needs. Every table has a nullable
// user_id so the owner_access RLS preset applies: end users (who never own
// rows) see nothing; only the service's secret key can read and write.
func (s *Eurobase) schema() map[string][]col {
	id := col{Name: "id", Type: "text", Primary: true}
	owner := col{Name: "user_id", Type: "uuid", Nullable: true}
	ts := func(n string) col { return col{Name: n, Type: "timestamptz"} }
	tsN := func(n string) col { return col{Name: n, Type: "timestamptz", Nullable: true} }
	txt := func(n string) col { return col{Name: n, Type: "text", Nullable: true} }
	num := func(n string) col { return col{Name: n, Type: "bigint"} }
	return map[string][]col{
		s.t("venues"): {id, {Name: "config", Type: "jsonb"}, ts("updated_at"), owner},
		s.t("bookings"): {id, txt("venue_id"), txt("offer_id"), txt("status"), txt("channel"), num("guests"),
			txt("date"), num("duration"), ts("start_at"), ts("end_at"), txt("name"), txt("email"), txt("phone"),
			txt("notes"), txt("lang"), num("price"), num("deposit"), tsN("hold_expires_at"), txt("manage_token"),
			txt("payment_id"), ts("created_at"), {Name: "lines", Type: "jsonb", Nullable: true, Added: true},
			{Name: "selection", Type: "jsonb", Nullable: true, Added: true},
			{Name: "seating", Type: "text", Nullable: true, Added: true},
			{Name: "fields", Type: "jsonb", Nullable: true, Added: true},
			{Name: "refund_due", Type: "bigint", Nullable: true, Added: true},
			{Name: "series_id", Type: "text", Nullable: true, Added: true},
			{Name: "series_no", Type: "bigint", Nullable: true, Added: true},
			{Name: "guest_key", Type: "text", Nullable: true, Added: true},
			{Name: "stage", Type: "text", Nullable: true, Added: true},
			{Name: "pay_method", Type: "text", Nullable: true, Added: true},
			{Name: "transfer_due_at", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "transfer_reminded_at", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "source", Type: "text", Nullable: true, Added: true}, owner},
		s.t("allocations"): {id, txt("venue_id"), txt("booking_id"), txt("block_id"), txt("resource_id"),
			ts("start_at"), ts("end_at"), num("units"), tsN("expires_at"), ts("created_at"), owner},
		s.t("blocks"): {id, txt("venue_id"), {Name: "resource_ids", Type: "jsonb"}, ts("start_at"), ts("end_at"),
			txt("reason"), ts("created_at"), owner},
		s.t("attachments"): {id, txt("venue_id"), txt("booking_id"), txt("name"), txt("content_type"), num("size"), txt("file_key"), ts("created_at"), owner},
		s.t("guest_notes"): {id, txt("venue_id"), txt("guest_key"), {Name: "note", Type: "text", Nullable: true}, ts("updated_at"),
			{Name: "profile", Type: "jsonb", Nullable: true, Added: true}, {Name: "merged_into", Type: "text", Nullable: true, Added: true}, owner},
		// member_id, not user_id: that column is the RLS owner
		s.t("memberships"): {id, txt("venue_id"), txt("member_id"), txt("email"), txt("role"), ts("created_at"), owner},
		s.t("erasures"):    {id, txt("venue_id"), txt("guest_key"), ts("created_at"), owner},
		s.t("audit"):       {id, txt("venue_id"), txt("booking_id"), ts("at"), txt("actor"), txt("action"), txt("detail"), owner},
		s.t("push_subs"):   {id, txt("venue_id"), txt("member_id"), txt("endpoint"), txt("p256dh"), txt("auth"), txt("lang"), ts("created_at"), owner},
		s.t("invites"):     {id, txt("venue_id"), txt("email"), txt("email_key"), txt("role"), txt("invited_by"), ts("created_at"), ts("expires_at"), owner},
		s.t("optouts"):     {id, txt("venue_id"), txt("email_hash"), ts("created_at"), owner},
		s.t("mollie_links"): {id, txt("access_token"), txt("refresh_token"), ts("expires_at"), txt("profile_id"), txt("org_name"),
			{Name: "testmode", Type: "boolean"}, ts("connected_at"), txt("connected_by"), tsN("failed_at"), owner},
		s.t("plans"): {id, txt("plan"), tsN("trial_ends"), ts("updated_at"),
			{Name: "tier", Type: "text", Nullable: true, Added: true},
			{Name: "paid_until", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "past_due_since", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "canceled_at", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "mollie_customer", Type: "text", Nullable: true, Added: true},
			{Name: "mollie_subscription", Type: "text", Nullable: true, Added: true},
			{Name: "mollie_mandate", Type: "text", Nullable: true, Added: true},
			{Name: "vat_id", Type: "text", Nullable: true, Added: true},
			{Name: "country", Type: "text", Nullable: true, Added: true},
			{Name: "dpa_version", Type: "text", Nullable: true, Added: true},
			{Name: "dpa_accepted_at", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "dpa_accepted_by", Type: "text", Nullable: true, Added: true},
			{Name: "billing_company", Type: "text", Nullable: true, Added: true}, {Name: "billing_name", Type: "text", Nullable: true, Added: true},
			{Name: "billing_street", Type: "text", Nullable: true, Added: true}, {Name: "billing_zip", Type: "text", Nullable: true, Added: true},
			{Name: "billing_city", Type: "text", Nullable: true, Added: true}, owner},
		s.t("billing_payments"): {id, txt("venue_id"), txt("purpose"), txt("tier"), num("amount"), txt("currency"), txt("status"),
			ts("created_at"), tsN("paid_at"), tsN("period_start"), tsN("period_end"), txt("venue_name"), txt("payer_email"),
			{Name: "net", Type: "bigint", Nullable: true, Added: true}, {Name: "vat", Type: "bigint", Nullable: true, Added: true},
			{Name: "vat_rate", Type: "bigint", Nullable: true, Added: true}, {Name: "reverse_charge", Type: "boolean", Nullable: true, Added: true},
			{Name: "buyer_vat_id", Type: "text", Nullable: true, Added: true}, {Name: "seller_vat_id", Type: "text", Nullable: true, Added: true},
			{Name: "tax_note", Type: "text", Nullable: true, Added: true}, owner},
		s.t("invoices"): {id, num("number"), txt("payment_id"), txt("venue_id"), txt("buyer_name"), txt("buyer_email"), txt("buyer_street"),
			txt("buyer_city"), txt("buyer_country"), txt("description"), ts("period_from"), ts("period_to"), num("amount"), txt("currency"),
			ts("issued_at"), ts("paid_at"), txt("status"), tsN("mailed_at"), txt("product"), txt("seller"), txt("tax_note"),
			{Name: "copied_at", Type: "timestamptz", Nullable: true, Added: true},
			{Name: "net", Type: "bigint", Nullable: true, Added: true}, {Name: "vat", Type: "bigint", Nullable: true, Added: true},
			{Name: "vat_rate", Type: "bigint", Nullable: true, Added: true}, {Name: "reverse_charge", Type: "boolean", Nullable: true, Added: true},
			{Name: "buyer_vat_id", Type: "text", Nullable: true, Added: true}, {Name: "seller_vat_id", Type: "text", Nullable: true, Added: true},
			{Name: "buyer_contact", Type: "text", Nullable: true, Added: true}, owner},
		s.t("api_keys"): {id, txt("venue_id"), txt("name"), txt("prefix"), txt("scope"), txt("created_by"), ts("created_at"),
			tsN("last_used_at"), tsN("revoked_at"), owner},
		s.t("waitlist"): {id, txt("email"), txt("lang"), txt("kind"), txt("source"), txt("consent"), txt("token_hash"),
			txt("prev_token_hash"), {Name: "sends", Type: "bigint", Nullable: true}, tsN("sends_since"), tsN("token_sent_at"), tsN("confirmed_at"), ts("created_at"),
			{Name: "demo_hash", Type: "text", Nullable: true, Added: true}, {Name: "demo_prev_hash", Type: "text", Nullable: true, Added: true},
			{Name: "demo_venue", Type: "text", Nullable: true, Added: true}, owner},
		s.t("claims"): {id, ts("expires_at"), owner},
		s.t("threads"): {id, txt("venue_id"), txt("subject"), {Name: "announcement", Type: "boolean", Nullable: true}, txt("status"),
			ts("created_at"), txt("created_by"), ts("updated_at"), txt("last_from"), owner},
		s.t("thread_messages"): {id, txt("thread_id"), txt("venue_id"), txt("from_side"), txt("author"), txt("body"),
			{Name: "internal", Type: "boolean", Nullable: true}, ts("created_at"), owner},
		s.t("thread_reads"): {id, txt("thread_id"), txt("party"), ts("read_at"), owner},
		s.t("access_log"):   {id, txt("venue_id"), txt("actor_id"), txt("email"), txt("reason"), ts("at"), ts("until"), owner},
		s.t("questions"):    {id, txt("email"), txt("message"), txt("page"), txt("lang"), ts("created_at"), tsN("answered_at"), owner},
		s.t("settings"):     {id, {Name: "value", Type: "jsonb"}, ts("updated_at"), owner},
		s.t("emails"): {id, txt("venue_id"), txt("booking_id"), txt("kind"), txt("status"), num("attempts"),
			txt("error"), txt("provider_id"), ts("created_at"), tsN("sent_at"), owner},
		s.t("webhooks"): {id, txt("venue_id"), txt("url"), {Name: "events", Type: "jsonb", Nullable: true}, txt("description"),
			txt("secret"), {Name: "disabled", Type: "boolean", Nullable: true}, txt("created_by"), ts("created_at"), owner},
		s.t("webhook_deliveries"): {id, txt("venue_id"), txt("webhook_id"), txt("event"), txt("booking_id"), txt("status"),
			num("attempts"), num("code"), txt("error"), ts("created_at"), tsN("tried_at"), tsN("sent_at"), owner},
		s.t("locks"): {id, txt("token"), ts("expires_at"), owner,
			{Name: "key", Type: "text", Nullable: true, Added: true}, {Name: "gen", Type: "bigint", Nullable: true, Added: true}},
	}
}

// Migrate creates missing tables. For existing tables it adds the columns
// that were introduced later (marked Added). Eurobase has no column listing
// and no information_schema access, so it simply tries to add them and
// treats "already exists" (SQLSTATE 42701) as done.
func (s *Eurobase) Migrate(ctx context.Context) error {
	for name, cols := range s.schema() {
		err := s.do(ctx, http.MethodGet, "/v1/db/"+name, url.Values{"limit": {"1"}}, nil, nil)
		if err == nil {
			for _, c := range cols {
				if !c.Added {
					continue
				}
				err := s.do(ctx, http.MethodPost, "/v1/db/schema/tables/"+name+"/columns", nil, c, nil)
				var apiErr *APIError
				exists := errors.As(err, &apiErr) && (apiErr.Status == http.StatusBadRequest || apiErr.Status == http.StatusConflict) &&
					(strings.Contains(apiErr.Body, "42701") || strings.Contains(apiErr.Body, "already exists"))
				if err != nil && !exists {
					return fmt.Errorf("add column %s.%s: %w", name, c.Name, err)
				}
			}
			continue
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
			return fmt.Errorf("check %s: %w", name, err)
		}
		body := map[string]any{"name": name, "columns": cols, "rls_preset": "owner_access"}
		if err := s.do(ctx, http.MethodPost, "/v1/db/schema/tables/", nil, body, nil); err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
	}
	return nil
}

// upsert writes a row that is usually there already (settings, plans,
// read marks …): update it first and insert only when it is missing, so a
// routine write isn't a failed insert (409) in the database's log; an
// insert that loses a race to another writer updates after all.
func (s *Eurobase) upsert(ctx context.Context, table, id string, row any, patch map[string]any) error {
	path := "/v1/db/" + table + "/" + url.PathEscape(id)
	err := s.do(ctx, http.MethodPatch, path, nil, patch, nil)
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	err = s.do(ctx, http.MethodPost, "/v1/db/"+table, nil, row, nil)
	if errors.Is(err, ErrConflict) {
		return s.do(ctx, http.MethodPatch, path, nil, patch, nil)
	}
	return err
}

// DropAll removes this store's tables (tests only). Tables that don't
// exist (a migration stopped before them) are fine; other failures are
// returned, after trying every table.
func (s *Eurobase) DropAll(ctx context.Context) error {
	var errs []error
	for name := range s.schema() {
		if err := s.do(ctx, http.MethodDelete, "/v1/db/schema/tables/"+name, nil, nil, nil); err != nil && !errors.Is(err, ErrNotFound) {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	// and this store's files — only for throwaway test prefixes, never a
	// real deployment's attachments and backups
	if !strings.HasPrefix(s.Prefix, "zt") {
		return errors.Join(errs...)
	}
	if fs, err := s.ListFiles(ctx, ""); err == nil {
		for _, f := range fs {
			if err := s.DeleteFile(ctx, f.Key); err != nil && !errors.Is(err, ErrNotFound) {
				errs = append(errs, fmt.Errorf("file %s: %w", f.Key, err))
			}
		}
	} else {
		errs = append(errs, fmt.Errorf("list files: %w", err))
	}
	return errors.Join(errs...)
}

type page[T any] struct {
	Count int `json:"count"`
	Data  []T `json:"data"`
}

const pageSize = 500

// list pages through all rows. The order always ends with id so offset
// paging is stable, and it stops only when `count` rows were read (or an
// empty page arrives), so a server-side limit cap cannot silently truncate.
func list[T any](ctx context.Context, s *Eurobase, table string, q url.Values) ([]T, error) {
	out := []T{}
	order := "id.asc"
	if o := q.Get("order"); o != "" {
		order = o + ",id.asc"
	}
	for offset := 0; ; {
		qq := url.Values{}
		for k, v := range q {
			qq[k] = v
		}
		qq.Set("order", order)
		qq.Set("limit", fmt.Sprint(pageSize))
		qq.Set("offset", fmt.Sprint(offset))
		var p page[T]
		if err := s.do(ctx, http.MethodGet, "/v1/db/"+table, qq, nil, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Data...)
		offset += len(p.Data)
		if len(p.Data) == 0 || len(out) >= p.Count {
			return out, nil
		}
	}
}

// eq builds an equality filter. Ids are validated by callers; this rejects
// anything that could be read as filter syntax.
func eq(v string) []string {
	for _, r := range v {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return []string{"eq.__invalid__"}
		}
	}
	return []string{"eq." + v}
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

type venueRow struct {
	ID        string          `json:"id"`
	Config    json.RawMessage `json:"config"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (s *Eurobase) GetVenue(ctx context.Context, id string) (engine.Venue, error) {
	var v engine.Venue
	rows, err := list[venueRow](ctx, s, s.t("venues"), url.Values{"id": eq(id)})
	if err != nil {
		return v, err
	}
	if len(rows) == 0 {
		return v, ErrNotFound
	}
	err = json.Unmarshal(rows[0].Config, &v)
	return v, err
}

func (s *Eurobase) PutVenue(ctx context.Context, v engine.Venue) error {
	cfg, err := json.Marshal(v)
	if err != nil {
		return err
	}
	rows, err := list[venueRow](ctx, s, s.t("venues"), url.Values{"id": eq(v.ID)})
	if err != nil {
		return err
	}
	row := venueRow{ID: v.ID, Config: cfg, UpdatedAt: time.Now()}
	if len(rows) == 0 {
		err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("venues"), nil, row, nil)
		if !errors.Is(err, ErrConflict) {
			return err
		}
		// Created concurrently: update instead.
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("venues")+"/"+url.PathEscape(v.ID), nil,
		map[string]any{"config": json.RawMessage(cfg), "updated_at": row.UpdatedAt}, nil)
}

func (s *Eurobase) Allocations(ctx context.Context, venueID string, from, to time.Time) ([]Allocation, error) {
	return list[Allocation](ctx, s, s.t("allocations"), url.Values{
		"venue_id": eq(venueID),
		"start_at": {"lt." + ts(to)},
		"end_at":   {"gt." + ts(from)},
		"order":    {"start_at.asc"},
	})
}

func (s *Eurobase) InsertAllocations(ctx context.Context, as []Allocation) error {
	for _, a := range as {
		if err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("allocations"), nil, a, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Eurobase) deleteAllocationsBy(ctx context.Context, field, id string) error {
	if id == "" {
		return nil
	}
	rows, err := list[Allocation](ctx, s, s.t("allocations"), url.Values{field: eq(id)})
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("allocations")+"/bulk-delete", nil, map[string]any{"ids": ids}, nil)
}

func (s *Eurobase) DeleteBookingAllocations(ctx context.Context, id string) error {
	return s.deleteAllocationsBy(ctx, "booking_id", id)
}

func (s *Eurobase) DeleteBlockAllocations(ctx context.Context, id string) error {
	return s.deleteAllocationsBy(ctx, "block_id", id)
}

func (s *Eurobase) ReassignAllocations(ctx context.Context, from, to string, expires *time.Time) error {
	rows, err := list[Allocation](ctx, s, s.t("allocations"), url.Values{"booking_id": eq(from)})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("allocations")+"/"+url.PathEscape(r.ID), nil,
			map[string]any{"booking_id": to, "expires_at": expires}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Eurobase) ClearExpiry(ctx context.Context, bookingID string) error {
	rows, err := list[Allocation](ctx, s, s.t("allocations"), url.Values{"booking_id": eq(bookingID)})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("allocations")+"/"+url.PathEscape(r.ID), nil,
			map[string]any{"expires_at": nil}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Eurobase) InsertBooking(ctx context.Context, b Booking) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("bookings"), nil, b, nil)
}

func (s *Eurobase) GetBooking(ctx context.Context, id string) (Booking, error) {
	rows, err := list[Booking](ctx, s, s.t("bookings"), url.Values{"id": eq(id)})
	if err != nil {
		return Booking{}, err
	}
	if len(rows) == 0 {
		return Booking{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) UpdateBooking(ctx context.Context, b Booking, fields ...string) error {
	m, err := BookingFields(b, fields...)
	if err != nil {
		return err
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("bookings")+"/"+url.PathEscape(b.ID), nil, m, nil)
}

func (s *Eurobase) DeleteAllocations(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("allocations")+"/bulk-delete", nil, map[string]any{"ids": ids}, nil)
}

func (s *Eurobase) Bookings(ctx context.Context, venueID string, from, to time.Time) ([]Booking, error) {
	q := url.Values{"venue_id": eq(venueID), "order": {"start_at.asc"}}
	q.Add("start_at", "gte."+ts(from))
	q.Add("start_at", "lt."+ts(to))
	return list[Booking](ctx, s, s.t("bookings"), q)
}

func (s *Eurobase) BookingsCreated(ctx context.Context, from, to time.Time) ([]Booking, error) {
	q := url.Values{"order": {"created_at.asc"}}
	q.Add("created_at", "gte."+ts(from))
	q.Add("created_at", "lt."+ts(to))
	return list[Booking](ctx, s, s.t("bookings"), q)
}

func (s *Eurobase) GuestBookings(ctx context.Context, venueID, guestKey string) ([]Booking, error) {
	if guestKey == "" {
		return nil, nil
	}
	q := url.Values{"venue_id": eq(venueID), "guest_key": eq(guestKey), "order": {"start_at.desc"}}
	return list[Booking](ctx, s, s.t("bookings"), q)
}

// BookingsByIDPrefix: like.<prefix>% (the prefix is only letters and
// digits, so it holds no pattern characters; a range on id doesn't work
// with the database's collation).
func (s *Eurobase) BookingsByIDPrefix(ctx context.Context, venueID, prefix string) ([]Booking, error) {
	if !IDPrefixOK(prefix) {
		return nil, nil
	}
	q := url.Values{"venue_id": eq(venueID), "id": {"like." + prefix + "%"}}
	bs, err := list[Booking](ctx, s, s.t("bookings"), q)
	if err != nil {
		return nil, err
	}
	out := bs[:0]
	for _, b := range bs { // whatever the database's collation says
		if strings.HasPrefix(b.ID, prefix) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *Eurobase) SeriesBookings(ctx context.Context, venueID, seriesID string) ([]Booking, error) {
	if seriesID == "" {
		return nil, nil
	}
	q := url.Values{"venue_id": eq(venueID), "series_id": eq(seriesID), "order": {"series_no.asc"}}
	return list[Booking](ctx, s, s.t("bookings"), q)
}

func (s *Eurobase) InsertBlock(ctx context.Context, b Block) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("blocks"), nil, b, nil)
}

func (s *Eurobase) GetBlock(ctx context.Context, id string) (Block, error) {
	rows, err := list[Block](ctx, s, s.t("blocks"), url.Values{"id": eq(id)})
	if err != nil {
		return Block{}, err
	}
	if len(rows) == 0 {
		return Block{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) DeleteBlock(ctx context.Context, id string) error {
	rows, err := list[Block](ctx, s, s.t("blocks"), url.Values{"id": eq(id)})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return ErrNotFound
	}
	return s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("blocks")+"/"+url.PathEscape(id), nil, nil, nil)
}

func (s *Eurobase) Blocks(ctx context.Context, venueID string, from, to time.Time) ([]Block, error) {
	return list[Block](ctx, s, s.t("blocks"), url.Values{
		"venue_id": eq(venueID),
		"start_at": {"lt." + ts(to)},
		"end_at":   {"gt." + ts(from)},
		"order":    {"start_at.asc"},
	})
}

// Lock relies on the primary key. Each acquisition inserts the next
// generation row key-<n+1>; of two writers racing for the same generation
// only one insert succeeds (409 for the other). Rows are never taken over or
// deleted by someone else while current, so an expired lock can't end up
// with two holders. Unlock expires the holder's own generation row.
func (s *Eurobase) Lock(ctx context.Context, key, token string, ttl time.Duration) error {
	if !lockKeyOK(key) {
		return fmt.Errorf("store: bad lock key %q", key)
	}
	rows, err := list[LockRow](ctx, s, s.t("locks"), url.Values{"key": eq(key), "order": {"gen.desc"}})
	if err != nil {
		return err
	}
	var gen int64
	if len(rows) > 0 {
		cur := rows[0]
		if time.Now().Before(cur.ExpiresAt) {
			return ErrLocked
		}
		gen = cur.Gen
	}
	row := LockRow{ID: fmt.Sprintf("%s-%d", key, gen+1), Key: key, Gen: gen + 1, Token: token, ExpiresAt: time.Now().Add(ttl).UTC()}
	if err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("locks"), nil, row, nil); err != nil {
		if errors.Is(err, ErrConflict) {
			return ErrLocked
		}
		return err
	}
	// Old generations are history: tidy up (best effort, never the current row).
	if len(rows) > 0 {
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		_ = s.do(ctx, http.MethodPost, "/v1/db/"+s.t("locks")+"/bulk-delete", nil, map[string]any{"ids": ids}, nil)
	}
	return nil
}

// membershipRow: the user id is stored as member_id (user_id is taken by
// the row-level-security owner column).
type membershipRow struct {
	ID        string    `json:"id"`
	VenueID   string    `json:"venue_id"`
	MemberID  string    `json:"member_id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Eurobase) PutMembership(ctx context.Context, m Membership) error {
	m.ID = MembershipID(m.VenueID, m.UserID)
	m.Role = NormRole(m.Role)
	row := membershipRow{m.ID, m.VenueID, m.UserID, m.Email, m.Role, m.CreatedAt}
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("memberships"), nil, row, nil)
	if errors.Is(err, ErrConflict) {
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("memberships")+"/"+url.PathEscape(m.ID), nil,
			map[string]any{"email": m.Email, "role": m.Role}, nil)
	}
	return err
}

func (s *Eurobase) DeleteMembership(ctx context.Context, venueID, userID string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("memberships")+"/"+url.PathEscape(MembershipID(venueID, userID)), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *Eurobase) VenueMembers(ctx context.Context, venueID string) ([]Membership, error) {
	return s.memberships(ctx, url.Values{"venue_id": eq(venueID)})
}

func (s *Eurobase) UserMemberships(ctx context.Context, userID string) ([]Membership, error) {
	return s.memberships(ctx, url.Values{"member_id": eq(userID)})
}

func (s *Eurobase) memberships(ctx context.Context, q url.Values) ([]Membership, error) {
	rows, err := list[membershipRow](ctx, s, s.t("memberships"), q)
	out := make([]Membership, len(rows))
	for i, r := range rows {
		out[i] = Membership{r.ID, r.VenueID, r.MemberID, r.Email, NormRole(r.Role), r.CreatedAt}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].VenueID != out[j].VenueID {
			return out[i].VenueID < out[j].VenueID
		}
		return out[i].UserID < out[j].UserID
	})
	return out, err
}

func (s *Eurobase) PutErasure(ctx context.Context, e Erasure) error {
	e.ID = GuestNoteID(e.VenueID, e.Key)
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("erasures"), nil, e, nil)
	if errors.Is(err, ErrConflict) { // recorded before: move the time forward, never back
		old, err := list[Erasure](ctx, s, s.t("erasures"), url.Values{"id": eq(e.ID)})
		if err != nil || len(old) == 1 && !e.CreatedAt.After(old[0].CreatedAt) {
			return err
		}
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("erasures")+"/"+url.PathEscape(e.ID), nil,
			map[string]any{"created_at": e.CreatedAt}, nil)
	}
	return err
}

func (s *Eurobase) Erasures(ctx context.Context, venueID string) ([]Erasure, error) {
	return list[Erasure](ctx, s, s.t("erasures"), url.Values{"venue_id": eq(venueID)})
}

func (s *Eurobase) PutOptOut(ctx context.Context, o OptOut) error {
	o.ID = o.VenueID + "-" + o.EmailHash
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("optouts"), nil, o, nil)
	if errors.Is(err, ErrConflict) { // recorded before: move the time forward, never back
		old, err := list[OptOut](ctx, s, s.t("optouts"), url.Values{"id": eq(o.ID)})
		if err != nil || len(old) == 1 && !o.CreatedAt.After(old[0].CreatedAt) {
			return err
		}
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("optouts")+"/"+url.PathEscape(o.ID), nil,
			map[string]any{"created_at": o.CreatedAt}, nil)
	}
	return err
}

func (s *Eurobase) OptOuts(ctx context.Context, venueID string) ([]OptOut, error) {
	return list[OptOut](ctx, s, s.t("optouts"), url.Values{"venue_id": eq(venueID)})
}

// Leases live in the locks table: id lease-<id>, key lease-<scope>.
func (s *Eurobase) PutLease(ctx context.Context, scope, id string, ttl time.Duration) error {
	if !lockKeyOK(scope) || !lockKeyOK(id) {
		return fmt.Errorf("store: bad lease %q/%q", scope, id)
	}
	row := LockRow{ID: "lease-" + id, Key: "lease-" + scope, Token: id, ExpiresAt: time.Now().Add(ttl).UTC()}
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("locks"), nil, row, nil)
}

func (s *Eurobase) DeleteLease(ctx context.Context, id string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("locks")+"/"+url.PathEscape("lease-"+id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *Eurobase) Leases(ctx context.Context, scope string) (int, error) {
	rows, err := list[LockRow](ctx, s, s.t("locks"), url.Values{"key": eq("lease-" + scope), "expires_at": {"gt." + ts(time.Now())}})
	return len(rows), err
}

func (s *Eurobase) Locked(ctx context.Context, key string) (bool, error) {
	rows, err := list[LockRow](ctx, s, s.t("locks"), url.Values{"key": eq(key), "expires_at": {"gt." + ts(time.Now())}})
	if err != nil {
		return false, err
	}
	return len(rows) > 0, nil
}

func (s *Eurobase) Unlock(ctx context.Context, key, token string) error {
	// by key, the token compared here: secrets stay out of URLs (and the
	// database's request logs)
	rows, err := list[LockRow](ctx, s, s.t("locks"), url.Values{"key": eq(key)})
	if err != nil {
		return err
	}
	past := time.Now().Add(-time.Hour).UTC()
	for _, r := range rows { // our own generation(s) only
		if r.Token != token {
			continue
		}
		if err := s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("locks")+"/"+url.PathEscape(r.ID), nil,
			map[string]any{"expires_at": past}, nil); err != nil {
			return err
		}
	}
	return nil
}

// Lock keys become row ids in URL paths: keep them to safe characters.
func lockKeyOK(k string) bool {
	if k == "" || len(k) > 100 {
		return false
	}
	for _, r := range k {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func (s *Eurobase) GetGuestNote(ctx context.Context, venueID, key string) (GuestNote, error) {
	rows, err := list[GuestNote](ctx, s, s.t("guest_notes"), url.Values{"id": eq(GuestNoteID(venueID, key))})
	if err != nil {
		return GuestNote{}, err
	}
	if len(rows) == 0 {
		return GuestNote{}, ErrNotFound
	}
	return rows[0], nil
}

// PutGuestNote inserts the note, or updates it if it exists (409).
func (s *Eurobase) PutGuestNote(ctx context.Context, n GuestNote) error {
	n.ID = GuestNoteID(n.VenueID, n.Key)
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("guest_notes"), nil, n, nil)
	if errors.Is(err, ErrConflict) {
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("guest_notes")+"/"+url.PathEscape(n.ID), nil,
			patchNote(n), nil)
	}
	return err
}

// patchNote: the fields an update writes. A merge pointer is never cleared
// by an update (a slow write that read the row before the merge must not
// undo it); a merged row is deleted, not un-merged.
func patchNote(n GuestNote) map[string]any {
	m := map[string]any{"note": n.Note, "profile": n.Profile, "updated_at": n.UpdatedAt}
	if n.MergedInto != "" {
		m["merged_into"] = n.MergedInto
	}
	return m
}

func (s *Eurobase) DeleteGuestNote(ctx context.Context, venueID, key string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("guest_notes")+"/"+url.PathEscape(GuestNoteID(venueID, key)), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ---- files: Eurobase storage (/v1/storage, Scaleway Object Storage, France)

// fileKey puts this store's files in a folder of their own (like the table
// prefix), e.g. "bk/attachments/…".
func (s *Eurobase) fileKey(key string) string {
	return strings.TrimSuffix(s.Prefix, "_") + "/" + key
}

func storagePath(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/v1/storage/" + strings.Join(parts, "/")
}

// files can be large: a longer timeout than table calls
var fileHTTP = &http.Client{Timeout: 3 * time.Minute}

func (s *Eurobase) PutFile(ctx context.Context, key, ct string, data []byte) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	// the key before the file: streaming parsers read fields in order
	if err := w.WriteField("key", s.fileKey(key)); err != nil {
		return err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="upload"`)
	h.Set("Content-Type", ct)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL+"/v1/storage/upload", &body)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", s.Key)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := fileHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		return &APIError{res.StatusCode, strings.TrimSpace(string(b))}
	}
	return nil
}

func (s *Eurobase) GetFile(ctx context.Context, key string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.BaseURL+storagePath(s.fileKey(key)), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("apikey", s.Key)
	res, err := fileHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		return nil, "", &APIError{res.StatusCode, strings.TrimSpace(string(b))}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	return data, res.Header.Get("Content-Type"), err
}

func (s *Eurobase) DeleteFile(ctx context.Context, key string) error {
	err := s.do(ctx, http.MethodDelete, storagePath(s.fileKey(key)), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *Eurobase) ListFiles(ctx context.Context, prefix string) ([]FileInfo, error) {
	folder := s.fileKey("")
	var out []FileInfo
	cursor := ""
	for {
		q := url.Values{"prefix": {s.fileKey(prefix)}, "limit": {"1000"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Objects    []FileInfo `json:"objects"`
			NextCursor string     `json:"next_cursor"`
			HasMore    bool       `json:"has_more"`
		}
		if err := s.do(ctx, http.MethodGet, "/v1/storage", q, nil, &page); err != nil {
			return nil, err
		}
		for _, f := range page.Objects {
			f.Key = strings.TrimPrefix(f.Key, folder)
			out = append(out, f)
		}
		if !page.HasMore || page.NextCursor == "" {
			return out, nil
		}
		cursor = page.NextCursor
	}
}

// ---- attachments (metadata)

func (s *Eurobase) InsertAttachment(ctx context.Context, a Attachment) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("attachments"), nil, a, nil)
}

func (s *Eurobase) Attachments(ctx context.Context, venueID, bookingID string) ([]Attachment, error) {
	q := url.Values{"venue_id": eq(venueID), "booking_id": eq(bookingID), "order": {"created_at.asc"}}
	return list[Attachment](ctx, s, s.t("attachments"), q)
}

func (s *Eurobase) GetAttachment(ctx context.Context, id string) (Attachment, error) {
	rows, err := list[Attachment](ctx, s, s.t("attachments"), url.Values{"id": eq(id)})
	if err != nil {
		return Attachment{}, err
	}
	if len(rows) == 0 {
		return Attachment{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) DeleteAttachment(ctx context.Context, id string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("attachments")+"/"+url.PathEscape(id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ---- backups

func (s *Eurobase) VenueIDs(ctx context.Context) ([]string, error) {
	rows, err := list[venueRow](ctx, s, s.t("venues"), url.Values{"order": {"id.asc"}})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out, nil
}

func (s *Eurobase) GuestNotes(ctx context.Context, venueID string) ([]GuestNote, error) {
	return list[GuestNote](ctx, s, s.t("guest_notes"), url.Values{"venue_id": eq(venueID)})
}

func (s *Eurobase) VenueAttachments(ctx context.Context, venueID string) ([]Attachment, error) {
	return list[Attachment](ctx, s, s.t("attachments"), url.Values{"venue_id": eq(venueID)})
}

// bulkDelete removes rows by id in chunks.
func (s *Eurobase) bulkDelete(ctx context.Context, table string, ids []string) error {
	for len(ids) > 0 {
		n := min(len(ids), pageSize)
		if err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t(table)+"/bulk-delete", nil, map[string]any{"ids": ids[:n]}, nil); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

func (s *Eurobase) DeleteVenueData(ctx context.Context, venueID string) error {
	ids := func(n int, id func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = id(i)
		}
		return out
	}
	as, err := s.Allocations(ctx, venueID, AllFrom, AllTo)
	if err != nil {
		return err
	}
	if err := s.bulkDelete(ctx, "allocations", ids(len(as), func(i int) string { return as[i].ID })); err != nil {
		return err
	}
	bs, err := s.Bookings(ctx, venueID, AllFrom, AllTo)
	if err != nil {
		return err
	}
	if err := s.bulkDelete(ctx, "bookings", ids(len(bs), func(i int) string { return bs[i].ID })); err != nil {
		return err
	}
	bl, err := s.Blocks(ctx, venueID, AllFrom, AllTo)
	if err != nil {
		return err
	}
	if err := s.bulkDelete(ctx, "blocks", ids(len(bl), func(i int) string { return bl[i].ID })); err != nil {
		return err
	}
	ns, err := s.GuestNotes(ctx, venueID)
	if err != nil {
		return err
	}
	if err := s.bulkDelete(ctx, "guest_notes", ids(len(ns), func(i int) string { return ns[i].ID })); err != nil {
		return err
	}
	at, err := s.VenueAttachments(ctx, venueID)
	if err != nil {
		return err
	}
	return s.bulkDelete(ctx, "attachments", ids(len(at), func(i int) string { return at[i].ID }))
}

func (s *Eurobase) InsertEmail(ctx context.Context, e Email) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("emails"), nil, e, nil)
}

func (s *Eurobase) UpdateEmail(ctx context.Context, e Email) error {
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("emails")+"/"+url.PathEscape(e.ID), nil, map[string]any{
		"status": e.Status, "attempts": e.Attempts, "error": e.Error, "provider_id": e.ProviderID, "sent_at": e.SentAt}, nil)
}

func (s *Eurobase) BookingEmails(ctx context.Context, venueID, bookingID string) ([]Email, error) {
	return list[Email](ctx, s, s.t("emails"), url.Values{"venue_id": eq(venueID), "booking_id": eq(bookingID), "order": {"created_at.asc"}})
}

func (s *Eurobase) OpenEmails(ctx context.Context, venueID string) ([]Email, error) {
	var out []Email
	for _, st := range []string{EmailPending, EmailFailed} {
		es, err := list[Email](ctx, s, s.t("emails"), url.Values{"venue_id": eq(venueID), "status": eq(st), "order": {"created_at.asc"}})
		if err != nil {
			return nil, err
		}
		out = append(out, es...)
	}
	return out, nil
}

func (s *Eurobase) CountEmails(ctx context.Context, venueID string, since time.Time) (int, error) {
	var p page[Email]
	q := url.Values{"venue_id": eq(venueID), "created_at": {"gte." + ts(since)}, "limit": {"1"}, "order": {"id.asc"}}
	if err := s.do(ctx, http.MethodGet, "/v1/db/"+s.t("emails"), q, nil, &p); err != nil {
		return 0, err
	}
	return p.Count, nil
}

func (s *Eurobase) GetPlan(ctx context.Context, venueID string) (Plan, error) {
	rows, err := list[Plan](ctx, s, s.t("plans"), url.Values{"id": eq(venueID)})
	if err != nil {
		return Plan{}, err
	}
	if len(rows) == 0 {
		return Plan{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) PutPlan(ctx context.Context, p Plan) error {
	return s.upsert(ctx, s.t("plans"), p.ID, p, map[string]any{"plan": p.Plan, "trial_ends": p.TrialEnds, "updated_at": p.UpdatedAt, "tier": p.Tier, "paid_until": p.PaidUntil,
		"past_due_since": p.PastDueSince, "canceled_at": p.CanceledAt, "mollie_customer": p.MollieCustomer,
		"mollie_subscription": p.MollieSubscription, "mollie_mandate": p.MollieMandate, "vat_id": p.VATID, "country": p.Country,
		"dpa_version": p.DPAVersion, "dpa_accepted_at": p.DPAAcceptedAt, "dpa_accepted_by": p.DPAAcceptedBy,
		"billing_company": p.BillingCompany, "billing_name": p.BillingName, "billing_street": p.BillingStreet, "billing_zip": p.BillingZip, "billing_city": p.BillingCity})
}

func (s *Eurobase) PutBillingPayment(ctx context.Context, p BillingPayment) error {
	return s.upsert(ctx, s.t("billing_payments"), p.ID, p, map[string]any{"venue_id": p.VenueID, "purpose": p.Purpose, "tier": p.Tier, "amount": p.Amount, "currency": p.Currency,
		"status": p.Status, "created_at": p.CreatedAt, "paid_at": p.PaidAt, "period_start": p.PeriodStart, "period_end": p.PeriodEnd,
		"venue_name": p.VenueName, "payer_email": p.PayerEmail, "net": p.Net, "vat": p.VAT, "vat_rate": p.VATRate,
		"reverse_charge": p.ReverseCharge, "buyer_vat_id": p.BuyerVATID, "seller_vat_id": p.SellerVATID, "tax_note": p.TaxNote})
}

func (s *Eurobase) GetBillingPayment(ctx context.Context, id string) (BillingPayment, error) {
	rows, err := list[BillingPayment](ctx, s, s.t("billing_payments"), url.Values{"id": eq(id)})
	if err != nil {
		return BillingPayment{}, err
	}
	if len(rows) == 0 {
		return BillingPayment{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) VenueBillingPayments(ctx context.Context, venueID string) ([]BillingPayment, error) {
	return list[BillingPayment](ctx, s, s.t("billing_payments"), url.Values{"venue_id": eq(venueID), "order": {"created_at.desc"}})
}

func (s *Eurobase) InsertInvoice(ctx context.Context, inv Invoice) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("invoices"), nil, inv, nil)
}

func (s *Eurobase) UpdateInvoice(ctx context.Context, inv Invoice) error {
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("invoices")+"/"+url.PathEscape(inv.ID), nil,
		map[string]any{"status": inv.Status}, nil)
}

func (s *Eurobase) MarkInvoiceMailed(ctx context.Context, id string, mailed, copied *time.Time) error {
	m := map[string]any{}
	if mailed != nil {
		m["mailed_at"] = mailed
	}
	if copied != nil {
		m["copied_at"] = copied
	}
	if len(m) == 0 {
		return nil
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("invoices")+"/"+url.PathEscape(id), nil, m, nil)
}

func (s *Eurobase) LastInvoiceNumber(ctx context.Context) (int64, error) {
	var p page[Invoice]
	q := url.Values{"order": {"id.desc"}, "limit": {"1"}}
	if err := s.do(ctx, http.MethodGet, "/v1/db/"+s.t("invoices"), q, nil, &p); err != nil {
		return 0, err
	}
	if len(p.Data) == 0 {
		return 0, nil
	}
	return p.Data[0].Number, nil
}

func (s *Eurobase) InvoiceByPayment(ctx context.Context, paymentID string) (Invoice, error) {
	rows, err := list[Invoice](ctx, s, s.t("invoices"), url.Values{"payment_id": eq(paymentID)})
	if err != nil {
		return Invoice{}, err
	}
	if len(rows) == 0 {
		return Invoice{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) VenueInvoices(ctx context.Context, venueID string) ([]Invoice, error) {
	return list[Invoice](ctx, s, s.t("invoices"), url.Values{"venue_id": eq(venueID), "order": {"number.desc"}})
}

func (s *Eurobase) Plans(ctx context.Context) ([]Plan, error) {
	return list[Plan](ctx, s, s.t("plans"), url.Values{})
}

type settingRow struct {
	ID        string          `json:"id"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (s *Eurobase) GetSetting(ctx context.Context, key string) ([]byte, error) {
	rows, err := list[settingRow](ctx, s, s.t("settings"), url.Values{"id": eq(key)})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0].Value, nil
}

func (s *Eurobase) PutSetting(ctx context.Context, key string, value []byte) error {
	row := settingRow{ID: key, Value: value, UpdatedAt: time.Now().UTC()}
	return s.upsert(ctx, s.t("settings"), key, row, map[string]any{"value": row.Value, "updated_at": row.UpdatedAt})
}

func (s *Eurobase) InsertAPIKey(ctx context.Context, k APIKey) error {
	k.Scope = NormRole(k.Scope)
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("api_keys"), nil, k, nil)
}

func (s *Eurobase) GetAPIKey(ctx context.Context, id string) (APIKey, error) {
	rows, err := list[APIKey](ctx, s, s.t("api_keys"), url.Values{"id": eq(id)})
	if err != nil {
		return APIKey{}, err
	}
	if len(rows) == 0 {
		return APIKey{}, ErrNotFound
	}
	return normKeys(rows)[0], nil
}

func (s *Eurobase) APIKeys(ctx context.Context, venueID string) ([]APIKey, error) {
	ks, err := list[APIKey](ctx, s, s.t("api_keys"), url.Values{"venue_id": eq(venueID)})
	sort.SliceStable(ks, func(i, j int) bool { return ks[i].CreatedAt.Before(ks[j].CreatedAt) })
	return normKeys(ks), err
}

func (s *Eurobase) UpdateAPIKey(ctx context.Context, k APIKey, fields ...string) error {
	patch := map[string]any{}
	for _, f := range fields {
		switch f {
		case "revoked_at":
			patch[f] = k.RevokedAt
		case "last_used_at":
			patch[f] = k.LastUsedAt
		default:
			return fmt.Errorf("store: unknown api key field %q", f)
		}
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("api_keys")+"/"+url.PathEscape(k.ID), nil, patch, nil)
}

func (s *Eurobase) InsertWaitlist(ctx context.Context, e WaitlistEntry) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("waitlist"), nil, e, nil)
}

func (s *Eurobase) GetWaitlist(ctx context.Context, id string) (WaitlistEntry, error) {
	return s.oneWaitlist(ctx, url.Values{"id": eq(id)})
}

func (s *Eurobase) WaitlistByToken(ctx context.Context, tokenHash string) (WaitlistEntry, error) {
	e, err := s.oneWaitlist(ctx, url.Values{"token_hash": eq(tokenHash)})
	if errors.Is(err, ErrNotFound) {
		return s.oneWaitlist(ctx, url.Values{"prev_token_hash": eq(tokenHash)})
	}
	return e, err
}

func (s *Eurobase) oneWaitlist(ctx context.Context, q url.Values) (WaitlistEntry, error) {
	rows, err := list[WaitlistEntry](ctx, s, s.t("waitlist"), q)
	if err != nil {
		return WaitlistEntry{}, err
	}
	if len(rows) == 0 {
		return WaitlistEntry{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) UpdateWaitlist(ctx context.Context, e WaitlistEntry, fields ...string) error {
	if _, err := s.GetWaitlist(ctx, e.ID); err != nil {
		return err // like memory: ErrNotFound for a missing entry
	}
	patch := map[string]any{}
	for _, f := range fields {
		switch f {
		case "token_hash":
			patch[f] = e.TokenHash
		case "token_sent_at":
			patch[f] = e.TokenSentAt
		case "prev_token_hash":
			patch[f] = e.PrevTokenHash
		case "sends":
			patch[f] = e.Sends
		case "sends_since":
			patch[f] = e.SendsSince
		case "confirmed_at":
			patch[f] = e.ConfirmedAt
		case "demo_hash":
			patch[f] = e.DemoHash
		case "demo_prev_hash":
			patch[f] = e.DemoPrevHash
		case "demo_venue":
			patch[f] = e.DemoVenue
		case "lang":
			patch[f] = e.Lang
		case "kind":
			patch[f] = e.Kind
		default:
			return fmt.Errorf("store: unknown waitlist field %q", f)
		}
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("waitlist")+"/"+url.PathEscape(e.ID), nil, patch, nil)
}

func (s *Eurobase) DeleteWaitlist(ctx context.Context, id string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("waitlist")+"/"+url.PathEscape(id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *Eurobase) WaitlistEntries(ctx context.Context) ([]WaitlistEntry, error) {
	rows, err := list[WaitlistEntry](ctx, s, s.t("waitlist"), url.Values{})
	sortWaitlist(rows)
	return rows, err
}

// claimRow: a one-time key; the primary key makes a second insert fail
// (409), on every instance alike.
type claimRow struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Eurobase) ClaimOnce(ctx context.Context, key string, until time.Time) (bool, error) {
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("claims"), nil, claimRow{key, until.UTC()}, nil)
	if errors.Is(err, ErrConflict) {
		return false, nil
	}
	return err == nil, err
}

func (s *Eurobase) PurgeClaims(ctx context.Context, now time.Time) (int, error) {
	rows, err := list[claimRow](ctx, s, s.t("claims"), url.Values{"expires_at": {"lt." + ts(now)}})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	n := 0
	for len(rows) > 0 {
		batch := rows[:min(len(rows), 500)]
		rows = rows[len(batch):]
		ids := make([]string, len(batch))
		for i, r := range batch {
			ids[i] = r.ID
		}
		if err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("claims")+"/bulk-delete", nil, map[string]any{"ids": ids}, nil); err != nil {
			return n, err
		}
		n += len(ids)
	}
	return n, nil
}

func (s *Eurobase) DeleteVenue(ctx context.Context, venueID string) error {
	if err := s.DeleteVenueData(ctx, venueID); err != nil {
		return err
	}
	ms, err := s.VenueMembers(ctx, venueID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if err := s.DeleteMembership(ctx, venueID, m.UserID); err != nil {
			return err
		}
	}
	// rows that DeleteVenueData keeps (the venue lives on there)
	for _, table := range []string{"emails", "api_keys", "erasures", "optouts", "invites", "webhooks", "webhook_deliveries", "audit", "push_subs"} {
		type row struct {
			ID string `json:"id"`
		}
		rs, err := list[row](ctx, s, s.t(table), url.Values{"venue_id": eq(venueID)})
		if err != nil {
			return err
		}
		ids := make([]string, len(rs))
		for i, r := range rs {
			ids[i] = r.ID
		}
		if err := s.bulkDelete(ctx, table, ids); err != nil {
			return err
		}
	}
	for _, table := range []string{"plans", "venues"} {
		err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t(table)+"/"+url.PathEscape(venueID), nil, nil, nil)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Eurobase) InsertQuestion(ctx context.Context, q Question) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("questions"), nil, q, nil)
}

func (s *Eurobase) Questions(ctx context.Context) ([]Question, error) {
	qs, err := list[Question](ctx, s, s.t("questions"), url.Values{})
	sortQuestions(qs)
	return qs, err
}

func (s *Eurobase) UpdateQuestion(ctx context.Context, q Question, fields ...string) error {
	patch := map[string]any{}
	for _, f := range fields {
		switch f {
		case "answered_at":
			patch[f] = q.AnsweredAt
		default:
			return fmt.Errorf("store: unknown question field %q", f)
		}
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("questions")+"/"+url.PathEscape(q.ID), nil, patch, nil)
}

func (s *Eurobase) DeleteQuestion(ctx context.Context, id string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("questions")+"/"+url.PathEscape(id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *Eurobase) Webhooks(ctx context.Context, venueID string) ([]Webhook, error) {
	ws, err := list[Webhook](ctx, s, s.t("webhooks"), url.Values{"venue_id": eq(venueID), "order": {"created_at.asc"}})
	if ws == nil && err == nil {
		ws = []Webhook{}
	}
	return ws, err
}

func (s *Eurobase) PutWebhook(ctx context.Context, w Webhook) error {
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("webhooks"), nil, w, nil)
	if !errors.Is(err, ErrConflict) {
		return err
	}
	old, err := list[Webhook](ctx, s, s.t("webhooks"), url.Values{"id": eq(w.ID)})
	if err != nil {
		return err
	}
	if len(old) != 1 || old[0].VenueID != w.VenueID {
		return ErrConflict
	}
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("webhooks")+"/"+url.PathEscape(w.ID), nil, map[string]any{
		"url": w.URL, "events": w.Events, "description": w.Description, "secret": w.Secret, "disabled": w.Disabled}, nil)
}

func (s *Eurobase) DeleteWebhook(ctx context.Context, venueID, id string) error {
	old, err := list[Webhook](ctx, s, s.t("webhooks"), url.Values{"id": eq(id), "venue_id": eq(venueID)})
	if err != nil {
		return err
	}
	if len(old) == 0 {
		return ErrNotFound
	}
	return s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("webhooks")+"/"+url.PathEscape(id), nil, nil, nil)
}

func (s *Eurobase) InsertDelivery(ctx context.Context, d Delivery) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("webhook_deliveries"), nil, d, nil)
}

func (s *Eurobase) UpdateDelivery(ctx context.Context, d Delivery) error {
	return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("webhook_deliveries")+"/"+url.PathEscape(d.ID), nil, map[string]any{
		"status": d.Status, "attempts": d.Attempts, "code": d.Code, "error": d.Error, "tried_at": d.TriedAt, "sent_at": d.SentAt}, nil)
}

func (s *Eurobase) OpenDeliveries(ctx context.Context, venueID string) ([]Delivery, error) {
	var out []Delivery
	for _, st := range []string{EmailPending, EmailFailed} {
		ds, err := list[Delivery](ctx, s, s.t("webhook_deliveries"), url.Values{"venue_id": eq(venueID), "status": eq(st), "order": {"created_at.asc"}})
		if err != nil {
			return nil, err
		}
		out = append(out, ds...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *Eurobase) WebhookDeliveries(ctx context.Context, venueID, webhookID string) ([]Delivery, error) {
	ds, err := list[Delivery](ctx, s, s.t("webhook_deliveries"), url.Values{"venue_id": eq(venueID), "webhook_id": eq(webhookID), "order": {"created_at.desc"}})
	if ds == nil && err == nil {
		ds = []Delivery{}
	}
	return ds, err
}

func (s *Eurobase) DeleteDeliveries(ctx context.Context, venueID string, before time.Time) error {
	type row struct {
		ID string `json:"id"`
	}
	rs, err := list[row](ctx, s, s.t("webhook_deliveries"), url.Values{"venue_id": eq(venueID), "created_at": {"lt." + ts(before)}})
	if err != nil {
		return err
	}
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	return s.bulkDelete(ctx, "webhook_deliveries", ids)
}

func (s *Eurobase) PutInvite(ctx context.Context, i Invite) error {
	i.ID, i.EmailKey = InviteID(i.VenueID, i.Email), InviteEmailKey(i.Email)
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("invites"), nil, i, nil)
	if errors.Is(err, ErrConflict) {
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("invites")+"/"+url.PathEscape(i.ID), nil, map[string]any{
			"role": i.Role, "invited_by": i.InvitedBy, "created_at": i.CreatedAt, "expires_at": i.ExpiresAt}, nil)
	}
	return err
}

func (s *Eurobase) DeleteInvite(ctx context.Context, venueID, id string) error {
	old, err := list[Invite](ctx, s, s.t("invites"), url.Values{"id": eq(id), "venue_id": eq(venueID)})
	if err != nil {
		return err
	}
	if len(old) == 0 {
		return ErrNotFound
	}
	return s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("invites")+"/"+url.PathEscape(id), nil, nil, nil)
}

func (s *Eurobase) VenueInvites(ctx context.Context, venueID string) ([]Invite, error) {
	is, err := list[Invite](ctx, s, s.t("invites"), url.Values{"venue_id": eq(venueID), "order": {"created_at.asc"}})
	if is == nil && err == nil {
		is = []Invite{}
	}
	return is, err
}

func (s *Eurobase) EmailInvites(ctx context.Context, email string) ([]Invite, error) {
	is, err := list[Invite](ctx, s, s.t("invites"), url.Values{"email_key": eq(InviteEmailKey(email)), "order": {"created_at.asc"}})
	if is == nil && err == nil {
		is = []Invite{}
	}
	return is, err
}

func (s *Eurobase) InsertAudit(ctx context.Context, e AuditEntry) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("audit"), nil, e, nil)
}

func (s *Eurobase) BookingAudit(ctx context.Context, venueID, bookingID string) ([]AuditEntry, error) {
	return list[AuditEntry](ctx, s, s.t("audit"), url.Values{
		"venue_id":   eq(venueID),
		"booking_id": eq(bookingID),
		"order":      {"at.asc"},
	})
}

func (s *Eurobase) PutPushSub(ctx context.Context, p PushSub) error {
	err := s.do(ctx, http.MethodPost, "/v1/db/"+s.t("push_subs"), nil, p, nil)
	if errors.Is(err, ErrConflict) {
		return s.do(ctx, http.MethodPatch, "/v1/db/"+s.t("push_subs")+"/"+url.PathEscape(p.ID), nil,
			map[string]any{"member_id": p.UserID, "p256dh": p.P256dh, "auth": p.Auth, "lang": p.Lang, "created_at": p.CreatedAt}, nil)
	}
	return err
}

func (s *Eurobase) PushSubs(ctx context.Context, venueID string) ([]PushSub, error) {
	return list[PushSub](ctx, s, s.t("push_subs"), url.Values{"venue_id": eq(venueID)})
}

func (s *Eurobase) DeletePushSub(ctx context.Context, id string) error {
	return s.bulkDelete(ctx, "push_subs", []string{id})
}

func (s *Eurobase) PutThread(ctx context.Context, t Thread) error {
	return s.upsert(ctx, s.t("threads"), t.ID, t, map[string]any{"venue_id": t.VenueID, "subject": t.Subject, "announcement": t.Announcement, "status": t.Status,
		"created_at": t.CreatedAt, "created_by": t.CreatedBy, "updated_at": t.UpdatedAt, "last_from": t.LastFrom})
}

func (s *Eurobase) GetThread(ctx context.Context, id string) (Thread, error) {
	ts, err := list[Thread](ctx, s, s.t("threads"), url.Values{"id": eq(id)})
	if err != nil {
		return Thread{}, err
	}
	if len(ts) == 0 {
		return Thread{}, ErrNotFound
	}
	return ts[0], nil
}

func (s *Eurobase) Threads(ctx context.Context, venueID string) ([]Thread, error) {
	q := url.Values{"venue_id": eq(venueID)}
	if venueID == "" { // announcements: no venue (an empty or a null one)
		q = url.Values{"announcement": {"eq.true"}}
	}
	ts, err := list[Thread](ctx, s, s.t("threads"), q)
	sortThreads(ts)
	return ts, err
}

func (s *Eurobase) AllThreads(ctx context.Context) ([]Thread, error) {
	ts, err := list[Thread](ctx, s, s.t("threads"), url.Values{})
	sortThreads(ts)
	return ts, err
}

func (s *Eurobase) InsertThreadMessage(ctx context.Context, m ThreadMessage) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("thread_messages"), nil, m, nil)
}

func (s *Eurobase) ThreadMessages(ctx context.Context, threadID string) ([]ThreadMessage, error) {
	ms, err := list[ThreadMessage](ctx, s, s.t("thread_messages"), url.Values{"thread_id": eq(threadID)})
	sortMessages(ms)
	return ms, err
}

func (s *Eurobase) PutThreadRead(ctx context.Context, r ThreadRead) error {
	return s.upsert(ctx, s.t("thread_reads"), r.ID, r, map[string]any{"read_at": r.ReadAt})
}

func (s *Eurobase) ThreadReads(ctx context.Context, party string) (map[string]time.Time, error) {
	rs, err := list[ThreadRead](ctx, s, s.t("thread_reads"), url.Values{"party": eq(party)})
	out := map[string]time.Time{}
	for _, r := range rs {
		out[r.ThreadID] = r.ReadAt
	}
	return out, err
}

func (s *Eurobase) InsertAccessLog(ctx context.Context, e AccessLogEntry) error {
	return s.do(ctx, http.MethodPost, "/v1/db/"+s.t("access_log"), nil, e, nil)
}

func (s *Eurobase) VenueAccessLog(ctx context.Context, venueID string) ([]AccessLogEntry, error) {
	es, err := list[AccessLogEntry](ctx, s, s.t("access_log"), url.Values{"venue_id": eq(venueID)})
	sortAccessLog(es)
	return es, err
}

func (s *Eurobase) GetMollieLink(ctx context.Context, venueID string) (MollieLink, error) {
	rows, err := list[MollieLink](ctx, s, s.t("mollie_links"), url.Values{"id": eq(venueID)})
	if err != nil {
		return MollieLink{}, err
	}
	if len(rows) == 0 {
		return MollieLink{}, ErrNotFound
	}
	return rows[0], nil
}

func (s *Eurobase) PutMollieLink(ctx context.Context, l MollieLink) error {
	return s.upsert(ctx, s.t("mollie_links"), l.ID, l, map[string]any{"access_token": l.AccessToken, "refresh_token": l.RefreshToken,
		"expires_at": l.ExpiresAt, "profile_id": l.ProfileID, "org_name": l.OrgName, "testmode": l.Testmode, "connected_at": l.ConnectedAt,
		"connected_by": l.ConnectedBy, "failed_at": l.FailedAt})
}

func (s *Eurobase) DeleteMollieLink(ctx context.Context, venueID string) error {
	err := s.do(ctx, http.MethodDelete, "/v1/db/"+s.t("mollie_links")+"/"+url.PathEscape(venueID), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
