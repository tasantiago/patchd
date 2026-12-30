package api_test

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
)

// Quem criou sabe, no privado, que a campanha parou, terminou ou foi cancelada, uma vez por mudança;
// o que a própria pessoa fez não volta para ela.
func TestTelegramAvisaQuemCriouACampanha(t *testing.T) {
	t.Cleanup(api.SetTelegramCampaignsEvery(0)) // desfeito depois de o robô parar
	r, c := roboComCampanha(t)
	if c.CreatedBy != "thyago" {
		t.Fatalf("criada por %q", c.CreatedBy)
	}
	// O aviso sai na volta seguinte do laço, junto da resposta de uma destas mensagens.
	aviso := func() string {
		var s string
		for range 2 {
			for _, x := range r.diz(t, "/ajuda") {
				if h, _ := x.P["text"].(string); strings.Contains(h, "A sua campanha") {
					s += h
					if d := tgBotao([]tgChamada{x}, "Ver a campanha"); d != "k:1" {
						t.Errorf("botão %q", d)
					}
				}
			}
		}
		return s
	}
	muda := func(state, detail string) { t.Helper(); terminaCampanha(t, r.st, 1, state, detail) }
	if s := aviso(); s != "" {
		t.Errorf("em andamento, avisou: %s", s)
	}
	muda(campaign.StatePaused, "pausada por thyago")
	if s := aviso(); s != "" {
		t.Errorf("a própria pessoa pausou, e avisou: %s", s)
	}
	muda(campaign.StateRunning, "retomada por thyago")
	muda(campaign.StatePaused, "Piloto passou do limite de falhas: 2 <de> 3 (campaign resume)")
	s := aviso()
	for _, q := range []string{"⏸️ A sua campanha parou", "nº 1 · tudo <b>de dezembro", "passou do limite de falhas: 2 <de> 3\n", " de 7 prontos", "até alguém retomar"} {
		if !strings.Contains(s, q) {
			t.Errorf("falta %q em:\n%s", q, s)
		}
	}
	if s := aviso(); s != "" {
		t.Errorf("avisou duas vezes: %s", s)
	}
	muda(campaign.StateRunning, "retomada por bruno")
	muda(campaign.StateDone, "todas as etapas concluídas")
	if s := aviso(); !strings.Contains(s, "✅ A sua campanha terminou") || strings.Count(s, "A sua campanha") != 1 {
		t.Errorf("o fim: %s", s)
	}
}

// Cancelada por outra pessoa avisa; a que mudou há mais de um dia, não. A que nasceu da repetição avisa quem a ligou.
func TestTelegramAvisoDeCampanhaVelhaNaoSai(t *testing.T) {
	t.Cleanup(api.SetTelegramCampaignsEvery(-48 * time.Hour)) // a cada volta, mesmo com o relógio voltando
	var adiante atomic.Int64
	adiante.Store(int64(25 * time.Hour))
	r := novoRobo(t, api.WithClock(func() time.Time { return time.Now().Add(time.Duration(adiante.Load())) }))
	if _, err := r.st.CreateCampaign(t.Context(), campaign.Campaign{Name: "antiga", Type: jobs.TypeRescan, CreatedBy: "repetição · thyago"}); err != nil {
		t.Fatal(err)
	}
	terminaCampanha(t, r.st, 1, campaign.StateCanceled, "cancelada por bruno")
	avisos := func() string { // o aviso pode sair em qualquer volta do robô
		r.diz(t, "/ajuda")
		r.diz(t, "/ajuda")
		return tgTexto(r.todas())
	}
	if s := avisos(); strings.Contains(s, "A sua campanha") {
		t.Errorf("avisou do que mudou há mais de um dia:\n%s", s)
	}
	adiante.Store(0)
	if s := avisos(); !strings.Contains(s, "A sua campanha foi cancelada\nnº 1 · antiga\n\ncancelada por bruno") {
		t.Errorf("sem o aviso:\n%s", s)
	}
}
