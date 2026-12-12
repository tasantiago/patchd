package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A página de alertas lia os 500 mais recentes e só depois filtrava pela medida: com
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
	for i := 0; i < 501; i++ { // 501 alertas de CPU depois dele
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
		t.Error("o alerta de disco sumiu do filtro (os 500 mais recentes eram de CPU)")
	}
}

// Com mais de 500 alertas no histórico, a lista mostra os 500 mais recentes e avisa (antes
// parecia o histórico inteiro).
func TestAlertasAvisaQuandoPassaDoTeto(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	_, _ = st.SaveInventory(ctx, "maq-1", protocol.InventoryReport{SchemaVersion: 1, Hash: "a", OS: protocol.OSInfo{ID: "windows", Hostname: "pc-01"}})
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: protocol.MinPolicyMins}
	at := time.Now().UTC().Add(-60 * 24 * time.Hour).Truncate(time.Minute)
	var lote []protocol.PerfSample
	for i := 0; i < 501; i++ {
		for _, cpu := range []float64{99, 99, 1, 1} {
			lote = append(lote, protocol.PerfSample{At: at, CPU: cpu, Mem: 1})
			at = at.Add(time.Minute)
		}
	}
	if _, err := st.SavePerf(ctx, "maq-1", lote, pol, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", "/painel/alertas?estado=todos", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Mostrando os 500 mais recentes; há mais") {
		t.Error("a lista com 501 alertas não avisa que mostra só os 500 mais recentes")
	}
	if b := pagina(h, "GET", "/painel/alertas", sessaoAdmin, nil).Body.String(); strings.Contains(b, "há mais") {
		t.Error("sem alertas abertos, avisou do teto")
	}
}
