package inventory

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// machO monta o começo de um executável do Mac; com mais de um processador, um universal.
func machO(cpus ...uint32) []byte {
	thin := func(cpu uint32, sub int) []byte {
		b := make([]byte, 32)
		binary.LittleEndian.PutUint32(b, 0xfeedfacf)
		binary.LittleEndian.PutUint32(b[4:], cpu)
		binary.LittleEndian.PutUint32(b[8:], uint32(sub))
		binary.LittleEndian.PutUint32(b[12:], 2) // executável
		return b
	}
	if len(cpus) == 1 {
		return thin(cpus[0], 0)
	}
	const passo = 4096
	b := make([]byte, passo*(len(cpus)+1))
	binary.BigEndian.PutUint32(b, 0xcafebabe)
	binary.BigEndian.PutUint32(b[4:], uint32(len(cpus)))
	for i, c := range cpus {
		e, at := b[8+20*i:], passo*(i+1)
		binary.BigEndian.PutUint32(e, c)
		binary.BigEndian.PutUint32(e[4:], uint32(i))
		binary.BigEndian.PutUint32(e[8:], uint32(at))
		binary.BigEndian.PutUint32(e[12:], 32)
		binary.BigEndian.PutUint32(e[16:], 12)
		copy(b[at:], thin(c, i))
	}
	return b
}

func TestConfereOsAplicativosComODisco(t *testing.T) {
	const intel, arm = 0x01000007, 0x0100000c
	dir := t.TempDir()
	grava := func(p string, b []byte) {
		t.Helper()
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plist := func(id, versao, exe string) string {
		return `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string><key>CFBundleShortVersionString</key><string>` + versao + `</string><key>CFBundleExecutable</key><string>` + exe + `</string></dict></plist>`
	}
	run := runnerFalso{}
	responde := func(app, xml, assinado string) {
		run["/usr/bin/plutil -convert xml1 -o - "+app+"/Contents/Info.plist"] = respostaFalsa{saida: xml}
		r := respostaFalsa{saida: "Executable=" + app + "/Contents/MacOS/principal\nIdentifier=x\n" + assinado}
		if assinado == "" {
			r = respostaFalsa{saida: app + ": code object is not signed at all\n", err: errors.New("exit status 1")}
		}
		run[`/bin/sh -c exec /usr/bin/codesign -d --verbose=2 -- "$1" 2>&1 sh `+app] = r
	}
	programa := func(app, xml, assinado string, exe []byte) {
		t.Helper()
		grava(app+"/Contents/Info.plist", []byte("x"))
		if exe != nil {
			grava(app+"/Contents/MacOS/principal", exe)
		}
		responde(app, xml, assinado)
	}
	const empresa = "Authority=Developer ID Application: Empresa Exemplo LLC (ABCDE12345)\nAuthority=Developer ID Certification Authority\n"
	programa("/Applications/Já Visto.app", plist("com.exemplo.visto", "9", "principal"), empresa, nil)
	programa("/Applications/Recém Instalado.app", plist("com.exemplo.novo", " 1.2 ", "principal"), empresa, machO(arm, intel))
	programa("/Applications/Fabricante/Leitor.app", plist("com.exemplo.leitor", "3", "principal"), "Authority=Apple Mac OS Application Signing\n", machO(arm, arm)) // o arm64 e o arm64e
	programa("/Applications/Ferramentas.app", plist("com.apple.dt", "26.1", "principal"), "Authority=Software Signing\n", machO(intel))
	programa("/Applications/Caseiro.app", plist("com.exemplo.caseiro", "", "../principal"), "", machO(intel))
	grava("/Applications/Caseiro.app/Contents/principal", machO(intel))
	programa("/Applications/De iPhone.app", "", empresa, nil)
	run["/usr/bin/plutil -convert xml1 -o - /Applications/De iPhone.app/Contents/Info.plist"] = respostaFalsa{err: errors.New("exit status 1")}
	programa("/Applications/Sem Nome.app", plist("", "1", ""), empresa, nil)
	// Os que não contam responderiam, se alguém perguntasse.
	for _, app := range []string{"/Applications/.escondido/Oculto.app", "/Applications/Fabricante/Pasta/Fundo.app"} {
		programa(app, plist("com.exemplo.fora", "1", ""), empresa, nil)
	}
	for _, app := range []string{"/Applications/Arquivo.app", "/Applications/Atalho.app", "/Applications/Pasta Ligada/Emprestado.app"} {
		responde(app, plist("com.exemplo.fora", "1", ""), empresa)
	}
	grava("/Applications/Arquivo.app", []byte("x"))
	grava("/Applications/leia-me.txt", []byte("x"))
	grava("/Fora/Emprestado.app/Contents/Info.plist", []byte("x"))
	for atalho, alvo := range map[string]string{"Atalho.app": "Applications/Já Visto.app", "Pasta Ligada": "Fora"} {
		if err := os.Symlink(filepath.Join(dir, filepath.FromSlash(alvo)), filepath.Join(dir, "Applications", atalho)); err != nil && runtime.GOOS != "windows" {
			t.Fatal(err)
		}
	}

	visto := Software{Name: "Já Visto", Version: "9", Publisher: "Empresa Exemplo LLC", Scope: "machine", Uninstall: "app", Source: "/Applications/Já Visto.app"}
	saiu := Software{Name: "Já Saiu", Version: "1", Scope: "machine", Source: "/Applications/Já Saiu.app"}
	got := reconcileApps(context.Background(), run, macDisk(dir), []Software{visto, saiu})
	slices.SortFunc(got, func(a, b Software) int { return strings.Compare(a.Source, b.Source) })
	quer := []Software{
		{Name: "Caseiro", Scope: "machine", Uninstall: protocol.UninstallApp, Source: "/Applications/Caseiro.app"},
		{Name: "Leitor", Version: "3", Scope: "machine", Arch: "arm64", Uninstall: protocol.UninstallApp, Source: "/Applications/Fabricante/Leitor.app"},
		{Name: "Ferramentas", Version: "26.1", Publisher: "Apple", Scope: "machine", Arch: "x86_64", Source: "/Applications/Ferramentas.app"},
		visto,
		{Name: "Recém Instalado", Version: "1.2", Publisher: "Empresa Exemplo LLC", Scope: "machine", Arch: "universal", Uninstall: protocol.UninstallApp, Source: "/Applications/Recém Instalado.app"},
	}
	if !slices.Equal(got, quer) {
		t.Errorf("lista:\n%+v\nquero:\n%+v", got, quer)
	}

	// Sem o system_profiler, a pasta sozinha ainda diz o que há; com a coleta interrompida, não insiste.
	if l := reconcileApps(context.Background(), run, macDisk(dir), nil); len(l) != 5 {
		t.Errorf("só com o disco: %+v", l)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l := reconcileApps(ctx, run, macDisk(dir), []Software{visto}); len(l) != 1 {
		t.Errorf("interrompida: %+v", l)
	}
	if l := reconcileApps(context.Background(), run, macDisk(filepath.Join(dir, "vazio")), nil); len(l) != 0 {
		t.Errorf("sem a pasta: %+v", l)
	}
	if a := machoArch(filepath.Join(dir, "Applications", "leia-me.txt")); a != "" {
		t.Errorf("não é um executável: %q", a)
	}
}
