package booking_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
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

// UC: the team exports all bookings (or a period) to Excel, one row each,
// with the resources taken; cancelled ones only when asked.
func TestExportBookingsXLSX(t *testing.T) {
	s, _, _ := setup(t)
	a, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "0301", at(14, 0)))
	party, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	later := staffReq("Bert", "bert@example.com", "0302", at(15, 0).AddDate(0, 0, 3))
	_, _ = s.Book(ctx, "schwarzlicht-insel", later)
	gone, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Cleo", "cleo@example.com", "0303", at(18, 0)))
	if _, err := s.Cancel(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	rows := func(all string) int { return strings.Count(all, "<row ") - 1 } // minus the heading
	// everything (no period), German
	data, name, err := s.ExportBookingsXLSX(ctx, "schwarzlicht-insel", "", "", false, "de")
	if err != nil {
		t.Fatal(err)
	}
	all := unzipAll(t, data)
	if !strings.HasSuffix(name, ".xlsx") || strings.ContainsAny(name, `/\" `) {
		t.Fatalf("file name %q", name)
	}
	for _, w := range []string{"Datum", "Ressourcen", "Anna", "Bert", "anna@example.com", "05.12.2026", "14:00", "Bestätigt", "Bowlingbahn"} {
		if !strings.Contains(all, w) {
			t.Fatalf("%q missing", w)
		}
	}
	if strings.Contains(all, "Cleo") || rows(all) != 3 {
		t.Fatalf("cancelled exported or rows wrong: %d", rows(all))
	}
	if strings.Contains(all, a.ManageToken) || strings.Contains(all, party.ManageToken) {
		t.Fatal("manage token in the export")
	}
	// the package lists all its resources (tables and lanes) on one row
	if !strings.Contains(all, "Partytisch") {
		t.Fatal("package resources missing")
	}
	// with cancelled ones
	data, _, _ = s.ExportBookingsXLSX(ctx, "schwarzlicht-insel", "", "", true, "en")
	if all := unzipAll(t, data); !strings.Contains(all, "Cleo") || !strings.Contains(all, "Cancelled") || rows(all) != 4 {
		t.Fatalf("with cancelled: %d", rows(all))
	}
	// a period: only Saturday
	data, _, _ = s.ExportBookingsXLSX(ctx, "schwarzlicht-insel", "2026-12-05", "2026-12-05", false, "en")
	if all := unzipAll(t, data); strings.Contains(all, "Bert") || rows(all) != 2 {
		t.Fatalf("period: %d", rows(all))
	}
	// rows come in time order
	data, _, _ = s.ExportBookingsXLSX(ctx, "schwarzlicht-insel", "", "", false, "en")
	all = unzipAll(t, data)
	if i, j := strings.Index(all, "Anna"), strings.Index(all, "Bert"); i < 0 || j < i {
		t.Fatal("not in time order")
	}
	for _, bad := range [][2]string{{"2026-12-06", "2026-12-05"}, {"05.12.2026", ""}, {"", "x"}} {
		if _, _, err := s.ExportBookingsXLSX(ctx, "schwarzlicht-insel", bad[0], bad[1], false, "en"); !errors.Is(err, booking.ErrInvalid) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}
