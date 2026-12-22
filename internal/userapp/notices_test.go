package userapp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os avisos no topo de qualquer aba, escapados; o vencido não aparece.
func TestAvisosDaTINaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	a := New(c.call)
	a.Addr = "127.0.0.1:5555"
	if strings.Contains(get(a, a.base()+"?aba=loja").Body.String(), "Aviso da TI") {
		t.Error("sem aviso, nada")
	}
	agora := time.Now()
	loja.Catalog.Notices = []protocol.SelfServiceNotice{
		{ID: 1, Text: "A internet <caiu>\nvolta às 14h", Level: protocol.NoticeWarn, At: agora, Until: agora.Add(time.Hour)},
		{ID: 2, Text: "já passou", Level: protocol.NoticeInfo, At: agora, Until: agora.Add(-time.Second)}}
	for _, aba := range []string{"loja", "pedidos", "atualizacoes"} {
		pg := get(a, a.base()+"?aba="+aba).Body.String()
		if strings.Count(pg, "<b>Aviso da TI</b>") != 1 || !strings.Contains(pg, "A internet &lt;caiu&gt;\nvolta às 14h") || !strings.Contains(pg, `class="aviso atencao aviso-ti"`) || strings.Contains(pg, "já passou") {
			t.Errorf("aba %s", aba)
		}
	}
}

// O balão: cada aviso uma vez; o agente ou o servidor sem os avisos não é incomodado.
func TestBalaoDoAvisoDaTI(t *testing.T) {
	agora := time.Now()
	n := func(id int64, texto string) protocol.SelfServiceNotice {
		return protocol.SelfServiceNotice{ID: id, Text: texto, Level: protocol.NoticeWarn, At: agora, Until: agora.Add(time.Hour)}
	}
	vencido := n(9, "velho")
	vencido.Until = agora.Add(-time.Minute)
	passo := 0
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out := make(chan Notice, 8)
	acabou := make(chan bool)
	a := New(func(_ context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op != localapi.OpNotices {
			t.Errorf("a pergunta é leve: %s", r.Op)
		}
		passo++
		switch passo {
		case 1:
			return localapi.Response{OK: true, Notices: []protocol.SelfServiceNotice{n(1, "a internet\ncaiu"), vencido}}, nil
		case 2:
			return localapi.Response{OK: true, Notices: []protocol.SelfServiceNotice{n(1, "a internet\ncaiu"), n(2, "a impressão também")}}, nil
		case 3:
			return localapi.Response{Code: localapi.CodeOff}, nil // daqui em diante, horas sem perguntar
		}
		t.Error("perguntou de novo a quem não tem avisos")
		return localapi.Response{}, nil
	})
	go func() { a.WatchNotices(ctx, 0, time.Millisecond, out); close(acabou) }()
	var ditos []string
	for len(ditos) < 2 {
		select {
		case x := <-out:
			titulo, texto := noticeText(x)
			ditos = append(ditos, titulo+": "+texto)
		case <-ctx.Done():
			t.Fatalf("%q", ditos)
		}
	}
	time.Sleep(30 * time.Millisecond)
	cancel()
	<-acabou
	if len(out) != 0 || ditos[0] != "Aviso da TI: a internet caiu" || ditos[1] != "Aviso da TI: a impressão também" || passo != 3 {
		t.Errorf("%q %d", ditos, passo)
	}
}
