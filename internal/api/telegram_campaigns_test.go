package api_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// roboComCampanha: o parque por prédio e uma campanha criada pelo painel, com o Fórum de piloto (2) e a Sede depois (5).
func roboComCampanha(t *testing.T) (*roboTeste, campaign.Campaign) {
	t.Helper()
	r := novoRobo(t)
	ids := parquePorPredio(t, r.st)
	f := url.Values{"nome": {"tudo <b>de dezembro"}, "tipo": {"sistema_todas"}, "predio": {fmt.Sprint(ids["PREDIO SEDE"]), fmt.Sprint(ids["FORUM GERAL"])},
		"piloto": {"predio"}, "piloto_predio": {fmt.Sprint(ids["FORUM GERAL"])}, "observacao": {"24"}, "quando": {"prazo"}, "prazo": {"24"}, "reenvios": {"0"}}
	if l := local(pagina(r.h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, r.h, f))); !strings.HasSuffix(l, "?criada=1") {
		t.Fatal(l)
	}
	return r, maisNova(t, r.st)
}

// jobDaCampanha cria o job de um computador na etapa atual, no estado dado.
func jobDaCampanha(t *testing.T, st *store.Memory, id int64, idx int, maquina, estado, detalhe string) {
	t.Helper()
	jid, err := st.NextJobID(t.Context())
	if err == nil {
		err = st.CreateJob(t.Context(), jobs.Record{ID: jid, MachineID: maquina, Type: jobs.TypeRescan, CampaignID: id, CampaignIdx: idx, NotAfter: time.Now().Add(time.Hour)})
	}
	if err != nil {
		t.Fatal(err)
	}
	if estado == jobs.StatePending {
		return
	}
	if ok, err := st.FinishJob(t.Context(), jid, estado, detalhe, time.Now().UTC()); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestTelegramVerCampanhas(t *testing.T) {
	r := novoRobo(t)
	if s := tgTexto(r.diz(t, "/campanhas")); !strings.Contains(s, "Nenhuma em andamento") {
		t.Fatalf("sem campanhas:\n%s", s)
	}
	r, c := roboComCampanha(t)
	c.LaunchedIdx, c.State = 0, campaign.StatePaused
	c.Detail = "FORUM GERAL: 1 job(s) sem sucesso (1 falhou); retome (campaign resume) para aceitar e seguir. Jobs: job 1 falhou"
	if ok, err := r.st.SaveCampaign(t.Context(), c, campaign.StateRunning); !ok || err != nil {
		t.Fatal(ok, err)
	}
	jobDaCampanha(t, r.st, c.ID, 0, "EQ2001", jobs.StateDone, "")
	jobDaCampanha(t, r.st, c.ID, 0, "EQ2002", jobs.StateFailed, "0x80070643 <x>")

	cs := r.diz(t, "/campanhas")
	s := tgTexto(cs)
	for _, quer := range []string{"⏸️ nº 1 · tudo <b>de dezembro", "etapa 1 de 2 · 1 de 7 pronto · 1 falhou · 5 esperam a etapa anterior", "retome para aceitar e seguir"} {
		if !strings.Contains(s, quer) {
			t.Errorf("lista sem %q:\n%s", quer, s)
		}
	}
	if strings.Contains(s, "campaign resume") || strings.Contains(s, "job 1") {
		t.Errorf("a lista fala do terminal:\n%s", s)
	}
	abre := tgBotao(cs, "nº 1")
	if abre != "k:1" {
		t.Fatalf("botão: %q", abre)
	}
	cs = r.toca(t, abre)
	s = tgTexto(cs)
	for _, quer := range []string{"pausada", "Leva: todas as atualizações do sistema aprovadas", "assim que o computador falar com o servidor, em até 1 dia", "◉ ", "1 de 2 pronto · 1 falhou",
		"○ ", "0 de 5 prontos · 5 esperam a etapa anterior", "Criada por thyago", "Abrir no painel"} {
		if !strings.Contains(s, quer) {
			t.Errorf("andamento sem %q:\n%s", quer, s)
		}
	}
	if !strings.Contains(tgHTML(cs), `href="https://patchd.exemplo.local:8443/painel/campanhas/1"`) {
		t.Errorf("sem o link:\n%s", tgHTML(cs))
	}
	// Atualizar muda a mesma mensagem.
	if x := r.toca(t, tgBotao(cs, "Atualizar")); !tgTem(x, "editMessageText") || tgTem(x, "sendMessage") {
		t.Errorf("atualizar: %s", tgTexto(x))
	}
	falhas := r.toca(t, tgBotao(cs, "1 falhou"))
	if s := tgTexto(falhas); !strings.Contains(s, "1 computador não recebeu") || !strings.Contains(s, "EQ2002 · falhou") || !strings.Contains(s, "0x80070643 <x>") {
		t.Errorf("falhas:\n%s", s)
	}
	if s := tgTexto(r.toca(t, tgBotao(falhas, "EQ2002"))); !strings.Contains(s, "EQ2002") {
		t.Errorf("a máquina:\n%s", s)
	}
	if b := tgBotao(falhas, "Voltar"); b != "k:1" {
		t.Errorf("voltar: %q", b)
	}
	if s := tgTexto(r.toca(t, tgBotao(cs, "Por prédio"))); strings.Index(s, "Forum") > strings.Index(s, "Sede") || !strings.Contains(s, "5 esperam a etapa anterior") {
		t.Errorf("por prédio:\n%s", s)
	}
	// Pelo número, pelo nome sem acento, e a que não existe.
	for arg, quer := range map[string]string{"1": "Andamento", "#1": "Andamento", "DEZEMBRO": "Andamento", "99": "Nenhuma campanha com 99"} {
		if s := tgTexto(r.diz(t, "/campanhas "+arg)); !strings.Contains(s, quer) {
			t.Errorf("/campanhas %s:\n%s", arg, s)
		}
	}
	for _, d := range []string{"k:99", "k:0", "k:-1", "k:x", "u:"} {
		if s := tgTexto(r.toca(t, d)); strings.Contains(s, "Andamento") {
			t.Errorf("%s abriu algo:\n%s", d, s)
		}
	}
	// Encerrada: sai das abertas, e fica no fim da lista.
	terminaCampanha(t, r.st, 1, campaign.StateDone, "todas as etapas concluídas")
	if s := tgTexto(r.diz(t, "/campanhas")); !strings.Contains(s, "Nenhuma em andamento") || !strings.Contains(s, "✅ nº 1 · tudo <b>de dezembro · concluída") {
		t.Errorf("encerrada:\n%s", s)
	}
	if !slices.ContainsFunc(r.todas(), func(c tgChamada) bool {
		return c.Metodo == "setMyCommands" && strings.Contains(fmt.Sprint(c.P["commands"]), "campanhas")
	}) {
		t.Error("fora do menu do aplicativo")
	}
}
