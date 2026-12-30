package agent

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A chamada vem do check-in, fica só na memória e some quando ele deixa de trazê-la, ou quando a conversa acaba.
func TestChamadaDaConversa(t *testing.T) {
	fim, codigo := false, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.TalkPath {
			t.Errorf("caminho %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(codigo)
		_ = json.NewEncoder(w).Encode(protocol.TalkView{ID: 7, Ended: fim})
	}))
	defer srv.Close()
	a := &Agent{Client: NewClient(srv.URL, "x", "v"), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	fala := func(id int64) error {
		_, err := a.Talk(t.Context(), protocol.TalkRequest{ID: id, Account: "ana", Action: protocol.TalkRead})
		return err
	}
	a.setTalk(&protocol.TalkCall{})
	if a.TalkCall() != nil {
		t.Error("sem número não é conversa")
	}
	a.setTalk(&protocol.TalkCall{ID: 7})
	if err := fala(7); err != nil || a.TalkCall() == nil {
		t.Fatal("aberta: ", err)
	}
	codigo = http.StatusNotFound // para uma conta pode não existir, e para outra sim
	if err := fala(7); err == nil || a.TalkCall() == nil {
		t.Error("a recusa apagou a chamada")
	}
	codigo, fim = http.StatusOK, true
	if _ = fala(6); a.TalkCall() == nil {
		t.Error("a que acabou era outra")
	}
	if _ = fala(7); a.TalkCall() != nil {
		t.Error("a que acabou ainda chama")
	}
	a.setTalk(&protocol.TalkCall{ID: 8})
	a.setTalk(nil)
	if a.TalkCall() != nil {
		t.Error("o check-in sem conversa não a tirou")
	}
}

// A pergunta na tela: a Central sabe dela enquanto dura; a que terminou não apaga a seguinte.
func TestPerguntaNaTela(t *testing.T) {
	a := &Agent{}
	if a.TalkAsk() != nil {
		t.Error("sem pergunta")
	}
	primeira := a.Asking("tecnico", "ver a sua tela")
	if q := a.TalkAsk(); q == nil || q.By != "tecnico" || q.What != "ver a sua tela" {
		t.Errorf("%+v", q)
	}
	segunda := a.Asking("outro", "rodar comandos neste computador")
	if primeira(); a.TalkAsk() == nil || a.TalkAsk().By != "outro" {
		t.Error("o fim da primeira apagou a segunda")
	}
	if segunda(); a.TalkAsk() != nil {
		t.Error("ainda pergunta")
	}
}
