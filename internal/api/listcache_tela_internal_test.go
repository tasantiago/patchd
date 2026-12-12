package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// O clique da Tela remota (um por segundo numa sessão) não zera a cópia da lista do
// Inventário; os outros formulários do painel zeram.
func TestCliqueDaTelaNaoZeraALista(t *testing.T) {
	a := &api{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now}
	h := a.sameOrigin(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	post := func(path string) {
		a.invList.rows, a.invList.at = []store.InventoryRow{{}}, time.Now()
		req := httptest.NewRequest("POST", path, strings.NewReader("t.x=1&t.y=2"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	post("/painel/tela/" + strings.Repeat("ab", 16) + "/clique")
	if a.invList.rows == nil {
		t.Error("o clique da Tela remota zerou a lista do Inventário")
	}
	post("/painel/maquinas/x/aposentar")
	if a.invList.rows != nil {
		t.Error("o formulário comum não zerou a lista")
	}
}
