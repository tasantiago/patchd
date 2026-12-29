package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TestCertificadosDoSecureBoot (docs/bios-certificados.md): cada computador na situação dele, por modelo, com a planilha e a linha na aba BIOS.
func TestCertificadosDoSecureBoot(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	k := 0
	const comPagina = "60ef97e4-0001"
	poe := func(nome, modelo string, fw *protocol.Firmware, id ...string) {
		t.Helper()
		k++
		m := n.registraComo(st, fmt.Sprintf("a1b2c3d4-0000-4000-8000-%012d", k), fmt.Sprintf("3f2504e0-4f89-41d3-9a0c-0305e82c%04x", 0x3000+k), fmt.Sprintf("BRJ%05d", 7000+k), nome)
		if len(id) > 0 {
			m.id = id[0]
		}
		if _, err := st.SaveInventory(t.Context(), m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: fmt.Sprint("c", k), OS: protocol.OSInfo{Family: "windows", Hostname: nome},
			Hardware: &protocol.Hardware{Manufacturer: "HP", Model: modelo, Sources: []string{}, Firmware: fw}}); err != nil {
			t.Fatal(err)
		}
	}
	fw := func(on bool, certs, erro string) *protocol.Firmware {
		return &protocol.Firmware{Mode: protocol.FirmwareUEFI, SecureBoot: &on, SecureBootCerts: certs, SecureBootCertsError: erro}
	}
	const g5, g8 = "HP ProDesk 600 G5", "HP EliteBook 840 G8"
	poe("PC-1", g5, fw(true, "2011", "0x80070013"), comPagina)
	poe("PC-2", g5, fw(true, "2011", ""))
	poe("PC-3", g5, fw(true, "andamento", ""))
	poe("PC-4", g8, fw(true, "2023", ""))
	poe("PC-5", g8, fw(false, "2011", ""))
	poe("PC-6", g8, &protocol.Firmware{Mode: protocol.FirmwareLegacy})
	poe("PC-7", g8, nil)
	poe("PC-8", "", fw(true, "2023", ""))
	poe("VM-1", "Virtual Machine", fw(true, "2011", ""))
	const pg = "/painel/bios/certificados"
	ver := func(p string) string {
		t.Helper()
		r := pagina(h, "GET", p, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, r.Code)
		}
		return r.Body.String()
	}
	b := ver(pg)
	for rotulo, quer := range map[string]string{"A troca falhou": "1", "Só os de 2011": "1", "A caminho": "1", "Com os de 2023": "2", "Secure Boot desligado": "2", "Não se sabe": "1"} {
		_, x, _ := strings.Cut(b, `<span class="kpi-rot">`+rotulo+`</span>`)
		_, x, _ = strings.Cut(x, `">`)
		if x, _, _ = strings.Cut(x, "<"); x != quer {
			t.Errorf("%s: %q, quero %s", rotulo, x, quer)
		}
	}
	if strings.Contains(b, "Virtual Machine") || strings.Index(b, g5) > strings.Index(b, g8) || !strings.Contains(b, "Modelo não informado") {
		t.Error("os modelos: o que tem mais a resolver vem antes, sem as máquinas virtuais")
	}
	if b = ver(pg + "?ver=erro"); !strings.Contains(b, "PC-1") || !strings.Contains(b, "erro 0x80070013") || strings.Contains(b, "PC-2") {
		t.Error("o filtro")
	}
	if b = ver(pg + "?modelo=hp+elitebook+840+g8"); !strings.Contains(b, "PC-4") || !strings.Contains(b, "PC-7") || strings.Contains(b, "PC-1<") {
		t.Error("a página do modelo")
	}
	if b = ver(pg + ".csv?ver=antigos"); strings.Count(b, "\n") != 2 || !strings.Contains(b, "PC-2") {
		t.Errorf("a planilha: %s", b)
	}
	if r := pagina(h, "GET", pg+"?modelo=nenhum", sessaoTeste, nil); r.Code != http.StatusNotFound {
		t.Errorf("modelo que não existe: %d", r.Code)
	}
	if b = ver("/painel/maquinas/" + comPagina + "?aba=bios"); !strings.Contains(b, "Certificados do Secure Boot") || !strings.Contains(b, "o Windows anotou o erro 0x80070013") {
		t.Error("a aba BIOS")
	}
}
