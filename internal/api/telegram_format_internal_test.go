package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O que vem de fora (nome de máquina, usuário, programa, rótulo, motivo) chega escapado: um
// <a href> no nome vira texto, não um link no Telegram de quem está de plantão.
func TestMensagensDoRoboEscapamOQueVemDeFora(t *testing.T) {
	mal := `<a href="http://exemplo.invalid/x">Clique</a> & <b>`
	agora := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	a := &api{store: store.NewMemory(), now: func() time.Time { return agora }, publicURL: "https://patchd.exemplo.local:8443"}
	e := equip{ID: "60ef97e4-0001", Name: mal, OS: mal, IP: "192.0.2.10", Online: true,
		Users: []protocol.LoggedUser{{Account: mal, DisplayName: mal, Active: true}}}
	for nome, h := range map[string]telegram.HTML{
		"máquina":   a.tgMachineText(context.Background(), e),
		"cartão":    tgCard(mal+"\n"+mal, tgOutcome("Aprovado por "+mal+".")),
		"correção":  tgPatchLine(patchItem{ID: mal, FixedIn: mal, Severity: mal, Note: mal}),
		"resultado": tgOutcome("Nada foi pedido: " + mal),
	} {
		s := string(h)
		if strings.Contains(s, `<a href="http://exemplo.invalid`) || strings.Contains(s, "& <b>") {
			t.Errorf("%s: o texto de fora virou marcação:\n%s", nome, s)
		}
		if !strings.Contains(s, `&lt;a href="http://exemplo.invalid/x"&gt;Clique&lt;/a&gt; &amp; &lt;b&gt;`) {
			t.Errorf("%s: sem o texto escapado:\n%s", nome, s)
		}
	}
	// O link do painel é o único <a>, com o endereço do próprio patchd.
	if s := string(a.tgMachineText(context.Background(), e)); strings.Count(s, "<a href=") != 1 ||
		!strings.Contains(s, `<a href="https://patchd.exemplo.local:8443/painel/maquinas/60ef97e4-0001">Abrir no painel</a>`) {
		t.Errorf("link do painel:\n%s", s)
	}
	// Os sinais dos resultados.
	for s, quer := range map[string]string{"Aprovado por ana.": "✅", "Já estava aprovado; a aprovação original foi mantida.": "ℹ️",
		"Não aprovado: o pedido não existe mais.": "⚠️", "Erro ao aprovar; nada mudou.": "⚠️", "Busca pedida por ana: job 3.": "✅"} {
		if got := string(tgOutcome(s)); !strings.HasPrefix(got, quer+" ") {
			t.Errorf("%q: %s", s, got)
		}
	}
}

func TestResumoPorAssunto(t *testing.T) {
	s := fleetSummary{
		Total: 3200, Online: 1200, Compliant: true, complianceRefreshing: true,
		Compliance: map[string]int{"em_dia": 3100, "faltando": 90, "desconhecido": 10},
		Stalled:    6, BySignal: map[string]int{"registro": 1, "rede": 2, "trend": 3},
		Down:    systemsOut{{Name: "Portal <TI> & RH", Since: "10h"}},
		Refused: 1, PerfOpen: 1, JobsFailed: 2, Patches: 1, TPs: 2, Requests: 3,
	}
	h := string(s.text("https://patchd.exemplo.local/", true))
	for _, want := range []string{
		"🖥 <b>3.200</b> computadores\n🟢 <b>1.200</b> com contato há até 2 h",
		"❔ <b>10</b> sem avaliação\n<i>Avaliação em andamento</i>",
		"Portal &lt;TI&gt; &amp; RH", "🔌 <b>Agente sem contato</b>",
		`?ver=parados&amp;sinal=registro#filtros">Registro recusado</a> · <b>1</b>`,
		`?ver=parados&amp;sinal=rede#filtros">Visto na rede</a> · <b>2</b>`,
		`?ver=parados&amp;sinal=trend#filtros">Só na Trend</a> · <b>3</b>`,
		`<a href="https://patchd.exemplo.local/painel/resumo">Baixar em Excel ou CSV</a>`, "📈 <b>1</b> alerta de desempenho", "❌ <b>2</b> tarefas com falha em 24 h",
		"<b>6</b> aguardando aprovação · /pendencias", "• <b>1</b> correção\n• <b>2</b> programas\n• <b>3</b> pedidos",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("faltou %q em %s", want, h)
		}
	}
	if strings.Contains(h, "(s)") || strings.Contains(h, "local//") || strings.Count(h, "Abrir o painel") != 1 {
		t.Error(h)
	}
	plain := string(s.text("", false))
	if strings.Contains(plain, "<a ") || !strings.Contains(plain, "Inventário › Sem o agente") || strings.Contains(plain, "/registros") || strings.Contains(plain, "/pendencias") {
		t.Error(plain)
	}
	s = fleetSummary{Total: 1, Compliant: true, Compliance: map[string]int{"faltando": 1}}
	quiet := string(s.text("", false))
	if strings.Contains(quiet, "Nada pedindo atenção") || strings.Contains(quiet, "Alertas") || strings.Contains(quiet, "Agente sem contato") || strings.Contains(quiet, "computadores") {
		t.Error(quiet)
	}
}
