package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// roboTeste: o painel com o robô ligado a um Telegram de mentira, e o Telegram 81 vinculado à
// conta thyago (admin do AD), com autenticador.
type roboTeste struct {
	*tgServidor
	h       http.Handler
	st      *store.Memory
	segredo []byte
	upd     int64
	delta   int64
}

func novoRobo(t *testing.T, opts ...api.Option) *roboTeste {
	t.Helper()
	return novoRoboNoCanal(t, "", opts...)
}

// novoRoboNoCanal: o mesmo, com o canal dos avisos ligado.
func novoRoboNoCanal(t *testing.T, canal string, opts ...api.Option) *roboTeste {
	t.Helper()
	ctx := context.Background()
	f := novoTGServidor(t)
	c, err := telegram.New("123456789:"+strings.Repeat("R", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, append([]api.Option{api.WithJobKey(priv), api.WithPublicURL("https://patchd.exemplo.local:8443"),
		api.WithTelegram(&tgFalso{c: c, chat: canal}, chave, "", func(r func(context.Context) error) { run = r })}, opts...)...)
	r := &roboTeste{tgServidor: f, h: h, st: st, delta: -1}
	r.segredo = autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("ROBOROBOR2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("ROBOROBOR2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	t.Cleanup(func() { cancel(); <-fim })
	return r
}

// diz manda um texto na conversa privada e devolve as chamadas do robô.
func (r *roboTeste) diz(t *testing.T, texto string) []tgChamada {
	t.Helper()
	r.upd++
	return r.passo(t, msgPriv(r.upd, r.upd, 81, texto))
}

// toca aperta um botão (o callback_data).
func (r *roboTeste) toca(t *testing.T, data string) []tgChamada {
	t.Helper()
	r.upd++
	return r.passo(t, botao(r.upd, 81, data, 1000+r.upd, true))
}

// confirma aperta o botão de uma ação ("a:"), confirma e manda o código do autenticador (cada
// código vale uma vez: até três confirmações por teste).
func (r *roboTeste) confirma(t *testing.T, data string) []tgChamada {
	t.Helper()
	r.toca(t, data)
	r.toca(t, "c:"+strings.TrimPrefix(data, "a:"))
	d := r.delta
	r.delta++
	return r.diz(t, codigoAgora(r.segredo, d))
}

// tgBotao: o callback_data do botão com o texto; "" se não há.
func tgBotao(cs []tgChamada, texto string) string {
	for _, c := range cs {
		kb, _ := c.P["reply_markup"].(map[string]any)
		linhas, _ := kb["inline_keyboard"].([]any)
		for _, l := range linhas {
			for _, b := range l.([]any) {
				m := b.(map[string]any)
				if s, _ := m["text"].(string); strings.Contains(s, texto) {
					d, _ := m["callback_data"].(string)
					return d
				}
			}
		}
	}
	return ""
}
