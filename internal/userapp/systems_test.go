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
	if pg := ver(); !strings.Contains(pg, "Um sistema está lento.") || !strings.Contains(pg, "Um sistema está sem informação recente.") || strings.Contains(pg, "Nenhum sistema fora do ar agora.") {
		t.Error("a faixa de status deve informar lentidão e leituras ausentes")
	}
	loja.Catalog.Systems = loja.Catalog.Systems[1:2]
	if pg := ver(); !strings.Contains(pg, "Nenhum sistema fora do ar agora.") || strings.Contains(pg, `title="há sistema fora do ar"`) {
		t.Error("tudo no ar")
	}
}

// A manutenção programada: a que vem aparece antes; durante, o sistema parado não é uma queda, e a pessoa lê até
// quando. Quem diz que é agora é o servidor, e não o relógio do computador.
func TestManutencaoNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	a := appDeTeste(&canal{loja: loja})
	a.Loc = time.UTC
	agora := a.now() // 17/10, 09:30
	mostra := func(m *protocol.SystemMaintenance, estado string) string {
		desde := agora.Add(-10 * time.Minute)
		s := protocol.SelfServiceSystem{Name: "Processo", State: estado, Hint: "Use o plantão.", Maint: m}
		if estado == protocol.SystemDown {
			s.Since = &desde
		}
		loja.Catalog.Systems = []protocol.SelfServiceSystem{s, {Name: "Correio", State: protocol.SystemUp}}
		return get(a, a.base()+"?aba=sistemas").Body.String()
	}
	em := func(de, ate time.Duration, nota string) *protocol.SystemMaintenance {
		return &protocol.SystemMaintenance{From: agora.Add(de), Until: agora.Add(ate), Note: nota}
	}
	for quer, m := range map[string]*protocol.SystemMaintenance{
		"Manutenção programada hoje, das 20:00 às 22:00. Volta com a versão nova.": em(630*time.Minute, 750*time.Minute, "Volta com a versão nova."),
		"Manutenção programada amanhã, das 08:30 às 10:30.":                        em(23*time.Hour, 25*time.Hour, ""),
		"Manutenção programada 20/10, das 09:30 às 10:30.":                         em(72*time.Hour, 73*time.Hour, ""),
		"Manutenção programada de 17/10 21:30 a 18/10 05:30.":                      em(12*time.Hour, 20*time.Hour, ""),
	} {
		pg := mostra(m, protocol.SystemUp)
		if !strings.Contains(pg, quer) || !strings.Contains(pg, "Nenhum sistema fora do ar agora.") || strings.Contains(pg, "em manutenção") {
			t.Errorf("sem %q", quer)
		}
	}
	m := em(-time.Hour, time.Hour, "Prazos suspensos <b>.")
	m.Now = true
	pg := mostra(m, protocol.SystemDown)
	for _, quer := range []string{`<span class="selo atencao">em manutenção</span>`, "Programada pela equipe de TI, até 10:30. Prazos suspensos &lt;b&gt;.", "Um sistema está em manutenção programada: veja abaixo até quando."} {
		if !strings.Contains(pg, quer) {
			t.Errorf("durante: sem %q", quer)
		}
	}
	for _, nao := range []string{"fora do ar</span>", `title="há sistema fora do ar"`, "Nenhum sistema fora", "Use o plantão", "Desde "} {
		if strings.Contains(pg, nao) {
			t.Errorf("durante: com %q", nao)
		}
	}
	if pg := mostra(m, protocol.SystemUp); !strings.Contains(pg, "Em manutenção programada até 10:30: pode parar a qualquer momento. Prazos suspensos") || !strings.Contains(pg, ">no ar</span>") {
		t.Error("durante, e ainda respondendo")
	}
	// Marcada para depois, e o sistema caiu antes: é uma queda, com a manutenção que vem contada ao lado.
	if pg := mostra(em(time.Hour, 2*time.Hour, ""), protocol.SystemDown); !strings.Contains(pg, "Desde 09:20. A equipe de TI já sabe. Use o plantão. Manutenção programada hoje, das 10:30 às 11:30.") || !strings.Contains(pg, "Um sistema está fora do ar.") {
		t.Error("caiu antes da manutenção")
	}
}
