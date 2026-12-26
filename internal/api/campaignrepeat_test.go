package api_test

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// terminaCampanha deixa a campanha no estado, como o motor faria.
func terminaCampanha(t *testing.T, st *store.Memory, id int64, state, detail string) campaign.Campaign {
	t.Helper()
	c, ok, err := st.Campaign(t.Context(), id)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	de := c.State
	c.State, c.Detail = state, detail
	if ok, err := st.SaveCampaign(t.Context(), c, de); !ok || err != nil {
		t.Fatal(ok, err)
	}
	return c
}

func maisNova(t *testing.T, st *store.Memory) campaign.Campaign {
	t.Helper()
	l, err := st.Campaigns(t.Context(), 1)
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	return l[0]
}

// Executar de novo: a conferência já preenchida, com todas as escolhas, e nada criado antes dela.
func TestExecutarCampanhaDeNovo(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithTimezone("America/Porto_Velho"))
	ids := parquePorPredio(t, st)
	tombosComMaisUm(t, st)
	sede, forum := fmt.Sprint(ids["PREDIO SEDE"]), fmt.Sprint(ids["FORUM GERAL"])
	f := url.Values{"nome": {"tudo da sede"}, "tipo": {"sistema_todas"}, "predio": {sede, forum}, "piloto": {"predio"}, "piloto_predio": {forum}, "observacao": {"48"},
		"quando": {"horario"}, "hora": {"02:30"}, "duracao": {"180"}, "reenvios": {"3"}, "ligar": {"1"}, "prazo": {"24"}, "aviso": {"15"}}
	r := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, f))
	if l := r.Header().Get("Location"); !strings.HasSuffix(l, "?criada=1") {
		t.Fatalf("criar: %d %s", r.Code, l)
	}
	c := maisNova(t, st)
	base := fmt.Sprintf("/painel/campanhas/%d", c.ID)

	// Em andamento, não há o que executar de novo; quem só lê não executa.
	if l := local(pagina(h, "POST", base+"/de-novo", sessaoAdmin, url.Values{})); !strings.Contains(l, "erro=estado") {
		t.Errorf("em andamento: %s", l)
	}
	terminaCampanha(t, st, c.ID, campaign.StateDone, "")
	if r := pagina(h, "POST", base+"/de-novo", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if b := pagina(h, "GET", base, sessaoTeste, nil).Body.String(); strings.Contains(b, "/de-novo") || strings.Contains(b, `id="repetir"`) {
		t.Error("a leitura vê o cartão sem nada para ver")
	}
	if b := pagina(h, "GET", base, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `action="`+base+`/de-novo"`) || !strings.Contains(b, "Repetir esta campanha") {
		t.Fatalf("sem o botão:\n%s", b)
	}

	// Um computador novo entra no Fórum antes da segunda vez.
	entraNoForum(t, st, "EQ2003")
	b := pagina(h, "POST", base+"/de-novo", sessaoAdmin, url.Values{}).Body.String()
	for _, quer := range []string{"Conferir a campanha", `name="nome" value="tudo da sede"`, `name="tipo" value="sistema_todas"`, `name="quando" value="horario"`, `name="hora" value="02:30"`,
		`name="reenvios" value="3"`, `name="ligar" value="1"`, `name="observacao" value="48"`, `name="predio" value="` + sede + `"`, `name="piloto_predio" value="` + forum + `"`,
		`name="origem" value="` + fmt.Sprint(c.ID) + `"`, "<dt>Equipamentos</dt><dd>8 · 3 no piloto, 5 depois</dd>"} {
		if !strings.Contains(b, quer) {
			t.Errorf("conferência sem %q", quer)
		}
	}
	if n := maisNova(t, st); n.ID != c.ID {
		t.Fatal("criou antes da conferência")
	}
	form := camposDe(b)
	form.Set("confirmar", "1")
	if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form)); !strings.HasSuffix(l, "?criada=1") {
		t.Fatalf("criar de novo: %s", l)
	}
	n := maisNova(t, st)
	if n.ID == c.ID || n.OriginID != c.ID || n.Name != c.Name || n.Type != c.Type || n.AutoResend != 3 || !n.Wake || n.Observe != c.Observe || n.Daily == nil ||
		n.Daily.String() != c.Daily.String() || n.Scope.Pilot == nil || n.Scope.Stages[0].Machines != 3 || n.State != campaign.StateRunning || n.CreatedBy != "thyago" {
		t.Fatalf("a segunda: %+v", n)
	}
	// As duas se veem, e a terceira continua ligada à primeira.
	b = pagina(h, "GET", base, sessaoTeste, nil).Body.String()
	if !strings.Contains(b, "<h3>Execuções</h3>") || !strings.Contains(b, fmt.Sprintf(`<a href="/painel/campanhas/%d">%d</a>`, n.ID, n.ID)) || !strings.Contains(b, "(esta)") {
		t.Errorf("execuções:\n%s", b)
	}
	terminaCampanha(t, st, n.ID, campaign.StateDone, "")
	form = camposDe(pagina(h, "POST", fmt.Sprintf("/painel/campanhas/%d/de-novo", n.ID), sessaoAdmin, url.Values{}).Body.String())
	// Corrigir volta ao formulário sem perder de onde veio.
	form.Set("corrigir", "1")
	if b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form).Body.String(); !strings.Contains(b, `<form class="campanha"`) || !strings.Contains(b, fmt.Sprintf(`name="origem" value="%d"`, n.ID)) || !strings.Contains(b, `value="tudo da sede"`) {
		t.Errorf("corrigir:\n%s", b)
	}
	form.Del("corrigir")
	form.Set("confirmar", "1")
	pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form)
	if x := maisNova(t, st); x.OriginID != c.ID {
		t.Errorf("a terceira: %+v", x)
	}
	// Origem inventada: a campanha nasce sozinha.
	f.Set("origem", "987654")
	pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, f))
	if x := maisNova(t, st); x.OriginID != 0 {
		t.Errorf("origem inventada: %+v", x)
	}
}

// Cada tipo de campanha volta à conferência com o que era dela.
func TestExecutarDeNovoCadaTipo(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	parquePorPredio(t, st)
	for _, c := range []struct {
		kv   []string
		quer []string
	}{
		{[]string{"tipo", "rescan"}, []string{`name="prazo" value="24"`, `name="sem_local" value="1"`}},
		{[]string{"tipo", "update", "fontes", "curl, bluez"}, []string{`name="fontes" value="curl, bluez"`}},
		{[]string{"tipo", "windows_update", "fontes", "KB5127648", "microsoft", "1"}, []string{`name="fontes" value="KB5127648"`, `name="microsoft" value="1"`}},
		{[]string{"tipo", "reboot", "aviso", "30"}, []string{`name="aviso" value="30"`}},
	} {
		if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, formCampanha(c.kv...)))); !strings.Contains(l, "criada=1") {
			t.Fatalf("%v: %s", c.kv, l)
		}
		a := maisNova(t, st)
		terminaCampanha(t, st, a.ID, campaign.StateDone, "")
		b := pagina(h, "POST", fmt.Sprintf("/painel/campanhas/%d/de-novo", a.ID), sessaoAdmin, url.Values{}).Body.String()
		for _, q := range append(c.quer, "Conferir a campanha") {
			if !strings.Contains(b, q) {
				t.Errorf("%v: sem %q", c.kv, q)
			}
		}
		form := camposDe(b)
		form.Set("confirmar", "1")
		pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form)
		n := maisNova(t, st)
		if n.OriginID != a.ID || n.Type != a.Type || !slices.Equal(n.Sources, a.Sources) || n.RebootDelay != a.RebootDelay || n.TTL != a.TTL || n.MicrosoftFallback != a.MicrosoftFallback {
			t.Errorf("%v: %+v, era %+v", c.kv, n, a)
		}
	}
}

// Ligar, mudar e parar a repetição, na criação e depois, e o que as telas dizem.
func TestRepetirCampanhaPeloPainel(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithTimezone("America/Porto_Velho"))
	ctx := t.Context()
	parquePorPredio(t, st)

	// Na criação, sem executar agora.
	f := formCampanha("tipo", "sistema_todas", "nome", "todo domingo", "repetir", "semana", "repetir_dia", "dom", "repetir_hora", "22:00", "repetir_depois", "1", "repetir_todos", "1",
		"repetir_mes", "1", "repetir_patch", "3")
	b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f).Body.String()
	for _, quer := range []string{"<dt>Repetir</dt><dd>toda semana (dom), às 22:00; a próxima em ", "com os prédios novos", "Ao criar, nada executa", `name="repetir_dia" value="dom"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("conferência sem %q", quer)
		}
	}
	if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, f))); !strings.HasSuffix(l, "?criada=guardada") {
		t.Fatalf("guardar: %s", l)
	}
	c := maisNova(t, st)
	if !campaign.IsStored(c.State, c.Detail) {
		t.Fatalf("a guardada: %+v", c)
	}
	rep, ok, _ := st.CampaignRepeat(ctx, c.ID)
	if !ok || rep.Kind != campaign.RepeatWeekly || rep.String() != "toda semana (dom), às 22:00" || !rep.AllBuildings || rep.SetBy != "thyago" || !rep.NextAt.After(time.Now()) ||
		rep.Location.String() != "America/Porto_Velho" {
		t.Fatalf("repetição: %+v", rep)
	}
	base := fmt.Sprintf("/painel/campanhas/%d", c.ID)
	if b := pagina(h, "GET", base+"?criada=guardada", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "guardada para repetir") || !strings.Contains(b, "Mudar a repetição") ||
		!strings.Contains(b, "Parar de repetir") || !strings.Contains(b, "nada executa agora") || strings.Contains(b, "Excluir a campanha") {
		t.Errorf("página da guardada:\n%s", b)
	}
	if b := pagina(h, "GET", "/painel/campanhas", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Campanhas que repetem") || !strings.Contains(b, "toda semana (dom), às 22:00") {
		t.Error("a lista não mostra a que repete")
	}
	if b := pagina(h, "GET", base, sessaoTeste, nil).Body.String(); !strings.Contains(b, "toda semana (dom), às 22:00") || strings.Contains(b, "parar-repeticao") {
		t.Error("a leitura vê a repetição, sem os botões")
	}

	// Mudar, com os erros, e só o administrador.
	muda := url.Values{"repetir": {"patch"}, "repetir_patch": {"5"}, "repetir_hora": {"07:15"}, "repetir_mes": {"1"}}
	if r := pagina(h, "POST", base+"/repetir", sessaoTeste, muda); r.Code != http.StatusForbidden {
		t.Errorf("leitura muda: %d", r.Code)
	}
	for k, v := range map[string]string{"repetir": "ano", "repetir_patch": "15", "repetir_hora": "25:00"} {
		x := url.Values{}
		for a, b := range muda {
			x[a] = b
		}
		x.Set(k, v)
		if l := local(pagina(h, "POST", base+"/repetir", sessaoAdmin, x)); !strings.Contains(l, "erro=repeticao") {
			t.Errorf("%s=%s: %s", k, v, l)
		}
	}
	for _, x := range []url.Values{{}, {"repetir": {"semana"}, "repetir_hora": {"08:00"}}, {"repetir": {"semana"}, "repetir_dia": {"segunda"}, "repetir_hora": {"08:00"}}, {"repetir": {"mes"}, "repetir_mes": {"31"}, "repetir_hora": {"08:00"}}} {
		if l := local(pagina(h, "POST", base+"/repetir", sessaoAdmin, x)); !strings.Contains(l, "erro=repeticao") {
			t.Errorf("%v: %s", x, l)
		}
	}
	if l := local(pagina(h, "POST", base+"/repetir", sessaoAdmin, muda)); !strings.Contains(l, "feito=repetir") {
		t.Fatalf("mudar: %s", l)
	}
	if rep, _, _ = st.CampaignRepeat(ctx, c.ID); rep.String() != "todo mês, 5 dias depois da segunda terça-feira, às 07:15" || rep.AllBuildings {
		t.Errorf("mudada: %+v", rep)
	}
	if b := pagina(h, "GET", base, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `value="patch" checked`) || !strings.Contains(b, `<option value="5" selected>`) || !strings.Contains(b, `value="07:15"`) {
		t.Error("o formulário não volta com o que está gravado")
	}
	// Executar de novo uma que repete: a conferência diz que as próximas levam os dados desta.
	if b := pagina(h, "POST", base+"/de-novo", sessaoAdmin, url.Values{}).Body.String(); !strings.Contains(b, "As próximas execuções levam os dados desta") {
		t.Error("a conferência não avisa da repetição")
	}
	if l := local(pagina(h, "POST", base+"/parar-repeticao", sessaoAdmin, url.Values{})); !strings.Contains(l, "feito=parar-repeticao") {
		t.Errorf("parar: %s", l)
	}
	if _, ok, _ := st.CampaignRepeat(ctx, c.ID); ok {
		t.Error("não parou")
	}

	// Na criação, executando agora; e sem o dia, volta o formulário com o motivo.
	f = formCampanha("tipo", "sistema_todas", "repetir", "mes", "repetir_mes", "10", "repetir_hora", "08:00")
	if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, f))); !strings.HasSuffix(l, "?criada=repete") {
		t.Fatalf("criar: %s", l)
	}
	if c := maisNova(t, st); c.State != campaign.StateRunning {
		t.Errorf("com a repetição, a primeira executa agora: %+v", c)
	}
	f = formCampanha("repetir", "semana", "repetir_hora", "08:00")
	if r := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f); r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), "marque ao menos um dia") {
		t.Errorf("sem dia: %d", r.Code)
	}
	acoes := map[string]bool{}
	evs, _ := st.AuditEvents(ctx, store.AuditFilter{Limit: 100})
	for _, e := range evs {
		acoes[e.Action] = true
	}
	if !acoes["campanha.repetir"] || !acoes["campanha.repetir.parar"] {
		t.Errorf("auditoria: %v", acoes)
	}
}

// Na data: a nova execução leva os computadores do dia, e só sai quando deve.
func TestExecucoesDaRepeticao(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := t.Context()
	ids := parquePorPredio(t, st)
	tombosComMaisUm(t, st)
	forum := ids["FORUM GERAL"]
	pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, url.Values{"nome": {"fórum"}, "tipo": {"sistema_todas"}, "predio": {fmt.Sprint(forum)},
		"observacao": {"0"}, "quando": {"prazo"}, "prazo": {"24"}, "repetir": {"semana"}, "repetir_dia": {"seg"}, "repetir_hora": {"08:00"}}))
	um := maisNova(t, st)
	rep, ok, _ := st.CampaignRepeat(ctx, um.ID)
	if !ok || um.Scope.Stages[0].Machines != 2 {
		t.Fatalf("a primeira: %+v", um)
	}
	passa := func(now time.Time) {
		t.Helper()
		if err := api.RunRepeats(ctx, st, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	agora := func() campaign.Repeat { r, _, _ := st.CampaignRepeat(ctx, um.ID); return r }
	due := rep.NextAt

	// Antes da hora, nada. Na hora, com a primeira ainda em andamento, espera.
	passa(due.Add(-time.Second))
	passa(due)
	passa(due.Add(campaign.RepeatGrace))
	if maisNova(t, st).ID != um.ID || !agora().NextAt.Equal(due) {
		t.Fatal("saiu com a anterior em andamento")
	}
	if b := pagina(h, "GET", "/painel/campanhas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Campanhas que repetem") {
		t.Error("lista")
	}
	// Terminou, dentro das seis horas: sai, com o computador que chegou depois, e a anterior vai para as arquivadas.
	entraNoForum(t, st, "EQ2003")
	terminaCampanha(t, st, um.ID, campaign.StateDone, "")
	passa(due.Add(2 * time.Hour))
	dois := maisNova(t, st)
	if dois.ID == um.ID || dois.OriginID != um.ID || dois.State != campaign.StateRunning || dois.Scope.Stages[0].Machines != 3 || dois.CreatedBy != "repetição · thyago" || dois.Name != "fórum" {
		t.Fatalf("a segunda: %+v", dois)
	}
	if c, _, _ := st.Campaign(ctx, um.ID); c.ArchivedAt == nil {
		t.Error("a anterior ficou na lista")
	}
	due = due.AddDate(0, 0, 7)
	if !agora().NextAt.Equal(due) {
		t.Errorf("a próxima: %s, quer %s", agora().NextAt, due)
	}
	passa(due.Add(-time.Hour)) // no mesmo minuto ou na mesma semana, nada mais
	if maisNova(t, st).ID != dois.ID {
		t.Fatal("saiu duas vezes")
	}

	// Pausada por alguém: não sai, e diz por quê.
	terminaCampanha(t, st, dois.ID, campaign.StatePaused, "pausada por ana.souza")
	passa(due)
	if r := agora(); maisNova(t, st).ID != dois.ID || !strings.Contains(r.Note, "está pausada por ana.souza: retome ou cancele") || !r.NextAt.Equal(due.AddDate(0, 0, 7)) {
		t.Fatalf("pausada por alguém: %+v", r)
	}
	if b := pagina(h, "GET", fmt.Sprintf("/painel/campanhas/%d", dois.ID), sessaoTeste, nil).Body.String(); !strings.Contains(b, "A última não executou.") {
		t.Error("a página não diz que não executou")
	}
	due = due.AddDate(0, 0, 7)
	// Pausada pelo servidor (uma falha): dá lugar à nova.
	terminaCampanha(t, st, dois.ID, campaign.StatePaused, "Fórum: 1 job(s) sem sucesso")
	passa(due)
	tres := maisNova(t, st)
	if c, _, _ := st.Campaign(ctx, dois.ID); tres.ID == dois.ID || c.State != campaign.StateCanceled || !strings.Contains(c.Detail, "encerrada pela repetição; estava pausada: Fórum: 1 job(s)") {
		t.Fatalf("a pausada pelo servidor: %+v", c)
	}
	if agora().Note != "" {
		t.Error("o motivo antigo ficou")
	}
	due = due.AddDate(0, 0, 7)
	// Ainda em andamento seis horas depois: pula.
	passa(due.Add(campaign.RepeatGrace + time.Minute))
	if r := agora(); maisNova(t, st).ID != tres.ID || !strings.Contains(r.Note, "ainda estava em andamento 6 horas depois") || !r.NextAt.Equal(due.AddDate(0, 0, 7)) {
		t.Fatalf("em andamento demais: %+v", r)
	}
	due = due.AddDate(0, 0, 7)
	// O servidor fora do ar por dias: não sai atrasada, num dia que ninguém escolheu.
	terminaCampanha(t, st, tres.ID, campaign.StateDone, "")
	passa(due.Add(50 * time.Hour))
	if r := agora(); maisNova(t, st).ID != tres.ID || !strings.Contains(r.Note, "fora do ar") || !r.NextAt.Equal(due.AddDate(0, 0, 7)) {
		t.Fatalf("atrasada: %+v", r)
	}
	due = due.AddDate(0, 0, 7)
	// O prédio ficou vazio: pula com o motivo, e a repetição continua.
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "1001", Building: "PREDIO SEDE"}, {Tombo: "2001", Building: "FORUM GERAL"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"EQ2001"} {
		if ok, err := st.RetireMachine(ctx, id, "teste", "t"); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	passa(due)
	if r := agora(); maisNova(t, st).ID != tres.ID || !strings.Contains(r.Note, "Nenhum equipamento") {
		t.Fatalf("vazio: %+v", r)
	}
	due = due.AddDate(0, 0, 7)
	// Com "os prédios novos", a Sede entra, sem ninguém mudar a campanha.
	r := agora()
	r.AllBuildings = true
	if err := st.SetCampaignRepeat(ctx, r); err != nil {
		t.Fatal(err)
	}
	passa(due)
	quatro := maisNova(t, st)
	if quatro.ID == tres.ID || !slices.ContainsFunc(quatro.Scope.Buildings, func(b campaign.ScopeBuilding) bool { return b.ID == ids["PREDIO SEDE"] }) {
		t.Fatalf("com os novos: %+v", quatro)
	}
	acoes := map[string]int{}
	evs, _ := st.AuditEvents(ctx, store.AuditFilter{Limit: 200})
	for _, e := range evs {
		acoes[e.Action]++
	}
	if acoes["campanha.repeticao.criar"] != 3 || acoes["campanha.repeticao.pulada"] != 4 {
		t.Errorf("auditoria: %v", acoes)
	}
}

// Campanha guardada: na data, sai a primeira execução de verdade.
func TestGuardadaExecutaNaData(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	parquePorPredio(t, st)
	pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, formCampanha("tipo", "reboot", "aviso", "30", "repetir", "mes", "repetir_mes", "3", "repetir_hora", "21:00", "repetir_depois", "1")))
	c := maisNova(t, st)
	if l, _ := st.RunningCampaigns(t.Context()); len(l) != 0 {
		t.Fatalf("a guardada está em andamento: %+v", l)
	}
	rep, _, _ := st.CampaignRepeat(t.Context(), c.ID)
	if err := api.RunRepeats(t.Context(), st, nil, rep.NextAt); err != nil {
		t.Fatal(err)
	}
	if n := maisNova(t, st); n.ID == c.ID || n.State != campaign.StateRunning || n.Detail != "" || n.RebootDelay != 30*time.Minute || n.Type != jobs.TypeReboot {
		t.Errorf("a primeira de verdade: %+v", n)
	}
}

// Um erro do banco numa repetição não impede a outra.
func TestRepeticaoComErroNaoSeguraAsOutras(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	parquePorPredio(t, st)
	var ids []int64
	for range 2 {
		pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, formCampanha("repetir", "mes", "repetir_mes", "3", "repetir_hora", "21:00", "repetir_depois", "1", "nome", fmt.Sprintf("n%d", len(ids)))))
		ids = append(ids, maisNova(t, st).ID)
	}
	rep, _, _ := st.CampaignRepeat(t.Context(), ids[0])
	err := api.RunRepeats(t.Context(), quebraUma{st, ids[0]}, nil, rep.NextAt)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("repetição da campanha %d", ids[0])) {
		t.Errorf("erro: %v", err)
	}
	if n := maisNova(t, st); n.OriginID != ids[1] {
		t.Errorf("a outra não saiu: %+v", n)
	}
}

type quebraUma struct {
	*store.Memory
	id int64
}

func (q quebraUma) LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error) {
	if origin == q.id {
		return campaign.Campaign{}, false, errors.New("banco")
	}
	return q.Memory.LatestRun(ctx, origin)
}

// deNovoIgual encerra a campanha mais nova, executa de novo pela conferência, e confere que a segunda leva o mesmo que a primeira.
func deNovoIgual(t *testing.T, h http.Handler, st *store.Memory) {
	t.Helper()
	a := maisNova(t, st)
	terminaCampanha(t, st, a.ID, campaign.StateDone, "")
	r := pagina(h, "POST", fmt.Sprintf("/painel/campanhas/%d/de-novo", a.ID), sessaoAdmin, url.Values{})
	form := camposDe(r.Body.String())
	form.Set("confirmar", "1")
	if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form)); !strings.Contains(l, "criada=1") {
		t.Fatalf("de novo: %d %s; depois %s", r.Code, local(r), l)
	}
	n := maisNova(t, st)
	if n.OriginID != a.ID || n.Type != a.Type || n.App != a.App || n.Version != a.Version || n.Target() != a.Target() || !reflect.DeepEqual(n.Remove, a.Remove) || n.Observe != a.Observe {
		t.Errorf("a segunda: %+v %+v\nera: %+v %+v", n, n.Remove, a, a.Remove)
	}
}

var campoEscondido = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

// camposDe: os campos escondidos da conferência, como o navegador os mandaria.
func camposDe(b string) url.Values {
	out := url.Values{}
	if i := strings.Index(b, `id="criar"`); i >= 0 {
		b = b[i:]
	}
	for _, m := range campoEscondido.FindAllStringSubmatch(b, -1) {
		out.Add(m[1], html.UnescapeString(m[2]))
	}
	return out
}

// tombosComMaisUm: o patrimônio, com o EQ2003 já no Fórum, antes de o computador existir (o painel guarda o patrimônio por uns instantes).
func tombosComMaisUm(t *testing.T, st *store.Memory) {
	t.Helper()
	if err := st.ReplaceAssetLocations(t.Context(), []store.AssetLocation{
		{Tombo: "1001", Building: "PREDIO SEDE"}, {Tombo: "1002", Building: "PREDIO SEDE"}, {Tombo: "1003", Building: "PREDIO SEDE"},
		{Tombo: "1004", Building: "PREDIO SEDE"}, {Tombo: "1005", Building: "PREDIO SEDE"}, {Tombo: "2001", Building: "FORUM GERAL"},
		{Tombo: "2002", Building: "FORUM GERAL"}, {Tombo: "2003", Building: "FORUM GERAL"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
}

// entraNoForum: um computador novo no Fórum Geral.
func entraNoForum(t *testing.T, st *store.Memory, nome string) {
	t.Helper()
	if _, err := st.SaveInventory(t.Context(), nome, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + nome, OS: protocol.OSInfo{Family: "windows", Hostname: nome}}); err != nil {
		t.Fatal(err)
	}
}
