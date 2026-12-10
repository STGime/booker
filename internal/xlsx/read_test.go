package xlsx_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/STGime/booker/internal/xlsx"
)

func zipOf(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range parts {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const ns = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`

func TestReadRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	err := xlsx.Write(&buf, []xlsx.Sheet{{Name: "A", Rows: [][]xlsx.Cell{
		{xlsx.Head("Name"), xlsx.Head("Anzahl")},
		{xlsx.Text("Anna <Müller> & Co"), xlsx.Num(3)},
		{{}, xlsx.Num(2.5)},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := xlsx.Read(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Name", "Anzahl"}, {"Anna <Müller> & Co", "3"}, {"", "2.5"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %q", rows)
	}
}

// Like CentralPlanner's export: shared strings (one with rich text runs),
// empty cells, a gap in the columns, the first sheet found through the
// workbook's relationships.
func TestReadSharedStringsAndGaps(t *testing.T) {
	data := zipOf(t, map[string]string{
		"xl/workbook.xml":            `<workbook ` + ns + ` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Export" sheetId="1" r:id="rId7"/><sheet name="B" sheetId="2" r:id="rId8"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId8" Target="worksheets/b.xml"/><Relationship Id="rId7" Target="/xl/worksheets/data.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst ` + ns + `><si><t>Vorname</t></si><si><r><t>Nach</t></r><r><rPr><b/></rPr><t xml:space="preserve">name </t></r></si><si><t>Straße &amp; Nr</t></si></sst>`,
		"xl/worksheets/data.xml": `<worksheet ` + ns + `><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="D1" t="s"><v>2</v></c></row>` +
			`<row r="3"><c r="A3" t="inlineStr"><is><t>Ö</t></is></c><c r="B3" s="0"/><c r="C3" t="n"><v>22792789</v></c><c r="D3" t="b"><v>1</v></c><c r="E3" t="str"><v>x</v></c></row>` +
			`</sheetData></worksheet>`,
		"xl/worksheets/b.xml": `<worksheet ` + ns + `><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>wrong sheet</t></is></c></row></sheetData></worksheet>`,
	})
	rows, err := xlsx.Read(data)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Vorname", "Nachname ", "", "Straße & Nr"}, {}, {"Ö", "", "22792789", "TRUE", "x"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %q", rows)
	}
}

func TestReadRejects(t *testing.T) {
	if _, err := xlsx.Read([]byte("Vorname;Nachname\n")); !errors.Is(err, xlsx.ErrNotXLSX) {
		t.Fatalf("csv: %v", err)
	}
	if _, err := xlsx.Read(zipOf(t, map[string]string{"word/document.xml": "<x/>"})); !errors.Is(err, xlsx.ErrNotXLSX) {
		t.Fatalf("docx: %v", err)
	}
	// a shared string index out of range, a cell reference far out
	for _, sheet := range []string{
		`<row r="1"><c r="A1" t="s"><v>5</v></c></row>`,
		`<row r="1"><c r="ZZZZ1" t="inlineStr"><is><t>x</t></is></c></row>`,
		`<row r="9999999"><c r="A9999999" t="inlineStr"><is><t>x</t></is></c></row>`,
	} {
		data := zipOf(t, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet ` + ns + `><sheetData>` + sheet + `</sheetData></worksheet>`})
		if _, err := xlsx.Read(data); err == nil {
			t.Fatalf("accepted %s", sheet)
		}
	}
	// a part that unpacks to more than the limit (a zip bomb)
	big := `<worksheet ` + ns + `><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + strings.Repeat("a", xlsx.MaxPartSize+1) + `</t></is></c></row></sheetData></worksheet>`
	if _, err := xlsx.Read(zipOf(t, map[string]string{"xl/worksheets/sheet1.xml": big})); !errors.Is(err, xlsx.ErrTooLarge) {
		t.Fatalf("bomb: %v", err)
	}
}

// Small files that would unpack into huge data: one long shared string
// used by every cell (cut per cell), and sparse wide rows (a cell budget).
func TestReadAmplification(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<worksheet ` + ns + `><sheetData>`)
	for r := 1; r <= 200; r++ {
		fmt.Fprintf(&sb, `<row r="%d"><c r="A%d" t="s"><v>0</v></c></row>`, r, r)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	data := zipOf(t, map[string]string{
		"xl/sharedStrings.xml":     `<sst ` + ns + `><si><t>` + strings.Repeat("ä", 4<<20) + `</t></si></sst>`,
		"xl/worksheets/sheet1.xml": sb.String(),
	})
	rows, err := xlsx.Read(data)
	if err != nil {
		t.Fatal(err)
	}
	if s := rows[199][0]; len(s) > xlsx.MaxCellLen || !utf8.ValidString(s) || len(s) < xlsx.MaxCellLen-1 {
		t.Fatalf("cell of %d bytes", len(s))
	}

	sb.Reset()
	sb.WriteString(`<worksheet ` + ns + `><sheetData>`)
	for r := 1; r <= 3000; r++ { // 3000 rows × 500 columns > MaxCells
		fmt.Fprintf(&sb, `<row r="%d"><c r="SF%d" t="inlineStr"><is><t>x</t></is></c></row>`, r, r)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	if _, err := xlsx.Read(zipOf(t, map[string]string{"xl/worksheets/sheet1.xml": sb.String()})); !errors.Is(err, xlsx.ErrTooLarge) {
		t.Fatalf("sparse wide rows: %v", err)
	}
}
