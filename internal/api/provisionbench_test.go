package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A bancada: cada computador na coluna do ponto em que está, e o que precisa de alguém em destaque.
func TestBancada(t *testing.T) {
	agora := time.Now().UTC().Truncate(time.Second)
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }))
	n := navegador{t, h}
	const pag = "/painel/provisionamento/bancada"
	n.tem("vazia", n.ver(sessaoTeste, pag), `content="60"`, "Falta autorizar", "Entregues hoje", "Nenhum.")
	agora = agora.Add(-96 * time.Hour)
	n.fichaPronta(url.Values{"tombo": {"1001"}, "nome": {"PC-1001"}})
	agora = agora.Add(96 * time.Hour)
	p := n.fichaPronta(url.Values{"tombo": {"1002"}, "nome": {"PC-1002"}, "setor": {"PROTOCOLO"}, "pessoa": {"Rui <Lima>"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"1002"}, "prazo": {"3"}})
	b := n.ver(sessaoTeste, pag)
	coluna := func(titulo string) string {
		_, c, _ := strings.Cut(b, `aria-label="`+titulo+`">`)
		c, _, _ = strings.Cut(c, "</section>")
		return c
	}
	n.tem("falta autorizar", coluna("Falta autorizar"), `<span class="bn-n">1</span>`, "PC-1001", `class="bn-atencao"`, "esperando a autorização", "há 4 d")
	n.tem("pode formatar", coluna("Pode formatar"), `<span class="bn-n">1</span>`, "PC-1002", "PROTOCOLO", "Rui &lt;Lima&gt;", "até ")
	if strings.Contains(coluna("Pode formatar"), "atencao") || strings.Contains(b, `id="tempos"`) {
		t.Error("destaque em quem está em dia, ou tempos sem nenhum entregue")
	}
	n.tem("o aviso", b, "1 pede atenção")
	n.tem("pausada", n.ver(sessaoTeste, pag+"?pausa=1"), "Recarga pausada", "Voltar a atualizar")
	if b := n.ver(sessaoTeste, pag+"?pausa=1"); strings.Contains(b, `http-equiv="refresh"`) {
		t.Error("a página pausada recarrega")
	}
	n.tem("modo TV", n.ver(sessaoTeste, pag+"?tv=1"), `<body class="tv bn-tv">`, "<time>"+agora.Format("15:04")+"</time>", "Sair do modo TV", `http-equiv="refresh"`)
	// Na TV ninguém rola a tela: cabem seis por coluna, com quem pede atenção à frente. O tombo só aparece quando o nome não o tem.
	for i := range 7 {
		n.fichaPronta(url.Values{"tombo": {fmt.Sprint(2001 + i)}, "serie": {fmt.Sprint("SER", 2001+i)}, "nome": {fmt.Sprintf("SALA-%c", 'A'+i)}})
	}
	b = n.ver(sessaoTeste, pag+"?tv=1")
	if c := coluna("Falta autorizar"); strings.Count(c, "<li") != 6 || !strings.Contains(c, "e mais 2") || !strings.Contains(c, `<span class="bn-n">8</span>`) || strings.Index(c, "PC-1001") > strings.Index(c, "SALA-") || !strings.Contains(c, "<small>tombo 2007</small>") || strings.Contains(c, "tombo 1001") {
		t.Errorf("a coluna da TV: %s", c)
	}
	if b = n.ver(sessaoTeste, pag); strings.Count(coluna("Falta autorizar"), "<li") != 8 {
		t.Error("fora da TV, a coluna mostra todos")
	}
	if r := pagina(h, "GET", pag, "", nil); r.Code != http.StatusSeeOther {
		t.Errorf("sem sessão: %d", r.Code)
	}
	// Olhar não muda nada.
	agora = agora.Add(12 * time.Minute)
	if l, _ := st.ProvisionOrders(t.Context(), store.ProvisionFilter{Open: true}); len(l) != 9 || !slices.ContainsFunc(l, func(o provision.Order) bool { return o.Hostname == "PC-1002" && o.State == provision.Authorized }) {
		t.Errorf("fichas: %+v", l)
	}
}
