//go:build !windows

package sensor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No Mac: os plists de /Library e de cada conta, traduzidos pelo plutil; o ilegível entra pelo nome.
func TestInicioNoMac(t *testing.T) {
	root := t.TempDir()
	lib, home := filepath.Join(root, "Library"), filepath.Join(root, "Users", "ana")
	for _, p := range []string{lib + "/LaunchDaemons/b.plist", lib + "/LaunchDaemons/a.plist", lib + "/LaunchDaemons/leia.txt", home + "/Library/LaunchAgents/c.plist"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(_ context.Context, name string, args ...string) ([]byte, int, error) {
		if name != "/usr/bin/plutil" || args[len(args)-2] != "--" {
			t.Errorf("%s %v", name, args)
		}
		switch filepath.Base(args[len(args)-1]) {
		case "a.plist":
			return []byte(`{"Label":"com.exemplo.a","ProgramArguments":["/opt/a","-x"],"RunAtLoad":true,"KeepAlive":{"x":1}}`), 0, nil
		case "c.plist":
			return []byte(`{"Label":"com.exemplo.c","Program":"/bin/sh","ProgramArguments":["sh","/tmp/c"],"Disabled":true}`), 0, nil
		}
		return []byte("Unexpected character"), 1, nil
	}
	l, extra, err := macAutostart(run, lib, func() ([]Profile, error) { return []Profile{{User: "ana", Home: home}}, nil })(t.Context())
	if err != nil || len(l) != 3 || !strings.HasPrefix(extra, "1 arquivo(s) sem leitura; ") {
		t.Fatalf("%+v %q %v", l, extra, err)
	}
	if e := l[0]; e.Name != "com.exemplo.a" || e.Command != `"/opt/a" -x` || e.When != "ao ligar" || e.Source != autoDaemon {
		t.Errorf("%+v", e)
	}
	if e := l[1]; e.Name != "b" || e.Command != "" {
		t.Errorf("ilegível: %+v", e)
	}
	if e := l[2]; e.User != "ana" || e.Command != `"/bin/sh" /tmp/c` || !e.Off || e.When != "ao entrar" {
		t.Errorf("%+v", e)
	}
}
