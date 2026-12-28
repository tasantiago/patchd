package api_test

import (
	"net/http"
	"net/url"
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
		_, c, _ := strings.Cut(b, `<section aria-label="`+titulo+`">`)
		c, _, _ = strings.Cut(c, "</section>")
		return c
	}
	n.tem("falta autorizar", coluna("Falta autorizar"), "(1)", "PC-1001", `class="atencao"`, "esperando a autorização", "há 4 d")
	n.tem("pode formatar", coluna("Pode formatar"), "(1)", "PC-1002", "PROTOCOLO", "Rui &lt;Lima&gt;", "até ")
	if strings.Contains(coluna("Pode formatar"), "atencao") || strings.Contains(b, `id="tempos"`) {
		t.Error("destaque em quem está em dia, ou tempos sem nenhum entregue")
	}
	n.tem("o aviso", b, "1 pede atenção")
	n.tem("pausada", n.ver(sessaoTeste, pag+"?pausa=1"), "Recarga pausada", "Voltar a atualizar")
	if b := n.ver(sessaoTeste, pag+"?pausa=1"); strings.Contains(b, `http-equiv="refresh"`) {
		t.Error("a página pausada recarrega")
	}
	n.tem("modo TV", n.ver(sessaoTeste, pag+"?tv=1"), `<body class="tv">`, "Sair do modo TV", `http-equiv="refresh"`)
	if r := pagina(h, "GET", pag, "", nil); r.Code != http.StatusSeeOther {
		t.Errorf("sem sessão: %d", r.Code)
	}
	// Olhar não muda nada.
	agora = agora.Add(12 * time.Minute)
	if l, _ := st.ProvisionOrders(t.Context(), store.ProvisionFilter{Open: true}); len(l) != 2 || l[0].State != provision.Authorized {
		t.Errorf("fichas: %+v", l)
	}
}
