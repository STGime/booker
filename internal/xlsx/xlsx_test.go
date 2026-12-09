package xlsx_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/xlsx"
)

func TestWrite(t *testing.T) {
	var buf bytes.Buffer
	err := xlsx.Write(&buf, []xlsx.Sheet{
		{Name: "Gast", Widths: []float64{20, 40}, Rows: [][]xlsx.Cell{
			{xlsx.Head("Name"), xlsx.Text("Anna <Müller> & \"Co\"\x01")},
		}},
		{Name: "Buchungen: 2026/12 [alle]*?", Rows: [][]xlsx.Cell{
			{xlsx.Head("Preis")},
			{xlsx.Money(22500), xlsx.Num(9), {}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
		// every part is well-formed XML
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if _, ok := files[n]; !ok {
			t.Fatalf("missing %s", n)
		}
	}
	if zr.File[0].Name != "[Content_Types].xml" {
		t.Fatal("content types must come first")
	}
	s1 := files["xl/worksheets/sheet1.xml"]
	if !strings.Contains(s1, "Anna &lt;Müller&gt; &amp; &#34;Co&#34;") || strings.Contains(s1, "\x01") {
		t.Fatalf("text: %s", s1)
	}
	if !strings.Contains(files["xl/worksheets/sheet2.xml"], "<v>225</v>") {
		t.Fatalf("money: %s", files["xl/worksheets/sheet2.xml"])
	}
	// sheet names: no []:*?/\, at most 31 characters
	wb := files["xl/workbook.xml"]
	if !strings.Contains(wb, `name="Buchungen 2026 12 alle"`) {
		t.Fatalf("names: %s", wb)
	}
}
