package api_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A página de alertas lia os mais recentes e só depois filtrava pela medida: com
// "todos" (os fechados de 90 dias) e 500 alertas de CPU mais novos, o filtro "disco" não
// mostrava o alerta de disco mais antigo, que existe.
func TestAlertasFiltroPelaMedidaAntesDoLimite(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: protocol.MinPolicyMins}
	at := time.Now().UTC().Add(-60 * 24 * time.Hour).Truncate(time.Minute)
	var lote []protocol.PerfSample
	add := func(cpu, disk float64) {
		lote = append(lote, protocol.PerfSample{At: at, CPU: cpu, Mem: 1, Disks: map[string]float64{"D:": disk}})
		at = at.Add(time.Minute)
	}
	add(1, 5) // um alerta de disco, o mais antigo, que abre e fecha
	add(1, 5)
	add(1, 50)
	add(1, 50)
	for i := 0; i < 2001; i++ { // 2001 alertas de CPU depois dele
		add(99, 50)
		add(99, 50)
		add(1, 50)
		add(1, 50)
	}
	if _, err := st.SavePerf(ctx, "maq-1", lote, pol, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	b := pagina(h, "GET", "/painel/alertas?estado=todos&medida=disk", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Disco D:") {
		t.Error("o alerta de disco sumiu do filtro (os 2000 mais recentes eram de CPU)")
	}
}

// Com mais de 2000 alertas no histórico, a lista é dos 2000 mais recentes e avisa (antes
// parecia o histórico inteiro).
func TestAlertasAvisaQuandoPassaDoTeto(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: protocol.MinPolicyMins}
	at := time.Now().UTC().Add(-60 * 24 * time.Hour).Truncate(time.Minute)
	var lote []protocol.PerfSample
	for i := 0; i < 2001; i++ {
		for _, cpu := range []float64{99, 99, 1, 1} {
			lote = append(lote, protocol.PerfSample{At: at, CPU: cpu, Mem: 1})
			at = at.Add(time.Minute)
		}
	}
	if _, err := st.SavePerf(ctx, "maq-1", lote, pol, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", "/painel/alertas?estado=todos", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Aqui estão os 2000 mais recentes; há mais") {
		t.Error("a lista com 2001 alertas não avisa que mostra só os 2000 mais recentes")
	}
	if b := pagina(h, "GET", "/painel/alertas", sessaoAdmin, nil).Body.String(); strings.Contains(b, "há mais") {
		t.Error("sem alertas abertos, avisou do teto")
	}
}

// Centenas de alertas abertos: cinquenta por página, a busca pelo nome ou pelo lugar, e quem reconhece um volta para onde estava. O "todos" do lote é o do filtro, e
// não o do parque: quem buscou um prédio não fecha os dos outros.
func TestAlertasPaginasBuscaEVoltarAoLugar(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: protocol.MinPolicyMins}
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	disks := func(n int) map[string]float64 {
		m := map[string]float64{}
		for i := range n {
			m[fmt.Sprintf("/dados/%03d", i)] = 5
		}
		return m
	}
	for i := range pol.Minutes {
		if _, err := st.SavePerf(ctx, "maq-1", []protocol.PerfSample{{At: at.Add(time.Duration(i) * time.Minute), CPU: 1, Mem: 1, Disks: disks(120)}}, pol, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	open, err := st.PerfAlerts(ctx, store.PerfAlertFilter{OpenOnly: true, Limit: 1000})
	if err != nil || len(open) < 101 {
		t.Fatalf("%d alertas abertos (%v): o teste precisa de três páginas", len(open), err)
	}
	get := func(path string) string { return pagina(h, "GET", path, sessaoAdmin, nil).Body.String() }
	b := get("/painel/alertas")
	if n := strings.Count(b, `name="alerta" value=`); n < 50 || strings.Count(b, `form="alertas-lote"`) != 50 {
		t.Errorf("a primeira página tem %d linhas, e não 50", strings.Count(b, `form="alertas-lote"`))
	}
	if !strings.Contains(b, fmt.Sprintf("1 a 50 de %d", len(open))) || !strings.Contains(b, fmt.Sprintf("todos os %d abertos", len(open))) || !strings.Contains(b, `href="/painel/alertas?pagina=2"`) {
		t.Error("a primeira página não diz quantos há, ou não leva à segunda")
	}
	if b := get("/painel/alertas?medida=disk&busca=PC-01&pagina=3"); !strings.Contains(b, "101 a ") || !strings.Contains(b, `name="busca" value="PC-01"`) || !strings.Contains(b, "com “PC-01”") {
		t.Error("a busca pelo nome perdeu a página ou o texto")
	}
	if b := get("/painel/alertas?busca=outro"); !strings.Contains(b, "Nenhum alerta com “outro”") || strings.Contains(b, "alertas-lote") {
		t.Error("a busca sem resultado não o diz, ou oferece o lote")
	}
	w := pagina(h, "POST", fmt.Sprintf("/painel/alertas/%d/reconhecer", open[0].ID), sessaoAdmin, url.Values{"medida": {"disk"}, "busca": {"pc"}, "pagina": {"2"}})
	if got := w.Header().Get("Location"); got != fmt.Sprintf("/painel/alertas?busca=pc&medida=disk&pagina=2&reconhecido=%d", open[0].ID) {
		t.Errorf("depois de reconhecer, voltou para %q", got)
	}
	w = pagina(h, "POST", "/painel/alertas/lote", sessaoAdmin, url.Values{"acao": {"fechar"}, "quais": {"todos"}, "busca": {"outro"}})
	if got := w.Header().Get("Location"); w.Code != 303 || !strings.Contains(got, "erro=lote-vazio") {
		t.Errorf("o lote de uma busca vazia pegou alertas de fora dela: %d %q", w.Code, got)
	}
	if b := pagina(h, "POST", "/painel/alertas/lote", sessaoAdmin, url.Values{"acao": {"fechar"}, "quais": {"todos"}, "busca": {"pc"}}).Body.String(); !strings.Contains(b, "todos os abertos com “pc”") || !strings.Contains(b, `name="busca" value="pc"`) {
		t.Error("a conferência não diz a busca, ou a perde na confirmação")
	}
}
