package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// docs/bios-versoes.md: cada computador comparado com os iguais; a mínima é escolhida entre as versões que o parque mostra, e quem está abaixo aparece.
func TestVersoesDaBIOS(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	k := 0
	const velho = "60ef97e4-0001" // a que tem página no ambiente de teste
	poe := func(nome, fab, modelo, versao, data string, id ...string) {
		t.Helper()
		k++
		m := n.registraComo(st, fmt.Sprintf("a1b2c3d4-0000-4000-8000-%012d", k), fmt.Sprintf("3f2504e0-4f89-41d3-9a0c-0305e82c%04x", 0x3000+k), fmt.Sprintf("BRJ%05d", 7000+k), nome)
		if len(id) > 0 {
			m.id = id[0]
		}
		if _, err := st.SaveInventory(t.Context(), m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: fmt.Sprint("v", k), OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: nome},
			Hardware: &protocol.Hardware{Manufacturer: fab, Model: modelo, BIOSVersion: versao, BIOSDate: data, Sources: []string{}, Firmware: &protocol.Firmware{Mode: protocol.FirmwareUEFI}}}); err != nil {
			t.Fatal(err)
		}
	}
	poe("PC-041201", "HP", "HP ProDesk 600 G5", "R07 Ver. 02.09.00", "20210310000000.000000+000", velho)
	poe("PC-041202", "Hewlett-Packard", "HP ProDesk 600 G5", "R07 Ver. 02.15.01", "20230502000000.000000+000")
	poe("PC-041203", "HP", "HP ProDesk 600 G5", "R07 Ver. 02.19.00", "20250801000000.000000+000")
	poe("PC-041204", "HP", "HP ProDesk 600 G5", "", "")
	poe("PC-041205", "Dell Inc.", "OptiPlex <7090>", "1.21.0", "20250601000000.000000+000")
	poe("VM-1", "QEMU", "Standard PC", "1.16", "20140401000000.000000+000")
	const pg = "/painel/bios/versoes"
	const hp = pg + "?modelo=hp+prodesk+600+g5"
	ver := func(p, s string) string {
		t.Helper()
		r := pagina(h, "GET", p, s, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, r.Code)
		}
		return r.Body.String()
	}
	kpi := func(b, rotulo string) string {
		_, b, _ = strings.Cut(b, `<span class="kpi-rot">`+rotulo+`</span>`)
		_, b, _ = strings.Cut(b, `">`)
		x, _, _ := strings.Cut(b, "<")
		return x
	}

	b := ver(pg, sessaoTeste)
	if kpi(b, "Atrasados") != "2" || kpi(b, "Em dia") != "2" || kpi(b, "Sem comparar") != "1" || kpi(b, "Abaixo da mínima") != "0" {
		t.Errorf("os números: %q %q %q %q", kpi(b, "Atrasados"), kpi(b, "Em dia"), kpi(b, "Sem comparar"), kpi(b, "Abaixo da mínima"))
	}
	if strings.Contains(b, "QEMU") || strings.Contains(b, "<7090>") || !strings.Contains(b, "Dell OptiPlex &lt;7090&gt;") || strings.Count(b, "HP ProDesk 600 G5</b>") != 1 {
		t.Error("máquina virtual na lista, nome sem escape, ou o mesmo modelo duas vezes")
	}
	if strings.Index(b, "HP ProDesk") > strings.Index(b, "Dell OptiPlex") {
		t.Error("quem tem o que resolver vem antes")
	}
	b = ver(hp, sessaoTeste)
	if !strings.Contains(b, "a mais nova do parque") || !strings.Contains(b, "10/03/2021") || strings.Contains(b, `name="versao"`) {
		t.Error("a página do modelo, para quem só lê")
	}
	if i, j := strings.Index(b, "PC-041201"), strings.Index(b, "PC-041203"); i < 0 || j < i {
		t.Error("o mais antigo vem antes")
	}
	if r := pagina(h, "GET", pg+"?modelo=inventado", sessaoTeste, nil); r.Code != http.StatusNotFound {
		t.Errorf("modelo inventado: %d", r.Code)
	}

	// A mínima.
	muda := func(s, versao string) (int, string) {
		c, loc, _ := n.manda(s, pg+"/minima", url.Values{"modelo": {"hp prodesk 600 g5"}, "versao": {versao}})
		return c, loc
	}
	if c, _ := muda(sessaoTeste, "R07 Ver. 02.15.01"); c != http.StatusForbidden {
		t.Errorf("a leitura mudou a mínima: %d", c)
	}
	if _, loc := muda(sessaoAdmin, "R07 Ver. 99.99.99"); !strings.HasSuffix(loc, "&erro=versao") {
		t.Errorf("versão que ninguém tem: %s", loc)
	}
	if _, loc := muda(sessaoAdmin, "R07 Ver. 02.15.01"); !strings.HasSuffix(loc, "&minima=definida") {
		t.Fatalf("definir: %s", loc)
	}
	if l, _ := st.BIOSMinimums(t.Context()); len(l) != 1 || !l[0].Released.Equal(time.Date(2023, 5, 2, 0, 0, 0, 0, time.UTC)) || l[0].Name != "HP ProDesk 600 G5" {
		t.Errorf("gravada: %+v", l)
	}
	b = ver(pg+"?ver=abaixo", sessaoTeste)
	if kpi(b, "Abaixo da mínima") != "1" || kpi(b, "Atrasados") != "1" || !strings.Contains(b, "PC-041201") || strings.Contains(b, "PC-041202") {
		t.Error("abaixo da mínima")
	}
	if b = ver(hp, sessaoAdmin); !strings.Contains(b, `<option value="R07 Ver. 02.15.01" selected>`) || !strings.Contains(b, "abaixo da mínima") {
		t.Error("a mínima na página do modelo")
	}
	r := pagina(h, "GET", pg+".csv?modelo=hp+prodesk+600+g5&ver=abaixo", sessaoTeste, nil)
	if c := r.Body.String(); strings.Count(strings.TrimSpace(c), "\n") != 1 || !strings.Contains(c, "PC-041201") || !strings.Contains(c, "R07 Ver. 02.09.00") {
		t.Errorf("a planilha: %q", c)
	}
	// Na aba BIOS da máquina.
	if b = ver("/painel/maquinas/"+velho+"?aba=bios", sessaoTeste); !strings.Contains(b, "abaixo da mínima, R07 Ver. 02.15.01") || !strings.Contains(b, `href="`+strings.ReplaceAll(hp, "+", "&#43;")+`"`) {
		t.Error("a aba BIOS de quem está abaixo")
	}
	if ev, _ := st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.minima.definir", Limit: 5}); len(ev) != 1 {
		t.Errorf("trilha: %+v", ev)
	}
	poe("PC-041201", "HP", "HP ProDesk 600 G5", "R07 Ver. 02.19.00", "20250801000000.000000+000", velho) // atualizada
	if b = ver("/painel/maquinas/"+velho+"?aba=bios", sessaoTeste); !strings.Contains(b, "a mais nova entre 4 iguais") || !strings.Contains(b, "conforme a mínima") {
		t.Error("a aba BIOS de quem está em dia")
	}
	if _, loc := muda(sessaoAdmin, ""); !strings.HasSuffix(loc, "&minima=retirada") {
		t.Errorf("retirar: %s", loc)
	}
	if b = ver(pg, sessaoTeste); kpi(b, "Abaixo da mínima") != "0" {
		t.Error("retirada, e ainda cobra")
	}
}
