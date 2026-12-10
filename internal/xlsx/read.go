package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits of Read: files come from uploads, so a part that unpacks to more
// (a zip bomb) or a sheet larger than any real export is refused.
const (
	MaxPartSize = 64 << 20 // bytes of one unpacked sheet or string table
	MaxRows     = 100000
	MaxCols     = 500
	MaxCells    = 1 << 20  // cells kept (rows are padded up to their last cell), and shared strings
	MaxCellLen  = 32 << 10 // bytes of one cell's text; longer text is cut
	maxMetaSize = 1 << 20  // bytes of the workbook and its relationships
)

var (
	ErrNotXLSX  = errors.New("not an Excel (.xlsx) file")
	ErrTooLarge = errors.New("the spreadsheet is too large")
)

// Read returns the cells of the workbook's first sheet as text, row by row
// (row i of the result is sheet row i+1; missing rows are empty). Numbers
// come as written in the file ("22792789", "2.5"), booleans as TRUE/FALSE;
// dates stay serial numbers (styles are not read).
func Read(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrNotXLSX
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}
	sheet := firstSheet(files)
	if sheet == nil {
		return nil, ErrNotXLSX
	}
	var shared []string
	if f := files["xl/sharedStrings.xml"]; f != nil {
		if shared, err = sharedStrings(f); err != nil {
			return nil, err
		}
	}
	return readSheet(sheet, shared)
}

func open(f *zip.File, max int) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, ErrNotXLSX
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, int64(max)+1))
	if err != nil {
		return nil, ErrNotXLSX
	}
	if len(b) > max {
		return nil, ErrTooLarge
	}
	return b, nil
}

// firstSheet: the first sheet the workbook lists, found through its
// relationships; else xl/worksheets/sheet1.xml.
func firstSheet(files map[string]*zip.File) *zip.File {
	wb, rels := files["xl/workbook.xml"], files["xl/_rels/workbook.xml.rels"]
	if wb != nil && rels != nil {
		var w struct {
			Sheets []struct {
				ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			} `xml:"sheets>sheet"`
		}
		var r struct {
			Rel []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		b1, err1 := open(wb, maxMetaSize)
		b2, err2 := open(rels, maxMetaSize)
		if err1 == nil && err2 == nil && xml.Unmarshal(b1, &w) == nil && xml.Unmarshal(b2, &r) == nil && len(w.Sheets) > 0 {
			for _, rel := range r.Rel {
				if rel.ID != w.Sheets[0].ID {
					continue
				}
				p := rel.Target
				if strings.HasPrefix(p, "/") {
					p = strings.TrimPrefix(p, "/")
				} else {
					p = path.Join("xl", p)
				}
				if f := files[p]; f != nil {
					return f
				}
			}
		}
	}
	return files["xl/worksheets/sheet1.xml"]
}

// text collects the <t> elements inside the current element (plain or rich
// text runs; phonetic hints <rPh> are skipped) up to its end, cut to
// MaxCellLen.
func text(d *xml.Decoder) (string, error) {
	var sb strings.Builder
	depth, inT, skip := 1, false, 0
	for depth > 0 {
		tok, err := d.Token()
		if err != nil {
			return "", ErrNotXLSX
		}
		switch e := tok.(type) {
		case xml.StartElement:
			depth++
			if e.Name.Local == "rPh" {
				skip++
			}
			inT = e.Name.Local == "t" && skip == 0
		case xml.EndElement:
			depth--
			if e.Name.Local == "rPh" {
				skip--
			}
			inT = false
		case xml.CharData:
			if inT && sb.Len() < MaxCellLen {
				sb.Write(e[:min(len(e), MaxCellLen-sb.Len())])
			}
		}
	}
	return validPrefix(sb.String()), nil
}

// validPrefix drops a rune cut in half at the end.
func validPrefix(s string) string {
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s
}

func sharedStrings(f *zip.File) ([]string, error) {
	b, err := open(f, MaxPartSize)
	if err != nil {
		return nil, err
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var out []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, ErrNotXLSX
		}
		if e, ok := tok.(xml.StartElement); ok && e.Name.Local == "si" {
			if len(out) == MaxCells {
				return nil, ErrTooLarge
			}
			s, err := text(d)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
	}
}

// cellRef splits "AB12" into column index 27 and row 12.
func cellRef(r string) (col, row int, ok bool) {
	i := 0
	for i < len(r) && r[i] >= 'A' && r[i] <= 'Z' {
		col = col*26 + int(r[i]-'A'+1)
		if col > MaxCols {
			return 0, 0, false
		}
		i++
	}
	if i == 0 {
		return 0, 0, false
	}
	row, err := strconv.Atoi(r[i:])
	return col - 1, row, err == nil && row > 0
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func readSheet(f *zip.File, shared []string) ([][]string, error) {
	b, err := open(f, MaxPartSize)
	if err != nil {
		return nil, err
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var rows [][]string
	rowNum, col, cells := 0, 0, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, ErrNotXLSX
		}
		e, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "row":
			n := rowNum + 1
			if r := attr(e, "r"); r != "" {
				if n, err = strconv.Atoi(r); err != nil || n <= rowNum {
					return nil, fmt.Errorf("%w: bad row number", ErrNotXLSX)
				}
			}
			if n > MaxRows {
				return nil, ErrTooLarge
			}
			for len(rows) < n {
				rows = append(rows, []string{})
			}
			rowNum, col = n, 0
		case "c":
			if rowNum == 0 {
				return nil, ErrNotXLSX
			}
			if r := attr(e, "r"); r != "" {
				c, rn, ok := cellRef(r)
				if !ok || rn != rowNum {
					return nil, fmt.Errorf("%w: bad cell reference", ErrNotXLSX)
				}
				col = c
			}
			if col >= MaxCols {
				return nil, ErrTooLarge
			}
			v, err := cellValue(d, attr(e, "t"), shared)
			if err != nil {
				return nil, err
			}
			row := rows[rowNum-1]
			if v != "" {
				if col >= len(row) {
					if cells += col + 1 - len(row); cells > MaxCells {
						return nil, ErrTooLarge
					}
				}
				for len(row) <= col {
					row = append(row, "")
				}
				row[col] = v
				rows[rowNum-1] = row
			}
			col++
		}
	}
}

// cellValue reads a <c> element to its end.
func cellValue(d *xml.Decoder, typ string, shared []string) (string, error) {
	var v, inline string
	hasInline := false
	depth := 1
	for depth > 0 {
		tok, err := d.Token()
		if err != nil {
			return "", ErrNotXLSX
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "v":
				var s string
				if err := d.DecodeElement(&s, &e); err != nil {
					return "", ErrNotXLSX
				}
				v = validPrefix(s[:min(len(s), MaxCellLen)])
			case "is":
				if inline, err = text(d); err != nil {
					return "", err
				}
				hasInline = true
			default:
				if err := d.Skip(); err != nil { // formulas <f> and the like
					return "", ErrNotXLSX
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	switch typ {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || i < 0 || i >= len(shared) {
			return "", fmt.Errorf("%w: bad shared string", ErrNotXLSX)
		}
		return shared[i], nil
	case "inlineStr":
		return inline, nil
	case "b":
		if strings.TrimSpace(v) == "1" {
			return "TRUE", nil
		}
		return "FALSE", nil
	}
	if hasInline {
		return inline, nil
	}
	return v, nil
}
