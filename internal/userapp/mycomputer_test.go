package userapp

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

func centralComRetrato(loja localapi.Response, retrato *localapi.Response, vezes *atomic.Int64) *App {
	c := &canal{loja: loja}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpMyComputer {
			vezes.Add(1)
			return *retrato, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	return a
}

// A aba só existe se o servidor libera, só lê quando aberta, e o botão só leva aonde há o que fazer.
func TestMeuComputador(t *testing.T) {
	loja := lojaDeTeste(0)
	var vezes atomic.Int64
	r := localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{
		{ID: "senha", Level: protocol.MyAct, Title: "Sua senha vence em <3> dias", Do: "Troque agora."},
		{ID: "bateria", Level: protocol.MyWarn, Title: "A bateria está gasta", Do: "Peça a troca.", Tab: "ajuda"},
		{ID: "ligado", Level: protocol.MyWarn, Title: "Ligado há 20 dias", Tab: "reinicio"},
		{ID: "disco", Level: protocol.MyFine, Title: "Disco com espaço: 120 GB livres"}}}}
	a := centralComRetrato(loja, &r, &vezes)
	ver := func(aba string) string { return get(a, a.base()+"?aba="+aba).Body.String() }
	if pg := ver("computador"); strings.Contains(pg, "Meu computador") || vezes.Load() != 0 {
		t.Error("servidor que não libera: sem a aba")
	}
	loja.Catalog.MyComputer = protocol.MyComputerOn
	if pg := ver("loja"); !strings.Contains(pg, "Meu computador") || vezes.Load() != 0 {
		t.Error("nas outras abas, só o item do menu, sem ler nada")
	}
	pg := ver("computador")
	for _, quer := range []string{"Uma coisa precisa de você", "Sua senha vence em &lt;3&gt; dias", "Troque agora.", "✓ Disco com espaço: 120 GB livres", "Só você vê esta página"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Contains(pg, "btn-ir\" href") {
		t.Error("sem a aba de ajuda nem reinício a marcar, não há botão")
	}
	loja.Catalog.Help = &protocol.SelfServiceHelpState{}
	if pg := ver("computador"); strings.Count(pg, `class="btn-ir"`) != 1 || !strings.Contains(pg, "Pedir ajuda</a>") {
		t.Error("com a aba de ajuda, o botão dela")
	}
	r.MyComputer = &protocol.MyComputer{Items: r.MyComputer.Items[3:]}
	if pg := ver("computador"); !strings.Contains(pg, "Tudo certo com este computador") {
		t.Error("tudo certo")
	}
	r = localapi.Response{Code: localapi.CodeOff}
	if pg := ver("computador"); !strings.Contains(pg, "Não foi possível conferir") {
		t.Error("agente que não respondeu")
	}
}

// O ícone avisa só com os avisos ligados, só do que o agente marcou para hoje, uma vez por dia.
func TestIconeAvisaDoComputador(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.MyComputer = protocol.MyComputerOn
	var vezes atomic.Int64
	r := localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{
		{ID: "senha", Level: protocol.MyAct, Title: "Sua senha vence amanhã", Do: "Troque agora.", Notify: true},
		{ID: "disco", Level: protocol.MyAct, Title: "O disco está quase cheio"}}}}
	a := centralComRetrato(loja, &r, &vezes)
	var hora atomic.Int64
	hora.Store(time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC).Unix())
	a.Now, a.Loc = func() time.Time { return time.Unix(hora.Load(), 0) }, time.UTC
	roda := func(por time.Duration) []Notice {
		ctx, cancela := context.WithCancel(context.Background())
		out, fim := make(chan Notice), make(chan struct{})
		go func() { a.WatchComputer(ctx, 0, time.Millisecond, out); close(fim) }()
		var l []Notice
		prazo := time.After(por)
		for {
			select {
			case n := <-out:
				if l = append(l, n); len(l) == 1 {
					hora.Add(24 * 3600) // o dia seguinte: avisa de novo
				}
			case <-prazo:
				cancela()
				<-fim
				return l
			}
		}
	}
	if l := roda(50 * time.Millisecond); len(l) != 0 || vezes.Load() != 0 {
		t.Errorf("sem os avisos ligados: %+v", l)
	}
	loja.Catalog.MyComputer = protocol.MyComputerBalloon
	l := roda(200 * time.Millisecond)
	if len(l) != 2 || len(l[0].Mine) != 1 || l[0].Tab() != tabMine {
		t.Fatalf("um por dia, em dois dias: %+v", l)
	}
	if titulo, texto := noticeText(l[0]); titulo != "Seu computador" || texto != "Sua senha vence amanhã. Troque agora." {
		t.Errorf("%q %q", titulo, texto)
	}
	if _, texto := noticeText(Notice{Mine: r.MyComputer.Items}); texto != "Sua senha vence amanhã; O disco está quase cheio. Clique para ver o que fazer." {
		t.Errorf("%q", texto)
	}
}

// "O que mudou": por dia, com quem pediu; só com o servidor que sabe contar, e lido só quando se abre.
func TestOQueMudouNoComputador(t *testing.T) {
	agora := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	loja := lojaDeTeste(0)
	loja.Catalog.MyComputer = protocol.MyComputerOn
	resposta, vezes := localapi.Response{OK: true, Changes: &protocol.SelfServiceChanges{More: 3, Changes: []protocol.SelfServiceChange{
		{At: agora.Add(-time.Hour), Title: "7-Zip 24.08 instalado", By: protocol.ChangeByYou}, {At: agora.Add(-2 * time.Hour), Title: "Programas atualizados", Detail: "<Edge>; Java"},
		{At: agora.Add(-20 * time.Hour), Title: "Computador reiniciado", By: protocol.ChangeByIT}, {At: agora.Add(-10 * 24 * time.Hour), Title: "Correção feita: x", By: protocol.ChangeByOther}, {At: agora.Add(-10 * 24 * time.Hour), Title: "y", By: "inventado"}}}}, 0
	c := &canal{loja: loja}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		switch r.Op {
		case localapi.OpChanges:
			vezes++
			return resposta, nil
		case localapi.OpMyComputer:
			return localapi.Response{OK: true, MyComputer: &protocol.MyComputer{}}, nil
		}
		return c.call(ctx, r)
	})
	a.Addr, a.Loc, a.Now = "127.0.0.1:5555", time.UTC, func() time.Time { return agora }
	ver := func(q string) string { return get(a, a.base()+"?aba="+q).Body.String() }
	if pg := ver("computador"); strings.Contains(pg, "O que mudou") {
		t.Error("servidor anterior: sem o link")
	}
	if pg := ver("computador&ver=mudancas"); vezes != 0 || !strings.Contains(pg, "Tudo certo") {
		t.Error("nem pelo endereço")
	}
	loja.Catalog.Changes = true
	if pg := ver("computador"); !strings.Contains(pg, "aba=computador&amp;ver=mudancas") || vezes != 0 {
		t.Error("o link, sem ler nada")
	}
	pg := ver("computador&ver=mudancas")
	i := 0
	for _, quer := range []string{"<h2>Hoje</h2>", "7-Zip 24.08 instalado", "a seu pedido", "14:00", "&lt;Edge&gt;; Java", "<h2>Ontem</h2>", "pela equipe de TI", "<h2>13/12/2026</h2>", "a pedido de outra pessoa", "E mais 3, mais antigas."} {
		n := strings.Index(pg[i:], quer)
		if n < 0 {
			t.Fatalf("falta %q, nesta ordem, em\n%s", quer, pg[strings.Index(pg, "<main"):])
		}
		i += n
	}
	if strings.Contains(pg, "inventado") || strings.Count(pg, "13/12/2026") != 1 {
		t.Error("quem pediu sai de uma lista; o dia aparece uma vez")
	}
	resposta.Changes = &protocol.SelfServiceChanges{}
	if !strings.Contains(ver("computador&ver=mudancas"), "Nada mudou neste computador nos últimos 30 dias.") {
		t.Error("vazia")
	}
	// O servidor conhece o computador há menos tempo: a página diz desde quando, com e sem mudanças.
	desde := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	resposta.Changes.Since = &desde
	if pg := ver("computador&ver=mudancas"); !strings.Contains(pg, "Nada mudou neste computador desde 09/12/2026, até onde o registro alcança.") || strings.Contains(pg, "últimos 30 dias") {
		t.Error("vazia e recente")
	}
	resposta.Changes.Changes = []protocol.SelfServiceChange{{At: desde.Add(time.Hour), Title: "Editor instalado"}}
	if pg := ver("computador&ver=mudancas"); !strings.Contains(pg, "Desde 09/12/2026, até onde o registro alcança, do mais novo") || strings.Contains(pg, "últimos 30 dias") {
		t.Error("recente")
	}
	resposta = localapi.Response{Code: localapi.CodeUnavailable}
	if !strings.Contains(ver("computador&ver=mudancas"), "Não foi possível ler agora.") {
		t.Error("sem resposta")
	}
}
