package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

func partes(t *testing.T, b []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		c, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		for d := xml.NewDecoder(bytes.NewReader(c)); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
		out[f.Name] = string(c)
	}
	return out
}

func TestPlanilhaExcel(t *testing.T) {
	quando := time.Date(2026, 12, 31, 10, 41, 0, 0, time.FixedZone("-04", -4*3600))
	folhas := []Sheet{
		{Name: "Agente sem contato", Header: []string{"Computador", "Dias", "Visto em", "Obs"}, Rows: [][]any{
			{"=HYPERLINK(\"http://x\")", 5, quando, "a & b <c>\x01\n"}, {"PC-02", 0, time.Time{}, nil}}},
		{Name: `agente/SEM:contato`, Header: []string{"A"}},
		{Name: "Agente sem contato"},
		{Name: strings.Repeat("ç", 40), Header: make([]string, 28)},
	}
	var b bytes.Buffer
	if err := Workbook(&b, folhas); err != nil {
		t.Fatal(err)
	}
	p := partes(t, b.Bytes())
	s := p["xl/worksheets/sheet1.xml"]
	for _, quer := range []string{`<c r="A2" t="inlineStr"><is><t xml:space="preserve">=HYPERLINK(`, `<c r="B2"><v>5</v></c>`, `<c r="C2" s="2"><v>46387.445139</v></c>`, "a &amp; b &lt;c&gt;", `<c r="B3"><v>0</v></c>`,
		`<autoFilter ref="A1:D3"/>`, `state="frozen"`, `<c r="A1" s="1" t="inlineStr">`} {
		if !strings.Contains(s, quer) {
			t.Errorf("faltou %s em %s", quer, s)
		}
	}
	if strings.Contains(s, "<f>") || strings.Contains(s, `r="C3"`) || strings.Contains(s, `r="D3"`) || strings.ContainsRune(s, 1) {
		t.Error(s)
	}
	for _, quer := range []string{`name="Agente sem contato"`, `name="agente SEM contato (2)"`, `name="Agente sem contato (3)"`, `name="` + strings.Repeat("ç", 31) + `"`, `$A$1:$AB$1`} {
		if !strings.Contains(p["xl/workbook.xml"], quer) {
			t.Errorf("faltou %s em %s", quer, p["xl/workbook.xml"])
		}
	}
	b.Reset()
	if err := SheetCSV(&b, folhas[0]); err != nil {
		t.Fatal(err)
	}
	if l := le(t, b.Bytes()); len(l) != 3 || !strings.HasPrefix(l[1][0], "'=HYPERLINK") || l[1][1] != "5" || l[1][2] != "2026-12-31 10:41" || l[2][2] != "" {
		t.Errorf("%q", l)
	}
	ruim := []Sheet{{Name: "x", Header: []string{"a"}, Rows: [][]any{{1.5}}}}
	if Workbook(io.Discard, ruim) == nil || SheetCSV(io.Discard, ruim[0]) == nil || Workbook(io.Discard, nil) == nil {
		t.Error("uma célula de outro tipo, ou nenhuma aba, tem que ser erro")
	}
	if c := clip(strings.Repeat("é", 40000)); len(c) != 2*xlsxMaxCell {
		t.Error(len(c))
	}
}
