package linuxapps

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type falso map[string]string

func (f falso) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{name}, args...), " ")
	for k, v := range f {
		if strings.HasPrefix(linha, k) {
			return []byte(v), nil
		}
	}
	return nil, fmt.Errorf("comando não previsto: %s", linha)
}

func grava(t *testing.T, base string, arquivos map[string]string) {
	t.Helper()
	for p, c := range arquivos {
		full := filepath.Join(base, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// O snapd atende num socket, com a lista em JSON. Só o que tem comando é programa: a base e o tema são peças.
func TestListaDoSnapPeloSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("socket de arquivo do Unix")
	}
	dir, err := os.MkdirTemp("", "snapd") // o caminho do socket tem limite: o de t.TempDir passa dele no Mac
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	d := Snapd{Socket: filepath.Join(dir, "s")}
	if d.Present() {
		t.Error("sem o socket, não há Snap")
	}
	l, err := net.Listen("unix", d.Socket)
	if err != nil {
		t.Fatal(err)
	}
	resposta := func(tipo string, v any) string {
		b, _ := json.Marshal(map[string]any{"type": tipo, "status-code": 200, "result": v})
		return string(b)
	}
	menu := t.TempDir()
	grava(t, menu, map[string]string{"firefox_firefox.desktop": "[Desktop Entry]\nType=Application\nName=Firefox\nName[pt_BR]=Navegador Firefox\n"})
	snap := func(nome, tipo, estado, rev string, apps ...string) map[string]any {
		var l []map[string]string
		for _, a := range apps {
			app := map[string]string{"snap": nome, "name": a}
			if a == nome {
				app["desktop-file"] = filepath.Join(menu, nome+"_"+a+".desktop")
			} else {
				app["daemon"] = "simple"
			}
			l = append(l, app)
		}
		return map[string]any{"name": nome, "title": strings.ToUpper(nome[:1]) + nome[1:], "version": "1.0-1", "revision": rev, "type": tipo, "status": estado,
			"installed-size": 1 << 20, "install-date": "2026-12-01T10:00:00-03:00", "publisher": map[string]string{"display-name": "Exemplo", "username": "exemplo"}, "apps": l}
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case "/v2/snaps":
			fmt.Fprint(w, resposta("sync", []any{snap("firefox", "app", "active", "20", "firefox"), snap("core24", "base", "active", "5"), snap("gtk-common-themes", "app", "active", "9"), snap("mesa-2404", "app", "active", "7", "component-monitor"),
				snap("hello", "app", "active", "2", "hello")}))
		case "/v2/snaps?select=all":
			fmt.Fprint(w, resposta("sync", []any{snap("firefox", "app", "installed", "19", "firefox"), snap("firefox", "app", "active", "20", "firefox")}))
		case "/v2/find?select=refresh":
			fmt.Fprint(w, resposta("error", map[string]string{"message": "unable to contact snap store", "kind": "network-timeout"}))
		default:
			t.Errorf("pedido %s", r.URL)
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	if !d.Present() {
		t.Error("com o socket, há Snap")
	}
	list, err := d.List(context.Background(), false)
	if err != nil || len(list) != 5 {
		t.Fatalf("lista: %+v %v", list, err)
	}
	var programas []string
	for _, s := range list {
		if s.Program() {
			programas = append(programas, s.Menu()+" "+s.Version+" "+s.Publisher.Name+" "+s.Installed.Format("2006-01-02"))
		}
	}
	if strings.Join(programas, ";") != "Navegador Firefox 1.0-1 Exemplo 2026-12-01;Hello 1.0-1 Exemplo 2026-12-01" {
		t.Errorf("programas: %q", programas)
	}
	todas, err := d.List(context.Background(), true)
	if err != nil || len(todas) != 2 || !todas[0].Active() || todas[1].Active() || todas[1].Revision != "19" {
		t.Errorf("revisões: %+v %v", todas, err)
	}
	if _, err := d.Outdated(context.Background()); err == nil || !strings.Contains(err.Error(), "unable to contact snap store") {
		t.Errorf("o erro da loja aparece: %v", err)
	}
}

func TestSnapdSemNadaInstaladoNaoEErro(t *testing.T) {
	for _, s := range []string{`{"type":"sync","result":[]}`, `{"type":"error","result":{"message":"no snaps installed"}}`, `{"type":"error","result":{"message":"x","kind":"snap-not-found"}}`} {
		if l, err := parseSnapd(strings.NewReader(s)); err != nil || len(l) != 0 {
			t.Errorf("%s: %v %v", s, l, err)
		}
	}
	for _, s := range []string{"", "não é json", `{"type":"sync","result":{"a":1}}`} {
		if _, err := parseSnapd(strings.NewReader(s)); err == nil {
			t.Errorf("%q: devia ser erro", s)
		}
	}
}

func TestListaDoFlatpak(t *testing.T) {
	run := falso{FlatpakPath + " list --system --app --columns=application,name,version,branch,arch,origin": "" +
		"Application ID\tName\tVersion\tBranch\tArch\tOrigin\n" + // o Flatpak antigo escreve o cabeçalho
		"org.gnome.Calculator\tCalculator\t47.1\tstable\tx86_64\tflathub\n" +
		"org.exemplo.SemNome\t\t\tmaster\tx86_64\tinterno\n" +
		"linha solta\n"}
	menu := t.TempDir()
	grava(t, menu, map[string]string{"org.gnome.Calculator.desktop": "[Desktop Entry]\nName[pt_BR]=Calculadora\nName=Calculator\nType=Application\n"})
	l, err := Stores{Run: run, Menu: menu}.Flatpaks(context.Background())
	if err != nil || len(l) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if l[0] != (Flatpak{ID: "org.gnome.Calculator", Name: "Calculator", Title: "Calculadora", Version: "47.1", Branch: "stable", Arch: "x86_64", Origin: "flathub"}) {
		t.Errorf("primeiro: %+v", l[0])
	}
	if l[1].Name != "org.exemplo.SemNome" || l[1].Title != l[1].Name || l[1].Version != "" {
		t.Errorf("sem nome, vale o identificador: %+v", l[1])
	}
}

func TestNomeDeUmProgramaDoFlatpak(t *testing.T) {
	for _, ok := range []string{"org.gnome.Calculator", "com.github.tchx84.Flatseal", "io.github.x_y.App-1"} {
		if !ValidFlatpakID(ok) {
			t.Errorf("%s vale", ok)
		}
	}
	for _, ruim := range []string{"", "firefox", "org.gnome", "-org.a.b", "org.a.b;rm", "org.a.b c", "../a.b.c", "org..b.c", "9org.a.b"} {
		if ValidFlatpakID(ruim) {
			t.Errorf("%q não vale", ruim)
		}
	}
}

const fichaDoPrograma = `<?xml version="1.0" encoding="UTF-8"?>
<component type="desktop-application">
  <id>com.exemplo.Notas</id>
  <name xml:lang="pt_BR">Notas do Exemplo</name>
  <name>Notes</name>
  <developer id="com.exemplo"><name>Exemplo</name></developer>
  <releases><release version="2.1" date="2026-11-01"><description><p>x</p></description></release><release version="2.0"/></releases>
</component>`

// O que a própria pessoa instalou fica na pasta dela. O atalho que ela criar não leva a leitura do root para fora.
func TestFlatpakDaPastaDaPessoa(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("atalhos do Unix")
	}
	home := t.TempDir()
	grava(t, home, map[string]string{
		".local/share/flatpak/app/com.exemplo.Notas/x86_64/stable/abc/files/share/metainfo/com.exemplo.Notas.metainfo.xml": fichaDoPrograma,
		".local/share/flatpak/app/com.exemplo.Notas/x86_64/stable/abc/export/share/applications/com.exemplo.Notas.desktop": "[Desktop Entry]\nType=Application\nName=Notes\nName[pt_BR]=Notas\n",
		".local/share/flatpak/app/com.exemplo.SemFicha/x86_64/stable/abc/files/x":                                          "",
		".local/share/flatpak/app/com.exemplo.Removido/x86_64/y":                                                           "",
		".local/share/flatpak/app/lixo/y": "",
	})
	app := filepath.Join(home, ".local/share/flatpak/app")
	for id, alvo := range map[string]string{"com.exemplo.Notas": "x86_64/stable", "com.exemplo.SemFicha": "x86_64/stable"} {
		for _, err := range []error{os.Symlink(alvo, filepath.Join(app, id, "current")), os.Symlink("abc", filepath.Join(app, id, alvo, "active"))} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	l := UserFlatpaks(home, "ana")
	if len(l) != 2 || l[0] != (Flatpak{ID: "com.exemplo.Notas", Name: "Notes", Title: "Notas", Version: "2.1", User: "ana"}) || l[1].Name != "com.exemplo.SemFicha" {
		t.Errorf("%+v", l)
	}
	// A pasta trocada por um atalho para fora: nada é lido.
	fora := t.TempDir()
	grava(t, fora, map[string]string{"org.fora.Dela/current/active/files/share/metainfo/org.fora.Dela.metainfo.xml": fichaDoPrograma})
	outra := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outra, ".local/share/flatpak"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fora, filepath.Join(outra, ".local/share/flatpak/app")); err != nil {
		t.Fatal(err)
	}
	if l := UserFlatpaks(outra, "ana"); len(l) != 0 {
		t.Errorf("seguiu o atalho para fora da pasta: %+v", l)
	}
	if l := UserFlatpaks(filepath.Join(outra, "nao-ha"), "ana"); l != nil {
		t.Errorf("sem a pasta: %+v", l)
	}
}

// Dos dois mil pacotes, só os que aparecem no menu têm nome, e em português quando há.
func TestNomesDoMenuPorPacote(t *testing.T) {
	dir := t.TempDir()
	entrada := func(linhas ...string) string {
		return "[Desktop Entry]\nType=Application\n" + strings.Join(linhas, "\n") + "\n"
	}
	grava(t, dir, map[string]string{
		"org.gimp.GIMP.desktop":      entrada("Name=GNU Image Manipulation Program", "Name[pt_BR]=GIMP  Editor de Imagens"),
		"a-outra-do-gimp.desktop":    entrada("Name=Outra"),
		"org.gnome.Evince.desktop":   entrada("Name=Document Viewer", "Name[pt]=Visualizador", "[Desktop Action new]", "Name=New Window"),
		"escondido.desktop":          entrada("Name=Escondido", "NoDisplay=true"),
		"pasta.desktop/x":            "",
		"atalho.desktop":             "[Desktop Entry]\nType=Link\nName=Sítio\n",
		"da-ti.desktop":              entrada("Name=Feito à mão"), // sem pacote
		"mimeinfo.cache":             "[MIME Cache]\n",
		"org.gnome.Settings.desktop": entrada("Name=Settings"),
	})
	donos := map[string]string{"org.gimp.GIMP": "gimp", "a-outra-do-gimp": "gimp", "org.gnome.Evince": "evince", "escondido": "peca", "atalho": "atalho", "org.gnome.Settings": "gnome-control-center"}
	quer := map[string]string{"gimp": "GIMP Editor de Imagens", "evince": "Visualizador", "gnome-control-center": "Settings"}
	var dpkg, rpm strings.Builder
	dpkg.WriteString("diversion by dash from: /bin/sh\n")
	for f, p := range donos {
		if f == "org.gnome.Evince" {
			p += ":amd64, outro:amd64"
		}
		fmt.Fprintf(&dpkg, "%s: %s\n", p, filepath.Join(dir, f+".desktop"))
	}
	for f, p := range donos {
		fmt.Fprintf(&rpm, "%s\t/usr/bin/%s\n%s\t%s\n", p, p, p, filepath.Join(dir, f+".desktop"))
	}
	rpm.WriteString("file " + filepath.Join(dir, "da-ti.desktop") + " is not owned by any package\n")
	for manager, run := range map[string]falso{"dpkg": {"/usr/bin/dpkg-query -S " + dir + "/*.desktop": dpkg.String()}, "rpm": {"/usr/bin/rpm -qf --queryformat ": rpm.String()}} {
		got := Titles(context.Background(), run, manager, dir)
		if len(got) != len(quer) {
			t.Errorf("%s: %q", manager, got)
		}
		for p, n := range quer {
			if got[p] != n {
				t.Errorf("%s: %s é %q, queria %q", manager, p, got[p], n)
			}
		}
	}
	if got := Titles(context.Background(), falso{}, "dpkg", filepath.Join(dir, "nao-ha")); got != nil {
		t.Errorf("sem a pasta: %q", got)
	}
}

// catalogo monta um .mo com estes pares, em ordem.
func catalogo(order binary.ByteOrder, pares ...[2]string) []byte {
	n := len(pares)
	cab, corpo := make([]byte, 28+16*n), []byte{}
	for i, v := range []uint32{0x950412de, 0, uint32(n), 28, uint32(28 + 8*n), 0, 0} {
		order.PutUint32(cab[4*i:], v)
	}
	for lado := range 2 {
		for i, p := range pares {
			at := 28 + 8*n*lado + 8*i
			order.PutUint32(cab[at:], uint32(len(p[lado])))
			order.PutUint32(cab[at+4:], uint32(len(cab)+len(corpo)))
			corpo = append(append(corpo, p[lado]...), 0)
		}
	}
	return append(cab, corpo...)
}

// O Ubuntu guarda a tradução fora do .desktop.
func TestNomeDoMenuTraduzidoPeloUbuntu(t *testing.T) {
	dir := t.TempDir()
	antes := localeDirs
	t.Cleanup(func() { localeDirs = antes })
	localeDirs = []string{filepath.Join(dir, "langpack"), filepath.Join(dir, "locale")}
	for _, o := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		grava(t, dir, map[string]string{"langpack/pt_BR/LC_MESSAGES/evince.mo": string(catalogo(o, [2]string{"", "Language: pt_BR"}, [2]string{"Document Viewer", "Visualizador de documentos"}, [2]string{"Open", "Abrir"}))})
		if n := menuName([]byte("[Desktop Entry]\nType=Application\nName=Document Viewer\nX-Ubuntu-Gettext-Domain=evince\n")); n != "Visualizador de documentos" {
			t.Errorf("%v: %q", o, n)
		}
	}
	for desktop, quer := range map[string]string{
		"Name=Sem tradução\nX-Ubuntu-Gettext-Domain=evince":                         "Sem tradução",
		"Name=Document Viewer\nX-Ubuntu-Gettext-Domain=nao-ha":                      "Document Viewer",
		"Name=Document Viewer\nX-Ubuntu-Gettext-Domain=../../../etc/x":              "Document Viewer",
		"Name=Document Viewer\nName[pt_BR]=Já veio\nX-Ubuntu-Gettext-Domain=evince": "Já veio",
	} {
		if n := menuName([]byte("[Desktop Entry]\nType=Application\n" + desktop + "\n")); n != quer {
			t.Errorf("%q: %q", desktop, n)
		}
	}
}

func FuzzCatalogoDeTraducao(f *testing.F) {
	f.Add(catalogo(binary.LittleEndian, [2]string{"a", "b"}), "a")
	f.Add([]byte("\xde\x12\x04\x95"), "a")
	f.Fuzz(func(t *testing.T, data []byte, msg string) { lookupMO(data, msg) }) // não estoura com arquivo estragado
}
