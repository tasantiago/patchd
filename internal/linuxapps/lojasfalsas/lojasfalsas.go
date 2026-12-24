// Package lojasfalsas é um serviço do Snap de mentira, para os testes de quem lê ou muda os programas do Linux (internal/linuxapps).
package lojasfalsas

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/tasantiago/patchd/internal/linuxapps"
)

// Snapd atende num socket, como o de verdade. Os campos mudam com o teste rodando pelos métodos.
type Snapd struct {
	mu     sync.Mutex
	snaps  []linuxapps.Snap
	novos  []string // os que têm versão nova na loja
	recusa string   // o erro que ele responde a tudo
	Socket string
}

// Programa é um programa do Snap em uso, com um comando.
func Programa(nome, titulo, versao string) linuxapps.Snap {
	return linuxapps.Snap{Name: nome, Title: titulo, Version: versao, Revision: "20", Type: "app", Status: "active", Apps: []linuxapps.SnapApp{{Name: nome}}}
}

// Peca é o que os programas dividem: aparece na lista, e não é programa.
func Peca(nome string) linuxapps.Snap {
	return linuxapps.Snap{Name: nome, Title: nome, Version: "1", Revision: "5", Type: "base", Status: "active"}
}

// Antiga é a revisão que o Snap guarda para voltar atrás.
func Antiga(nome, revisao string) linuxapps.Snap {
	s := Programa(nome, nome, "0.9")
	s.Revision, s.Status = revisao, "installed"
	return s
}

// Novo põe o serviço no ar até o fim do teste.
func Novo(t testing.TB, snaps ...linuxapps.Snap) *Snapd {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("socket de arquivo do Unix")
	}
	dir, err := os.MkdirTemp("", "snapd") // o caminho de um socket tem limite, e o de t.TempDir passa dele no Mac
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := &Snapd{snaps: snaps, Socket: filepath.Join(dir, "s")}
	l, err := net.Listen("unix", s.Socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: s} // #nosec G112 -- só existe durante o teste, num socket local
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return s
}

// ServeHTTP responde como o snapd: a lista em uso, todas as revisões, ou o que tem versão nova.
func (s *Snapd) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recusa != "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "result": map[string]string{"message": s.recusa}})
		return
	}
	out := []linuxapps.Snap{}
	for _, a := range s.snaps {
		switch {
		case r.URL.Path == "/v2/find" && slices.Contains(s.novos, a.Name) && a.Active(),
			r.URL.Path == "/v2/snaps" && (a.Active() || r.URL.Query().Get("select") == "all"):
			out = append(out, a)
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "sync", "result": out})
}

// Tira remove um programa; com a revisão, só ela.
func (s *Snapd) Tira(nome, revisao string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snaps = slices.DeleteFunc(s.snaps, func(a linuxapps.Snap) bool { return a.Name == nome && (revisao == "" || a.Revision == revisao) })
}

// Versao troca a versão em uso de um programa; ele deixa de ter versão nova na loja.
func (s *Snapd) Versao(nome, versao string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.snaps {
		if a.Name == nome && a.Active() {
			s.snaps[i].Version = versao
		}
	}
	s.novos = slices.DeleteFunc(s.novos, func(n string) bool { return n == nome })
}

// TemNova diz que a loja tem versão nova destes.
func (s *Snapd) TemNova(nomes ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.novos = nomes
}

// Recusa faz o serviço responder com este erro; vazio, ele volta ao normal.
func (s *Snapd) Recusa(erro string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recusa = erro
}

// Poe instala um programa.
func (s *Snapd) Poe(a linuxapps.Snap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snaps = append(s.snaps, a)
}
