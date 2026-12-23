package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// predioComProblemas: no anexo, um disco que vai falhar com a bateria gasta e uma anotação, um que cai e demora,
// e um em ordem; na sede, um em ordem; e um sem prédio, com uma anotação.
func predioComProblemas(t *testing.T, st *store.Memory) {
	t.Helper()
	ctx, agora, ruim := t.Context(), time.Now().UTC(), true
	for id, nome := range map[string]string{"v-1": "SALA-900001", "v-2": "SALA-900002", "v-3": "SALA-900003", "v-4": "SALA-900004", "v-5": "AVULSO"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO <I>", Room: "SALA 20"}, {Tombo: "900002", Building: "ANEXO <I>", Room: "SALA 10"}, {Tombo: "900003", Building: "ANEXO <I>", Room: "SALA 1"}, {Tombo: "900004", Building: "SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 1, MachineID: "v-1", ReceivedAt: agora, Data: protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "Disco <X>", Failing: &ruim, Kind: "SSD"}}, Battery: &protocol.DiagBattery{Health: 38}}})
	_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 2, MachineID: "v-2", ReceivedAt: agora, Data: protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "Y", Kind: "HDD"}}, Battery: &protocol.DiagBattery{Health: 90}}})
	_ = st.SaveExperience(ctx, store.MachineExperience{MachineID: "v-2", SeenAt: agora, Data: protocol.Experience{CollectedAt: agora, Boot: &protocol.DiagBoot{Typical: 420}, Crashes: []protocol.DiagCrash{{Kind: protocol.DiagCrashHeat, Count: 2, Last: agora}}}})
	for id, texto := range map[string]string{"v-1": "Placa de rede\nfalha <às vezes>", "v-5": "sem etiqueta"} {
		if _, ok, err := st.AddMachineNote(ctx, store.MachineNote{MachineID: id, At: agora, By: "bia.lima", Text: texto, Pinned: true}); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
}

func TestVisitaAoPredio(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	predioComProblemas(t, st)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		b := r.Body.String()
		return b[strings.Index(b, `<main`):]
	}
	b := ver("/painel/visita")
	anexo := "/painel/visita?" + url.Values{"predio": {"ANEXO <I>"}}.Encode()
	for _, s := range []string{`<a href="` + strings.ReplaceAll(anexo, "+", "&#43;") + `">Anexo &lt;i&gt;</a></td><td class="num">2</td><td class="num"><b class="nivel-erro">2</b></td><td class="num">3</td>`, "Sem prédio no patrimônio"} {
		if !strings.Contains(b, s) {
			t.Errorf("os prédios: falta %q em\n%s", s, b)
		}
	}
	if strings.Contains(b, "Sede") {
		t.Error("o prédio em ordem não aparece")
	}
	b = ver(anexo)
	i := 0
	for _, s := range []string{"2 de 3 computadores precisam de alguém", "<b>2</b> com urgência", "Leve:</b> um disco, para trocar o que vai falhar; um SSD, no lugar do disco mecânico; uma bateria de notebook; ar comprimido.",
		"Sala 10", "SALA-900002", "Desligou por calor, 2 vezes em 7 dias", "Limpe a ventoinha", "Demora 7 min para ligar", "O disco é mecânico: leve um SSD.",
		"Sala 20", "SALA-900001", "tombo 900001", "O disco avisa que vai falhar: Disco &lt;X&gt;", "Copie os dados e troque o disco.", "Bateria gasta: segura 38%", "Anotação: Placa de rede falha &lt;às vezes&gt;"} {
		n := strings.Index(b[i:], s)
		if n < 0 {
			t.Fatalf("falta %q, nesta ordem, em\n%s", s, b)
		}
		i += n
	}
	if strings.Contains(b, "SALA-900003") {
		t.Error("o que está em ordem fica de fora")
	}
	if b := ver("/painel/visita?predio=SEDE"); !strings.Contains(b, "O único computador daqui não precisa de visita.") {
		t.Errorf("prédio em ordem:\n%s", b)
	}
	if b := ver("/painel/visita?predio=-"); !strings.Contains(b, "AVULSO") {
		t.Error("sem prédio")
	}
	if r := pagina(h, "GET", "/painel/visita?predio=Inventado", sessaoN1, nil); r.Code != http.StatusNotFound {
		t.Errorf("prédio que não existe: %d", r.Code)
	}
	if r := pagina(h, "GET", "/painel/visita", sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if b := pagina(h, "GET", "/painel/parque", sessaoTeste, nil).Body.String(); strings.Contains(b, "/painel/visita") {
		t.Error("a leitura não vê o item do menu")
	}
}

// A rede que cai e o cabo ruim também são motivo de visita; a queda de um diagnóstico velho, não.
func TestVisitaPelaRede(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx, agora := t.Context(), time.Now().UTC()
	var tombos []store.AssetLocation
	for i, d := range []struct {
		ha   int // dias
		rede protocol.DiagNetwork
	}{{0, protocol.DiagNetwork{LinkMbps: 1000, Drops: &protocol.DiagDrops{Count: 5}}}, {20, protocol.DiagNetwork{Drops: &protocol.DiagDrops{Count: 5}}}, {20, protocol.DiagNetwork{LinkMbps: 10}}, {0, protocol.DiagNetwork{LinkMbps: 100, Drops: &protocol.DiagDrops{Count: 2}}}} {
		id, tombo := fmt.Sprint("r-", i), fmt.Sprintf("90001%d", i)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Hostname: "SALA-" + tombo}}); err != nil {
			t.Fatal(err)
		}
		tombos = append(tombos, store.AssetLocation{Tombo: tombo, Building: "ANEXO", Room: fmt.Sprint("SALA ", i)})
		_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: int64(i + 1), MachineID: id, ReceivedAt: agora.AddDate(0, 0, -d.ha), Data: protocol.Diagnosis{Network: &d.rede}})
	}
	if err := st.ReplaceAssetLocations(ctx, tombos, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	b := pagina(h, "GET", "/painel/visita?predio=ANEXO", sessaoN1, nil).Body.String()
	for _, s := range []string{"2 de 4 computadores precisam de alguém", "Leve:</b> 2 cabos de rede.", "SALA-900010", "A rede caiu e voltou 5 vezes em 7 dias", "SALA-900012", "Cabo de rede a 10 Mbps", "Teste outra tomada e outra porta do switch."} {
		if !strings.Contains(b, s) {
			t.Errorf("falta %q", s)
		}
	}
	for _, s := range []string{"SALA-900011", "SALA-900013"} {
		if strings.Contains(b, s) {
			t.Errorf("sobra %q", s)
		}
	}
}

func TestVisitaNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	r := novoRobo(t)
	predioComProblemas(t, r.st)
	if s := tgTexto(r.diz(t, "/visita")); !strings.Contains(s, "• Anexo <i>: 2, 2 com urgência") || !strings.Contains(s, "• Sem prédio no patrimônio: 1") {
		t.Errorf("todos:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/visita ANÉXO")); !strings.Contains(s, "🧰 Anexo <i>: 2 de 3 precisam de visita") || !strings.Contains(s, "🎒 Leve: um disco") || !strings.Contains(s, "SALA-900002 · Sala 10") || !strings.Contains(s, "🔴 Desligou por calor") {
		t.Errorf("um:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/visita <sede>")); !strings.Contains(s, "Nenhum prédio com “<sede>” precisa de visita") {
		t.Errorf("em ordem:\n%s", s)
	}
}
