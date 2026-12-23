package filevault

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
)

// mac é um Mac de mentira: o fdesetup, o plutil, quem está na tela, e a guarda do outro lado.
type mac struct {
	t           *testing.T
	dados       string
	on          bool
	adiado      string // onde a pessoa vai escrever a chave
	chave       string
	n           int
	contas      map[string]string // conta que abre o disco → senha
	semDonos    bool
	naTela      string
	erroUsuario error
	morre       bool // o comando escreve a chave e sai com erro, como se o agente parasse no meio
	mudo        bool // o macOS não responde o que se espera
	guardaPriv  []byte
	guardaPub   []byte
	caixaPriv   []byte
	caixaPub    []byte
	fora        bool // o servidor não responde
	chegou      []protocol.DiskKey
	recados     int
	comandos    []string
	segredos    []string
	avisos      strings.Builder
	agora       time.Time
	mudou       int
}

func novo(t *testing.T) *mac {
	m := &mac{t: t, dados: t.TempDir(), contas: map[string]string{"ana.souza": "a senha da ana", "suporte": adminpw.Generate()}, naTela: "ana.souza", agora: time.Now().UTC()}
	m.guardaPriv, _ = machinebox.Generate()
	m.guardaPub, _ = machinebox.Public(m.guardaPriv)
	m.caixaPriv, _ = machinebox.Generate()
	m.caixaPub, _ = machinebox.Public(m.caixaPriv)
	m.segredos = append(m.segredos, m.contas["suporte"])
	return m
}

func (m *mac) nova() string {
	m.n++
	m.chave = fmt.Sprintf("AAAA-BBBB-CCCC-DDDD-EEEE-%04d", m.n)
	m.segredos = append(m.segredos, m.chave)
	return m.chave
}

func (m *mac) escreve(p string) {
	m.t.Helper()
	b := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>EnabledUser</key><string>x</string><key>RecoveryKey</key><string>` + m.nova() + `</string></dict></plist>`
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Chtimes(p, m.agora, m.agora); err != nil {
		m.t.Fatal(err)
	}
}

// aPessoaLiga: a pessoa entrou de novo na conta e disse que sim.
func (m *mac) aPessoaLiga() {
	m.t.Helper()
	if m.adiado == "" {
		m.t.Fatal("o macOS não foi avisado")
	}
	m.escreve(m.adiado)
	m.on, m.adiado = true, ""
}

func campos(raw string) map[string]string {
	out, key := map[string]string{}, ""
	d := xml.NewDecoder(strings.NewReader(raw))
	for {
		tok, err := d.Token()
		if err != nil {
			return out
		}
		if e, ok := tok.(xml.StartElement); ok && (e.Name.Local == "key" || e.Name.Local == "string") {
			var v string
			_ = d.DecodeElement(&v, &e)
			if e.Name.Local == "key" {
				key = v
			} else {
				out[key] = v
			}
		}
	}
}

func (m *mac) exec(_ context.Context, stdin, out, name string, args ...string) (string, error) {
	linha := name + " " + strings.Join(args, " ")
	m.comandos = append(m.comandos, linha)
	for _, s := range m.segredos {
		if strings.Contains(linha, s) {
			m.t.Errorf("segredo nos argumentos: %s", linha)
		}
	}
	entrada := campos(stdin)
	autentica := func() bool {
		if u := entrada["Username"]; u != "" {
			return m.contas[u] != "" && m.contas[u] == entrada["Password"]
		}
		return m.chave != "" && entrada["Password"] == m.chave
	}
	if m.mudo {
		return "", nil
	}
	switch {
	case name == plutilPath:
		b, err := os.ReadFile(args[len(args)-1])
		if v := campos(string(b))["RecoveryKey"]; err == nil && v != "" {
			return v + "\n", nil
		}
		return "Could not extract value", errors.New("exit status 1")
	case args[0] == "status":
		switch {
		case m.on:
			return "FileVault is On.\nEncryption in progress: Percent completed = 7\n", nil
		case m.adiado != "":
			return "FileVault is Off.\nDeferred enablement appears to be active for user 'ana.souza'.\n", nil
		}
		return "FileVault is Off.\n", nil
	case args[0] == "disable":
		if m.on {
			m.t.Fatal("desligou o FileVault")
		}
		m.adiado = ""
		return "FileVault is already Off.\n", errors.New("exit status 1")
	case args[0] == "enable" && args[1] == "-defer":
		if m.on {
			m.t.Fatal("pediu para ligar o que já está ligado")
		}
		m.adiado = args[2]
		return "", nil
	case args[0] == "validaterecovery":
		if autentica() {
			return "true\n", nil
		}
		return "false\n", errors.New("exit status 11")
	case args[0] == "enable" || args[0] == "changerecovery":
		if out == "" || !strings.HasSuffix(linha, " enable -inputplist -outputplist") && !strings.HasSuffix(linha, " changerecovery -personal -inputplist -outputplist") {
			m.t.Fatalf("a chave não vai para um arquivo, ou o pedido é outro: %s", linha)
		}
		if err := os.WriteFile(out, nil, 0o600); err != nil {
			m.t.Fatal(err)
		}
		if !autentica() {
			return "Error: User could not be authenticated.", errors.New("exit status 11")
		}
		m.on = true
		m.escreve(out)
		if m.morre {
			return "", errors.New("signal: killed")
		}
		return "", nil
	}
	m.t.Fatalf("comando inesperado: %s", linha)
	return "", nil
}

// liga monta o agente, como ao iniciar: o que estava no disco vale.
func (m *mac) liga() *Keeper {
	k := New(m.dados)
	k.Exec, k.Machine, k.BoxKeyID = m.exec, "mac-ana", machinebox.KeyID(m.caixaPub)
	k.Open = func(p string, s []byte) ([]byte, error) { return machinebox.Open(m.caixaPriv, p, s) }
	k.Owners = func(context.Context) ([]string, bool) {
		if m.semDonos {
			return nil, false
		}
		var l []string
		for c := range m.contas {
			l = append(l, c)
		}
		slices.Sort(l)
		return l, true
	}
	k.Users = func(context.Context) ([]protocol.LoggedUser, error) {
		if m.naTela == "" || m.erroUsuario != nil {
			return nil, m.erroUsuario
		}
		return []protocol.LoggedUser{{Account: m.naTela, Session: protocol.SessionConsole, Active: true}, {Account: "rui.lima", Session: protocol.SessionConsole}, {Account: "de.fora", Session: protocol.SessionSSH, Active: true}}, nil
	}
	k.Tell = func(context.Context, string, string) (string, error) { m.recados++; return "", nil }
	k.Send = func(_ context.Context, d protocol.DiskKey) error {
		if m.fora {
			return errors.New("sem resposta")
		}
		m.chegou = append(m.chegou, d)
		return nil
	}
	k.Now = func() time.Time { m.agora = m.agora.Add(time.Millisecond); return m.agora }
	k.Warn = func(msg string, a ...any) { fmt.Fprintln(&m.avisos, append([]any{msg}, a...)...) }
	k.Changed = func() { m.mudou++ }
	return k
}

func (m *mac) escrow() string { return base64.StdEncoding.EncodeToString(m.guardaPub) }

func (m *mac) fecha(purpose, v string) string {
	b, err := machinebox.Seal(m.caixaPub, purpose, []byte(v))
	if err != nil {
		m.t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func (m *mac) comChave(acao, chave string) jobs.FileVaultParams {
	p := jobs.FileVaultParams{Action: acao, Key: m.fecha(diskkey.PurposeMachine, chave), Guard: 3, BoxKey: machinebox.KeyID(m.caixaPub)}
	if acao == jobs.FileVaultRotate {
		p.Escrow = m.escrow()
	}
	return p
}

func (m *mac) comConta(acao, senha string) jobs.FileVaultParams {
	return jobs.FileVaultParams{Action: acao, Escrow: m.escrow(), Account: "suporte", Password: m.fecha(adminpw.PurposeMachine, senha), BoxKey: machinebox.KeyID(m.caixaPub)}
}

// guardada: a última chave que chegou, aberta como o servidor abriria.
func (m *mac) guardada() string {
	m.t.Helper()
	if len(m.chegou) == 0 {
		return ""
	}
	d := m.chegou[len(m.chegou)-1]
	if err := jobs.CheckDiskKey(d); err != nil || d.KeyID != machinebox.KeyID(m.guardaPub) {
		m.t.Errorf("a entrega: %+v %v", d, err)
	}
	b, _ := base64.StdEncoding.DecodeString(d.Sealed)
	key, err := diskkey.Open(m.guardaPriv, "mac-ana", b)
	if err != nil {
		m.t.Fatal(err)
	}
	return key
}

// limpo: nada de chave legível no disco, nos avisos nem no estado.
func (m *mac) limpo(k *Keeper) {
	m.t.Helper()
	_ = filepath.WalkDir(m.dados, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			for _, s := range m.segredos {
				if strings.Contains(string(b), s) {
					m.t.Errorf("segredo legível em %s", filepath.Base(p))
				}
			}
		}
		return nil
	})
	for _, s := range m.segredos {
		if strings.Contains(m.avisos.String(), s) || strings.Contains(fmt.Sprintf("%+v", k.Report()), s) {
			m.t.Error("segredo nos avisos ou no estado")
		}
	}
}

func TestAPessoaLiga(t *testing.T) {
	m := novo(t)
	k := m.liga()
	d, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()})
	if err != nil || d != "o macOS vai perguntar a ana.souza quando entrar de novo na conta" || m.recados != 1 {
		t.Fatalf("%q %v; recados %d", d, err, m.recados)
	}
	if c := m.comandos[len(m.comandos)-1]; !strings.HasSuffix(c, "ligado.plist -forceatlogin 9999 -dontaskatlogout -user ana.souza") {
		t.Errorf("pediu: %s", c)
	}
	if r := k.Report(); r == nil || r.JobID != 7 || r.Waiting != protocol.FileVaultLogin || r.Unsent || r.Problem != "" {
		t.Errorf("estado: %+v", r)
	}
	k.Tick(t.Context())
	if len(m.chegou) != 0 {
		t.Error("entregou uma chave que não existe")
	}
	// O Mac reinicia, a pessoa entra e liga; o servidor está fora por um tempo.
	k = m.liga()
	m.fora = true
	m.aPessoaLiga()
	k.Tick(t.Context())
	m.limpo(k)
	if r := k.Report(); r == nil || !r.Unsent || r.Waiting != "" {
		t.Errorf("esperando o servidor: %+v", r)
	}
	k = m.liga() // e reinicia de novo, antes de entregar
	m.fora = false
	k.Tick(t.Context())
	if m.guardada() != m.chave || len(m.chegou) != 1 || m.chegou[0].JobID != 7 || k.Report() != nil {
		t.Errorf("entrega: %d chaves, estado %+v", len(m.chegou), k.Report())
	}
	k.Tick(t.Context())
	if len(m.chegou) != 1 {
		t.Error("entregou duas vezes")
	}
	m.limpo(k)
}

func TestExigirEQuemEntrarPrimeiro(t *testing.T) {
	m := novo(t)
	m.naTela = ""
	d, err := m.liga().Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow(), Force: 3})
	if c := m.comandos[len(m.comandos)-1]; err != nil || m.recados != 0 || !strings.Contains(d, "quem entrar primeiro") || !strings.HasSuffix(c, "-forceatlogin 3 -dontaskatlogout") {
		t.Errorf("%q %v; pediu %s", d, err, c)
	}
}

// Com a conta de suporte, tudo se faz a distância.
func TestComAContaDeSuporte(t *testing.T) {
	m := novo(t)
	k := m.liga()
	d, err := k.Do(t.Context(), 7, m.comConta(jobs.FileVaultOn, m.contas["suporte"]))
	if err != nil || d != "FileVault ligado; a guarda recebeu a chave" || !m.on || m.guardada() != m.chave || k.Report() != nil {
		t.Fatalf("ligar: %q %v; estado %+v", d, err, k.Report())
	}
	antes := m.chave
	if d, err = k.Do(t.Context(), 8, m.comConta(jobs.FileVaultKeep, m.contas["suporte"])); err != nil || d != "chave nova feita; a guarda recebeu a chave" || m.chave == antes || m.guardada() != m.chave {
		t.Errorf("guardar: %q %v", d, err)
	}
	if d, err = k.Do(t.Context(), 9, m.comChave(jobs.FileVaultCheck, m.chave)); err != nil || d != "a chave guardada abre este disco" {
		t.Errorf("conferir: %q %v", d, err)
	}
	velha := m.chave
	m.fora = true
	if d, err = k.Do(t.Context(), 10, m.comChave(jobs.FileVaultRotate, velha)); err != nil || d != "chave trocada; a chave vai para a guarda no próximo contato com o servidor" || m.chave == velha {
		t.Errorf("trocar: %q %v", d, err)
	}
	if r := k.Report(); r == nil || !r.Unsent {
		t.Errorf("esperando o servidor: %+v", r)
	}
	m.fora = false
	k.Tick(t.Context())
	if m.guardada() != m.chave || k.Report() != nil {
		t.Errorf("a trocada não chegou: %+v", k.Report())
	}
	for _, acao := range []string{jobs.FileVaultCheck, jobs.FileVaultRotate} { // a guarda ficou para trás
		atual := m.chave
		if _, err := k.Do(t.Context(), 11, m.comChave(acao, velha)); !errors.Is(err, jobs.ErrRefused) || !errors.Is(err, jobs.ErrStaleDiskKey) || m.chave != atual {
			t.Errorf("%s com a chave velha: %v", acao, err)
		}
		if k.Report() != nil || m.liga().Report() != nil {
			t.Errorf("%s recusado, e ficou um pedido: %+v", acao, k.Report())
		}
	}
	m.mudo = true
	if d, err := k.Do(t.Context(), 12, m.comChave(jobs.FileVaultCheck, m.chave)); err == nil || d != "" {
		t.Errorf("o macOS não disse nada, e a resposta foi %q", d)
	}
	if err := k.valid(t.Context(), m.chave); err == nil || errors.Is(err, jobs.ErrStaleDiskKey) {
		t.Errorf("sem resposta, a chave não é boa nem velha: %v", err)
	}
	m.limpo(k)
}

// A senha não vale mais: nada muda, e o pedido que já esperava continua esperando.
func TestSenhaQueNaoVale(t *testing.T) {
	m := novo(t)
	k := m.liga()
	if _, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}); err != nil {
		t.Fatal(err)
	}
	if d, err := k.Do(t.Context(), 8, m.comConta(jobs.FileVaultOn, "outra senha")); err == nil || errors.Is(err, jobs.ErrRefused) || d != "" || m.on {
		t.Errorf("%q %v", d, err)
	}
	if r := m.liga().Report(); r == nil || r.JobID != 7 || r.Waiting != protocol.FileVaultLogin {
		t.Errorf("o pedido de antes se perdeu: %+v", r)
	}
	if l, _ := filepath.Glob(filepath.Join(Dir(m.dados), "*.plist*")); len(l) > 0 {
		t.Errorf("sobrou %q", l)
	}
}

// O agente para logo depois de o macOS fazer a chave: ela não se perde.
func TestParaNoMeio(t *testing.T) {
	m := novo(t)
	m.morre = true
	d, err := m.liga().Do(t.Context(), 7, m.comConta(jobs.FileVaultOn, m.contas["suporte"]))
	if err != nil || m.guardada() != m.chave {
		t.Errorf("o comando caiu, com a chave escrita: %q %v", d, err)
	}
	// Agora para antes mesmo de olhar o arquivo.
	m.escreve(filepath.Join(Dir(m.dados), freshFile+partial))
	k := New(m.dados)
	if err := k.save(&order{JobID: 9, Escrow: m.guardaPub, Since: m.agora}); err != nil {
		t.Fatal(err)
	}
	k = m.liga()
	k.Tick(t.Context())
	if m.guardada() != m.chave || m.chegou[len(m.chegou)-1].JobID != 9 {
		t.Error("a chave do arquivo que ficou não chegou")
	}
	// E, sem o pedido no disco, o próximo a leva para a guarda dele, antes de fazer outra.
	m.escreve(filepath.Join(Dir(m.dados), deferredFile))
	esquecida, chegaram := m.chave, len(m.chegou)
	k = m.liga()
	k.Tick(t.Context())
	if k.Report() == nil || !k.Report().Unsent || len(m.chegou) != chegaram {
		t.Errorf("sem a guarda, a chave espera: %+v", k.Report())
	}
	if _, err := k.Do(t.Context(), 12, m.comChave(jobs.FileVaultRotate, esquecida)); err != nil || len(m.chegou) != chegaram+2 {
		t.Errorf("%v; chegaram %d", err, len(m.chegou)-chegaram)
	}
	b, _ := base64.StdEncoding.DecodeString(m.chegou[chegaram].Sealed)
	if got, err := diskkey.Open(m.guardaPriv, "mac-ana", b); err != nil || got != esquecida || m.guardada() != m.chave {
		t.Errorf("a esquecida: %v", err)
	}
	m.limpo(k)
}

func TestNoTerminal(t *testing.T) {
	m := novo(t)
	m.on = true
	m.nova()
	roda := func(erro error, escreve bool) error {
		return terminal(t.Context(), m.dados, func(_ context.Context, out, name string, args ...string) error {
			if name != fdesetupPath || strings.Join(args, " ") != "changerecovery -personal -outputplist" {
				t.Errorf("rodou %s %q", name, args)
			}
			if err := os.WriteFile(out, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if escreve {
				m.escreve(out)
			}
			return erro
		})
	}
	if err := roda(nil, true); !errors.Is(err, ErrNoOrder) {
		t.Errorf("sem o pedido do painel, a chave ficaria sem guarda: %v", err)
	}
	k := m.liga()
	d, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultKeep, Escrow: m.escrow()})
	if err != nil || !strings.Contains(d, "sudo patchd-agent filevault") || k.Report().Waiting != protocol.FileVaultTerminal {
		t.Fatalf("%q %v %+v", d, err, k.Report())
	}
	errou := errors.New("exit status 11")
	if err := roda(errou, false); !errors.Is(err, errou) {
		t.Errorf("senha errada: %v", err)
	}
	if l, _ := filepath.Glob(filepath.Join(Dir(m.dados), "nova*")); len(l) > 0 {
		t.Errorf("senha errada, e sobrou %q", l)
	}
	if err := roda(nil, true); err != nil {
		t.Fatal(err)
	}
	if err := roda(nil, true); !errors.Is(err, ErrOnTheWay) {
		t.Errorf("a chave que o serviço ainda não recolheu se perderia: %v", err)
	}
	k.Tick(t.Context())
	if m.guardada() != m.chave || k.Report() != nil {
		t.Errorf("a chave do Terminal não chegou: %+v", k.Report())
	}
	m.limpo(k)
}

func TestDesfazerOPedido(t *testing.T) {
	m := novo(t)
	k := m.liga()
	desfaz := func() (string, error) {
		return k.Do(t.Context(), 8, jobs.FileVaultParams{Action: jobs.FileVaultCancel})
	}
	if _, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}); err != nil {
		t.Fatal(err)
	}
	if d, err := desfaz(); err != nil || d != "pedido desfeito" || m.adiado != "" || k.Report() != nil {
		t.Errorf("%q %v %+v", d, err, k.Report())
	}
	m.on = true // já ligado: desfazer nunca o desliga
	if _, err := desfaz(); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("ligado, sem pedido: %v", err)
	}
	if _, err := k.Do(t.Context(), 9, jobs.FileVaultParams{Action: jobs.FileVaultKeep, Escrow: m.escrow()}); err != nil {
		t.Fatal(err)
	}
	if d, err := desfaz(); err != nil || !strings.Contains(d, "continua ligado") || k.Report() != nil || !m.on {
		t.Errorf("ligado, esperando o Terminal: %q %v", d, err)
	}
}

func TestRecusas(t *testing.T) {
	ligar := func(m *mac) jobs.FileVaultParams {
		return jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}
	}
	for nome, c := range map[string]struct {
		prepara func(m *mac)
		pedido  func(m *mac) jobs.FileVaultParams
		diz     string
	}{
		"parâmetros": {nil, func(*mac) jobs.FileVaultParams { return jobs.FileVaultParams{Action: "desligar"} }, "ação desconhecida"},
		"já ligado":  {func(m *mac) { m.on = true }, ligar, "já está ligado"},
		"desligado: guardar": {nil, func(m *mac) jobs.FileVaultParams {
			return jobs.FileVaultParams{Action: jobs.FileVaultKeep, Escrow: m.escrow()}
		}, "está desligado"},
		"desligado: trocar": {nil, func(m *mac) jobs.FileVaultParams {
			return m.comChave(jobs.FileVaultRotate, "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF")
		}, "está desligado"},
		"ninguém abre o disco": {func(m *mac) { m.contas = nil }, ligar, "nenhuma conta deste Mac tem o token"},
		"não leu quem abre":    {func(m *mac) { m.semDonos = true }, ligar, "não deu para ver quais contas"},
		"não leu quem está":    {func(m *mac) { m.erroUsuario = errors.New("x") }, ligar, "não deu para ver quem está"},
		"quem está não abre":   {func(m *mac) { m.naTela = "bia.reis" }, ligar, "(bia.reis) não abre o disco dele; quem abre: ana.souza, suporte"},
		"não é uma chave":      {func(m *mac) { m.on = true }, func(m *mac) jobs.FileVaultParams { return m.comChave(jobs.FileVaultCheck, "x") }, "não tem o formato"},
		"fechado para outra caixa": {func(m *mac) { m.on = true }, func(m *mac) jobs.FileVaultParams {
			p := m.comChave(jobs.FileVaultCheck, "x")
			p.BoxKey = "000000000000"
			return p
		}, "outra chave deste computador"},
		"envelope de outra coisa": {func(m *mac) { m.on = true }, func(m *mac) jobs.FileVaultParams {
			p := m.comChave(jobs.FileVaultCheck, "x")
			p.Key = m.fecha(adminpw.PurposeMachine, "x")
			return p
		}, "não abre neste computador"},
	} {
		m := novo(t)
		if c.prepara != nil {
			c.prepara(m)
		}
		k := m.liga()
		d, err := k.Do(t.Context(), 7, c.pedido(m))
		if !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.diz) || d != "" || k.Report() != nil || m.adiado != "" || len(m.chegou) > 0 {
			t.Errorf("%s: %q %v; estado %+v", nome, d, err, k.Report())
		}
	}
}

// O que dá errado depois do pedido aparece no estado.
func TestProblemas(t *testing.T) {
	for nome, c := range map[string]struct {
		acontece func(m *mac)
		diz      string
	}{
		"ligado por outro caminho": {func(m *mac) { m.on, m.adiado = true, "" }, "ligado por outro caminho"},
		"alguém desfez no Mac":     {func(m *mac) { m.adiado = "" }, "alguém o desfez"},
		"arquivo que não se lê": {func(m *mac) {
			_ = os.WriteFile(m.adiado, []byte("lixo"), 0o600)
			_ = os.Chtimes(m.adiado, m.agora, m.agora)
			m.on, m.adiado = true, ""
		}, "não entende"},
	} {
		m := novo(t)
		k := m.liga()
		if _, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}); err != nil {
			t.Fatal(err)
		}
		c.acontece(m)
		for range 3 {
			k.Tick(t.Context())
		}
		if r := k.Report(); r.Problem != "" || r.Unsent != (nome == "arquivo que não se lê") {
			t.Errorf("%s: reclamou cedo: %+v", nome, r)
		}
		mudou := m.mudou
		m.agora = m.agora.Add(settle + time.Minute)
		k.Tick(t.Context())
		m.agora = m.agora.Add(settle + time.Minute)
		k.Tick(t.Context())
		if r := m.liga().Report(); r == nil || !strings.Contains(r.Problem, c.diz) || m.mudou != mudou+1 {
			t.Errorf("%s: %+v; avisou %d vezes", nome, r, m.mudou-mudou)
		}
	}
}

// Sem servidor, a entrega espera cada vez mais, até 10 minutos; a chave nova que o Terminal fez não some se o serviço a pega antes.
func TestInsistirNaEntrega(t *testing.T) {
	m := novo(t)
	k := m.liga()
	tentou := 0
	k.Send = func(_ context.Context, d protocol.DiskKey) error {
		if tentou++; m.fora {
			return errors.New("sem resposta")
		}
		m.chegou = append(m.chegou, d)
		return nil
	}
	if _, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}); err != nil {
		t.Fatal(err)
	}
	m.aPessoaLiga()
	m.fora = true
	var quando []int
	for i := range 45 {
		antes := tentou
		k.Tick(t.Context())
		if tentou > antes {
			quando = append(quando, i)
		}
		m.agora = m.agora.Add(Every)
	}
	if fmt.Sprint(quando) != "[0 1 3 7 15 25 35]" {
		t.Errorf("tentou nos minutos %v", quando)
	}
	m.fora = false
	for range 11 {
		k.Tick(t.Context())
		m.agora = m.agora.Add(Every)
	}
	if m.guardada() != m.chave || k.Report() != nil {
		t.Errorf("não entregou: %+v", k.Report())
	}
	if k.wait != 0 || !k.next.IsZero() {
		t.Errorf("entregou, e a próxima chave ainda esperaria %s", k.wait)
	}

	if _, err := k.Do(t.Context(), 8, jobs.FileVaultParams{Action: jobs.FileVaultKeep, Escrow: m.escrow()}); err != nil {
		t.Fatal(err)
	}
	if err := terminal(t.Context(), m.dados, func(_ context.Context, out, _ string, _ ...string) error {
		m.escreve(out)
		k.Tick(t.Context())
		return nil
	}); err != nil || m.guardada() != m.chave {
		t.Errorf("o serviço recolheu a chave antes de o comando terminar: %v", err)
	}
}

// Um arquivo com algo dentro que o agente não entende pode ser uma chave: nenhum pedido novo escreve por cima dele.
func TestNaoEscrevePorCima(t *testing.T) {
	m := novo(t)
	m.on = true
	m.nova()
	k := m.liga()
	arq := filepath.Join(Dir(m.dados), freshFile)
	if err := os.MkdirAll(Dir(m.dados), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arq, []byte("lixo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d, err := k.Do(t.Context(), 7, m.comChave(jobs.FileVaultRotate, m.chave)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "ainda não foi fechada") || d != "" {
		t.Errorf("%q %v", d, err)
	}
	if b, _ := os.ReadFile(arq); string(b) != "lixo" || m.n != 1 {
		t.Errorf("no arquivo %q; %d chaves feitas", b, m.n)
	}
}

// O macOS não aceita o pedido: vale o que valia antes.
func TestOMacOSNaoAceitaOPedido(t *testing.T) {
	m := novo(t)
	k := m.liga()
	k.Exec = func(ctx context.Context, stdin, out, name string, args ...string) (string, error) {
		if args[0] == "enable" {
			return "Error: not permitted", errors.New("exit status 1")
		}
		return m.exec(ctx, stdin, out, name, args...)
	}
	if d, err := k.Do(t.Context(), 7, jobs.FileVaultParams{Action: jobs.FileVaultOn, Escrow: m.escrow()}); err == nil || errors.Is(err, jobs.ErrRefused) || d != "" || !strings.Contains(err.Error(), "not permitted") || m.recados != 0 {
		t.Errorf("%q %v", d, err)
	}
	if k.Report() != nil || m.liga().Report() != nil {
		t.Errorf("ficou um pedido que o macOS não tem: %+v", k.Report())
	}
}
