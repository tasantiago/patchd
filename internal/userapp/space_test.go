package userapp

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/protocol"
)

// contaDeMentira: cada byte vale 1 MB.
func contaDeMentira(t *testing.T) (*myspace.Reader, *int64) {
	t.Helper()
	home, lixo := t.TempDir(), int64(2<<30)
	cria := func(rel string, mb, dias int) {
		p := filepath.Join(home, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, make([]byte, mb), 0o600); err != nil {
			t.Fatal(err)
		}
		q := time.Now().Add(-time.Duration(dias) * 24 * time.Hour)
		_ = os.Chtimes(p, q, q)
	}
	cria("Downloads/a & b/instalador.iso", 4096, 300)
	cria("Documents/video.mp4", 900, 10)
	cria("AppData/Local/Temp/velho.tmp", 1200, 30)
	return &myspace.Reader{Home: home, Temp: filepath.Join(home, "AppData", "Local", "Temp"), Now: time.Now,
		Disk:      func(string) (uint64, uint64, error) { return 5 << 30, 100 << 30, nil },
		TrashSize: func() (int64, error) { return lixo, nil }, EmptyTrash: func() error { lixo = 0; return nil },
		Remote: func(fs.FileInfo) bool { return false }, Bytes: func(i fs.FileInfo) int64 { return i.Size() << 20 }}, &lixo
}

func TestLiberarEspaco(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	chamadas := 0
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpMyComputer {
			return localapi.Response{OK: true, MyComputer: &protocol.MyComputer{Items: []protocol.MyItem{{ID: "disco", Level: protocol.MyAct, Title: "Disco quase cheio", Tab: tabHelp}}}}, nil
		}
		switch {
		case r.Op == localapi.OpCatalog, r.Op == localapi.OpShield, r.Op == localapi.OpMacUpdate && r.Action == "" && r.At == nil: // o que toda aba pergunta
		default:
			chamadas++
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	ver := func(q string) string { return get(a, a.base()+"?aba="+q).Body.String() }
	loja.Catalog.MyComputer = protocol.MyComputerOn
	if strings.Contains(ver("espaco"), "Liberar espaço") {
		t.Error("sem o leitor, sem a aba")
	}
	r, lixo := contaDeMentira(t)
	a.Space = r
	loja.Catalog.MyComputer = ""
	if strings.Contains(ver("espaco"), "Liberar espaço") {
		t.Error("com o Meu computador desligado, sem a aba")
	}
	loja.Catalog.MyComputer = protocol.MyComputerOn
	if pg := ver("computador"); !strings.Contains(pg, `?aba=espaco">Liberar espaço</a>`) {
		t.Error("o disco cheio leva à aba")
	}
	pronta := func() string {
		t.Helper()
		for range 200 {
			w := get(a, a.base()+"?aba=espaco")
			if !strings.Contains(w.Body.String(), "Conferindo o que ocupa") {
				if w.Header().Get("Refresh") != "" {
					t.Error("pronta, a página não se recarrega")
				}
				return w.Body.String()
			}
			if w.Header().Get("Refresh") == "" {
				t.Fatal("conferindo, a página volta sozinha")
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("não terminou")
		return ""
	}
	pg := pronta()
	for _, quer := range []string{"Restam <b>5,0 GB</b> de 100 GB", "instalador.iso", "Downloads › a &amp; b", "4,0 GB", "Documentos", "900 MB", "Temporários antigos", "1,2 GB", "confirmar=lixeira"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Contains(pg, r.Home) || strings.Contains(pg, `value="lixeira"`) {
		t.Error("o caminho completo aparece, ou a Lixeira esvazia sem perguntar")
	}
	if pg := ver("espaco&confirmar=lixeira"); !strings.Contains(pg, "não dá para recuperar") || !strings.Contains(pg, `value="lixeira"`) {
		t.Error("a pergunta")
	}
	origem := "http://127.0.0.1:5555"
	manda := func(acao, n, de string) int {
		return post(a, a.base()+"espaco", url.Values{"acao": {acao}, "n": {n}}, de).Code
	}
	if manda("lixeira", "", "http://exemplo.invalid") != 403 || *lixo == 0 {
		t.Error("de outra origem")
	}
	if manda("apagar", "0", origem) != 400 {
		t.Error("não existe apagar arquivo")
	}
	var aberto string
	a.revealFile = func(p string) { aberto = p }
	if manda("abrir", "0", origem); aberto != filepath.Join(r.Home, "Downloads", "a & b", "instalador.iso") {
		t.Errorf("abrir: %q", aberto)
	}
	aberto = ""
	for _, n := range []string{"9", "-1", "x"} {
		if manda("abrir", n, origem); aberto != "" || !strings.Contains(ver("espaco"), "A lista mudou") {
			t.Errorf("abrir %s", n)
		}
	}
	manda("lixeira", "", origem)
	if pg := pronta(); *lixo != 0 || strings.Contains(pg, "confirmar=lixeira") || !strings.Contains(pg, "A Lixeira está vazia.") {
		t.Error("esvaziar")
	}
	manda("temporarios", "", origem)
	a.mu.Lock()
	f := a.flash
	a.mu.Unlock()
	if f == nil || !strings.Contains(f.Text, "1,2 GB a mais") {
		t.Errorf("%+v", f)
	}
	if pg := pronta(); !strings.Contains(pg, "não há temporários antigos") || !strings.Contains(pg, "instalador.iso") {
		t.Error("limpo, e o documento fica")
	}
	r.TrashSize, r.EmptyTrash = func() (int64, error) { return 0, errors.New("sem acesso") }, func() error { return errors.New("sem acesso") }
	manda("lixeira", "", origem)
	if pg := pronta(); !strings.Contains(pg, "O sistema não deixa ver daqui") {
		t.Error("Lixeira que o sistema não mostra")
	}
	if chamadas != 0 {
		t.Errorf("algo foi dito ao agente: %d", chamadas)
	}
}
