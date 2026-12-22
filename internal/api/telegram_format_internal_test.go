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
