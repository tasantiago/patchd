package tpfetch

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/authsig/authsigtest"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// O instalador pelo Evergreen: a consulta diz a versão, o link e (às vezes) o SHA-256; com o
// SHA, o arquivo é conferido por ele; sem o SHA, vale a assinatura exigida pela regra. O que a
// consulta devolve fora do esperado (link http, SHA que não é SHA, versão estranha) não baixa.
func TestFonteEvergreen(t *testing.T) {
	inst := authsigtest.Exe("Exemplo Software Ltda")
	outro := authsigtest.Exe("Outra Empresa")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/2.1.0/setup.exe":
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(inst))
		case "/app/2.2.0/setup.exe":
			w.Write(outro)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := pkgcache.NewFetcher("patchd-teste")
	f.HTTP = srv.Client()
	f.HTTP.CheckRedirect = pkgcache.HTTPSOnly
	f.Wait = time.Millisecond
	st := store.NewMemory()
	ctx := context.Background()
	rule := thirdparty.App{ID: "exemplo-app", OS: "windows", Name: "Exemplo App",
		Install: &thirdparty.Install{Winget: "Exemplo.App", Signer: "Exemplo Software Ltda"}}
	src := store.InstallerSource{AppID: rule.ID, Kind: store.SourceEvergreen, PackageID: "ExemploApp", Filter: "Architecture=x64", Type: "nullsoft"}

	var got struct {
		app, typ, ver string
		filter        map[string]string
	}
	answer := thirdparty.EvergreenInstaller{}
	var answerErr error
	lookup := func(_ context.Context, app string, filter map[string]string, typ, ver string) (thirdparty.EvergreenInstaller, error) {
		got.app, got.filter, got.typ, got.ver = app, filter, typ, ver
		return answer, answerErr
	}
	run := func(version string) (bool, string) {
		var out strings.Builder
		ok := Evergreen(ctx, lookup, f, st, rule, src, version, t.TempDir(), &out)
		return ok, out.String()
	}

	// Com o SHA (em maiúsculas, como algumas fontes publicam): guardado com ele.
	answer = thirdparty.EvergreenInstaller{Version: "2.1.0", URI: srv.URL + "/app/2.1.0/setup.exe", SHA256: strings.ToUpper(shaHex(inst))}
	if ok, out := run(""); !ok || !strings.Contains(out, "(do Evergreen)") || !strings.Contains(out, "a mais nova") {
		t.Fatalf("com SHA:\n%s", out)
	}
	if got.app != "ExemploApp" || got.filter["Architecture"] != "x64" || got.typ != "nullsoft" || got.ver != "" {
		t.Errorf("consulta: %+v", got)
	}
	pk, _ := st.ThirdPartyPackages(ctx)
	if len(pk) != 1 || pk[0].SHA256 != shaHex(inst) || pk[0].Version != "2.1.0" || pk[0].WingetID != OriginEvergreen {
		t.Fatalf("pacote: %+v", pk)
	}

	// Sem o SHA: calculado, e a assinatura de outra empresa não fica.
	answer = thirdparty.EvergreenInstaller{Version: "2.2.0", URI: srv.URL + "/app/2.2.0/setup.exe"}
	if ok, out := run("2.2.0"); ok || !strings.Contains(out, `assinado por "Outra Empresa"`) {
		t.Errorf("assinatura errada:\n%s", out)
	}
	if got.ver != "2.2.0" {
		t.Errorf("versão pedida: %q", got.ver)
	}

	for nome, c := range map[string]struct {
		in   thirdparty.EvergreenInstaller
		err  error
		quer string
	}{
		"erro da consulta":  {err: errors.New("Evergreen fora do ar"), quer: "Evergreen fora do ar"},
		"versão estranha":   {in: thirdparty.EvergreenInstaller{Version: "latest", URI: srv.URL + "/app/2.1.0/setup.exe"}, quer: "precisa começar por um número"},
		"link http":         {in: thirdparty.EvergreenInstaller{Version: "2.1.0", URI: "http://192.0.2.10/app/setup.exe", SHA256: shaHex(inst)}, quer: "https"},
		"link com usuário":  {in: thirdparty.EvergreenInstaller{Version: "2.1.0", URI: "https://u:p@192.0.2.10/setup.exe", SHA256: shaHex(inst)}, quer: "https"},
		"SHA curto":         {in: thirdparty.EvergreenInstaller{Version: "2.1.0", URI: srv.URL + "/app/2.1.0/setup.exe", SHA256: "abc"}, quer: "não é um SHA-256"},
		"msi para nullsoft": {in: thirdparty.EvergreenInstaller{Version: "2.1.0", URI: srv.URL + "/app/2.1.0/setup.msi", SHA256: shaHex(inst)}, quer: ".msi"},
	} {
		answer, answerErr = c.in, c.err
		if ok, out := run(""); ok || !strings.Contains(out, c.quer) {
			t.Errorf("%s:\n%s", nome, out)
		}
	}
	answerErr = nil

	// Sem SHA e sem assinatura exigida: nada garante o arquivo.
	semAssinante := rule
	semAssinante.Install = &thirdparty.Install{Winget: "Exemplo.App"}
	answer = thirdparty.EvergreenInstaller{Version: "2.1.0", URI: srv.URL + "/app/2.1.0/setup.exe"}
	var out strings.Builder
	if Evergreen(ctx, lookup, f, st, semAssinante, src, "", t.TempDir(), &out) || !strings.Contains(out.String(), "assinatura") {
		t.Errorf("sem SHA nem O=:\n%s", out.String())
	}
}

func TestConfereFonteEvergreen(t *testing.T) {
	rule := thirdparty.App{ID: "exemplo-app", OS: "windows", Name: "Exemplo App",
		Install: &thirdparty.Install{Winget: "Exemplo.App", Signer: "Exemplo Software Ltda"}}
	ok := store.InstallerSource{PackageID: "ExemploApp", Filter: "Architecture=x64; Channel=Stable", Type: "msi"}
	if err := CheckEvergreen(ok, rule); err != nil {
		t.Fatal(err)
	}
	exe := ok
	exe.Type, exe.Arguments = "exe", "/quiet /norestart"
	if err := CheckEvergreen(exe, rule); err != nil {
		t.Fatalf("exe com argumentos: %v", err)
	}
	mac := rule
	mac.OS = "macos"
	semInstalacao := rule
	semInstalacao.Install = nil
	for nome, c := range map[string]struct {
		s    store.InstallerSource
		r    thirdparty.App
		quer string
	}{
		"macOS":          {ok, mac, "Windows"},
		"sem instalação": {ok, semInstalacao, "Windows"},
		"aplicativo":     {store.InstallerSource{PackageID: "Exemplo App; rm", Type: "msi"}, rule, "aplicativo do Evergreen"},
		"filtro":         {store.InstallerSource{PackageID: "ExemploApp", Filter: "Architecture", Type: "msi"}, rule, "filtro"},
		"tipo":           {store.InstallerSource{PackageID: "ExemploApp", Type: "zip"}, rule, "tipo"},
		"exe sem args":   {store.InstallerSource{PackageID: "ExemploApp", Type: "exe"}, rule, "argumentos"},
	} {
		if err := CheckEvergreen(c.s, c.r); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%s: %v", nome, err)
		}
	}
}
