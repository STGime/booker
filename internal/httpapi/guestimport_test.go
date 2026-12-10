package httpapi_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/xlsx"
)

func TestImportGuestsEndpoint(t *testing.T) {
	ts, _ := server(t)
	base := ts.URL + "/v1/admin/venues/schwarzlicht-insel/guests"
	var file bytes.Buffer
	head := []xlsx.Cell{xlsx.Head("CentralPlanner Kontakt ID"), xlsx.Head("Anrede"), xlsx.Head("Vorname"), xlsx.Head("Nachname"), xlsx.Head("Telefon"), xlsx.Head("E-Mail")}
	_ = xlsx.Write(&file, []xlsx.Sheet{{Name: "CentralPlanner XLS Export", Rows: [][]xlsx.Cell{head,
		{xlsx.Num(22792876), xlsx.Text("Herr"), xlsx.Text("David"), xlsx.Text("Bowie"), xlsx.Text("030 1234564"), xlsx.Text("")},
		{xlsx.Num(22792789), {}, xlsx.Text("Luris"), xlsx.Text("Bluff"), xlsx.Text("x"), xlsx.Text("kaputt@")},
	}}})
	upload := func(q string, data []byte, token string) (int, map[string]any) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", "CentralPlanner_Kontakte.xlsx")
		_, _ = fw.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest("POST", base+"/import"+q, &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, out := upload("?dry=1", file.Bytes(), "secret")
	res, _ := out["result"].(map[string]any)
	if code != 200 || res["created"] != 2.0 || len(out["preview"].([]any)) != 2 || len(res["problems"].([]any)) != 2 {
		t.Fatalf("dry: %d %v", code, out)
	}
	var list map[string]any
	call(t, "GET", base+"?q=bowie", "secret", nil, &list)
	if n := len(list["guests"].([]any)); n != 0 {
		t.Fatalf("dry run imported %d", n)
	}
	if code, out := upload("", file.Bytes(), "secret"); code != 200 || out["result"].(map[string]any)["created"] != 2.0 {
		t.Fatalf("import: %d %v", code, out)
	}
	call(t, "GET", base+"?q=bowie", "secret", nil, &list)
	if gs := list["guests"].([]any); len(gs) != 1 || gs[0].(map[string]any)["phone"] != "030 1234564" {
		t.Fatalf("imported: %v", list)
	}
	// a clean file: problems is an empty list, not null
	var ok bytes.Buffer
	_ = xlsx.Write(&ok, []xlsx.Sheet{{Rows: [][]xlsx.Cell{{xlsx.Text("Vorname")}, {xlsx.Text("Ziggy")}}}})
	if code, out := upload("?dry=1", ok.Bytes(), "secret"); code != 200 || out["result"].(map[string]any)["problems"] == nil {
		t.Fatalf("clean: %d %v", code, out)
	}
	if code, out := upload("", []byte("Vorname;Nachname"), "secret"); code != 400 || out["error"] != "file_type" {
		t.Fatalf("csv: %d %v", code, out)
	}
	var other bytes.Buffer
	_ = xlsx.Write(&other, []xlsx.Sheet{{Rows: [][]xlsx.Cell{{xlsx.Text("Datum"), xlsx.Text("Umsatz")}}}})
	if code, out := upload("", other.Bytes(), "secret"); code != 400 || out["error"] != "not_contact_export" {
		t.Fatalf("other sheet: %d %v", code, out)
	}
	if code, _ := upload("", file.Bytes(), ""); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	if code, _ := upload("", []byte(strings.Repeat("x", 11<<20)), "secret"); code != 413 {
		t.Fatalf("large: %d", code)
	}
}

func TestImportBookingsEndpoint(t *testing.T) {
	ts, _ := server(t)
	base := ts.URL + "/v1/admin/venues/schwarzlicht-insel/bookings/import"
	var file bytes.Buffer
	head := []xlsx.Cell{xlsx.Head("ID"), xlsx.Head("Datum"), xlsx.Head("Uhrzeit"), xlsx.Head("Anzahl Gäste"), xlsx.Head("Dauer in Minuten"), xlsx.Head("Raum"), xlsx.Head("Tisch"), xlsx.Head("Vorname"), xlsx.Head("E-Mail"), xlsx.Head("Status")}
	_ = xlsx.Write(&file, []xlsx.Sheet{{Rows: [][]xlsx.Cell{head,
		{xlsx.Num(36036487), xlsx.Text("12.12.2027"), xlsx.Text("16:00"), xlsx.Num(3), xlsx.Num(60), xlsx.Text("Allgemein"), xlsx.Text("2"), xlsx.Text("Luris"), xlsx.Text("l@example.com"), xlsx.Text("akzeptiert")},
	}}})
	upload := func(q, mapping string, data []byte) (int, map[string]any) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", "CentralPlanner_bookings.xlsx")
		_, _ = fw.Write(data)
		if mapping != "" {
			_ = w.WriteField("mapping", mapping)
		}
		_ = w.Close()
		req, _ := http.NewRequest("POST", base+q, &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer secret")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, out := upload("", "", file.Bytes())
	scan, _ := out["scan"].(map[string]any)
	if code != 200 || len(scan["areas"].([]any)) != 1 || scan["tables"].([]any)[0].(map[string]any)["suggest"] != "lane-2" || out["result"] != nil {
		t.Fatalf("scan: %d %v", code, out)
	}
	mapping := `{"areas":{"Allgemein":"bowling"},"tables":{"2":"lane-2"}}`
	if code, out := upload("?dry=1", mapping, file.Bytes()); code != 200 || out["result"].(map[string]any)["upcoming"] != 1.0 {
		t.Fatalf("dry: %d %v", code, out)
	}
	if code, out := upload("", mapping, file.Bytes()); code != 200 || out["result"].(map[string]any)["upcoming"] != 1.0 {
		t.Fatalf("import: %d %v", code, out)
	}
	if code, out := upload("", mapping, file.Bytes()); code != 200 || out["result"].(map[string]any)["existing"] != 1.0 {
		t.Fatalf("again: %d %v", code, out)
	}
	if code, out := upload("", `{"areas":`, file.Bytes()); code != 400 || out["error"] != "invalid_request" {
		t.Fatalf("bad mapping: %d %v", code, out)
	}
	var contacts bytes.Buffer
	_ = xlsx.Write(&contacts, []xlsx.Sheet{{Rows: [][]xlsx.Cell{{xlsx.Text("Vorname")}, {xlsx.Text("A")}}}})
	if code, out := upload("", "", contacts.Bytes()); code != 400 || out["error"] != "not_booking_export" {
		t.Fatalf("contacts file: %d %v", code, out)
	}
}
