package macremove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/protocol"
)

type processo struct {
	pid     int
	program string
	janela  string // a conta em que ele é um programa, com janela ou ícone; "" é só um processo
	teimoso bool   // não fecha com educação: tem algo por salvar
	surdo   bool   // não ouve o TERM
}

// mac é um Mac de mentira: o disco é uma pasta; os plists são JSON; os comandos do sistema respondem dela.
type mac struct {
	t        *testing.T
	root     string
	procs    []processo
	recibos  map[string][]string // a pasta de cada recibo, e o que ele pôs a partir dela
	feito    []string
	contas   map[string]string // conta → número
	quebrado string            // o comando que falha
	antes    func(cmd string)  // roda antes de cada comando
	esperou  time.Duration
}

func novo(t *testing.T) *mac {
	m := &mac{t: t, root: t.TempDir(), contas: map[string]string{"ana.souza": "501"}, recibos: map[string][]string{}}
	for _, d := range []string{"/Applications", "/Library/LaunchDaemons", "/Library/LaunchAgents", "/Library/PrivilegedHelperTools"} {
		if err := os.MkdirAll(m.disco(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func (m *mac) disco(p string) string { return filepath.Join(m.root, filepath.FromSlash(p)) }

func (m *mac) grava(p string, v any) {
	m.t.Helper()
	b, ok := v.(string)
	if !ok {
		j, _ := json.Marshal(v)
		b = string(j)
	}
	if err := os.MkdirAll(filepath.Dir(m.disco(p)), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(m.disco(p), []byte(b), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *mac) programa(app, id, versao string) {
	m.grava(app+"/Contents/Info.plist", map[string]string{"CFBundleIdentifier": id, "CFBundleShortVersionString": versao, "CFBundleVersion": versao + ".77"})
	m.grava(app+"/Contents/MacOS/principal", "x")
}

func (m *mac) tem(p string) bool {
	_, err := os.Lstat(m.disco(p))
	return err == nil
}

// arvore: tudo o que há no disco.
func (m *mac) arvore() string {
	var out []string
	_ = filepath.WalkDir(m.root, func(p string, _ fs.DirEntry, _ error) error { out = append(out, p); return nil })
	return strings.Join(out, "\n")
}

func (m *mac) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := path.Base(name) + " " + strings.Join(args, " ")
	if m.antes != nil {
		m.antes(cmd)
	}
	if m.quebrado != "" && strings.Contains(cmd, m.quebrado) {
		return nil, errors.New("exit status 1")
	}
	ler := func(p string) (map[string]any, error) {
		b, err := os.ReadFile(m.disco(p))
		if err != nil {
			return nil, err
		}
		var v map[string]any
		return v, json.Unmarshal(b, &v)
	}
	ultimo := args[len(args)-1]
	switch path.Base(name) {
	case "id":
		return []byte(m.contas[ultimo] + "\n"), nil
	case "plutil":
		v, err := ler(ultimo)
		if err != nil {
			return nil, err
		}
		if args[0] == "-convert" {
			return json.Marshal(v)
		}
		s, ok := v[args[1]].(string)
		if !ok {
			return nil, errors.New("Could not extract value")
		}
		return []byte(s + "\n"), nil
	case "ps":
		out := "    1 /sbin/launchd\n"
		for _, p := range m.procs {
			out += fmt.Sprintf("%5d %s\n", p.pid, p.program)
		}
		return []byte(out), nil
	case "kill":
		m.feito = append(m.feito, cmd)
		m.procs = slices.DeleteFunc(m.procs, func(p processo) bool {
			return slices.Contains(args[1:], strconv.Itoa(p.pid)) && (!p.surdo || args[0] == "-KILL")
		})
		return nil, nil
	case "pkgutil":
		switch args[0] {
		case "--pkgs":
			return []byte(strings.Join(slices.Sorted(maps.Keys(m.recibos)), "\n") + "\n"), nil
		case "--pkg-info":
			return []byte("package-id: " + ultimo + "\nversion: 1.0\nvolume: /\nlocation: " + m.recibos[ultimo][0] + "\ninstall-time: 1\n"), nil
		case "--only-files":
			return []byte(strings.Join(m.recibos[ultimo][1:], "\n") + "\n"), nil
		}
		m.feito = append(m.feito, cmd)
		return nil, nil
	case "launchctl":
		if args[0] != "asuser" {
			m.feito = append(m.feito, cmd)
			return nil, nil
		}
		// O osascript, na sessão de alguém.
		fecha := strings.Contains(ultimo, "CLOSE = true")
		_, resto, _ := strings.Cut(ultimo, "INSIDE = ")
		var app string
		if err := json.NewDecoder(strings.NewReader(resto)).Decode(&app); err != nil || app == "" {
			m.t.Fatalf("sem o aplicativo: %s", ultimo)
		}
		lista := []macsession.App{}
		m.procs = slices.DeleteFunc(m.procs, func(p processo) bool {
			if m.contas[p.janela] != args[1] || p.janela == "" || !strings.HasPrefix(p.program, app+"/") {
				return false
			}
			lista = append(lista, macsession.App{Name: strings.TrimSuffix(path.Base(app), ".app"), Path: app, PID: p.pid})
			return fecha && !p.teimoso
		})
		if fecha {
			m.feito = append(m.feito, "pede para fechar em "+args[1])
		}
		return json.Marshal(lista)
	}
	m.t.Fatalf("comando inesperado: %s", cmd)
	return nil, nil
}

func (m *mac) remover() *Remover {
	return &Remover{Run: m, Root: m.root, Mac: macsession.Mac{Run: m, Users: func(context.Context) (l []protocol.LoggedUser, _ error) {
		for c := range m.contas {
			l = append(l, protocol.LoggedUser{Account: c, Session: protocol.SessionConsole, Active: c == "ana.souza"})
		}
		return l, nil
	}}, Tell: func(_ context.Context, _, text string) (string, error) {
		m.feito = append(m.feito, "avisa: "+text)
		return "", nil
	}, Sleep: func(ctx context.Context, d time.Duration) bool {
		m.esperou += d
		if d >= time.Minute {
			m.feito = append(m.feito, "espera "+d.String())
		}
		return ctx.Err() == nil
	}}
}

func pedido(app, versao string) jobs.UninstallParams {
	return jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: strings.TrimSuffix(path.Base(app), ".app"), Version: versao, Key: app, Method: protocol.UninstallApp}}
}

func TestRemover(t *testing.T) {
	m := novo(t)
	const app = "/Applications/Acesso Remoto.app"
	m.programa(app, "com.exemplo.acesso", "7.1")
	m.programa("/Applications/Acesso Remoto.app.app", "com.exemplo.outro", "1.0")
	m.grava(app+"/Contents/Library/LaunchDaemons/dentro.plist", map[string]any{"Label": "com.exemplo.acesso.dentro", "BundleProgram": "Contents/MacOS/dentro"})
	// Nomes que não são dele, trazidos de dentro: o do próprio agente, um do macOS e o do serviço de outro programa.
	for nome, label := range map[string]string{"a": "io.github.tasantiago.patchd.agent", "b": "com.patchd.standardization", "c": "com.apple.exemplo", "d": "vigia"} {
		m.grava(app+"/Contents/Library/LaunchDaemons/"+nome+".plist", map[string]any{"Label": label, "BundleProgram": "Contents/MacOS/x"})
	}
	servico := func(p string, v map[string]any) { m.grava("/Library/"+p, v) }
	servico("LaunchDaemons/com.exemplo.acesso.servico.plist", map[string]any{"Label": "com.exemplo.acesso.servico", "ProgramArguments": []string{app + "/Contents/MacOS/servico", "--sempre"}})
	servico("LaunchAgents/com.exemplo.acesso.janela.plist", map[string]any{"Label": "com.exemplo.acesso.janela", "Program": app + "/Contents/MacOS/janela", "ProgramArguments": []string{"janela"}})
	servico("LaunchDaemons/com.exemplo.acesso.ajudante.plist", map[string]any{"Label": "com.exemplo.acesso.ajudante", "ProgramArguments": []string{"/Library/PrivilegedHelperTools/com.exemplo.acesso.ajudante"},
		"AssociatedBundleIdentifiers": []string{"com.exemplo.acesso"}})
	m.grava("/Library/PrivilegedHelperTools/com.exemplo.acesso.ajudante", "x")
	servico("LaunchAgents/com.exemplo.acesso.esperto.plist", map[string]any{"Label": "com.exemplo.acesso.esperto", "Program": "/Library/PrivilegedHelperTools/../fica", "AssociatedBundleIdentifiers": "com.exemplo.acesso"})
	m.grava("/Library/fica", "x")
	ficam := map[string]map[string]any{
		"LaunchDaemons/dois.plist":     {"Label": "dois", "ProgramArguments": []string{"/Library/PrivilegedHelperTools/dois"}, "AssociatedBundleIdentifiers": []string{"com.exemplo.acesso", "com.exemplo.outro"}},
		"LaunchDaemons/outro.plist":    {"Label": "outro", "ProgramArguments": []string{"/Applications/Acesso Remoto.app.app/Contents/MacOS/principal"}},
		"LaunchDaemons/vigia.plist":    {"Label": "vigia", "ProgramArguments": []string{"/usr/local/bin/vigia", app + "/Contents/MacOS/principal"}, "AssociatedBundleIdentifiers": []string{}},
		"LaunchDaemons/proprio.plist":  {"Label": "io.github.tasantiago.patchd.agent", "ProgramArguments": []string{app + "/Contents/MacOS/agente"}},
		"LaunchAgents/proprio.plist":   {"Label": "com.patchd.standardization", "ProgramArguments": []string{app + "/Contents/MacOS/agente"}},
		"LaunchAgents/nenhum.plist":    {"Label": "nenhum"},
		"LaunchAgents/com.exemplo.bak": {"Label": "bak", "Program": app + "/Contents/MacOS/janela"},
	}
	for p, v := range ficam {
		servico(p, v)
	}
	m.grava("/Library/LaunchDaemons/quebrado.plist", "{")
	m.grava("/Library/PrivilegedHelperTools/dois", "x")
	m.procs = []processo{{pid: 40, program: app + "/Contents/MacOS/principal", janela: "ana.souza"}, {pid: 41, program: app + "/Contents/MacOS/servico"},
		{pid: 42, program: app + "/Contents/MacOS/ajudante", surdo: true}, {pid: 43, program: "/Applications/Acesso Remoto.app.app/Contents/MacOS/principal"}}
	m.recibos = map[string][]string{
		"com.exemplo.acesso.pkg":     {"Applications", "Acesso Remoto.app/Contents/Info.plist", "", "Acesso Remoto.app/Contents/MacOS/principal"},
		"com.exemplo.acesso.proprio": {"Applications/Acesso Remoto.app", "Contents/Info.plist"},
		"com.exemplo.acesso.dentro":  {"Applications/Acesso Remoto.app/Contents", "Resources/extra.txt"},
		"com.exemplo.acesso.caixa":   {"/APPLICATIONS/", "acesso remoto.app/Contents/PkgInfo"},
		"com.exemplo.suite.pkg":      {"", "Applications/Acesso Remoto.app/Contents/Info.plist", "Library/Fontes/exemplo.ttf"},
		"com.apple.pkg.qualquer":     {"", "Applications/Acesso Remoto.app/Contents/Info.plist"},
		"com.exemplo.outro.parecido": {"Applications", "Acesso Remoto.app.app/Contents/Info.plist"},
		"com.exemplo.fontes":         {"Library/Fontes", "Acesso Remoto.app/Contents/Info.plist"},
		"-forget":                    {"", "Applications/Acesso Remoto.app/Contents/Info.plist"},
	}
	m.grava("/Library/Fontes/exemplo.ttf", "x")
	m.grava("/Applications/"+leaving+"12/Contents/resto", "x")
	m.grava("/Applications/"+leaving+"12b/fica", "x")

	got, err := m.remover().Remove(t.Context(), 77, pedido(app, "7.1"))
	if err != nil {
		t.Fatal(err)
	}
	const quer = "Acesso Remoto 7.1 removido; estava aberto e fechou, com aviso; serviços dele apagados: 4; o instalador com.exemplo.suite.pkg pôs mais coisas no Mac, que ficaram (/Library/Fontes/exemplo.ttf)"
	if got != quer {
		t.Errorf("resposta:\n%s\nquero:\n%s", got, quer)
	}
	for _, p := range []string{app, "/Applications/" + leaving + "77", "/Applications/" + leaving + "12", "/Library/LaunchDaemons/com.exemplo.acesso.servico.plist",
		"/Library/LaunchDaemons/com.exemplo.acesso.ajudante.plist", "/Library/LaunchAgents/com.exemplo.acesso.janela.plist", "/Library/LaunchAgents/com.exemplo.acesso.esperto.plist", "/Library/PrivilegedHelperTools/com.exemplo.acesso.ajudante"} {
		if m.tem(p) {
			t.Errorf("ficou: %s", p)
		}
	}
	for p := range ficam {
		if !m.tem("/Library/" + p) {
			t.Errorf("apagou o que não é dele: %s", p)
		}
	}
	for _, p := range []string{"/Applications/Acesso Remoto.app.app/Contents/Info.plist", "/Library/PrivilegedHelperTools/dois", "/Library/LaunchDaemons/quebrado.plist", "/Applications/" + leaving + "12b/fica", "/Library/Fontes/exemplo.ttf", "/Library/fica"} {
		if !m.tem(p) {
			t.Errorf("apagou o que não é dele: %s", p)
		}
	}
	if len(m.procs) != 1 || m.procs[0].pid != 43 {
		t.Errorf("processos: %+v", m.procs)
	}
	feito := strings.Join(m.feito, "\n")
	const passos = `avisa: O programa Acesso Remoto vai ser removido deste Mac e fecha sozinho em 1 minuto.

Salve agora o que estiver aberto nele. Os seus arquivos continuam no lugar.
espera 1m0s
pede para fechar em 501
launchctl bootout system/com.exemplo.acesso.ajudante
launchctl bootout system/com.exemplo.acesso.servico
launchctl bootout system/com.exemplo.acesso.dentro
launchctl bootout gui/501/com.exemplo.acesso.esperto
launchctl bootout gui/501/com.exemplo.acesso.janela
kill -TERM 41 42
kill -KILL 42
pkgutil --forget com.exemplo.acesso.caixa
pkgutil --forget com.exemplo.acesso.dentro
pkgutil --forget com.exemplo.acesso.pkg
pkgutil --forget com.exemplo.acesso.proprio`
	if feito != passos {
		t.Errorf("passos:\n%s\nquero:\n%s", feito, passos)
	}
}

// Fechado, sai sem incomodar ninguém; o da pasta do fabricante e o da App Store da Apple também.
func TestRemoverFechado(t *testing.T) {
	for app, id := range map[string]string{"/Applications/Leitor.app": "com.exemplo.leitor", "/Applications/Fabricante/Leitor.app": "com.exemplo.leitor", "/Applications/Pages.app": "com.apple.iWork.Pages"} {
		m := novo(t)
		m.contas["rui.lima"] = "502"
		m.programa(app, id, "2.0")
		m.grava(app+"/Contents/_MASReceipt/receipt", "x")
		m.grava(app+"/Contents/Library/SystemExtensions/.DS_Store", "x")
		m.procs = []processo{{pid: 50, program: "/Applications/Outro.app/Contents/MacOS/x", janela: "rui.lima"}}
		got, err := m.remover().Remove(t.Context(), 1, pedido(app, "2.0.77")) // o número da compilação também serve
		if err != nil || got != strings.TrimSuffix(path.Base(app), ".app")+" 2.0.77 removido" || m.tem(app) || len(m.feito) > 0 || len(m.procs) != 1 {
			t.Errorf("%s: %q %v; fez %q", app, got, err, m.feito)
		}
	}
}

func TestRecusas(t *testing.T) {
	const app = "/Applications/Leitor.app"
	for nome, c := range map[string]struct {
		prepara func(m *mac)
		pedido  jobs.UninstallParams
		diz     string
	}{
		"método":     {nil, jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: "x", Key: protocol.SourceDpkg, Method: protocol.UninstallPackage}}, "só o que está na pasta Aplicativos"},
		"caminho":    {nil, pedido("/Applications/../Users/ana/Leitor.app", ""), "só o que está na pasta Aplicativos"},
		"já saiu":    {func(m *mac) { _ = os.RemoveAll(m.disco(app)) }, pedido(app, "2.0"), "Leitor não está mais na pasta Aplicativos"},
		"versão":     {nil, pedido(app, "1.9"), "a versão instalada de Leitor é 2.0, não a 1.9 do pedido"},
		"sem versão": {func(m *mac) { m.grava(app+"/Contents/Info.plist", map[string]string{"CFBundleIdentifier": "com.x"}) }, pedido(app, "2.0"), "é desconhecida, não a 2.0"},
		"iPhone":     {func(m *mac) { _ = os.Remove(m.disco(app + "/Contents/Info.plist")) }, pedido(app, "2.0"), "tire pelo Finder"},
		"Apple":      {func(m *mac) { m.programa(app, "Com.Apple.Leitor", "2.0") }, pedido(app, "2.0"), "é da Apple"},
		"extensão": {func(m *mac) {
			m.grava(app+"/Contents/Library/SystemExtensions/com.exemplo.vpn.systemextension/x", "x")
		}, pedido(app, "2.0"), "Leitor tem uma extensão de sistema (com.exemplo.vpn.systemextension)"},
		"arquivo": {func(m *mac) { _ = os.RemoveAll(m.disco(app)); m.grava(app, "x") }, pedido(app, "2.0"), "é um atalho"},
	} {
		m := novo(t)
		m.programa(app, "com.exemplo.leitor", "2.0")
		m.procs = []processo{{pid: 9, program: app + "/Contents/MacOS/principal", janela: "ana.souza"}}
		if c.prepara != nil {
			c.prepara(m)
		}
		antes := m.arvore()
		got, err := m.remover().Remove(t.Context(), 5, c.pedido)
		if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.diz) || got != "" {
			t.Errorf("%s: %q %v", nome, got, err)
		}
		if m.arvore() != antes || len(m.feito) > 0 || len(m.procs) != 1 {
			t.Errorf("%s: recusou, mas mexeu: %q", nome, m.feito)
		}
	}
}

func TestAtalhoNaoSai(t *testing.T) {
	m := novo(t)
	m.programa("/System/Cryptexes/Safari.app", "com.exemplo.safari", "26.0")
	if err := os.Symlink(m.disco("/System/Cryptexes/Safari.app"), m.disco("/Applications/Safari.app")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink(m.disco("/System/Cryptexes"), m.disco("/Applications/Pasta")); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"/Applications/Safari.app", "/Applications/Pasta/Safari.app"} {
		if _, err := m.remover().Remove(t.Context(), 5, pedido(app, "26.0")); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("%s: %v", app, err)
		}
	}
	if !m.tem("/System/Cryptexes/Safari.app/Contents/Info.plist") || !m.tem("/Applications/Safari.app") {
		t.Error("mexeu fora da pasta Aplicativos")
	}
}

// Algo por salvar, ou uma dúvida sobre o que está aberto: nada muda, e o pedido volta para outra hora.
func TestAindaAberto(t *testing.T) {
	const app = "/Applications/Leitor.app"
	aberto := processo{pid: 9, program: app + "/Contents/MacOS/principal", janela: "ana.souza", teimoso: true}
	for nome, c := range map[string]struct {
		quebrado, diz string
		desiste       bool
	}{
		"por salvar":     {"", "Leitor continuou aberto, e pode haver algo por salvar; nada foi removido", false},
		"sem as sessões": {"id -u", "ver quem está usando o Mac", false},
		"sem a lista":    {"asuser 501", "ver os programas abertos de ana.souza", false},
		"sem o pedido":   {"CLOSE = true", "ver os programas abertos de ana.souza", false},
		"agente parando": {"", "context canceled; nada foi removido", true},
	} {
		m := novo(t)
		m.programa(app, "com.exemplo.leitor", "2.0")
		m.grava("/Library/LaunchDaemons/x.plist", map[string]any{"Label": "x", "Program": app + "/Contents/MacOS/x"})
		m.procs, m.quebrado = []processo{aberto}, c.quebrado
		antes := m.arvore()
		ctx, cancel := context.WithCancel(t.Context())
		r := m.remover()
		if c.desiste {
			r.Sleep = func(context.Context, time.Duration) bool { cancel(); return false }
			m.quebrado = "CLOSE = true" // depois disso, nem pede para fechar
		}
		_, err := r.Remove(ctx, 5, pedido(app, "2.0"))
		cancel()
		if !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) || errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.diz) {
			t.Errorf("%s: %v", nome, err)
		}
		if m.arvore() != antes || len(m.procs) != 1 || slices.ContainsFunc(m.feito, func(f string) bool { return strings.HasPrefix(f, "launchctl") || strings.HasPrefix(f, "kill") }) {
			t.Errorf("%s: não removeu, mas mexeu: %q", nome, m.feito)
		}
		if m.esperou > notice+time.Minute+poll {
			t.Errorf("%s: esperou %s", nome, m.esperou)
		}
	}
}

// Um serviço reabre o programa assim que ele fecha: o que reabriu não tem nada por salvar, e a remoção segue.
func TestReabreSozinho(t *testing.T) {
	m := novo(t)
	const app = "/Applications/Leitor.app"
	m.programa(app, "com.exemplo.leitor", "2.0")
	m.procs = []processo{{pid: 9, program: app + "/Contents/MacOS/principal", janela: "ana.souza"}}
	m.antes = func(cmd string) {
		if strings.Contains(cmd, "CLOSE = false") && len(m.procs) == 0 {
			m.procs = []processo{{pid: 10, program: app + "/Contents/MacOS/principal", janela: "ana.souza"}}
		}
	}
	if _, err := m.remover().Remove(t.Context(), 5, pedido(app, "2.0")); err != nil || m.tem(app) || len(m.procs) > 0 {
		t.Errorf("%v; processos %+v", err, m.procs)
	}
}

// O macOS não deixou tirar do lugar: os serviços voltam, e nada muda.
func TestNaoDeixouTirar(t *testing.T) {
	m := novo(t)
	const app = "/Applications/Leitor.app"
	m.programa(app, "com.exemplo.leitor", "2.0")
	m.grava("/Library/LaunchDaemons/x.plist", map[string]any{"Label": "x", "Program": app + "/Contents/MacOS/x"})
	m.grava("/Library/LaunchAgents/y.plist", map[string]any{"Label": "y", "Program": app + "/Contents/MacOS/y"})
	m.grava(app+"/Contents/Library/LaunchAgents/z.plist", map[string]any{"Label": "z"})
	m.antes = func(cmd string) {
		if strings.HasPrefix(cmd, "ps ") { // alguém tirou antes
			_ = os.Rename(m.disco(app), m.disco("/Leitor.app"))
		}
	}
	_, err := m.remover().Remove(t.Context(), 5, pedido(app, "2.0"))
	if err == nil || !errors.Is(err, jobs.ErrNotStarted) || errors.Is(err, jobs.ErrRetry) || errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "nada foi removido") {
		t.Errorf("%v", err)
	}
	quer := []string{"launchctl bootout system/x", "launchctl bootout gui/501/y", "launchctl bootout gui/501/z", "launchctl bootstrap system /Library/LaunchDaemons/x.plist", "launchctl bootstrap gui/501 /Library/LaunchAgents/y.plist"}
	if !slices.Equal(m.feito, quer) || !m.tem("/Library/LaunchDaemons/x.plist") || !m.tem("/Library/LaunchAgents/y.plist") {
		t.Errorf("fez %q", m.feito)
	}
	if e := explain(&fs.PathError{Op: "renameat", Path: "Leitor.app", Err: fs.ErrPermission}).Error(); !strings.Contains(e, "Acesso Total ao Disco") || !strings.Contains(e, "Bloqueado") {
		t.Errorf("sem permissão: %s", e)
	}
}

// Sem conseguir ler ou esquecer o recibo, o programa saiu do mesmo jeito, e a resposta diz.
func TestReciboQueNaoSai(t *testing.T) {
	const app = "/Applications/Leitor.app"
	for quebrado, diz := range map[string]string{"--pkgs": "; não deu para ler os recibos de instalação: o inventário pode continuar mostrando o pacote", "--pkg-info": "",
		"--only-files": "; não deu para ler o recibo com.x", "--forget": "; não deu para esquecer o recibo com.x"} {
		m := novo(t)
		m.programa(app, "com.exemplo.leitor", "2.0")
		m.recibos["com.x"] = []string{"Applications", "Leitor.app/Contents/Info.plist"}
		m.quebrado = quebrado
		if got, err := m.remover().Remove(t.Context(), 5, pedido(app, "")); err != nil || got != "Leitor removido"+diz || m.tem(app) {
			t.Errorf("%s: %q %v", quebrado, got, err)
		}
	}
}
