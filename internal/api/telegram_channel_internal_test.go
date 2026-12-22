package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// canalFalso: o Telegram (só o sendMessage) e o servidor (canal, avisos ligados, status).
type canalFalso struct {
	mu    sync.Mutex
	msgs  []map[string]any
	c     *telegram.Client
	kinds []string
	notas []error
	fora  bool // o Telegram não responde
}

func (f *canalFalso) Client() *telegram.Client { return f.c }
func (f *canalFalso) Chat() string             { return "@canal_da_ti" }
func (f *canalFalso) Kinds() []string          { return f.kinds }
func (f *canalFalso) NoteChannel(err error, _ time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notas = append(f.notas, err)
}

func (f *canalFalso) enviadas() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.msgs...)
}

func novoCanalFalso(t *testing.T, kinds ...string) *canalFalso {
	f := &canalFalso{kinds: kinds}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(b, &p)
		f.mu.Lock()
		fora := f.fora
		if !fora {
			f.msgs = append(f.msgs, p)
		}
		f.mu.Unlock()
		if fora {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":-100,"type":"channel"}}}`)
	}))
	t.Cleanup(srv.Close)
	c, err := telegram.New("123456789:"+strings.Repeat("D", 35), telegram.Options{HTTP: srv.Client(), BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	f.c = c
	return f
}

// O resumo das pendências sai no horário (no fuso do painel), uma vez por horário, com os botões
// de 24 h; fora do horário, com o horário vencido há mais de 2 h ou sem nada esperando, não sai.
func TestResumoDasPendenciasNoCanal(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	f := novoCanalFalso(t, "pedidos")
	agora := time.Date(2026, 12, 17, 7, 59, 0, 0, time.UTC)
	a := &api{store: st, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return agora }, timezone: "UTC", tg: f}
	if _, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\ana.souza`, AppID: "7zip",
		Version: "26.05", Action: "instalar"}); err != nil {
		t.Fatal(err)
	}
	if err := a.tgDigest(ctx, f.c, "@canal_da_ti"); err != nil || len(f.enviadas()) != 0 {
		t.Fatalf("antes do horário: %v %d", err, len(f.enviadas()))
	}
	agora = agora.Add(6 * time.Minute) // 08:05
	if err := a.tgDigest(ctx, f.c, "@canal_da_ti"); err != nil || len(f.enviadas()) != 1 {
		t.Fatalf("no horário: %v %d", err, len(f.enviadas()))
	}
	m := f.enviadas()[0]
	txt, _ := m["text"].(string)
	for _, quer := range []string{"Resumo das pendências</b> · 17/12 08:00", "Pedidos do autoatendimento</b> (1)", "nº 1: 7zip <code>26.05</code>", "Os botões valem 24 horas"} {
		if !strings.Contains(txt, quer) {
			t.Errorf("resumo sem %q:\n%s", quer, txt)
		}
	}
	if m["chat_id"] != "@canal_da_ti" || m["reply_markup"] == nil {
		t.Errorf("destino ou botões: %v", m)
	}
	if len(f.notas) != 1 || f.notas[0] != nil {
		t.Errorf("status do canal: %v", f.notas)
	}
	// O mesmo horário não repete.
	agora = agora.Add(30 * time.Minute)
	_ = a.tgDigest(ctx, f.c, "@canal_da_ti")
	if len(f.enviadas()) != 1 {
		t.Fatal("o resumo saiu duas vezes")
	}
	// No dia seguinte, com o servidor voltando às 10:30: o horário passou há mais de 2 h.
	agora = time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	_ = a.tgDigest(ctx, f.c, "@canal_da_ti")
	if len(f.enviadas()) != 1 {
		t.Fatal("o resumo vencido saiu")
	}
	// Sem nada esperando, não sai.
	st2 := store.NewMemory()
	b := &api{store: st2, logger: a.logger, now: func() time.Time { return time.Date(2026, 12, 17, 8, 1, 0, 0, time.UTC) }, timezone: "UTC", tg: f}
	if err := b.tgDigest(ctx, f.c, "@canal_da_ti"); err != nil || len(f.enviadas()) != 1 {
		t.Fatalf("sem pendências: %v %d", err, len(f.enviadas()))
	}
}

// O pedido do autoatendimento vai ao canal com o botão (com "pedidos" ligado), uma vez.
func TestPedidoComBotaoNoCanal(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	_, _ = st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "60ef97e4-0001", Account: `EXEMPLO\ana.souza`, AppID: "7zip", Version: "26.05", Action: "instalar"})
	sem := novoCanalFalso(t, "campanhas")
	a := &api{store: st, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now, tg: sem}
	if err := a.tgChannelAlerts(ctx, sem.c, "@canal_da_ti"); err != nil || len(sem.enviadas()) != 0 {
		t.Fatalf("sem pedidos ligado: %v %v", err, sem.enviadas())
	}
	com := novoCanalFalso(t, "pedidos")
	a.tg = com
	if err := a.tgChannelAlerts(ctx, com.c, "@canal_da_ti"); err != nil || len(com.enviadas()) != 1 {
		t.Fatalf("com pedidos: %v %d", err, len(com.enviadas()))
	}
	txt, _ := com.enviadas()[0]["text"].(string)
	if !strings.Contains(txt, "1 aprovação(ões) nova(s) esperando") || !strings.Contains(txt, `🙋 nº 1: 7zip <code>26.05</code> (instalar) · EXEMPLO\ana.souza`) ||
		!strings.Contains(string(mustJSON(com.enviadas()[0]["reply_markup"])), "pedido 1") {
		t.Fatalf("aviso:\n%s", txt)
	}
	_ = a.tgChannelAlerts(ctx, com.c, "@canal_da_ti")
	if len(com.enviadas()) != 1 {
		t.Fatal("o mesmo pedido avisou de novo")
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// Os horários do resumo e o que fazer com cada falha do canal.
func TestHorariosEFalhasDoCanal(t *testing.T) {
	for v, quer := range map[string]string{"08:00": "08:00", " 14:30 , 08:00,08:00": "08:00,14:30", "desligado": "desligado", "": "desligado"} {
		mins, err := ParseTelegramDigest(v)
		if err != nil || FormatTelegramDigest(mins) != quer {
			t.Errorf("%q: %v %v", v, mins, err)
		}
	}
	for _, ruim := range []string{"8h", "24:00", "08:5", "1:00,2:00,3:00,4:00,5:00,6:00,7:00"} {
		if _, err := ParseTelegramDigest(ruim); err == nil {
			t.Errorf("%q aceito", ruim)
		}
	}
	for e, quer := range map[string]string{
		"telegram sendMessage: 400 Bad Request: chat not found":                          "Canal não encontrado",
		"telegram sendMessage: 403 Forbidden: bot is not a member of the channel chat":   "não está no canal",
		"telegram sendMessage: 400 Bad Request: not enough rights to send text messages": "como administrador",
		"telegram sendMessage: 401 Unauthorized":                                         "token",
	} {
		if h := tgChannelHint(e, "@canal_da_ti"); !strings.Contains(h, quer) {
			t.Errorf("%q: %s", e, h)
		}
	}
	// Com o ID de canal certo, o "chat not found" é o robô fora do canal.
	if h := tgChannelHint("telegram sendMessage: 400 Bad Request: chat not found", "-1003367683197"); !strings.Contains(h, "Adicionar administrador") {
		t.Errorf("ID de canal: %s", h)
	}
	// O quadro da aba: a falha depois da última entrega é "não está recebendo".
	f := &statusFalso{okAt: time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC), errAt: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC),
		err: "telegram sendMessage: 400 Bad Request: chat not found", kinds: []string{"pedidos", "desempenho"}}
	a := &api{now: time.Now, timezone: "UTC", tg: f}
	cv := a.telegramChannelView()
	if !cv.Failing || !strings.Contains(cv.Hint, "Canal não encontrado") || cv.Kinds != "pedidos esperando a TI (com o botão), alertas de desempenho" || cv.Digest != "08:00" {
		t.Errorf("quadro: %+v", cv)
	}
	f.okAt = f.errAt.Add(time.Minute)
	if a.telegramChannelView().Failing {
		t.Error("entregue depois da falha: não está falhando")
	}

}

type statusFalso struct {
	okAt, errAt time.Time
	err         string
	kinds       []string
}

func (f *statusFalso) Client() *telegram.Client { return nil }
func (f *statusFalso) Chat() string             { return "@canal_da_ti" }
func (f *statusFalso) Kinds() []string          { return f.kinds }
func (f *statusFalso) ChannelStatus() (time.Time, time.Time, string) {
	return f.okAt, f.errAt, f.err
}
