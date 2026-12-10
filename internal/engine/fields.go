package engine

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Field is a venue's own field on bookings or guest records (CentralPlanner
// calls them custom fields): the invoice number, the occasion, "member
// until".
type Field struct {
	ID   string    `json:"id"`
	For  FieldFor  `json:"for"`
	Type FieldType `json:"type"`
	Name I18n      `json:"name"`
	// Options for choice fields.
	Options []FieldOption `json:"options,omitempty"`
	// Online: asked in the booking widget (booking fields only).
	Online bool `json:"online,omitempty"`
	// Required: guests must answer it online (staff may leave it empty).
	Required bool `json:"required,omitempty"`
}

// FieldOption is one answer of a choice field.
type FieldOption struct {
	ID   string `json:"id"`
	Name I18n   `json:"name"`
}

// FieldFor: what a field belongs to.
type FieldFor string

const (
	ForBooking FieldFor = "booking"
	ForGuest   FieldFor = "guest"
)

// FieldType: what a field holds. Values are strings: text, a number
// ("8", "12.5"), a date (YYYY-MM-DD), an option id, or "yes".
type FieldType string

const (
	FieldText   FieldType = "text"
	FieldNumber FieldType = "number"
	FieldDate   FieldType = "date"
	FieldChoice FieldType = "choice"
	FieldCheck  FieldType = "check"
)

// Limits on fields.
const (
	MaxFields       = 30
	MaxFieldOptions = 20
	MaxFieldValue   = 500
)

// ErrFields: a field value is missing or doesn't fit.
var ErrFields = errors.New("invalid field")

var fieldID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

func (v *Venue) validateFields() error {
	if len(v.Fields) > MaxFields {
		return cfgErr("fields_max", A{"max": MaxFields})
	}
	seen := map[string]bool{}
	for _, f := range v.Fields {
		if !fieldID.MatchString(f.ID) {
			return cfgErr("field_id", A{"field": f.ID})
		}
		if seen[f.ID] {
			return cfgErr("field_twice", A{"field": f.ID})
		}
		seen[f.ID] = true
		if f.For != ForBooking && f.For != ForGuest {
			return cfgErr("field_for", A{"field": f.ID})
		}
		switch f.Type {
		case FieldText, FieldNumber, FieldDate, FieldCheck:
			if len(f.Options) > 0 {
				return cfgErr("field_options", A{"field": f.ID})
			}
		case FieldChoice:
			if len(f.Options) == 0 || len(f.Options) > MaxFieldOptions {
				return cfgErr("field_options", A{"field": f.ID, "max": MaxFieldOptions})
			}
			ids := map[string]bool{}
			for _, o := range f.Options {
				if !fieldID.MatchString(o.ID) || ids[o.ID] || o.Name.empty() {
					return cfgErr("field_option", A{"field": f.ID, "option": o.ID})
				}
				ids[o.ID] = true
			}
		default:
			return cfgErr("field_type", A{"field": f.ID, "type": f.Type})
		}
		if f.Name.empty() {
			return cfgErr("field_name", A{"field": f.ID})
		}
		if (f.Online || f.Required) && f.For != ForBooking {
			return cfgErr("field_online", A{"field": f.ID})
		}
	}
	return nil
}

// CheckFields cleans the values given for a booking or guest: known fields
// only (online: only those asked online), each value fitting its type,
// empty ones left out, required ones present (online). It returns the
// values to store.
func (v Venue) CheckFields(of FieldFor, values map[string]string, online bool) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range v.Fields {
		if f.For != of || online && !f.Online {
			continue
		}
		val := strings.TrimSpace(values[f.ID])
		if val == "" {
			if online && f.Required {
				return nil, fmt.Errorf("%w: %s is required", ErrFields, f.ID)
			}
			continue
		}
		if len([]rune(val)) > MaxFieldValue {
			return nil, fmt.Errorf("%w: %s is too long", ErrFields, f.ID)
		}
		switch f.Type {
		case FieldNumber:
			n, err := strconv.ParseFloat(strings.Replace(val, ",", ".", 1), 64)
			if err != nil || len(val) > 20 {
				return nil, fmt.Errorf("%w: %s must be a number", ErrFields, f.ID)
			}
			val = strconv.FormatFloat(n, 'f', -1, 64)
		case FieldDate:
			d, err := time.Parse("2006-01-02", val)
			if err != nil || d.Format("2006-01-02") != val {
				return nil, fmt.Errorf("%w: %s must be a date (YYYY-MM-DD)", ErrFields, f.ID)
			}
		case FieldCheck:
			if val != "yes" {
				return nil, fmt.Errorf("%w: %s must be yes or empty", ErrFields, f.ID)
			}
		case FieldChoice:
			ok := false
			for _, o := range f.Options {
				ok = ok || o.ID == val
			}
			if !ok {
				return nil, fmt.Errorf("%w: %s has no option %q", ErrFields, f.ID, val)
			}
		}
		out[f.ID] = val
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// empty: no text in any language.
func (t I18n) empty() bool {
	for _, s := range t {
		if strings.TrimSpace(s) != "" {
			return false
		}
	}
	return true
}
