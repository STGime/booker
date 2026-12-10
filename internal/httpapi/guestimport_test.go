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
