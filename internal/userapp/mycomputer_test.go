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
