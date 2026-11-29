// Package xlsxtest builds small .xlsx files for tests.
package xlsxtest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"strconv"
	"strings"
)

// Build returns a workbook whose first sheet holds rows. The first row uses
// shared strings (with a phonetic hint that readers must ignore); later
// rows use numbers where a value parses as one and inline strings
// otherwise. Empty values are left out entirely, as Excel does.
func Build(rows [][]string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, body string) {
		w, _ := z.Create(name)
		w.Write([]byte(body))
	}
	put("xl/workbook.xml", `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	put("xl/_rels/workbook.xml.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/data.xml" Type="x"/></Relationships>`)
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var ss, sheet strings.Builder
	ss.WriteString(`<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	sheet.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	n := 0
	for i, row := range rows {
		sheet.WriteString(`<row r="` + strconv.Itoa(i+1) + `">`)
		for j, v := range row {
			if v == "" {
				continue
			}
			ref := colName(j) + strconv.Itoa(i+1)
			_, numErr := strconv.ParseFloat(v, 64)
			switch {
			case i == 0:
				ss.WriteString(`<si><t>` + esc(v) + `</t><rPh><t>ignored</t></rPh></si>`)
				sheet.WriteString(`<c r="` + ref + `" t="s"><v>` + strconv.Itoa(n) + `</v></c>`)
				n++
			case numErr == nil:
				sheet.WriteString(`<c r="` + ref + `"><v>` + v + `</v></c>`)
			default:
				sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + esc(v) + `</t></is></c>`)
			}
		}
		sheet.WriteString(`</row>`)
	}
	ss.WriteString(`</sst>`)
	sheet.WriteString(`</sheetData></worksheet>`)
	put("xl/sharedStrings.xml", ss.String())
	put("xl/worksheets/data.xml", sheet.String())
	z.Close()
	return buf.Bytes()
}

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}
