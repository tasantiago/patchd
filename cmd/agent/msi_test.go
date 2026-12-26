package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// posto finge o que o instalador do Windows deixa na pasta do programa, e guarda o que a pessoa leria.
type posto struct {
	programa string
	cfg      agentConfig
	textos   []string
	ruins    int
	cas      []string // as CAs para que o serviço foi apontado
}

func novoPosto(t *testing.T) *posto {
	t.Helper()
	dir := t.TempDir()
	return &posto{programa: filepath.Join(dir, "programa"), cfg: agentConfig{DataDir: filepath.Join(dir, "dados")}}
}

func (p *posto) deixa(t *testing.T, conteudo string) {
	t.Helper()
	pasta := filepath.Join(p.programa, "registro")
	if err := errors.Join(os.MkdirAll(pasta, 0o700), os.WriteFile(filepath.Join(pasta, "patchd-registro.json"), []byte(conteudo), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func (p *posto) instala(t *testing.T, s winpkg.Setup, imagem bool) func(error) {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	p.deixa(t, string(b))
	return p.le(imagem)
}

func (p *posto) le(imagem bool) func(error) {
	return takeMSI(slog.New(slog.NewTextHandler(io.Discard, nil)), p.programa, &p.cfg, msiRun{Image: imagem, Tell: func(s string, ruim bool) {
		p.textos = append(p.textos, s)
		if ruim {
			p.ruins++
		}
	}}, func(ca string) error { p.cas = append(p.cas, ca); return nil })
}

func (p *posto) disse(t *testing.T, ruim bool, quer ...string) {
	t.Helper()
	if len(p.textos) != 1 || (p.ruins == 1) != ruim {
		t.Fatalf("a janela: %q (%d ruins)", p.textos, p.ruins)
	}
	for _, q := range quer {
		if !strings.Contains(p.textos[0], q) {
			t.Errorf("faltou %q em %q", q, p.textos[0])
		}
	}
	if winpkg.Left(p.programa) {
		t.Error("os dados do instalador continuam no computador")
	}
}

func TestInstaladorRegistraNaPrimeiraPartida(t *testing.T) {
	ca := string(caDeTeste(t))
	p := novoPosto(t)
	if p.le(false) != nil || len(p.textos) != 0 {
		t.Fatal("sem o instalador, a partida é a de sempre")
	}
	depois := p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: ca, Relay: "203.0.113.10:8443"}, false)
	quer := offlineEnrollment{ServerURL: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CAFile: filepath.Join(p.cfg.DataDir, credential.ServerCAFile), Relay: "203.0.113.10:8443"}
	if got, err := readOffline(p.cfg.DataDir); err != nil || got != quer {
		t.Errorf("%+v %v", got, err)
	}
	if b, _ := os.ReadFile(quer.CAFile); string(b) != ca || p.cfg.CAFile != quer.CAFile || len(p.cas) != 1 || p.cas[0] != quer.CAFile {
		t.Errorf("a CA: %q %q", p.cfg.CAFile, p.cas)
	}
	if depois == nil || len(p.textos) != 0 {
		t.Fatalf("a janela só abre depois da primeira tentativa: %q", p.textos)
	}
	depois(nil)
	p.disse(t, false, "Pronto: este computador (", "está registrado em patchd.exemplo.", "Não é preciso reiniciar", "Guarde-o como uma senha")

	// O serviço que já aponta para a CA certa não é mexido.
	p.cas = nil
	if p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_y", CA: ca}, false) == nil || len(p.cas) != 0 {
		t.Errorf("a mesma CA: %q", p.cas)
	}
	if got, _ := readOffline(p.cfg.DataDir); got.Token != "patchd_enr_y" {
		t.Errorf("o token novo toma o lugar do que não serviu: %+v", got)
	}
	// O servidor passou a usar um certificado que o Windows já conhece: a CA de antes não vale mais.
	if p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_z"}, false) == nil || len(p.cas) != 1 || p.cas[0] != "" || p.cfg.CAFile != "" {
		t.Errorf("sem CA: %q %q", p.cas, p.cfg.CAFile)
	}
}

func TestOQueAJanelaDizQuandoNaoRegistra(t *testing.T) {
	for nome, c := range map[string]struct {
		err  error
		ruim bool
		quer []string
	}{
		"o token não serve":     {&refusedError{errors.New("recusou")}, true, []string{"recusou o token deste instalador", "renove o token: este computador entra sozinho", "crie outro, baixe o instalador de novo"}},
		"o servidor não falou":  {&unreachableError{errors.New("sem rota")}, false, []string{"não respondeu agora", "Ele se registra sozinho"}},
		"o certificado é outro": {errors.New("x509: outro nome."), true, []string{"ainda não se registrou em patchd.exemplo.\n\nX509: outro nome.\n", "Ele continua tentando.", filepath.Join("logs", "agent.log")}},
	} {
		p := novoPosto(t)
		p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x"}, false)(c.err)
		t.Log(nome)
		p.disse(t, c.ruim, c.quer...)
	}
}

func TestInstaladorOndeOAgenteJaEsta(t *testing.T) {
	registrado := func(t *testing.T, servidor string) *posto {
		p := novoPosto(t)
		if err := credential.Save(p.cfg.DataDir, credential.Credential{MachineID: "m1", Credential: "patchd_agt_x", ServerURL: servidor, EnrolledAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: string(caDeTeste(t))}
	semPedido := func(p *posto) {
		t.Helper()
		if _, err := readOffline(p.cfg.DataDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("sobrou um pedido de registro, com o token: %v", err)
		}
	}
	p := registrado(t, "https://patchd.exemplo:8443")
	if p.instala(t, s, false) != nil {
		t.Error("não há registro a esperar")
	}
	p.disse(t, false, "já estava registrado em patchd.exemplo", "funcionando")
	semPedido(p)
	if len(p.cas) != 1 { // a CA do servidor mudou: é o jeito de levar a nova
		t.Errorf("a CA nova não entrou: %q", p.cas)
	}
	p = registrado(t, "https://antigo.exemplo")
	if p.instala(t, s, false) != nil || len(p.cas) != 0 {
		t.Error("outro servidor: nada muda")
	}
	p.disse(t, true, "já está registrado em outro servidor (antigo.exemplo), e continua nele", "Para passar para patchd.exemplo, apague o arquivo "+credential.Path(p.cfg.DataDir))
	semPedido(p)
	// A imagem não sai de um computador que já tem identidade.
	p = registrado(t, "https://patchd.exemplo:8443")
	if p.instala(t, s, true) != nil {
		t.Error("a imagem num computador registrado")
	}
	p.disse(t, true, "A imagem precisa sair de um computador que nunca se registrou")
	semPedido(p)
}

func TestInstaladorPreparaAImagem(t *testing.T) {
	s := winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x"}
	p := novoPosto(t)
	if p.instala(t, s, true) != nil {
		t.Error("a imagem não se registra")
	}
	p.disse(t, false, "este computador não se registra", "patchd-agent.exe activate")
	if got, err := readOffline(p.cfg.DataDir); err != nil || !got.HoldImage {
		t.Errorf("%+v %v", got, err)
	}
	// No computador implantado, o instalador comum também libera o registro.
	if p.instala(t, s, false) == nil {
		t.Error("o instalador comum registra")
	}
	if got, _ := readOffline(p.cfg.DataDir); got.HoldImage {
		t.Error("continua à espera do activate")
	}
	p.textos, p.ruins = nil, 0
	if p.instala(t, s, true) != nil {
		t.Error("a imagem não volta a esperar depois de liberada")
	}
	p.disse(t, true, "já está à espera do servidor")
}

func TestInstaladorEstragado(t *testing.T) {
	p := novoPosto(t)
	p.deixa(t, "{")
	if p.le(false) != nil {
		t.Error("não há o que registrar")
	}
	p.disse(t, true, "baixe o instalador de novo")
	p = novoPosto(t)
	if p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: "não é um certificado"}, false) != nil || p.ruins != 1 {
		t.Errorf("a CA que não se lê: %q", p.textos)
	}
}

// Quem instalou fica sabendo da primeira tentativa, e só dela.
func TestPrimeiraTentativaDeRegistro(t *testing.T) {
	recusa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "não", http.StatusUnauthorized) }))
	defer recusa.Close()
	dir := t.TempDir()
	if err := saveOffline(dir, offlineEnrollment{ServerURL: recusa.URL, Token: "patchd_enr_x"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	vezes := 0
	_, err := waitOfflineEnrollment(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), dir, "v-teste", func(err error) {
		vezes++
		if !errors.As(err, new(*refusedError)) {
			t.Errorf("%v", err)
		}
	})
	if vezes != 1 || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%d vezes, %v", vezes, err)
	}
}

// O antivírus tirou a Central hoje, e ela só voltaria amanhã. Com o instalador aberto por cima, volta já; sem ele, nada muda.
func TestInstaladorPorCimaDevolveACentral(t *testing.T) {
	p := novoPosto(t)
	if err := os.MkdirAll(p.programa, 0o700); err != nil {
		t.Fatal(err)
	}
	g := newAppGuard(filepath.Join(p.programa, "patchd-app.exe"), func() ([]byte, error) { return []byte("a Central"), nil })
	if _, err := g.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(g.dest); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Sync(); !errors.Is(err, errAppGone) {
		t.Fatalf("no mesmo dia: %v", err)
	}
	p.le(false) // o computador ligou de novo, sem instalador
	if _, err := g.Sync(); !errors.Is(err, errAppGone) {
		t.Fatalf("sem o instalador: %v", err)
	}
	p.instala(t, winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x"}, false)
	if ch, err := g.Sync(); !ch || err != nil || g.Report() != nil {
		t.Errorf("com o instalador: %t %v", ch, err)
	}
}

// O servidor que não responde é um caso; o que recusa o token, ou não é quem diz ser, é outro.
func TestServidorQueNaoResponde(t *testing.T) {
	registra := func(url string) (semResposta, recusado bool) {
		t.Helper()
		_, err := enrollMachine(url, filepath.Join(t.TempDir(), "patchd"), "patchd_enr_x", "v-teste", io.Discard)
		if err == nil {
			t.Fatalf("%s: registrou", url)
		}
		return errors.As(err, new(*unreachableError)), errors.As(err, new(*refusedError))
	}
	responde := func(h http.HandlerFunc) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	outraCA := httptest.NewTLSServer(http.NotFoundHandler())
	defer outraCA.Close()
	fechado := httptest.NewServer(http.NotFoundHandler())
	fechado.Close()
	for nome, c := range map[string]struct {
		url                   string
		semResposta, recusado bool
	}{
		"o token recusado":       {responde(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "não", http.StatusUnauthorized) }), false, true},
		"o proxy sem o servidor": {responde(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "Bad Gateway", http.StatusBadGateway) }), true, false},
		"a conexão que se fecha": {responde(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), true, false},
		"o servidor que quebrou": {responde(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", http.StatusInternalServerError) }), false, false},
		"a CA errada":            {outraCA.URL, false, false},
		"ninguém escutando":      {fechado.URL, true, false},
	} {
		if s, r := registra(c.url); s != c.semResposta || r != c.recusado {
			t.Errorf("%s: sem resposta %t, recusado %t", nome, s, r)
		}
	}
}
