package userapp

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestSistemasNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	a := appDeTeste(c)
	a.Loc = time.UTC
	ver := func() string { return get(a, a.base()+"?aba=sistemas").Body.String() }
	if pg := ver(); strings.Contains(pg, "Os sistemas estão no ar?") || strings.Contains(pg, "aba=sistemas") && strings.Contains(pg, `title="Sistemas"`) {
		t.Error("sem sistema cadastrado, sem a aba")
	}
	hoje, ontem := a.now().Add(-90*time.Minute), a.now().Add(-26*time.Hour)
	loja.Catalog.Systems = []protocol.SelfServiceSystem{
		{Name: "Processo <b>", State: protocol.SystemDown, Since: &hoje, Hint: "Use o plantão."}, {Name: "Ponto", State: protocol.SystemDown, Since: &ontem},
		{Name: "Correio", State: protocol.SystemSlow}, {Name: "Intranet", State: protocol.SystemUp}, {Name: "Biblioteca", State: "palavra nova"}}
	r := get(a, a.base()+"?aba=sistemas")
	pg := r.Body.String()
	for _, quer := range []string{"Processo &lt;b&gt;", "Desde 08:00. A equipe de TI já sabe. Use o plantão.", "Desde 16/10 07:30. A equipe de TI já sabe.", "2 sistemas estão fora do ar", "não precisa ligar",
		"respondendo devagar", `<span class="selo sucesso">no ar</span>`, "sem informação agora", `title="há sistema fora do ar"`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if r.Header().Get("Refresh") != "60" {
		t.Error("a página volta sozinha")
	}
	// O aviso automático no topo das outras abas não tem hora para vencer; na própria aba, seria repetido.
	loja.Catalog.Notices = []protocol.SelfServiceNotice{{ID: protocol.SystemNoticeBase + 3, Text: "Processo está fora do ar", Level: protocol.NoticeWarn, At: hoje, Until: a.now().Add(time.Hour)}}
	if pg := get(a, a.base()+"?aba=loja").Body.String(); !strings.Contains(pg, "Processo está fora do ar") || strings.Contains(pg, "vale até") {
		t.Error("aviso no topo da loja")
	}
	if strings.Contains(ver(), "Aviso da TI") {
		t.Error("repetido na aba Sistemas")
	}
	loja.Catalog.Systems = loja.Catalog.Systems[2:]
	if pg := ver(); !strings.Contains(pg, "Nenhum sistema fora do ar agora.") || strings.Contains(pg, `title="há sistema fora do ar"`) {
		t.Error("tudo no ar")
	}
}
