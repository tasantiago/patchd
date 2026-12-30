package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// As campanhas pelo robô com o banco falhando: cada tela, cada passo da criação, cada comando e a própria
// criação, com cada consulta do caminho falhando uma vez. O robô sempre responde, não perde o rascunho,
// não diz que algo não existe por causa da falha, e não cria duas vezes.
func TestTelegramCampanhasComOBancoFalhando(t *testing.T) {
	r, st, falha, chave := novoRoboPG(t, "")
	ctx := t.Context()
	total := 0
	confere := func(onde, sql string, cs []tgChamada) {
		t.Helper()
		total++
		txt := strings.ReplaceAll(tgTexto(cs), "answerCallbackQuery: \n", "")
		if len(txt) < 40 {
			t.Errorf("%s: sem resposta (%q) quando falha %.90s", onde, txt, sql)
		}
		for _, ruim := range []string{"context canceled", "SQLSTATE", "failed to connect", "não existe", "Nenhuma campanha", "Nenhum aprovado", "Nada esperando", "venceu", "terminou. A de"} {
			if strings.Contains(txt, ruim) {
				t.Errorf("%s: diz %q quando falha %.90s\n%s", onde, ruim, sql, txt)
			}
		}
	}
	// falhando repete o passo com a consulta 1, 2, 3... falhando, até ele passar sem falha; devolve a resposta certa.
	falhando := func(onde string, faz func() []tgChamada) []tgChamada {
		t.Helper()
		for k := 1; ; k++ {
			falha.arma(k)
			cs := faz()
			sql := falha.desarma()
			if sql == "" {
				return cs
			}
			confere(onde, sql, cs)
			if k > 80 {
				t.Fatalf("%s: mais de 80 consultas", onde)
			}
		}
	}
	toca := func(cs []tgChamada, texto string) []tgChamada {
		t.Helper()
		b := tgBotao(cs, texto)
		if b == "" {
			t.Fatalf("falta %q em:\n%s", texto, tgTexto(cs))
		}
		return falhando("["+texto+"]", func() []tgChamada { return r.toca(t, b) })
	}
	codigo := func() string {
		r.segredo = autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
		return codigoAgora(r.segredo, 0)
	}

	// Criar, com falha em cada passo; a criação, com falha em cada consulta dela.
	cs := falhando("/campanhas nova", func() []tgChamada { return r.diz(t, "/campanhas nova") })
	for _, x := range []string{"Buscar atualizações", "Todos:", "Pronto", "Assim que falar", "6 horas", "Repetir", "Todo mês", "15", "08:00", "Pronto"} {
		cs = toca(cs, x)
	}
	querTexto(t, "conferência", cs, "Confira a campanha", "1 equipamento")
	criar := tgBotao(cs, "Criar a campanha")
	for k := 1; ; k++ {
		if k > 80 {
			t.Fatal("criar: mais de 80 consultas")
		}
		l, err := st.Campaigns(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(l) > 0 { // criou, e a falha veio depois: a tela não pode dizer que nada foi criado
			break
		}
		if s := tgTexto(r.toca(t, criar)); !strings.Contains(s, "código de 6 dígitos") {
			t.Fatalf("criar, na volta %d:\n%s", k, s)
		}
		c := codigo()
		falha.arma(k)
		cs = r.diz(t, c)
		sql := falha.desarma()
		if sql != "" {
			confere("{criar}", sql, cs)
		}
		l, err = st.Campaigns(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		disse := strings.Contains(tgTexto(cs), "Criada por thyago")
		if len(l) > 0 && !disse && !strings.Contains(tgTexto(cs), "veja em /campanhas se ela foi criada") || len(l) == 0 && disse {
			t.Errorf("%d campanha(s), e o robô disse:\n%s\n(falhou %.90s)", len(l), tgTexto(cs), sql)
		}
		r.diz(t, "/cancelar") // o que ficou esperando o código; o rascunho sai junto
		if len(l) == 0 {
			cs = r.toques(t, r.diz(t, "/campanhas nova"), "Buscar atualizações", "Todos:", "Pronto", "Assim que falar", "6 horas", "Repetir", "Todo mês", "15", "08:00", "Pronto")
			criar = tgBotao(cs, "Criar a campanha")
		}
	}

	// Ver, e cada botão das telas; comandar, com falha em cada consulta depois do código.
	l, _ := st.Campaigns(ctx, 10)
	x := l[0]
	id := x.ID
	x.LaunchedIdx = 0 // a etapa saiu
	if ok, err := st.SaveCampaign(ctx, x, x.State); !ok || err != nil {
		t.Fatal(ok, err)
	}
	jid, err := st.NextJobID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(ctx, jobs.Record{ID: jid, MachineID: maqWin, Type: jobs.TypeRescan, CampaignID: id, NotAfter: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.FinishJob(ctx, jid, jobs.StateFailed, "0x80072EFE", time.Now().UTC()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	ver := fmt.Sprintf("/campanhas %d", id)
	for _, x := range []string{"/campanhas", ver, "/campanhas Buscar"} {
		falhando(x, func() []tgChamada { return r.diz(t, x) })
	}
	toca(r.diz(t, "/campanhas"), "As que repetem")
	toca(r.diz(t, ver), "Atualizar")
	toca(r.diz(t, ver), "1 falhou")
	comanda := func(texto, estado string) {
		t.Helper()
		for k := 1; k < 60; k++ {
			b := tgBotao(r.diz(t, ver), texto)
			if b == "" {
				t.Fatalf("falta %q", texto)
			}
			r.toca(t, b)
			r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
			c := codigo()
			falha.arma(k)
			cs := r.diz(t, c)
			sql := falha.desarma()
			if sql != "" {
				confere("{"+texto+"}", sql, cs)
			}
			x, ok, err := st.Campaign(ctx, id)
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
			if sql == "" || x.State == estado && estado != "" {
				if sql == "" && estado != "" && x.State != estado {
					t.Errorf("%s: ficou %s\n%s", texto, x.State, tgTexto(cs))
				}
				return
			}
			r.diz(t, "/cancelar")
		}
	}
	comanda("Pausar", campaign.StatePaused)
	comanda("Retomar", campaign.StateRunning)
	comanda("Cancelar", campaign.StateCanceled)
	toca(r.diz(t, ver), "Executar de novo")
	if ev, err := st.AuditEvents(ctx, store.AuditFilter{Action: "campanha.criar"}); err != nil || len(ev) > 1 {
		t.Errorf("trilha: %d, %v", len(ev), err)
	}
	t.Logf("%d falhas", total)
	if total < 60 {
		t.Errorf("pouca coisa provada: %d falhas", total)
	}
}
