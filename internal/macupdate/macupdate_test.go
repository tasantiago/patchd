package macupdate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A lista de um Mac de verdade (macOS 26.7.3, Apple Silicon), em 23/12/2026.
const listaReal = `Software Update Tool

Finding available software
Software Update found the following new or updated software:
* Label: Safari27.3.1TahoeAuto-27.3.1
	Title: Safari, Version: 27.3.1, Size: 254666KiB, Recommended: YES, 
* Label: macOS Tahoe 26.7.5-25G450
	Title: macOS Tahoe 26.7.5, Version: 26.7.5, Size: 2940709KiB, Recommended: YES, Action: restart, 
* Label: macOS 27.3.1-26C91
	Title: macOS 27.3.1, Version: 27.3.1, Size: 11490590KiB, Recommended: YES, Action: restart, 
`

const (
	safari = "Safari27.3.1TahoeAuto-27.3.1"
	tahoe  = "macOS Tahoe 26.7.5-25G450"
	golden = "macOS 27.3.1-26C91"
)

// O que o softwareupdate escreveu quando não conseguiu preparar a atualização, no mesmo Mac.
const falhaReal = `Failed to download & prepare update: Error Domain=SUMacControllerError Code=7723 "[SUMacControllerErrorPreflightPersonalizeFailed=7723] Failed to perform PreflightPersonalize operation: [MobileSoftwareUpdateErrorDomain(MSU):1256]" UserInfo={NSUnderlyingError=0x9f10864c0 {Error Domain=MobileSoftwareUpdateErrorDomain Code=1256 "Failed to find SFR recovery volume" UserInfo={NSDebugDescription=Failed to find SFR recovery volume}}, SUMacControllerErrorIndicationsMask=0, NSDebugDescription=[SUMacControllerErrorPreflightPersonalizeFailed=7723] Failed to perform PreflightPersonalize operation: [MobileSoftwareUpdateErrorDomain(MSU):1256], NSLocalizedDescription=Failed to personalize the software update. Please try again.}`

// mac é um Mac de mentira: responde aos comandos com o que um Mac de verdade respondeu.
type mac struct {
	versao   string
	arm      string // "1", "0", ou "" (o sysctl não conhece a chave: Intel antigo)
	bateria  string
	gateway  string
	donos    string
	semDonos bool // o dscl não respondeu
	mdm      string
	leuMDM   int
	trava    string // o que o system_profiler diz do aparelho; "": não respondeu
	leuTrava int
	tcc      error // o que o macOS responde ao abrir o arquivo guardado
	livre    int64
	usuarios []protocol.LoggedUser
	reuniao  bool // um programa pede para a tela não apagar
	boot     time.Time
	agora    time.Time
	desperta []string          // os despertares marcados
	falhas   map[string]error  // o que o softwareupdate responde a "--download" e "--install"
	pedidos  []string          // os argumentos do softwareupdate, menos o --list
	entradas []string          // o que ele recebeu pela entrada
	senhas   map[string]string // a senha que vale em cada conta
	mudou    int
	semUsers error
}

func (m *mac) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name == "/usr/bin/pmset" && args[0] == "schedule" {
		m.desperta = append(m.desperta, strings.Join(args[1:], " "))
		return nil, nil
	}
	switch name + " " + strings.Join(args, " ") {
	case "/usr/bin/sw_vers -productVersion":
		return []byte(m.versao + "\n"), nil
	case "/usr/sbin/softwareupdate --list":
		return []byte(listaReal), nil
	case "/usr/sbin/sysctl -n hw.optional.arm64":
		if m.arm == "" {
			return nil, errors.New("/usr/sbin/sysctl: exit status 1 (stderr: sysctl: unknown oid 'hw.optional.arm64')")
		}
		return []byte(m.arm + "\n"), nil
	case "/usr/bin/pmset -g batt":
		return []byte(m.bateria), nil
	case "/usr/bin/pmset -g assertions":
		n := 0
		if m.reuniao {
			n = 1
		}
		return fmt.Appendf(nil, "2026-12-23 14:00:00 +0000 \nAssertion status system-wide:\n   BackgroundTask                 0\n   UserIsActive                   1\n   PreventUserIdleDisplaySleep    %d\n   PreventUserIdleSystemSleep     1\nListed by owning process:\n", n), nil
	case "/sbin/route -n get default":
		return []byte("   route to: default\ndestination: default\n    gateway: " + m.gateway + "\n  interface: en0\n"), nil
	case "/usr/bin/dscl . -list /Users AuthenticationAuthority":
		if m.semDonos {
			return []byte(m.donos), errors.New("exit status 1")
		}
		return []byte(m.donos), nil
	case "/usr/bin/profiles status -type enrollment":
		if m.leuMDM++; m.mdm == "" {
			return nil, errors.New("exit status 1")
		}
		return []byte(m.mdm), nil
	case "/usr/sbin/system_profiler SPHardwareDataType -json":
		if m.leuTrava++; m.trava == "" {
			return nil, errors.New("exit status 1")
		}
		return []byte(m.trava), nil
	}
	return nil, fmt.Errorf("comando fora do combinado: %s %v", name, args)
}

const (
	naTomada  = "Now drawing from 'AC Power'\n -InternalBattery-0 (id=22413411)\t87%; charging; 0:41 remaining present: true\n"
	naBateria = "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=22413411)\t63%; discharging; 4:10 remaining present: true\n"
	deMesa    = "Now drawing from 'AC Power'\n"
)

func novo(t *testing.T, m *mac) *Keeper {
	t.Helper()
	k := New(t.TempDir())
	m.ligar(t, k)
	return k
}

func (m *mac) ligar(t *testing.T, k *Keeper) {
	t.Helper()
	if m.agora.IsZero() {
		m.agora = time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	}
	if m.versao == "" {
		m.versao, m.bateria, m.gateway, m.livre = "26.7.3", naTomada, "192.0.2.1", 200*gib
		m.donos = "_spotlight\nana.souza     ;ShadowHash;HASHLIST:<SALTED-SHA512-PBKDF2> ;SecureToken; ;Kerberosv5;;ana.souza@LKDC:SHA1.00;\nsuporte       ;ShadowHash;HASHLIST:<SALTED-SHA512-PBKDF2>\n"
		m.boot = m.agora.Add(-72 * time.Hour)
	}
	k.Run = m
	k.Now = func() time.Time { return m.agora }
	k.Users = func(context.Context) ([]protocol.LoggedUser, error) { return m.usuarios, m.semUsers }
	k.Boot = func(context.Context) (time.Time, error) { return m.boot, nil }
	k.Free = func() (int64, error) { return m.livre, nil }
	k.Changed = func() { m.mudou++ }
	k.Log = func(msg string, args ...any) { t.Log(append([]any{msg}, args...)...) }
	k.OpenTCC = func() error { return m.tcc }
	k.BoxKeyID = caixa
	k.Open = func(sealed []byte) ([]byte, error) {
		if s, ok := strings.CutPrefix(string(sealed), "fechada:"); ok {
			return []byte(s), nil
		}
		return nil, errors.New("o envelope é de outra caixa")
	}
	k.Valid = func(_ context.Context, account, pw string) error {
		if m.senhas[account] != pw {
			return errors.New("o macOS recusou a senha")
		}
		return nil
	}
	k.Tool = func(_ context.Context, stdin string, line func(string), args ...string) error {
		m.pedidos, m.entradas = append(m.pedidos, strings.Join(args, " ")), append(m.entradas, stdin)
		if stdin == "" {
			line("Password: Software Update Tool")
		}
		line("Downloading: 45.10%")
		if err := m.falhas[args[0]]; err != nil {
			line(err.Error())
			return errors.New("exit status 1")
		}
		line("Downloading: 100.00%")
		return nil
	}
}

const caixa = "0123456789ab"

func fechada(pw string) string { return base64.StdEncoding.EncodeToString([]byte("fechada:" + pw)) }

func (m *mac) anda(k *Keeper, d time.Duration) *protocol.MacUpdate {
	m.agora = m.agora.Add(d)
	k.Step(context.Background())
	return k.Report()
}

func pedido(labels ...string) jobs.MacUpdateParams {
	var p jobs.MacUpdateParams
	for _, l := range labels {
		p.Updates = append(p.Updates, jobs.MacUpdate{Label: l})
	}
	return p
}

func encomenda(t *testing.T, k *Keeper, id int64, p jobs.MacUpdateParams) string {
	t.Helper()
	detail, err := k.Do(context.Background(), id, p)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func confere(t *testing.T, r *protocol.MacUpdate, fase string, espera ...string) {
	t.Helper()
	if r == nil {
		t.Fatalf("sem encomenda; esperada a fase %s", fase)
	}
	if r.Phase != fase || !slices.Equal(r.Blockers, espera) {
		t.Fatalf("fase %q %v (%s), esperada %q %v", r.Phase, r.Blockers, r.Detail, fase, espera)
	}
}

func TestAppleSiliconVaiAteAPessoa(t *testing.T) {
	m := &mac{arm: "1", usuarios: []protocol.LoggedUser{{Account: "ana.souza", Active: true}}}
	k := novo(t, m)
	prazo := time.Date(2026, 12, 30, 21, 0, 0, 0, time.UTC)
	p := pedido(safari, tahoe)
	p.Deadline = &prazo
	alone := m0(m).Add(8 * time.Hour)
	p.AloneUntil = &alone // a TI deixou, mas no Apple Silicon ninguém instala sem um dono do volume
	if d := encomenda(t, k, 7, p); d != "encomenda aceita: instala sem reiniciar: Safari 27.3.1; cuida de macOS Tahoe 26.7.5 (3,0 GB); o andamento aparece na página do Mac" {
		t.Errorf("resposta: %q", d)
	}
	r := m.anda(k, time.Minute)
	confere(t, r, protocol.MacPerson)
	if !slices.Equal(m.pedidos, []string{"--install " + safari, "--download " + tahoe}) {
		t.Fatalf("comandos: %q", m.pedidos)
	}
	if !r.Downloaded || r.Version != "26.7.5" || r.Title != "macOS Tahoe 26.7.5" || r.Size != 2940709<<10 || r.Need <= 0 || r.Free != 200*gib || !r.Deadline.Equal(prazo) {
		t.Errorf("andamento: %+v", r)
	}
	// Os minutos passam: nada se repete, e o disco não é gravado à toa.
	antes := m.mudou
	for range 30 {
		confere(t, m.anda(k, time.Minute), protocol.MacPerson)
	}
	if len(m.pedidos) != 2 || m.mudou != antes {
		t.Errorf("repetiu: %q, avisos %d → %d", m.pedidos, antes, m.mudou)
	}
	// A pessoa atualizou pelos Ajustes.
	m.versao = "26.7.5"
	confere(t, m.anda(k, 11*time.Minute), protocol.MacInstalled)
	if m.anda(k, 49*time.Hour); k.Report() != nil {
		t.Error("a encomenda atendida ficou depois de dois dias")
	}
}

func m0(m *mac) time.Time {
	if m.agora.IsZero() {
		return time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	}
	return m.agora
}

// Baixar antes é só um adianto: a falha real do softwareupdate não segura a vez da pessoa, e ele tenta de novo.
func TestDownloadQueFalhaNaoSeguraAPessoa(t *testing.T) {
	for _, arm := range []string{"1", "0", ""} {
		m := &mac{arm: arm, falhas: map[string]error{"--download": errors.New(falhaReal)}}
		k := novo(t, m)
		encomenda(t, k, 1, pedido(tahoe))
		r := m.anda(k, time.Minute)
		confere(t, r, protocol.MacPerson)
		if r.Downloaded || r.Detail != "baixar macOS Tahoe 26.7.5: o macOS respondeu: Failed to personalize the software update. Please try again." {
			t.Errorf("arm=%q: %+v", arm, r)
		}
		m.anda(k, 30*time.Minute)
		if len(m.pedidos) != 1 {
			t.Fatalf("tentou antes da hora: %q", m.pedidos)
		}
		m.falhas = nil
		r = m.anda(k, 31*time.Minute)
		confere(t, r, protocol.MacPerson)
		if !r.Downloaded || r.Detail != "" || len(m.pedidos) != 2 {
			t.Errorf("arm=%q, na segunda: %+v %q", arm, r, m.pedidos)
		}
	}
}

func TestEsperaATomadaOEspacoEARede(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	m.bateria, m.gateway, m.livre = naBateria, "172.20.10.1", 8*gib
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockBattery, protocol.MacBlockSpace, protocol.MacBlockHotspot)
	m.bateria, m.gateway = naTomada, "192.0.2.1"
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockSpace)
	if len(m.pedidos) != 0 {
		t.Fatalf("baixou sem condição: %q", m.pedidos)
	}
	// Um dia assim: a pessoa é avisada mesmo sem o download, com o que ela precisa resolver.
	r := m.anda(k, 24*time.Hour)
	confere(t, r, protocol.MacPerson, protocol.MacBlockSpace)
	if r.Downloaded || r.Free != 8*gib || r.Need != 15*gib {
		t.Errorf("%+v", r)
	}
	m.livre = 200 * gib
	r = m.anda(k, 11*time.Minute)
	confere(t, r, protocol.MacPerson)
	if !r.Downloaded {
		t.Errorf("com espaço, não baixou: %+v %q", r, m.pedidos)
	}
}

func TestIntelInstalaSozinhoSemNinguem(t *testing.T) {
	m := &mac{arm: "0"}
	k := novo(t, m)
	p := pedido(tahoe)
	ate := m.agora.Add(6 * time.Hour)
	p.AloneUntil = &ate
	encomenda(t, k, 1, p)
	m.usuarios = []protocol.LoggedUser{{Account: "ana.souza"}} // a sessão está aberta, com a tela bloqueada
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockInUse)
	m.usuarios, m.semUsers = nil, errors.New("o who falhou")
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockInUse) // sem saber, não reinicia
	m.semUsers, m.bateria = nil, naBateria
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockBattery)
	if !slices.Equal(m.pedidos, []string{"--download " + tahoe}) {
		t.Fatalf("comandos: %q", m.pedidos)
	}
	m.bateria = deMesa
	confere(t, m.anda(k, time.Minute), protocol.MacInstalling)
	if m.pedidos[1] != "--install "+tahoe+" --restart" {
		t.Fatalf("comandos: %q", m.pedidos)
	}
	// Uma encomenda nova não atropela a instalação.
	if _, err := k.Do(context.Background(), 2, p); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("no meio da instalação: %v", err)
	}
	// O Mac reiniciou: o agente volta com o que está no disco.
	volta := New(k.dir)
	m.boot, m.versao = m.agora.Add(25*time.Minute), "26.7.5"
	m.ligar(t, volta)
	confere(t, m.anda(volta, 30*time.Minute), protocol.MacInstalled)
}

const senhaDoSuporte = "abCD-2efg-HJ3k-mnpq"

// siliconComSuporte: um Mac com Apple Silicon em que a conta de suporte abre o disco, e a encomenda que a leva.
func siliconComSuporte(t *testing.T) (*mac, *Keeper, jobs.MacUpdateParams) {
	t.Helper()
	m := &mac{arm: "1", senhas: map[string]string{"suporte": senhaDoSuporte}}
	k := novo(t, m)
	m.donos = "ana.souza ;ShadowHash; ;SecureToken;\nsuporte ;ShadowHash; ;SecureToken;\n"
	p := pedido(tahoe)
	ate := m.agora.Add(6 * time.Hour)
	p.AloneUntil = &ate
	p.MacAuthority = jobs.MacAuthority{Account: "suporte", Password: fechada(senhaDoSuporte), BoxKey: caixa}
	return m, k, p
}

// noDisco: o que a encomenda guarda da conta.
func noDisco(t *testing.T, k *Keeper) string {
	t.Helper()
	b, err := os.ReadFile(k.path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), senhaDoSuporte) {
		t.Errorf("a senha está aberta no disco: %s", b)
	}
	var o order
	if err := json.Unmarshal(b, &o); err != nil || (o.Account == "") != (o.Password == "") {
		t.Fatalf("%v %s", err, b)
	}
	return o.Account
}

// No Apple Silicon, a conta de suporte de que o patchd cuida autoriza: a senha vai pela entrada, nunca nos argumentos, e só quando
// ninguém está usando.
func TestSiliconComAContaDeSuporte(t *testing.T) {
	m, k, p := siliconComSuporte(t)
	if d := encomenda(t, k, 1, p); !strings.HasSuffix(d, "; o andamento aparece na página do Mac; instala e reinicia com a conta suporte, quando ninguém estiver com a sessão aberta") {
		t.Errorf("resposta: %q", d)
	}
	m.usuarios = []protocol.LoggedUser{{Account: "ana.souza", Active: true}}
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockInUse)
	if !slices.Equal(m.pedidos, []string{"--download " + tahoe}) || noDisco(t, k) != "suporte" {
		t.Fatalf("comandos: %q", m.pedidos)
	}
	// A senha foi trocada enquanto ele esperava: a encomenda segue com a nova. A de outra conta não a muda.
	m.senhas["suporte"] = "nova-senha"
	k.Renewed("suporte", fechada("nova-senha"))
	k.Renewed("outra", fechada("x"))
	m.usuarios = nil
	confere(t, m.anda(k, time.Minute), protocol.MacInstalling)
	if m.pedidos[1] != "--install "+tahoe+" --restart --user suporte --stdinpass" || m.entradas[1] != "nova-senha\n" || m.entradas[0] != "" {
		t.Fatalf("comandos: %q, entradas: %q", m.pedidos, m.entradas)
	}
	volta := New(k.dir)
	m.boot, m.versao = m.agora.Add(25*time.Minute), "26.7.5"
	m.ligar(t, volta)
	confere(t, m.anda(volta, 30*time.Minute), protocol.MacInstalled)
	if c := noDisco(t, volta); c != "" {
		t.Errorf("depois de instalada, a encomenda ainda guarda a conta %s", c)
	}
}

// A conta que não autoriza não atrapalha: é a vez da pessoa, e a resposta diz por quê.
func TestSiliconComContaQueNaoAutoriza(t *testing.T) {
	for nome, c := range map[string]struct {
		muda func(*mac, *Keeper, *jobs.MacUpdateParams)
		diz  string
	}{
		"fechada para outra caixa": {func(_ *mac, _ *Keeper, p *jobs.MacUpdateParams) { p.BoxKey = "ba9876543210" }, "a senha dela foi fechada para outra chave deste Mac"},
		"o envelope não abre": {func(_ *mac, _ *Keeper, p *jobs.MacUpdateParams) {
			p.Password = base64.StdEncoding.EncodeToString([]byte("de outra caixa"))
		}, "o envelope da senha não abre neste Mac"},
		"sem o token": {func(m *mac, _ *Keeper, _ *jobs.MacUpdateParams) {
			m.donos = "ana.souza ;SecureToken;\nsuporte ;ShadowHash;\n"
		}, "ela não tem o token seguro neste Mac"},
		"trocaram a senha":  {func(m *mac, _ *Keeper, _ *jobs.MacUpdateParams) { m.senhas["suporte"] = "outra" }, "a senha dela neste Mac não é a que está na guarda"},
		"o agente não sabe": {func(_ *mac, k *Keeper, _ *jobs.MacUpdateParams) { k.Open = nil }, "este agente não abre a senha dela"},
	} {
		m, k, p := siliconComSuporte(t)
		c.muda(m, k, &p)
		if d := encomenda(t, k, 1, p); !strings.HasSuffix(d, "; a conta suporte não autoriza: "+c.diz) || strings.Contains(d, senhaDoSuporte) {
			t.Errorf("%s: %q", nome, d)
		}
		if noDisco(t, k) != "" {
			t.Errorf("%s: guardou a conta que não serve", nome)
		}
		confere(t, m.anda(k, time.Minute), protocol.MacPerson)
		if !slices.Equal(m.pedidos, []string{"--download " + tahoe}) {
			t.Errorf("%s: %q", nome, m.pedidos)
		}
	}
	// Servia quando o pedido chegou, e na hora de instalar não serve mais.
	m, k, p := siliconComSuporte(t)
	encomenda(t, k, 1, p)
	m.senhas["suporte"] = "trocada à mão"
	r := m.anda(k, time.Minute)
	confere(t, r, protocol.MacPerson)
	if r.Detail != "a conta suporte não autoriza mais: a senha dela neste Mac não é a que está na guarda" || len(m.pedidos) != 1 || noDisco(t, k) != "" {
		t.Errorf("%+v %q", r, m.pedidos)
	}
}

// Sem saber o processador, ou sem ler quem tem o token, o Mac não instala sozinho.
func TestSemSaberNaoInstalaSozinho(t *testing.T) {
	m, k, p := siliconComSuporte(t)
	m.arm = "?"
	encomenda(t, k, 1, p)
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
	m, k, p = siliconComSuporte(t)
	m.semDonos = true
	if d := encomenda(t, k, 1, p); !strings.HasSuffix(d, "a conta suporte não autoriza: ela não tem o token seguro neste Mac") {
		t.Errorf("sem ler as contas: %q", d)
	}
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
	if len(m.pedidos) != 1 {
		t.Errorf("%q", m.pedidos)
	}
}

// Acabou a hora em que o Mac podia instalar sozinho: a senha sai do disco, e é a vez da pessoa.
func TestSiliconNoFimDaJanela(t *testing.T) {
	m, k, p := siliconComSuporte(t)
	encomenda(t, k, 1, p)
	m.usuarios = []protocol.LoggedUser{{Account: "ana.souza", Session: protocol.SessionConsole, Active: true}}
	confere(t, m.anda(k, 5*time.Hour), protocol.MacWaiting, protocol.MacBlockInUse)
	confere(t, m.anda(k, 16*time.Minute), protocol.MacPerson)
	if noDisco(t, k) != "" {
		t.Error("a senha ficou no disco sem ter mais uso")
	}
	// Só o que não reinicia: a conta não faz falta, e não é guardada.
	p.Updates = pedido(safari).Updates
	if d := encomenda(t, k, 2, p); strings.Contains(d, "suporte") || noDisco(t, k) != "" {
		t.Errorf("sem atualização do sistema: %q", d)
	}
}

func TestIntelQueNaoConsegueSozinhoFicaComAPessoa(t *testing.T) {
	m := &mac{arm: "0"}
	k := novo(t, m)
	p := pedido(tahoe)
	ate := m.agora.Add(7 * 24 * time.Hour)
	p.AloneUntil = &ate
	encomenda(t, k, 1, p)
	confere(t, m.anda(k, time.Minute), protocol.MacInstalling)
	m.boot = m.agora.Add(20 * time.Minute) // reiniciou, e a versão continua a mesma
	r := m.anda(k, 25*time.Minute)
	confere(t, r, protocol.MacWaiting)
	if r.Detail != "instalar macOS Tahoe 26.7.5: o Mac reiniciou e continua no macOS 26.7.3" {
		t.Errorf("detalhe: %q", r.Detail)
	}
	m.falhas = map[string]error{"--install": errors.New("Installation failed. Try again later")}
	for i := range 5 {
		r = m.anda(k, 17*time.Hour)
		if i < 2 {
			confere(t, r, protocol.MacWaiting)
		}
	}
	confere(t, r, protocol.MacPerson)
	if n := len(m.pedidos); n != 5 { // baixar, e quatro tentativas
		t.Errorf("%d comandos: %q", n, m.pedidos)
	}
}

// O macOS preparou a instalação e não reiniciou: em meia hora, conta como falha, em vez de "instalando" para
// sempre.
func TestInstalacaoQueNaoReinicia(t *testing.T) {
	m := &mac{arm: "0"}
	k := novo(t, m)
	p := pedido(tahoe)
	ate := m.agora.Add(6 * time.Hour)
	p.AloneUntil = &ate
	encomenda(t, k, 1, p)
	confere(t, m.anda(k, time.Minute), protocol.MacInstalling)
	confere(t, m.anda(k, 20*time.Minute), protocol.MacInstalling)
	r := m.anda(k, 11*time.Minute)
	confere(t, r, protocol.MacWaiting)
	if r.Detail != "instalar macOS Tahoe 26.7.5: o macOS preparou a instalação e não reiniciou" {
		t.Errorf("detalhe: %q", r.Detail)
	}
}

// Com a versão no disco, a internet do celular já não atrapalha: a pessoa pode instalar.
func TestCelularSoSeguraODownload(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
	m.gateway = "172.20.10.1"
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
}

// O prazo de instalar sozinho acaba 45 minutos antes do fim da janela: uma instalação no meio do expediente
// é o que não pode acontecer.
func TestIntelRespeitaOFimDaJanela(t *testing.T) {
	m := &mac{arm: "0"}
	k := novo(t, m)
	p := pedido(tahoe)
	ini, fim := m.agora.Add(10*time.Hour), m.agora.Add(14*time.Hour)
	p.Start, p.AloneUntil = &ini, &fim
	encomenda(t, k, 1, p)
	confere(t, m.anda(k, time.Hour), protocol.MacWaiting, protocol.MacBlockTime)
	confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockTime)
	if len(m.pedidos) != 0 || len(m.desperta) != 0 {
		t.Fatalf("antes da janela: %q; notebook com despertar: %q", m.pedidos, m.desperta)
	}
	m.usuarios = []protocol.LoggedUser{{Account: "ana.souza", Active: true}}
	confere(t, m.anda(k, 9*time.Hour), protocol.MacWaiting, protocol.MacBlockInUse)
	m.usuarios = nil
	confere(t, m.anda(k, 3*time.Hour+20*time.Minute), protocol.MacPerson)
	if !slices.Equal(m.pedidos, []string{"--download " + tahoe}) {
		t.Errorf("comandos: %q", m.pedidos)
	}
}

// O Mac de mesa acorda sozinho no começo da janela, uma vez só.
func TestMacDeMesaAcordaNaJanela(t *testing.T) {
	m := &mac{arm: "0"}
	k := novo(t, m)
	m.bateria = deMesa
	p := pedido(tahoe)
	ini, fim := m.agora.Add(10*time.Hour), m.agora.Add(14*time.Hour)
	p.Start, p.AloneUntil = &ini, &fim
	encomenda(t, k, 1, p)
	for range 5 {
		confere(t, m.anda(k, time.Minute), protocol.MacWaiting, protocol.MacBlockTime)
	}
	if quer := "wake " + ini.Local().Format("01/02/2006 15:04:05") + " com.patchd.janela"; !slices.Equal(m.desperta, []string{quer}) {
		t.Errorf("despertar: %q, esperado %q", m.desperta, quer)
	}
}

func TestSemDonoDoVolume(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	m.donos = "_spotlight\nana.souza     ;ShadowHash;HASHLIST:<SALTED-SHA512-PBKDF2>\n"
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, time.Minute), protocol.MacPerson, protocol.MacBlockNoOwner)
	if s := k.State(context.Background()); s.Owners == nil || len(s.Owners) != 0 || s.AppleSilicon == nil || !*s.AppleSilicon {
		t.Errorf("estado: %+v", s)
	}
}

func TestSoOQueNaoReinicia(t *testing.T) {
	m := &mac{arm: "1", falhas: map[string]error{"--install": errors.New("Error downloading Safari")}}
	k := novo(t, m)
	encomenda(t, k, 1, pedido(safari))
	r := m.anda(k, time.Minute)
	confere(t, r, protocol.MacWaiting)
	if r.Detail != "instalar Safari 27.3.1: o macOS respondeu: Error downloading Safari" {
		t.Errorf("detalhe: %q", r.Detail)
	}
	for range 4 {
		r = m.anda(k, 17*time.Hour)
	}
	confere(t, r, protocol.MacFailed)
	if len(m.pedidos) != maxTries {
		t.Errorf("tentativas: %d", len(m.pedidos))
	}
	// Junto com a do sistema, a que não entra não prende a que importa.
	m.pedidos = nil
	encomenda(t, k, 2, pedido(safari, tahoe))
	for range maxTries {
		m.anda(k, 17*time.Hour)
	}
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
}

func TestPedidosRecusados(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	if _, err := k.Do(context.Background(), 1, pedido(golden)); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "troca de versão principal") {
		t.Errorf("troca de versão principal: %v", err)
	}
	if _, err := k.Do(context.Background(), 2, pedido("macOS Tahoe 26.7.4-25G429")); !errors.Is(err, jobs.ErrNotPending) {
		t.Errorf("fora da lista: %v", err)
	}
	if _, err := k.Do(context.Background(), 3, pedido("--all")); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("opção no lugar do rótulo: %v", err)
	}
	if k.Report() != nil || len(m.pedidos) != 0 {
		t.Errorf("sobrou: %+v %q", k.Report(), m.pedidos)
	}
	// O que está fora da lista não impede o resto, e a resposta diz.
	if d := encomenda(t, k, 4, pedido(tahoe, "macOS Tahoe 26.7.4-25G429")); !strings.HasSuffix(d, "fora da lista da Apple neste Mac: macOS Tahoe 26.7.4-25G429") {
		t.Errorf("resposta: %q", d)
	}
}

// Encomendar de novo a mesma versão muda o prazo sem baixar outra vez.
func TestEncomendaRepetidaNaoBaixaDeNovo(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	encomenda(t, k, 1, pedido(tahoe))
	confere(t, m.anda(k, time.Minute), protocol.MacPerson)
	p := pedido(tahoe)
	prazo := m.agora.Add(72 * time.Hour)
	p.Deadline = &prazo
	encomenda(t, k, 2, p)
	r := m.anda(k, time.Minute)
	confere(t, r, protocol.MacPerson)
	if len(m.pedidos) != 1 || r.JobID != 2 || !r.Downloaded || !r.Deadline.Equal(prazo) {
		t.Errorf("%q %+v", m.pedidos, r)
	}
}

func TestLinhasDoSoftwareupdate(t *testing.T) {
	var vistos []int
	o := output{last: -1, percent: func(n int) { vistos = append(vistos, n) }}
	for _, l := range []string{"Password: Software Update Tool", "", "Finding available software", "Downloading macOS Tahoe 26.7.5", "", "Downloading: 0.10%", "Downloading: 0.90%", "Downloading: 45.00%", "Downloading: 100.00%"} {
		o.line(l)
	}
	if o.err(nil) != nil || !slices.Equal(vistos, []int{0, 45, 100}) {
		t.Errorf("%v %v", o.err(nil), vistos)
	}
	o.line(falhaReal)
	if err := o.err(errors.New("exit status 1")); err == nil || err.Error() != "o macOS respondeu: Failed to personalize the software update. Please try again." {
		t.Errorf("%v", err)
	}
	o = output{}
	o.line("tab: No such update") // sem começar pela recusa: o código de saída é que vale
	if err := o.err(errors.New("exit status 1")); err == nil || err.Error() != "exit status 1" {
		t.Errorf("%v", err)
	}
}

// O que o "profiles status -type enrollment" escreve: o primeiro texto é o de um Mac de verdade (macOS 26.7.3).
func TestOutroMDM(t *testing.T) {
	for text, quer := range map[string]string{
		"Enrolled via DEP: No\nMDM enrollment: No\n": "",
		"Enrolled via DEP: Yes\nMDM enrollment: Yes (User Approved)\nMDM server: https://mdm.exemplo.local:443/mdm/ServerURL\n": "mdm.exemplo.local:443",
		"Enrolled via DEP: No\nMDM enrollment: Yes\nMDM server: mdm-antigo\n":                                                   "mdm-antigo",
		"Enrolled via DEP: No\nMDM enrollment: Yes\n":                                                                           "servidor não informado",
	} {
		if got := parseEnrollment(text); got == nil || *got != quer {
			t.Errorf("%q: %v", text, got)
		}
	}
	if got := parseEnrollment("Error: something\n"); got != nil {
		t.Errorf("sem resposta: %q", *got)
	}
	// Uma vez por hora: o registro só muda quando alguém mexe nele. O que falhou é lido de novo no próximo contato.
	m := &mac{arm: "1"}
	k := novo(t, m)
	estado := func() *string { return k.State(t.Context()).MDM }
	if a, b := estado(), estado(); a != nil || b != nil || m.leuMDM != 2 {
		t.Errorf("sem resposta: leu %d vezes", m.leuMDM)
	}
	m.mdm = "MDM enrollment: No\n"
	if a, b := estado(), estado(); a == nil || *a != "" || b == nil || m.leuMDM != 3 {
		t.Errorf("%v %v, leu %d vezes", a, b, m.leuMDM)
	}
	m.mdm = "MDM enrollment: Yes\nMDM server: https://mdm.exemplo.local/x\n"
	m.agora = m.agora.Add(59 * time.Minute)
	if a := estado(); *a != "" {
		t.Errorf("antes da hora: %q", *a)
	}
	m.agora = m.agora.Add(time.Minute)
	if a := estado(); a == nil || *a != "mdm.exemplo.local" {
		t.Errorf("depois: %v", a)
	}
}

// O Bloqueio de Ativação, como o system_profiler o diz: a linha é a de um Mac de verdade. O modelo que não tem o bloqueio não diz
// nada, e não é perguntado a cada contato.
func TestBloqueioDeAtivacao(t *testing.T) {
	com := func(linha string) string {
		return `{"SPHardwareDataType" : [{"_name" : "hardware_overview", ` + linha + `"machine_model" : "Mac14,14"}]}`
	}
	for texto, quer := range map[string]*bool{
		com(`"activation_lock_status" : "activation_lock_enabled", `):  new(true),
		com(`"activation_lock_status" : "activation_lock_disabled", `): new(false),
		com(`"activation_lock_status" : "outra coisa", `):              nil,
		com(""):                       nil,
		`{"SPHardwareDataType" : []}`: nil,
		"não é JSON":                  nil,
	} {
		if got := parseActivationLock([]byte(texto)); (got == nil) != (quer == nil) || got != nil && *got != *quer {
			t.Errorf("%s: %v", texto, got)
		}
	}
	m := &mac{arm: "1"}
	k := novo(t, m)
	estado := func() *bool { return k.State(t.Context()).ActivationLock }
	if a, b := estado(), estado(); a != nil || b != nil || m.leuTrava != 2 {
		t.Errorf("sem resposta: leu %d vezes", m.leuTrava)
	}
	m.trava = com("")
	if a, b := estado(), estado(); a != nil || b != nil || m.leuTrava != 3 {
		t.Errorf("modelo sem o bloqueio: leu %d vezes", m.leuTrava)
	}
	m.trava, m.agora = com(`"activation_lock_status" : "activation_lock_enabled", `), m.agora.Add(time.Hour)
	if a := estado(); a == nil || !*a || m.leuTrava != 4 {
		t.Errorf("depois: %v, leu %d vezes", a, m.leuTrava)
	}
}

func TestAcessoTotalAoDisco(t *testing.T) {
	m := &mac{arm: "1"}
	k := novo(t, m)
	for nome, c := range map[string]struct {
		err  error
		quer *bool
	}{"tem": {nil, new(true)}, "não tem": {&os.PathError{Op: "open", Path: tccPath, Err: syscall.EPERM}, new(false)}, "não se sabe": {os.ErrNotExist, nil}} {
		m.tcc = c.err
		if got := k.State(t.Context()).FullDisk; (got == nil) != (c.quer == nil) || got != nil && *got != *c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
}

func TestFatosDoMac(t *testing.T) {
	for text, want := range map[string][3]any{naTomada: {false, 87, true}, naBateria: {true, 63, true}, deMesa: {false, 0, false}} {
		if on, n, ok := parseBattery(text); on != want[0] || n != want[1] || ok != want[2] {
			t.Errorf("%q: %v %v %v", text, on, n, ok)
		}
	}
	a := parseAuto("{\n  \"AutomaticallyInstallMacOSUpdates\" => false\n  \"AutomaticDownload\" => true\n  \"ConfigDataInstall\" => 1\n  \"CriticalUpdateInstall\" => 0\n  \"LastResultCode\" => 0\n}\n")
	if a.Check != nil || a.Download == nil || !*a.Download || a.Install == nil || *a.Install || a.Security == nil || *a.Security {
		t.Errorf("%+v", a)
	}
	if got := parseOwners("_mbsetupuser ;SecureToken;\nana.souza ;ShadowHash; ;SecureToken;\nsuporte ;ShadowHash;\n\t;SecureToken;\n"); !slices.Equal(got, []string{"ana.souza", "suporte"}) {
		t.Errorf("donos do volume: %q", got)
	}
	if got := parseOwners(""); got == nil || len(got) != 0 {
		t.Errorf("sem contas: %#v", got)
	}
}
