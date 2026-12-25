package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/winpkg"
)

func TestOpcoesDoInstalador(t *testing.T) {
	for _, c := range []struct {
		args                   []string
		calado, elevado, vazio bool
	}{
		{nil, false, false, true},
		{[]string{"/quiet"}, true, false, true},
		{[]string{"/S"}, true, false, true},
		{[]string{"/elevado"}, false, true, true},
		{[]string{"install"}, false, false, false},
		{[]string{"install", "/quiet"}, false, false, false},
		{[]string{"-version"}, false, false, false},
	} {
		if q, e, a := setupOptions(c.args); q != c.calado || e != c.elevado || a != c.vazio {
			t.Errorf("%q: %v %v %v", c.args, q, e, a)
		}
	}
}

// comDados finge que este executável trouxe os dados da instalação.
func comDados(t *testing.T, s *winpkg.Setup) {
	t.Helper()
	antes := ownSetup
	ownSetup = s
	t.Cleanup(func() { ownSetup = antes })
}

func TestDadosDoArquivoValemQuandoNinguemDizOutros(t *testing.T) {
	comDados(t, &winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_do_arquivo", CA: "a CA", Relay: "203.0.113.10:8443"})
	cfg, err := loadAgentConfig(nil, withSetup(ambienteFalso(nil)), &bytes.Buffer{})
	if err != nil || cfg.ServerURL != "https://patchd.exemplo:8443" || cfg.Relay != "203.0.113.10:8443" {
		t.Fatalf("%+v %v", cfg, err)
	}
	cfg, err = loadAgentConfig([]string{"-server", "https://outro.exemplo"}, withSetup(ambienteFalso(map[string]string{"PATCHD_RELAY": "198.51.100.7:8443"})), &bytes.Buffer{})
	if err != nil || cfg.ServerURL != "https://outro.exemplo" || cfg.Relay != "198.51.100.7:8443" {
		t.Errorf("quem instala manda: %+v %v", cfg, err)
	}
	if tok, err := enrollToken("", ambienteFalso(nil)); err != nil || tok != "patchd_enr_do_arquivo" {
		t.Errorf("%q %v", tok, err)
	}
	if tok, _ := enrollToken("", ambienteFalso(map[string]string{"PATCHD_ENROLL_TOKEN": "patchd_enr_outro"})); tok != "patchd_enr_outro" {
		t.Errorf("%q", tok)
	}
	if ca, err := caData(agentConfig{}); err != nil || string(ca) != "a CA" {
		t.Errorf("%q %v", ca, err)
	}
	ownSetup = nil
	if ca, err := caData(agentConfig{}); err != nil || ca != nil {
		t.Errorf("sem os dados: %q %v", ca, err)
	}
	if _, err := enrollToken("", ambienteFalso(nil)); err == nil {
		t.Error("sem os dados, falta o token")
	}
}

func TestInstaladorGuardaACAQueTrouxe(t *testing.T) {
	ca := caDeTeste(t)
	comDados(t, &winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: string(ca)})
	cfg := agentConfig{DataDir: t.TempDir()}
	args, mudou, err := pinCA(&cfg, []string{"-log-level", "debug"})
	if err != nil || mudou || len(args) != 4 || args[2] != "-ca-file" || args[3] != cfg.CAFile || filepath.Dir(cfg.CAFile) != cfg.DataDir {
		t.Fatalf("%q %v %v", args, mudou, err)
	}
	if got, _ := os.ReadFile(cfg.CAFile); !bytes.Equal(got, ca) {
		t.Errorf("a CA guardada: %q", got)
	}
}

func TestVersaoMaisNovaQueADoArquivo(t *testing.T) {
	for _, c := range []struct {
		instalada, arquivo string
		quer               bool
	}{{"v0.91.0", "v0.90.0", true}, {"v0.90.0", "v0.90.0", false}, {"v0.89.0", "v0.90.0", false}, {"", "v0.90.0", false}, {"dev", "v0.90.0", false}, {"v0.90.0", "dev", false}} {
		if got := newerVersion(c.instalada, c.arquivo); got != c.quer {
			t.Errorf("%s sobre %s: %v", c.instalada, c.arquivo, got)
		}
	}
	for s, quer := range map[[2]bool]serviceState{{true, true}: serviceCurrent, {false, true}: serviceOtherExe, {true, false}: serviceOutdated, {false, false}: serviceOutdated} {
		if got := installedAs(s[0], s[1]); got != quer {
			t.Errorf("%v: %v", s, got)
		}
	}
}

// O servidor que não responde é um caso; o que recusa o token, ou não é quem diz ser, é outro.
func TestServidorQueNaoResponde(t *testing.T) {
	registra := func(url string) *installReport {
		rep := &installReport{}
		comDados(t, &winpkg.Setup{Server: url, Token: "patchd_enr_x"})
		cfg := agentConfig{DataDir: filepath.Join(t.TempDir(), "patchd"), ServerURL: url}
		if _, code := ensureEnrolled(cfg, ambienteFalso(nil), &bytes.Buffer{}, &bytes.Buffer{}, "v-teste", rep); code != exitRuntime {
			t.Fatalf("%s: %d", url, code)
		}
		return rep
	}
	recusa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "não", http.StatusUnauthorized) }))
	defer recusa.Close()
	if r := registra(recusa.URL); r.Unreachable || !r.Refused {
		t.Errorf("o token recusado não é falta de servidor: %+v", r)
	}
	// O servidor fora do ar atrás de um proxy: quem responde é ele, ou a conexão abre e se fecha.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "Bad Gateway", http.StatusBadGateway) }))
	defer proxy.Close()
	fecha := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer fecha.Close()
	erro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "quebrou", http.StatusInternalServerError) }))
	defer erro.Close()
	if !registra(proxy.URL).Unreachable || !registra(fecha.URL).Unreachable || registra(erro.URL).Unreachable {
		t.Error("o proxy sem o servidor atrás dele")
	}
	outraCA := httptest.NewTLSServer(http.NotFoundHandler())
	defer outraCA.Close()
	if registra(outraCA.URL).Unreachable {
		t.Error("a CA errada não é falta de servidor")
	}
	fechado := httptest.NewServer(http.NotFoundHandler())
	fechado.Close()
	if !registra(fechado.URL).Unreachable {
		t.Error("ninguém escutando")
	}
}

// falante guarda o que a pessoa veria.
type falante struct {
	textos []string
	ruins  int
}

func (f *falante) ui(admin bool, eleva func() (int, error)) setupUI {
	return setupUI{Admin: func() bool { return admin }, Elevate: eleva, Out: &bytes.Buffer{}, Tell: func(s string, ruim bool) {
		f.textos = append(f.textos, s)
		if ruim {
			f.ruins++
		}
	}}
}

func TestInstaladorPedeAPermissao(t *testing.T) {
	comDados(t, &winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x"})
	for nome, c := range map[string]struct {
		eleva   func() (int, error)
		codigo  int
		diz     string
		calado  bool
		elevado bool
	}{
		"a outra janela conta": {eleva: func() (int, error) { return exitOK, nil }},
		"a outra falhou":       {eleva: func() (int, error) { return exitRuntime, nil }, codigo: exitRuntime},
		"a pessoa disse não":   {eleva: func() (int, error) { return 0, errElevationRefused }, codigo: exitRuntime, diz: "cancelada na pergunta do Windows"},
		"a política não deixa": {eleva: func() (int, error) { return 0, errElevationBlocked }, codigo: exitRuntime, diz: "A política deste computador não deixa pedir a permissão de administrador. Abra"},
		"o Windows não abriu":  {eleva: func() (int, error) { return 0, errors.New("Acesso negado.") }, codigo: exitRuntime, diz: "Acesso negado."},
		"calado, não pergunta": {calado: true, codigo: exitRuntime, diz: "precisa de um administrador"},
		"já veio da permissão": {elevado: true, codigo: exitRuntime, diz: "precisa de um administrador"},
	} {
		f := &falante{}
		ui := f.ui(false, c.eleva)
		ui.Quiet, ui.Elevated = c.calado, c.elevado
		code := runSetup(ui, nil, ambienteFalso(nil), "v0.90.0")
		if code != c.codigo || (len(f.textos) == 1) != (c.diz != "") || c.diz != "" && (!strings.Contains(f.textos[0], c.diz) || f.ruins != 1) {
			t.Errorf("%s: %d %q", nome, code, f.textos)
		}
	}
	f := &falante{}
	if code := runSetup(f.ui(true, nil), winpkg.ErrDamaged, ambienteFalso(nil), "v0.90.0"); code != exitConfig || !strings.HasPrefix(f.textos[0], "O arquivo chegou estragado") {
		t.Errorf("estragado: %d %q", code, f.textos)
	}
}

func TestOQueAJanelaDoFimDiz(t *testing.T) {
	log := "patchd-agent v0.90.0\npatchd-agent: aviso: o relógio desta máquina difere do servidor em 7m0s\npatchd-agent: registro falhou: o relógio do servidor\n"
	for _, c := range []struct {
		codigo int
		depois bool
		rep    installReport
		log    string
		quer   []string
	}{
		{exitOK, false, installReport{}, "", []string{"Pronto: este computador (NOTE-42) está registrado em patchd.exemplo.", "Não é preciso reiniciar", "Guarde-o como uma senha"}},
		{exitOK, false, installReport{Already: true}, "", []string{"já estava registrado em patchd.exemplo"}},
		{exitOK, true, installReport{}, "", []string{"não respondeu agora", "Ele se registra sozinho"}},
		{exitRuntime, false, installReport{}, log, []string{"O agente não foi instalado.\n\nRegistro falhou: o relógio do servidor.", `O passo a passo está em C:\x\instalacao.log`}},
		{exitRuntime, false, installReport{Refused: true}, log, []string{"o servidor (patchd.exemplo) recusou o token deste arquivo.", "crie outro token e baixe o instalador de novo.", `O passo a passo está em C:\x\instalacao.log`}},
		{exitRuntime, false, installReport{}, "", []string{"O motivo não foi informado."}},
	} {
		text := setupText("NOTE-42", "patchd.exemplo", c.codigo, c.depois, c.rep, setupProblem(c.log), `C:\x\instalacao.log`)
		for _, q := range c.quer {
			if !strings.Contains(text, q) {
				t.Errorf("faltou %q em %q", q, text)
			}
		}
	}
}
