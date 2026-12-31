package export

import (
	"archive/zip"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Sheet é uma tabela que sai igual em CSV e em Excel. A célula é string, int, time.Time (já na hora local de quem lê; zero sai vazia) ou nil.
type Sheet struct {
	Name   string // a aba; o Excel aceita 31 letras e recusa []:*?/\
	Header []string
	Rows   [][]any
}

const (
	xlsxMaxCell = 32767   // letras numa célula
	xlsxMaxRows = 1048576 // linhas numa aba, com o cabeçalho
	xmlHead     = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	nsMain      = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	nsRel       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	typeBase    = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	sheetTime   = "2006-01-02 15:04"
)

// SheetCSV escreve a tabela com o mesmo BOM, separador e proteção contra fórmulas das outras exportações.
func SheetCSV(w io.Writer, s Sheet) error {
	cw, err := newWriter(w)
	if err != nil {
		return err
	}
	if err := writeRow(cw, append([]string(nil), s.Header...)...); err != nil {
		return err
	}
	for _, r := range s.Rows {
		if err := csvRow(cw, r); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func csvRow(cw *csv.Writer, r []any) error {
	fields := make([]string, len(r))
	for i, c := range r {
		switch v := c.(type) {
		case nil:
		case string:
			fields[i] = v
		case int:
			fields[i] = strconv.Itoa(v)
		case time.Time:
			if !v.IsZero() {
				fields[i] = v.Format(sheetTime)
			}
		default:
			return fmt.Errorf("célula %T", c)
		}
	}
	return writeRow(cw, fields...)
}

// Workbook escreve um .xlsx com uma aba por tabela: cabeçalho em destaque e parado no topo, filtro em cada coluna, número como número e data como data. O texto
// vai como texto da própria célula, que o Excel nunca calcula: um nome de computador que comece com "=" não vira fórmula.
func Workbook(w io.Writer, sheets []Sheet) error {
	if len(sheets) == 0 {
		return fmt.Errorf("planilha sem aba")
	}
	z := zip.NewWriter(w)
	part := func(name, body string) error {
		f, err := z.Create(name)
		if err == nil {
			_, err = io.WriteString(f, xmlHead+body)
		}
		return err
	}
	var types, list, rels, names strings.Builder
	used := map[string]bool{}
	for i, s := range sheets {
		n := i + 1
		name := sheetName(s.Name, used)
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="%sworksheet+xml"/>`, n, typeBase)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escape(name), n, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, n, nsRel, n)
		if len(s.Header) > 0 {
			fmt.Fprintf(&names, `<definedName name="_xlnm._FilterDatabase" localSheetId="%d" hidden="1">'%s'!$A$1:$%s$%d</definedName>`,
				i, escape(strings.ReplaceAll(name, "'", "''")), column(len(s.Header)-1), len(s.Rows)+1)
		}
	}
	if names.Len() > 0 {
		list.WriteString(`</sheets><definedNames>` + names.String() + `</definedNames>`)
	} else {
		list.WriteString(`</sheets>`)
	}
	for _, p := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="` + typeBase + `sheet.main+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="` + typeBase + `styles+xml"/>` + types.String() + `</Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + nsRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + nsMain + `" xmlns:r="` + nsRel + `"><sheets>` + list.String() + `</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() +
			`<Relationship Id="rId` + strconv.Itoa(len(sheets)+1) + `" Type="` + nsRel + `/styles" Target="styles.xml"/></Relationships>`},
		// Estilos: 0 comum, 1 cabeçalho, 2 data e hora.
		{"xl/styles.xml", `<styleSheet xmlns="` + nsMain + `"><numFmts count="1"><numFmt numFmtId="164" formatCode="dd/mm/yyyy\ hh:mm"/></numFmts>` +
			`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font></fonts>` +
			`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF1F3A5F"/><bgColor indexed="64"/></patternFill></fill></fills>` +
			`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
			`<cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/>` +
			`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
	} {
		if err := part(p[0], p[1]); err != nil {
			return err
		}
	}
	for i, s := range sheets {
		body, err := sheetXML(s)
		if err != nil {
			return fmt.Errorf("aba %q: %w", s.Name, err)
		}
		if err := part(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), body); err != nil {
			return err
		}
	}
	return z.Close()
}

func sheetXML(s Sheet) (string, error) {
	if len(s.Rows) >= xlsxMaxRows {
		return "", fmt.Errorf("%d linhas não cabem", len(s.Rows))
	}
	width := make([]int, len(s.Header))
	var rows strings.Builder
	line := func(n int, cells []any, style string) error {
		fmt.Fprintf(&rows, `<row r="%d">`, n)
		for i, c := range cells {
			ref, size := column(i)+strconv.Itoa(n), 0
			switch v := c.(type) {
			case nil:
			case string:
				if v == "" {
					break
				}
				v = clip(v)
				size = utf8.RuneCountInString(v)
				rows.WriteString(`<c r="` + ref + `"` + style + ` t="inlineStr"><is><t xml:space="preserve">` + escape(v) + `</t></is></c>`)
			case int:
				size = len(strconv.Itoa(v))
				rows.WriteString(`<c r="` + ref + `"><v>` + strconv.Itoa(v) + `</v></c>`)
			case time.Time:
				if !v.IsZero() {
					size = len(sheetTime)
					rows.WriteString(`<c r="` + ref + `" s="2"><v>` + strconv.FormatFloat(serial(v), 'f', 6, 64) + `</v></c>`)
				}
			default:
				return fmt.Errorf("célula %T", c)
			}
			if i < len(width) {
				width[i] = max(width[i], size)
			}
		}
		rows.WriteString(`</row>`)
		return nil
	}
	head := make([]any, len(s.Header))
	for i, h := range s.Header {
		head[i] = h
	}
	if err := line(1, head, ` s="1"`); err != nil {
		return "", err
	}
	for i, r := range s.Rows {
		if err := line(i+2, r, ""); err != nil {
			return "", err
		}
	}
	var out strings.Builder
	out.WriteString(`<worksheet xmlns="` + nsMain + `"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	if len(width) > 0 {
		out.WriteString(`<cols>`)
		for i, n := range width {
			fmt.Fprintf(&out, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, min(max(n, 8), 60)+4) // 4: o botão do filtro
		}
		out.WriteString(`</cols>`)
	}
	out.WriteString(`<sheetData>` + rows.String() + `</sheetData>`)
	if len(s.Header) > 0 {
		fmt.Fprintf(&out, `<autoFilter ref="A1:%s%d"/>`, column(len(s.Header)-1), len(s.Rows)+1)
	}
	out.WriteString(`</worksheet>`)
	return out.String(), nil
}

// serial: a data como o Excel a guarda, dias desde 30/12/1899, na hora que o relógio de v mostra.
func serial(v time.Time) float64 {
	wall := time.Date(v.Year(), v.Month(), v.Day(), v.Hour(), v.Minute(), v.Second(), 0, time.UTC)
	return wall.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Seconds() / 86400
}

// column: 0 é A, 25 é Z, 26 é AA.
func column(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func clip(s string) string {
	if len(s) <= xlsxMaxCell {
		return s
	}
	n := 0
	for i, c := range s { // o Excel conta em UTF-16
		if n++; c > 0xFFFF {
			n++
		}
		if n > xlsxMaxCell {
			return s[:i]
		}
	}
	return s
}

// escape troca o que o XML não aceita, os caracteres de controle inclusive.
func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // strings.Builder não falha
	return b.String()
}

func sheetName(s string, used map[string]bool) string {
	s = strings.Trim(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`[]:*?/\`, r) {
			return ' '
		}
		return r
	}, s), " '")
	if s == "" {
		s = "Planilha"
	}
	cut := func(n int) string {
		if r := []rune(s); len(r) > n {
			return strings.TrimRight(string(r[:n]), " '")
		}
		return s
	}
	name := cut(31)
	for i := 2; used[strings.ToLower(name)]; i++ {
		name = cut(26) + fmt.Sprintf(" (%d)", i)
	}
	used[strings.ToLower(name)] = true
	return name
}
