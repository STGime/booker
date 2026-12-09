package booking_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/booking"
)

// The export a venue can send to a guest: an Excel file in the guest's
// language, with their details and every booking.
func TestExportGuestXLSX(t *testing.T) {
	s, _, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "0301", at(14, 0)))
	_ = s.SetGuestNote(ctx, "schwarzlicht-insel", b.GuestKey, "Mag die Bahn am Fenster")
	for lang, want := range map[string][]string{
		"de": {"Gast", "Buchungen", "Anna", "anna@example.com", "Mag die Bahn am Fenster", "Bestätigt", "Schwarzlicht-Insel", "14:00", "Uhrzeit"},
		"en": {"Guest", "Bookings", "Anna", "Confirmed", "14:00", "Time"},
	} {
		data, name, err := s.ExportGuestXLSX(ctx, "schwarzlicht-insel", b.GuestKey, lang)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, ".xlsx") || strings.ContainsAny(name, `/\" `) {
			t.Fatalf("file name %q", name)
		}
		all := unzipAll(t, data)
		for _, w := range want {
			if !strings.Contains(all, w) {
				t.Fatalf("%s: %q missing", lang, w)
			}
		}
		if strings.Count(all, ">"+map[string]string{"de": "Besuche", "en": "Visits"}[lang]+"<") != 1 {
			t.Fatalf("%s: rows repeated", lang)
		}
		if strings.Contains(all, b.ID) || strings.Contains(all, "manage") {
			t.Fatalf("%s: internal ids in the export", lang)
		}
	}
	if _, _, err := s.ExportGuestXLSX(ctx, "schwarzlicht-insel", "nope", "de"); err == nil {
		t.Fatal("unknown guest")
	}
}

func unzipAll(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		sb.Write(b)
	}
	return sb.String()
}

// German must always be complete.
func TestExportTextsComplete(t *testing.T) {
	keys := func(p string) map[string]bool {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		k := map[string]bool{}
		for x, v := range m {
			if v == "" {
				t.Fatalf("%s: %s empty", p, x)
			}
			k[x] = true
		}
		return k
	}
	en, de := keys("i18n/export.en.json"), keys("i18n/export.de.json")
	for k := range en {
		if !de[k] {
			t.Fatalf("de lacks %s", k)
		}
	}
	for k := range de {
		if !en[k] {
			t.Fatalf("en lacks %s", k)
		}
	}
	_ = booking.ExportLangs
}
