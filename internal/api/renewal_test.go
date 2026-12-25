package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestQualTrocarPrimeiro(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx, agora := t.Context(), time.Now().UTC()
	const velho, novo = "Intel(R) Core(TM) i5-6500 CPU @ 3.20GHz", "12th Gen Intel(R) Core(TM) i5-12400"
	for _, m := range []struct {
		id, nome, sistema, cpu, fabricante, modelo, chassi string
		memoria                                            uint64
	}{
		{"r-1", "SALA-900001", "Windows 10 Pro", velho, "Exemplo", "Modelo <A>", "3", 8 << 30},
		{"r-2", "SALA-900002", "Windows 10 Pro", velho, "Exemplo", "Modelo B", "3", 8 << 30},
		{"r-3", "SALA-900003", "Windows 11 Pro", novo, "Exemplo", "Modelo C", "10", 4 << 30},
		{"r-4", "SALA-900004", "Windows 11 Pro", novo, "Exemplo", "Modelo C", "10", 16 << 30},
		{"r-5", "VIRTUAL", "Windows 10 Pro", velho, "QEMU", "Standard PC", "3", 2 << 30},
		{"r-7", "SUMIDO", "Windows 10 Pro", velho, "Exemplo", "Modelo B", "3", 8 << 30},
		{"r-6", "SRV", "Windows Server 2019 Standard", velho, "Exemplo", "Torre", "3", 2 << 30},
	} {
		if _, err := st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id, OS: protocol.OSInfo{Family: "windows", Name: m.sistema, Hostname: m.nome}, Hardware: &protocol.Hardware{Manufacturer: m.fabricante, Model: m.modelo, ChassisType: m.chassi, CPUModel: m.cpu, MemoryBytes: m.memoria}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO <I>", Room: "SALA 20"}, {Tombo: "900002", Building: "SEDE"}, {Tombo: "900003", Building: "SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	// O segundo, igual ao primeiro, também cai e tem o disco mecânico: vem antes. A queda de energia avulsa não conta.
	_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 1, MachineID: "r-2", ReceivedAt: agora, Data: protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "Y", Kind: "HDD"}}}})
	_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 2, MachineID: "r-3", ReceivedAt: agora, Data: protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "Z", Kind: "NVMe"}}, Battery: &protocol.DiagBattery{Health: 30}}})
	_ = st.SaveExperience(ctx, store.MachineExperience{MachineID: "r-2", SeenAt: agora, Data: protocol.Experience{CollectedAt: agora, Crashes: []protocol.DiagCrash{{Kind: protocol.DiagCrashSystem, Count: 2, Last: agora}, {Kind: protocol.DiagCrashPower, Count: 1, Last: agora}}}})

	if _, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: "r-7", Kind: "roubado", OpenedAt: agora, OpenedBy: "ana"}); !ok || err != nil {
		t.Fatal(ok, err)
	}

	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil) // a leitura também vê: não há nome de pessoa
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		b := r.Body.String()
		return b[strings.Index(b, "<main"):]
	}
	b := ver("/painel/renovacao")
	i := 0
	for _, s := range []string{`Trocar</span><span class="kpi-val nivel-erro">2<`, `Uma peça resolve</span><span class="kpi-val nivel-atencao">1<`, `Manter</span><span class="kpi-val nivel-ok">1<`, "Para comprar:</b> 2 computadores; 1 pente de memória; 1 bateria de notebook.",
		`<option value="ANEXO &lt;I&gt;">Anexo &lt;i&gt; (1 a trocar)</option>`, "SALA-900002", "Não aceita o Windows 11, e o Windows 10 não recebe", "Caiu 2 vezes em 7 dias", "O disco é mecânico", "SALA-900001", "tombo 900001", "Modelo &lt;A&gt;", "Sala 20"} {
		n := strings.Index(b[i:], s)
		if n < 0 {
			t.Fatalf("falta %q, nesta ordem, em\n%s", s, b)
		}
		i += n
	}
	for _, s := range []string{"VIRTUAL", "SRV", "SUMIDO", "SALA-900003"} {
		if strings.Contains(b, s) {
			t.Errorf("sobra %q", s)
		}
	}
	if b := ver("/painel/renovacao?ver=melhorar&predio=SEDE"); !strings.Contains(b, "Qual trocar primeiro: Sede") || !strings.Contains(b, "Comprar: memória, bateria") || !strings.Contains(b, "A bateria segura 30%") || !strings.Contains(b, "Para comprar:</b> 1 computador; 1 pente") {
		t.Errorf("na sede:\n%s", b)
	}
	if b := ver("/painel/renovacao?ver=inventado"); !strings.Contains(b, "SALA-900002") {
		t.Error("a situação que não existe volta para a primeira")
	}
	if r := pagina(h, "GET", "/painel/renovacao?predio=Inventado", sessaoTeste, nil); r.Code != http.StatusNotFound {
		t.Errorf("prédio que não existe: %d", r.Code)
	}
	r := pagina(h, "GET", "/painel/renovacao.csv?"+url.Values{"predio": {"ANEXO <I>"}}.Encode(), sessaoTeste, nil)
	if csv := r.Body.String(); r.Code != http.StatusOK || strings.Count(strings.TrimSpace(csv), "\n") != 1 || !strings.Contains(csv, "SALA-900001") || !strings.Contains(csv, "2015") {
		t.Errorf("planilha: %d %s", r.Code, csv)
	}
}

func TestRenovacaoSemComputadores(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	if r := pagina(h, "GET", "/painel/renovacao", sessaoTeste, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Qual trocar primeiro") {
		t.Errorf("%d", r.Code)
	}
}
