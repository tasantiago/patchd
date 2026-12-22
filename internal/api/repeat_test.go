package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O clique duplo: cinco vezes o mesmo formulário ao mesmo tempo vale uma, com a mesma resposta para
// todos; outro texto, outra pessoa ou depois da janela é outro pedido.
func TestCliqueDuplo(t *testing.T) {
	defer api.SetRepeatWindow(300 * time.Millisecond)()
	ctx := t.Context()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	_ = credencialDe(t, st, maqWin)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityDiagnose, protocol.CapabilityMessage})
	cinco := func(caminho string, f url.Values) (destinos map[string]int) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		destinos = map[string]int{}
		for range 5 {
			wg.Go(func() {
				r := pagina(h, "POST", caminho, sessaoAdmin, f)
				mu.Lock()
				defer mu.Unlock()
				destinos[r.Header().Get("Location")]++
				if r.Code != http.StatusSeeOther {
					t.Errorf("%s: %d", caminho, r.Code)
				}
			})
		}
		wg.Wait()
		return destinos
	}
	conta := func(tipo string) (n int) {
		l, _ := st.Jobs(ctx, maqWin, 100)
		for _, j := range l {
			if j.Type == tipo {
				n++
			}
		}
		return n
	}
	for caminho, x := range map[string]struct {
		f    url.Values
		tipo string
	}{
		"/painel/maquinas/" + maqWin + "/diagnostico": {url.Values{}, jobs.TypeDiagnose},
		"/painel/maquinas/" + maqWin + "/recado":      {url.Values{"texto": {"Vou reiniciar às 15h"}}, jobs.TypeMessage},
	} {
		if d := cinco(caminho, x.f); len(d) != 1 || strings.Contains(strings.Join(chaves(d), ""), "erro") {
			t.Errorf("%s: %v", caminho, d)
		}
		if n := conta(x.tipo); n != 1 {
			t.Errorf("%s: %d jobs", x.tipo, n)
		}
	}
	// Outro texto é outro recado, e o mesmo texto depois da janela também.
	pagina(h, "POST", "/painel/maquinas/"+maqWin+"/recado", sessaoAdmin, url.Values{"texto": {"Outro recado"}})
	time.Sleep(400 * time.Millisecond)
	pagina(h, "POST", "/painel/maquinas/"+maqWin+"/recado", sessaoAdmin, url.Values{"texto": {"Outro recado"}})
	if n := conta(jobs.TypeMessage); n != 3 {
		t.Errorf("recados: %d", n)
	}
	// A resposta de um não vai para a sessão do outro: a leitura continua recusada.
	f := url.Values{"texto": {"Aviso para todos"}, "nivel": {"info"}, "horas": {"4"}}
	if d := cinco("/painel/avisos/publicar", f); len(d) != 1 {
		t.Errorf("%v", d)
	}
	if r := pagina(h, "POST", "/painel/avisos/publicar", sessaoTeste, f); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if l, _ := st.ActiveUserNotices(ctx, time.Now()); len(l) != 1 {
		t.Errorf("avisos: %d", len(l))
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "aviso.publicar"}); len(ev) != 1 {
		t.Errorf("trilha: %d", len(ev))
	}
}

func chaves(m map[string]int) (out []string) {
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Quem usa o computador também clica duas vezes: o mesmo pedido de ajuda entra uma vez só.
func TestCliqueDuploNoPedidoDeAjuda(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.HelpKey: api.HelpOn}))
	cred := credencialDe(t, st, maqWin)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { pedeAjuda(t, h, cred, contaAna, "impressora", "a fila está travada") })
	}
	wg.Wait()
	if l, _ := st.HelpTickets(t.Context(), store.HelpFilter{}); len(l) != 1 {
		t.Errorf("%d pedidos", len(l))
	}
}
