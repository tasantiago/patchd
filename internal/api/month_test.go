package api_test

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/uptime"
)

func TestRelatorioDoMes(t *testing.T) {
	ctx, st := t.Context(), store.NewMemory()
	utc := func(mes time.Month, dia, hora int) time.Time {
		return time.Date(2026, mes, dia, hora, 0, 0, 0, time.UTC)
	}
	hoje := utc(12, 10, 15)
	h := api.New(st, slog.New(slog.DiscardHandler), api.WithTimezone("America/Sao_Paulo"), api.WithClock(func() time.Time { return hoje }))
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoTeste), panel.Session{Username: "consulta", Role: panel.RoleRead, Source: panel.SourceLocal, CreatedAt: hoje, ExpiresAt: hoje.Add(time.Hour), LastSeenAt: hoje}); err != nil {
		t.Fatal(err)
	}
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		b := r.Body.String()
		return b[strings.Index(b, "<main"):]
	}
	if b := ver("/painel/mes"); !strings.Contains(b, "<h1>Relatório da TI: dezembro de 2026</h1>") || !strings.Contains(b, "0 computadores receberam atualização em dezembro de 2026.") {
		t.Fatalf("sem nenhum computador:\n%s", b)
	}
	// Um entrou em outubro; o outro, em novembro.
	for id, quando := range map[string]time.Time{"p-1": utc(10, 5, 12), "p-2": utc(11, 5, 12)} {
		st.SetClock(func() time.Time { return quando })
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Name: "Windows 11 Pro", Hostname: id}, Hardware: &protocol.Hardware{CPUModel: "Intel(R) Core(TM) i3-3220 CPU @ 3.30GHz", MemoryBytes: 8 << 30}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, j := range []struct {
		maquina, tipo, autor, estado string
		fim                          time.Time
	}{
		{"p-1", jobs.TypeWinUpdate, "ana", jobs.StateDone, utc(10, 20, 12)},
		{"p-1", jobs.TypeWinUpdate, "ana", jobs.StateDone, utc(11, 2, 12)}, {"p-1", jobs.TypeThirdParty, "ana", jobs.StateDone, utc(11, 3, 12)},
		{"p-2", jobs.TypeThirdParty, "autoatendimento: rui", jobs.StateDone, utc(11, 6, 12)}, {"p-2", jobs.TypeWinUpdate, "ana", jobs.StateFailed, utc(11, 7, 12)},
		{"p-2", jobs.TypeQuickFix, "ana", jobs.StateDone, utc(11, 7, 12)}, {"p-2", jobs.TypeQuickFix, "autoatendimento: rui", jobs.StateDone, utc(11, 8, 12)},
		{"p-1", jobs.TypeWinUpdate, "ana", jobs.StateDone, utc(12, 1, 2)}, // às 23:00 de 30/11 no fuso do painel: é de novembro
		{"p-1", jobs.TypeWinUpdate, "ana", jobs.StateDone, utc(12, 2, 12)},
	} {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: j.maquina, Type: j.tipo, CreatedBy: j.autor, NotAfter: hoje}); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.FinishJob(ctx, id, j.estado, "", j.fim); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	id, err := st.SaveSystem(ctx, store.System{Name: "Processo <X>", Address: "https://processo.exemplo.local"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []store.SystemCheck{{State: uptime.State{Status: uptime.Down, Since: utc(11, 10, 12)}, Change: uptime.Fell}, {State: uptime.State{Status: uptime.Up, Since: utc(11, 10, 14)}, Change: uptime.Back}} {
		c.ID, c.Address = id, "https://processo.exemplo.local"
		if err := st.SaveSystemChecks(ctx, []store.SystemCheck{c}); err != nil {
			t.Fatal(err)
		}
	}

	b := ver("/painel/mes") // sem escolher: o último mês que terminou
	linha := func(rotulo, agora, antes string) string {
		return "<td>" + rotulo + `</td><td class="num"><b>` + agora + `</b></td><td class="num muted">` + antes + "</td>"
	}
	i := 0
	for _, s := range []string{"<h1>Relatório da TI: novembro de 2026</h1>", "Feito em 10/12/2026.", `<option value="2026-12">dezembro de 2026</option><option value="2026-11" selected>`, "outubro de 2026</option></select>",
		"2 computadores receberam atualização em novembro de 2026, e 2 problemas foram resolvidos sem ninguém ir até o computador.", `<th class="num">outubro de 2026</th>`, linha("Computadores que receberam atualização", "2", "1"), linha("Atualizações do sistema instaladas", "2", "1"),
		linha("Programas instalados ou atualizados", "2", "0"), linha("Instalações que falharam", "1", "0"), linha("Problemas corrigidos de longe pela TI", "1", "0"), linha("Problemas que a própria pessoa resolveu, pela Central", "1", "0"), linha("Programas que a própria pessoa instalou, sem chamado", "1", "0"),
		linha("Entraram no patchd", "1", "1"), "Processo &lt;X&gt;: 1 queda, 2 h 0 min fora do ar", "Hoje, 10/12/2026", "2 computadores no patchd.", "2 computadores parados"} {
		n := strings.Index(b[i:], s)
		if n < 0 {
			t.Fatalf("falta %q, nesta ordem, em\n%s", s, b)
		}
		i += n
	}
	if strings.Contains(b, "Pedidos de ajuda") || strings.Contains(b, "Foram aposentados") {
		t.Error("o que não aconteceu não ocupa linha")
	}
	b = ver("/painel/mes?mes=2026-12")
	if !strings.Contains(b, "O mês ainda corre: números até 10/12/2026.") || !strings.Contains(b, linha("Atualizações do sistema instaladas", "1", "2")) || !strings.Contains(b, "Nenhuma queda registrada.") {
		t.Errorf("dezembro:\n%s", b)
	}
	if b = ver("/painel/mes?mes=2026-10"); !strings.Contains(b, "Mês anterior") || !strings.Contains(b, linha("Atualizações do sistema instaladas", "1", "—")) {
		t.Errorf("no primeiro mês não há com o que comparar:\n%s", b)
	}
	if b = ver("/painel/mes?mes=1999-01"); !strings.Contains(b, "<h1>Relatório da TI: novembro de 2026</h1>") {
		t.Error("um mês fora da lista volta para o de sempre")
	}
}

// Em dia, só entre os avaliados: um sem avaliação não vira "atrasado" no papel que vai à chefia.
func TestRelatorioDoMesSoContaOsAvaliados(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	if b := pagina(h, "GET", "/painel/mes", sessaoTeste, nil).Body.String(); !strings.Contains(b, "1 com as correções em dia, de 2 avaliados (50%).") {
		t.Errorf("em dia:\n%s", b[strings.Index(b, "Hoje,"):])
	}
	// Sem conseguir ler, o papel diz que falta, em vez de sair sem a frase.
	h, _, _ = ambientePaginas(t, api.WithCompliance(&complianceFalso{err: errors.New("o banco caiu")}))
	if b := pagina(h, "GET", "/painel/mes", sessaoTeste, nil).Body.String(); !strings.Contains(b, "correções em dia: não deu para ler agora") {
		t.Error("não diz que faltou a conformidade")
	}
}
