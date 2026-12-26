package userapp

import (
	"context"
	"errors"
	"fmt"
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
	for _, quer := range []string{"<strong>5,0 GB</strong>", "95 GB usados de 100 GB", "95% do disco em uso", "Disco quase cheio", "instalador.iso", "Downloads › a &amp; b", "4,0 GB", "Documentos", "900 MB", "Temporários antigos", "1,2 GB", "confirmar=lixeira"} {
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

func TestEspacoListasELeituraLocal(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.MyComputer = protocol.MyComputerOn
	a := appDeTeste(&canal{loja: loja})
	a.Space, _ = contaDeMentira(t)
	a.Loc = time.FixedZone("local", -4*60*60)
	now := time.Now().Add(-2 * time.Minute)
	report := &myspace.Report{At: now, Total: 953 << 30, Free: 731 << 30, Trash: 81 << 20}
	for i := range 6 {
		dir := fmt.Sprintf("Parte %d", i)
		name := fmt.Sprintf("Vídeo da conferência %s & anexo-%d.ZIP", strings.Repeat("ã", 30), i)
		size := int64(100-i) << 20
		rel := filepath.Join(dir, name)
		report.Files = append(report.Files, myspace.File{Rel: rel, Path: filepath.Join(a.Space.Home, rel), Bytes: size, At: now})
		report.Places = append(report.Places, myspace.Place{Name: dir, Bytes: size})
	}
	report.Places[5].Bytes = 100
	a.space.report = report
	page := get(a, a.base()+"?aba=espaco").Body.String()
	for _, want := range []string{
		"Análise de " + now.In(a.loc()).Format("02/01 15:04"), "23% do disco em uso", "<strong>731 GB</strong>",
		"222 GB usados de 953 GB", `value="conferir"`, "Ver mais 1 arquivo", "Ver mais 1 pasta", "&lt; 1 MB",
		"esp-compactado", "…", "anexo-5.ZIP", " &amp; anexo-5.ZIP", "Mostrar nome completo",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("faltou %q", want)
		}
	}
	if strings.Contains(page, a.Space.Home) || strings.Contains(page, "Consultar de novo") || strings.Contains(page, `class="esp-mais" open`) {
		t.Error("caminho privado exposto, controle de atualização duplicado ou lista expandida na entrada")
	}

	var opened string
	a.revealFile = func(path string) { opened = path }
	const origin = "http://127.0.0.1:5555"
	w := post(a, a.base()+"espaco", url.Values{"acao": {"abrir"}, "n": {"5"}}, origin)
	target := w.Header().Get("Location")
	if w.Code != 303 || opened != report.Files[5].Path || target != a.base()+"?aba=espaco&arquivos=todos#arquivo-5" {
		t.Fatalf("arquivo extra: %q, %d, %q", opened, w.Code, target)
	}
	path, _, _ := strings.Cut(target, "#")
	if !strings.Contains(get(a, path).Body.String(), `class="esp-mais" open`) {
		t.Error("perdeu a linha ao voltar da pasta")
	}

	report.Partial, report.Total, report.Trash = true, 0, 0
	page = get(a, a.base()+"?aba=espaco").Body.String()
	if !strings.Contains(page, "Análise parcial") || !strings.Contains(page, "Não foi possível ler a capacidade") || strings.Contains(page, "Tudo limpo") || strings.Contains(page, "% do disco em uso") {
		t.Error("informação incompleta apresentada como definitiva")
	}
	w = post(a, a.base()+"espaco", url.Values{"acao": {"conferir"}}, origin)
	if w.Code != 303 || a.space.report != nil || w.Header().Get("Location") != a.base()+"?aba=espaco" {
		t.Error("Analisar novamente manteve a leitura anterior")
	}
}

func TestEspacoNomeComAcentos(t *testing.T) {
	f := spaceFile{Name: strings.Repeat("ã", 38) + ".zip"}
	if f.ShortName() != "" {
		t.Error("o nome com 42 caracteres cabe inteiro")
	}
	f.Name = "Ó" + f.Name
	want := "Ó" + strings.Repeat("ã", 19) + "…" + strings.Repeat("ã", 10) + ".zip"
	if got := f.ShortName(); got != want {
		t.Errorf("nome curto %q, queria %q", got, want)
	}
}
