package tpfetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/winget"
)

// O arquivo servido não bate com o SHA-256 do manifesto: nada é guardado (nem o registro,
// nem o arquivo na pasta), e a mensagem separa o caso comum (endereço sem a versão: o
// fabricante publicou outra build) do suspeito (endereço com a versão e conteúdo diferente).
func TestArquivoTrocadoNaoEGuardado(t *testing.T) {
	esperado := []byte("o instalador que o manifesto conhece")
	sum := sha256.Sum256(esperado)
	for nome, c := range map[string]struct {
		caminho string
		quer    string
	}{
		"endereço sem a versão": {"/latest/OpenJDK_x64.msi", "o endereço não tem a versão"},
		"endereço com a versão": {"/11.0.33.10/OpenJDK_x64.msi", "é\n              suspeito"},
	} {
		t.Run(nome, func(t *testing.T) {
			var yaml string
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/manifests/e/EclipseAdoptium/Temurin/11/JDK/11.0.33.10/EclipseAdoptium.Temurin.11.JDK.installer.yaml":
					_, _ = w.Write([]byte(yaml))
				case c.caminho:
					_, _ = w.Write([]byte("um arquivo trocado no meio do caminho"))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			yaml = fmt.Sprintf("PackageIdentifier: EclipseAdoptium.Temurin.11.JDK\nPackageVersion: 11.0.33.10\nInstallerType: wix\nScope: machine\n"+
				"Installers:\n- Architecture: x64\n  InstallerUrl: %s%s\n  InstallerSha256: %s\nManifestType: installer\nManifestVersion: 1.6.0\n",
				srv.URL, c.caminho, strings.ToUpper(hex.EncodeToString(sum[:])))
			m, _ := thirdparty.Default()
			var rule thirdparty.App
			for _, a := range m.For("windows") {
				if a.ID == "temurin-11-jdk" {
					rule = a
				}
			}
			st := store.NewMemory()
			dir := t.TempDir()
			var out bytes.Buffer
			ok := One(context.Background(), &winget.Client{HTTP: srv.Client(), RawURL: srv.URL, APIURL: srv.URL},
				&pkgcache.Fetcher{HTTP: srv.Client()}, st, rule, Options{Version: "11.0.33.10", Arch: "x64"}, dir, &out)
			if ok || !strings.Contains(out.String(), "RECUSADO") || !strings.Contains(out.String(), c.quer) {
				t.Fatalf("%v:\n%s", ok, out.String())
			}
			if pkgs, _ := st.ThirdPartyPackages(context.Background()); len(pkgs) != 0 {
				t.Fatalf("registrou o arquivo trocado: %+v", pkgs)
			}
			files := 0
			_ = walk(dir, func(string) { files++ })
			if files != 0 {
				t.Fatalf("o arquivo trocado ficou na pasta (%d arquivo(s))", files)
			}
		})
	}
}

func walk(dir string, f func(string)) error {
	es, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range es {
		p := dir + string(os.PathSeparator) + e.Name()
		if e.IsDir() {
			_ = walk(p, f)
			continue
		}
		f(p)
	}
	return nil
}

// O que não vem do winget é recusado antes de qualquer download.
func TestResolveRecusaOQueNaoEDoWinget(t *testing.T) {
	for nome, in := range map[string]thirdparty.Install{
		"instalador próprio": {Upload: true},
		"Chocolatey":         {Chocolatey: "notepadplusplus"},
		"site do fabricante": {Vendor: true},
	} {
		in := in
		a := thirdparty.App{ID: "teste", Install: &in}
		if _, err := Resolve(context.Background(), nil, a, "1.0"); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
}
