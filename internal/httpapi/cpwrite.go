package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

// Writes in the CentralPlanner-shaped API: contacts and tags. Bodies come
// wrapped as CentralPlanner sends them ({"contact": {…}}, {"tag": {…}});
// unwrapped bodies work too. PUT changes only the fields given.

// cpBody reads a JSON body, unwrapping {"<name>": {…}}.
func cpBody(w http.ResponseWriter, r *http.Request, name string, out any) bool {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&raw); err != nil {
		cpErr(w, 400, "bad-request", "invalid JSON: "+err.Error())
		return false
	}
	body, err := json.Marshal(raw)
	if inner, ok := raw[name]; ok {
		body, err = inner, nil
	}
	if err == nil {
		err = json.Unmarshal(body, out)
	}
	if err != nil {
		cpErr(w, 400, "bad-request", "invalid "+name+": "+err.Error())
		return false
	}
	return true
}

// cpFields answers a validation error per field, as CentralPlanner does.
func cpFields(w http.ResponseWriter, fields map[string]string) {
	out := map[string][]string{}
	for f, msg := range fields {
		out[f] = []string{msg}
	}
	writeJSON(w, 422, out)
}

type cpContactIn struct {
	Title        *string         `json:"title"`
	First        *string         `json:"first"`
	Last         *string         `json:"last"`
	Note         *string         `json:"note"`
	Phone        *string         `json:"phone"`
	Phone2       *string         `json:"phone2"`
	Mail         *string         `json:"mail"`
	Company      *string         `json:"company"`
	Street       *string         `json:"street"`
	Zip          *string         `json:"zip"`
	City         *string         `json:"city"`
	Newsletter   *string         `json:"newsletter"`
	CustomFields []cpCustomField `json:"custom_fields"`
	// not in CentralPlanner's API: the contact's tags, by name or id
	Tags   *[]string `json:"tags"`
	TagIDs *[]string `json:"tag_ids"`
}

// cpSalutation: CentralPlanner's title (English or German) as ours.
func cpSalutation(t string) string {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(t), ".")) {
	case "mr", "herr", "m", "monsieur":
		return "mr"
	case "ms", "mrs", "frau", "mme", "madame":
		return "ms"
	case "mx", "divers":
		return "mx"
	}
	return ""
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// apply puts the given fields onto a record (first and last make the name).
func (c cpContactIn) apply(p *store.GuestProfile, curName string) {
	first, last := splitName(curName)
	if c.First != nil {
		first = *c.First
	}
	if c.Last != nil {
		last = *c.Last
	}
	if c.First != nil || c.Last != nil {
		p.Name = strings.TrimSpace(first + " " + last)
	}
	if c.Title != nil {
		p.Salutation = cpSalutation(*c.Title)
	}
	for _, f := range []struct {
		in  *string
		out *string
	}{{c.Phone, &p.Phone}, {c.Phone2, &p.Phone2}, {c.Mail, &p.Email}, {c.Company, &p.Company}, {c.Street, &p.Street}, {c.Zip, &p.Zip}, {c.City, &p.City}} {
		if f.in != nil {
			*f.out = strings.TrimSpace(*f.in)
		}
	}
	if len(c.CustomFields) > 0 {
		fs := map[string]string{}
		for k, v := range p.Fields {
			fs[k] = v
		}
		for _, f := range c.CustomFields {
			fs[strings.Trim(string(f.TypeID), `"`)] = f.Name
		}
		p.Fields = fs
	}
}

// tagNames: the tags a contact body sets (names, and ids turned into names).
func (a *API) cpTagNames(r *http.Request, c cpContactIn) ([]string, bool, error) {
	if c.Tags == nil && c.TagIDs == nil {
		return nil, false, nil
	}
	names := []string{}
	if c.Tags != nil {
		names = append(names, *c.Tags...)
	}
	if c.TagIDs != nil {
		ts, err := a.svc.GuestTags(r.Context(), cpVenue(r))
		if err != nil {
			return nil, true, err
		}
		for _, id := range *c.TagIDs {
			found := false
			for _, t := range ts {
				if cpTagID(t.Tag) == id {
					names, found = append(names, t.Tag), true
				}
			}
			if !found {
				return nil, true, store.ErrNotFound
			}
		}
	}
	return names, true, nil
}

// cpAfterContact: tags, note and newsletter, which are set on their own.
func (a *API) cpAfterContact(w http.ResponseWriter, r *http.Request, key string, c cpContactIn, noteDone bool) (booking.Guest, bool) {
	ctx, venueID := r.Context(), cpVenue(r)
	names, set, err := a.cpTagNames(r, c)
	if err == nil && set {
		_, err = a.svc.SetGuestTags(ctx, venueID, key, names)
	}
	if err == nil && c.Note != nil && !noteDone {
		err = a.svc.SetGuestNote(ctx, venueID, key, *c.Note)
	}
	if err == nil && c.Newsletter != nil {
		switch *c.Newsletter {
		case "subscribed":
			_, err = a.svc.SubscribeByAPI(ctx, venueID, key, r.Context().Value(cpKey{}).(store.APIKey).Name)
		case "unsubscribed", "not_subscribed":
			_, err = a.svc.WithdrawNewsletter(ctx, venueID, key)
			if errors.Is(err, store.ErrNotFound) { // no record, so no consent
				err = nil
			}
		}
	}
	if err != nil {
		cpFail(w, err)
		return booking.Guest{}, false
	}
	g, _, err := a.svc.GuestDetail(ctx, venueID, key)
	if err != nil {
		cpFail(w, err)
		return g, false
	}
	return g, true
}

func cpNewsletterOK(c cpContactIn) bool {
	switch str(c.Newsletter) {
	case "", "not_subscribed", "subscribed", "waiting_for_opt_in", "bounced", "unsubscribed":
		return true
	}
	return false
}

func (a *API) cpCreateContact(w http.ResponseWriter, r *http.Request) {
	var c cpContactIn
	if !cpBody(w, r, "contact", &c) {
		return
	}
	if strings.TrimSpace(str(c.First)+str(c.Last)+str(c.Company)) == "" {
		cpFields(w, map[string]string{"last": "has to be filled"})
		return
	}
	if !cpNewsletterOK(c) {
		cpFields(w, map[string]string{"newsletter": "is not included in the list"})
		return
	}
	p := store.GuestProfile{}
	c.apply(&p, "")
	g, err := a.svc.CreateGuest(r.Context(), cpVenue(r), p, str(c.Note))
	var exists booking.GuestExistsError
	if errors.As(err, &exists) {
		writeJSON(w, 422, map[string]any{"error": "unprocessable-entity",
			"description": "a contact with this e-mail address or phone number exists: change it with PUT /api/contacts/" + exists.Key,
			"contact_id":  exists.Key})
		return
	}
	if err != nil {
		cpFail(w, err)
		return
	}
	if g, ok := a.cpAfterContact(w, r, g.Key, c, true); ok {
		e, err := a.svc.Engine(r.Context(), cpVenue(r))
		if err != nil {
			cpFail(w, err)
			return
		}
		writeJSON(w, 201, cpContactJSON(e.Venue(), g))
	}
}

func (a *API) cpUpdateContact(w http.ResponseWriter, r *http.Request) {
	var c cpContactIn
	if !cpBody(w, r, "contact", &c) {
		return
	}
	if !cpNewsletterOK(c) {
		cpFields(w, map[string]string{"newsletter": "is not included in the list"})
		return
	}
	ctx, venueID := r.Context(), cpVenue(r)
	cur, _, err := a.svc.GuestDetail(ctx, venueID, r.PathValue("id"))
	if err != nil {
		cpFail(w, err)
		return
	}
	key := cur.Key
	profileFields := c.Title != nil || c.First != nil || c.Last != nil || c.Phone != nil || c.Phone2 != nil || c.Mail != nil ||
		c.Company != nil || c.Street != nil || c.Zip != nil || c.City != nil || len(c.CustomFields) > 0
	if profileFields {
		p := store.GuestProfile{}
		if cur.Profile != nil {
			p = cur.Profile.Clone()
		}
		// the record shows the current name and contact (as the admin's form does)
		if p.Name == "" {
			p.Name = cur.Name
		}
		if p.Email == "" {
			p.Email = cur.Email
		}
		if p.Phone == "" {
			p.Phone = cur.Phone
		}
		p.Tags, p.Newsletter = nil, nil // set on their own
		if len(c.CustomFields) == 0 {
			p.Fields = nil // kept
		}
		c.apply(&p, cur.Name)
		if strings.TrimSpace(p.Name+p.Company) == "" {
			cpFields(w, map[string]string{"last": "has to be filled"})
			return
		}
		g, err := a.svc.SetGuestProfile(ctx, venueID, key, p)
		var exists booking.GuestExistsError
		if errors.As(err, &exists) {
			writeJSON(w, 422, map[string]any{"error": "unprocessable-entity",
				"description": "another contact has this e-mail address: " + exists.Key, "contact_id": exists.Key})
			return
		}
		if err != nil {
			cpFail(w, err)
			return
		}
		key = g.Key // a new email address can move the guest
	}
	if g, ok := a.cpAfterContact(w, r, key, c, false); ok {
		e, err := a.svc.Engine(ctx, venueID)
		if err != nil {
			cpFail(w, err)
			return
		}
		writeJSON(w, 200, cpContactJSON(e.Venue(), g))
	}
}

// cpDeleteContact erases the guest (as the admin's "forget"): refused while
// they have bookings that haven't ended.
func (a *API) cpDeleteContact(w http.ResponseWriter, r *http.Request) {
	ctx, venueID := r.Context(), cpVenue(r)
	g, _, err := a.svc.GuestDetail(ctx, venueID, r.PathValue("id"))
	if err != nil {
		cpFail(w, err)
		return
	}
	e, err := a.svc.Engine(ctx, venueID)
	if err != nil {
		cpFail(w, err)
		return
	}
	if _, err := a.svc.ForgetGuest(ctx, venueID, g.Key); err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, cpContactJSON(e.Venue(), g))
}

// ---- tags ----

func cpTagOut(venueID, name string) map[string]any {
	return map[string]any{"tag": map[string]any{"id": cpTagID(name), "account_id": venueID, "name": name}}
}

// cpTagByID: the tag's name, by its id.
func (a *API) cpTagByID(r *http.Request) (string, error) {
	ts, err := a.svc.GuestTags(r.Context(), cpVenue(r))
	if err != nil {
		return "", err
	}
	for _, t := range ts {
		if cpTagID(t.Tag) == r.PathValue("id") {
			return t.Tag, nil
		}
	}
	return "", store.ErrNotFound
}

type cpTagIn struct {
	Name *string `json:"name"`
}

func (a *API) cpCreateTag(w http.ResponseWriter, r *http.Request) {
	var in cpTagIn
	if !cpBody(w, r, "tag", &in) {
		return
	}
	if strings.TrimSpace(str(in.Name)) == "" {
		cpFields(w, map[string]string{"name": "has to be filled"})
		return
	}
	name, err := a.svc.AddVenueTag(r.Context(), cpVenue(r), *in.Name)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 201, cpTagOut(cpVenue(r), name))
}

func (a *API) cpUpdateTag(w http.ResponseWriter, r *http.Request) {
	var in cpTagIn
	if !cpBody(w, r, "tag", &in) {
		return
	}
	old, err := a.cpTagByID(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	if in.Name == nil {
		writeJSON(w, 200, cpTagOut(cpVenue(r), old))
		return
	}
	if strings.TrimSpace(*in.Name) == "" {
		cpFields(w, map[string]string{"name": "has to be filled"})
		return
	}
	name, err := a.svc.RenameTag(r.Context(), cpVenue(r), old, *in.Name)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, cpTagOut(cpVenue(r), name))
}

func (a *API) cpDeleteTag(w http.ResponseWriter, r *http.Request) {
	name, err := a.cpTagByID(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	if err := a.svc.DeleteTag(r.Context(), cpVenue(r), name); err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, cpTagOut(cpVenue(r), name))
}
