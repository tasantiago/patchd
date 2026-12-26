package quickfix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/pkgstate"
)

// comandos: um Runner de mentira. resp dá a saída e o erro pela linha de comando inteira; o que
// não está lá sai vazio, sem erro.
type comandos struct {
	resp map[string]string
	erro map[string]error
	fez  []string
	// depois muda uma resposta quando a linha roda (a fila que esvazia).
	depois map[string]func(*comandos)
}

func (c *comandos) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l := strings.Join(append([]string{name}, args...), " ")
	c.fez = append(c.fez, l)
	out, err := c.resp[l], c.erro[l]
	if f := c.depois[l]; f != nil {
		f(c)
	}
	return []byte(out), err
}

func (c *comandos) rodou(parte string) bool {
	return slices.ContainsFunc(c.fez, func(s string) bool { return strings.Contains(s, parte) })
}

func tudoExiste(string) bool { return true }

func pede(t *testing.T, sys system, c *comandos, fix string) (string, error) {
	t.Helper()
	f := &Fixer{Run: c, Outside: c, Exists: tudoExiste, Packages: pacotes(c, pkgstate.Dpkg, nil, nil), Session: sessaoDaAna(t, "x11"), sys: sys}
	return f.Fix(t.Context(), jobs.QuickFixParams{Fix: fix})
}

func TestForaDoCatalogo(t *testing.T) {
	c := &comandos{}
	for _, sys := range []system{linuxSystem{}, macSystem{}, windowsSystem{}} {
		if _, err := pede(t, sys, c, "rm -rf"); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("%T: %v", sys, err)
		}
	}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixPolicy); !errors.Is(err, jobs.ErrRefused) || !errors.Is(err, ErrNotHere) {
		t.Errorf("política no Linux: %v", err)
	}
	if len(c.fez) != 0 {
		t.Errorf("nada deveria rodar: %q", c.fez)
	}
}

// Cada sistema atende tudo o que o catálogo promete para ele.
func TestCatalogoAtendido(t *testing.T) {
	for so, sys := range map[string]system{"linux": linuxSystem{}, "darwin": macVazio, "windows": windowsSystem{root: t.TempDir(), services: &falsos{rodando: map[string]bool{}}, sleep: func(time.Duration) {}, reg: registroFalso{}, guestOff: func() error { return nil }, lock: func(context.Context) (int, error) { return 1, nil }}} {
		if len(jobs.QuickFixesFor(so)) == 0 {
			t.Errorf("%s sem correções", so)
		}
		for _, q := range jobs.QuickFixes {
			_, err := pede(t, sys, &comandos{}, q.ID)
			if serve := slices.Contains(q.OS, so); serve == errors.Is(err, ErrNotHere) {
				t.Errorf("%s em %s: serve=%v, erro=%v", q.ID, so, serve, err)
			}
		}
	}
}

func TestLinuxImpressao(t *testing.T) {
	c := &comandos{resp: map[string]string{
		"/usr/bin/lpstat -o": "HP-1 ana 1024 x\nHP-2 ana 1024 x\n",
		"/usr/bin/lpstat -p": "printer HP disabled since x -\n\tPaused\nprinter Epson is idle.\nprinter -x disabled since y\n",
	}, depois: map[string]func(*comandos){"/usr/bin/cancel -a -x": func(c *comandos) { c.resp["/usr/bin/lpstat -o"] = "" }}}
	d, err := pede(t, linuxSystem{}, c, jobs.QuickFixPrint)
	if err != nil || d != "serviço de impressão reiniciado; fila vazia (2 trabalhos descartados); religada(s): HP" {
		t.Errorf("%q %v", d, err)
	}
	if !c.rodou("systemctl restart cups.service") || !c.rodou("cupsenable -- HP") || c.rodou("cupsenable -- -x") || c.rodou("Epson") {
		t.Errorf("comandos: %q", c.fez)
	}
	// A fila que não esvazia é falha.
	c = &comandos{resp: map[string]string{"/usr/bin/lpstat -o": "HP-1 ana 1 x\n"}}
	if _, err := pede(t, macSystem{}, c, jobs.QuickFixPrint); err == nil || !strings.Contains(err.Error(), "a fila ainda tem 1 trabalho") || !c.rodou("kickstart -k system/org.cups.cupsd") {
		t.Errorf("fila presa: %v %q", err, c.fez)
	}
	// Sem o CUPS.
	f := &Fixer{Run: &comandos{}, Exists: func(string) bool { return false }, sys: linuxSystem{}}
	if _, err := f.Fix(t.Context(), jobs.QuickFixParams{Fix: jobs.QuickFixPrint}); err == nil || !strings.Contains(err.Error(), "CUPS") {
		t.Errorf("sem CUPS: %v", err)
	}
}

// Bloquear a tela: só as sessões gráficas de gente; diz que bloqueou só quando o logind confirma.
func TestBloquearATela(t *testing.T) {
	antes := lockWait
	lockWait = 4 * time.Millisecond
	defer func() { lockWait = antes }()
	const ctl = "/usr/bin/loginctl "
	c := &comandos{resp: map[string]string{
		ctl + "list-sessions --no-legend":            "  2 1000 ana seat0 tty2 active\nc1 120 gdm seat0\n 5 1001 bia - pts/0\n; x\n",
		ctl + "show-session 2 --value -p Type":       "wayland\n",
		ctl + "show-session 2 --value -p Class":      "user\n",
		ctl + "show-session c1 --value -p Type":      "x11\n",
		ctl + "show-session c1 --value -p Class":     "greeter\n",
		ctl + "show-session 5 --value -p Type":       "tty\n",
		ctl + "show-session 5 --value -p Class":      "user\n",
		ctl + "show-session 2 --value -p LockedHint": "no\n",
	}, depois: map[string]func(*comandos){ctl + "lock-session 2": func(c *comandos) { c.resp[ctl+"show-session 2 --value -p LockedHint"] = "yes\n" }}}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixLock); err != nil || d != "tela bloqueada" || c.rodou("lock-session c1") || c.rodou("lock-session 5") || c.rodou(";") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	// O ambiente que ignora o pedido: não se diz que bloqueou.
	c.depois, c.resp[ctl+"show-session 2 --value -p LockedHint"] = nil, "no\n"
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLock); err == nil || !strings.Contains(err.Error(), "não atendeu") {
		t.Errorf("%v", err)
	}
	c.resp[ctl+"list-sessions --no-legend"] = ""
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixLock); err == nil || !strings.Contains(err.Error(), "ninguém") {
		t.Errorf("%v", err)
	}
	for n, quer := range map[int]string{1: "tela bloqueada (1 sessão)", 2: "tela bloqueada (2 sessões)"} {
		w := windowsSystem{lock: func(context.Context) (int, error) { return n, nil }}
		if d, err := pede(t, w, c, jobs.QuickFixLock); d != quer || err != nil {
			t.Errorf("%q %v", d, err)
		}
	}
	for _, e := range []error{nil, errors.New("acesso negado")} {
		w := windowsSystem{lock: func(context.Context) (int, error) { return 0, e }}
		if _, err := pede(t, w, c, jobs.QuickFixLock); err == nil {
			t.Error("ninguém, ou recusado: falha")
		}
	}
	so := func(existe bool) *Fixer { return &Fixer{Exists: func(string) bool { return existe }} }
	if !so(false).CanLock("windows") || so(false).CanLock("linux") || !so(true).CanLock("linux") || !so(false).CanLock("darwin") {
		t.Error("quem anuncia")
	}
	semSystemd := &Fixer{Exists: func(p string) bool { return p != "/run/systemd/system" }}
	if semSystemd.CanLock("linux") {
		t.Error("sem o systemd no comando, o loginctl não bloqueia nada")
	}
}

func TestLinuxServicosERelogio(t *testing.T) {
	c := &comandos{resp: map[string]string{
		"/usr/bin/systemctl is-enabled cups.service": "enabled\n", "/usr/bin/systemctl is-active cups.service": "failed\n",
		"/usr/bin/systemctl is-enabled sssd.service": "enabled\n", "/usr/bin/systemctl is-active sssd.service": "active\n",
		"/usr/bin/systemctl is-enabled ufw.service": "disabled\n",
	}, depois: map[string]func(*comandos){"/usr/bin/systemctl start cups.service": func(c *comandos) { c.resp["/usr/bin/systemctl is-active cups.service"] = "active\n" }}}
	d, err := pede(t, linuxSystem{}, c, jobs.QuickFixServices)
	if err != nil || d != "1 serviço iniciado: cups" || c.rodou("start ufw") || c.rodou("start sssd") {
		t.Errorf("%q %v %q", d, err, c.fez)
	}
	// O que não sobe volta como falha, com o nome.
	c.resp["/usr/bin/systemctl is-active cups.service"] = "failed\n"
	c.depois = nil
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixServices); err == nil || !strings.Contains(err.Error(), "cups.service: iniciou e parou de novo") {
		t.Errorf("%v", err)
	}
	// O que falta neste computador para ele subir não é defeito: não entra na conta.
	c.resp["/usr/bin/systemctl show -p ConditionResult --value cups.service"] = "no\n"
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixServices); err != nil || d != "nenhum serviço essencial estava parado" {
		t.Errorf("%q %v", d, err)
	}
	// Relógio: chrony; sem ele, o timesyncd habilitado; sem nenhum, falha.
	c = &comandos{resp: map[string]string{"/usr/bin/chronyc -a makestep": "200 OK\n"}}
	if d, err := pede(t, linuxSystem{}, c, jobs.QuickFixClock); err != nil || !strings.Contains(d, "200 OK") {
		t.Errorf("%q %v", d, err)
	}
	c = &comandos{erro: map[string]error{"/usr/bin/chronyc -a makestep": errors.New("x")}, resp: map[string]string{"/usr/bin/systemctl is-enabled systemd-timesyncd.service": "enabled"}}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixClock); err != nil || !c.rodou("restart systemd-timesyncd.service") {
		t.Errorf("%v %q", err, c.fez)
	}
	c = &comandos{erro: map[string]error{"/usr/bin/chronyc -a makestep": errors.New("x")}}
	if _, err := pede(t, linuxSystem{}, c, jobs.QuickFixClock); err == nil {
		t.Error("sem serviço de hora")
	}
}

// falsos: um gerenciador de serviços de mentira.
type falsos struct {
	rodando map[string]bool
	manual  map[string]bool
	deps    map[string][]string
	naoPara string
	naoSobe string
	ordem   []string
}

func (s *falsos) Status(n string) (bool, bool, bool, error) {
	r, ok := s.rodando[n]
	return ok, r, !s.manual[n], nil
}

func (s *falsos) Stop(_ context.Context, n string) ([]string, error) {
	if !s.rodando[n] {
		return nil, nil
	}
	if n == s.naoPara {
		return nil, errors.New("ocupado")
	}
	out := []string{n}
	for _, d := range s.deps[n] {
		if s.rodando[d] {
			s.rodando[d] = false
			s.ordem = append(s.ordem, "para "+d)
			out = append(out, d)
		}
	}
	s.rodando[n] = false
	s.ordem = append(s.ordem, "para "+n)
	return out, nil
}

func (s *falsos) Start(_ context.Context, n string) error {
	if n == s.naoSobe {
		return errors.New("parou logo depois de iniciar (código 1067)")
	}
	s.rodando[n] = true
	s.ordem = append(s.ordem, "inicia "+n)
	return nil
}

func winSys(t *testing.T, s *falsos) windowsSystem {
	t.Helper()
	root := t.TempDir()
	spool := filepath.Join(root, "System32", "spool", "PRINTERS")
	if err := os.MkdirAll(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	return windowsSystem{root: root, spool: spool, services: s, sleep: func(time.Duration) {}, reg: registroFalso{}, guestOff: func() error { return nil }}
}

func arquivo(t *testing.T, partes ...string) string {
	t.Helper()
	p := filepath.Join(partes...)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func existe(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestWindowsImpressao(t *testing.T) {
	s := &falsos{rodando: map[string]bool{"Spooler": true, "Fax": true}, deps: map[string][]string{"Spooler": {"Fax"}}}
	w := winSys(t, s)
	fora := arquivo(t, w.spool, "leia.txt")
	a, b := arquivo(t, w.spool, "00012.SPL"), arquivo(t, w.spool, "00012.shd")
	sub := arquivo(t, w.spool, "pasta.spl", "dentro.spl")
	d, err := pede(t, w, &comandos{}, jobs.QuickFixPrint)
	if err != nil || d != "serviço de impressão reiniciado; fila vazia (1 trabalho descartado)" {
		t.Fatalf("%q %v", d, err)
	}
	if existe(a) || existe(b) || !existe(fora) || !existe(sub) {
		t.Error("só os arquivos da fila saem")
	}
	if got := strings.Join(s.ordem, ","); got != "para Fax,para Spooler,inicia Spooler,inicia Fax" {
		t.Errorf("ordem: %s", got)
	}
	// Já parado: inicia assim mesmo.
	s.rodando["Spooler"], s.rodando["Fax"] = false, false
	if _, err := pede(t, w, &comandos{}, jobs.QuickFixPrint); err != nil || !s.rodando["Spooler"] {
		t.Errorf("parado: %v", err)
	}
	// Não para: a fila fica como está.
	s.naoPara = "Spooler"
	c := arquivo(t, w.spool, "00013.SPL")
	if _, err := pede(t, w, &comandos{}, jobs.QuickFixPrint); err == nil || !existe(c) {
		t.Errorf("não parou: %v", err)
	}
	// Não volta: a falha diz.
	s.naoPara, s.naoSobe = "", "Spooler"
	if _, err := pede(t, w, &comandos{}, jobs.QuickFixPrint); err == nil || !strings.Contains(err.Error(), "a impressão não voltou") {
		t.Errorf("não voltou: %v", err)
	}
}

func TestWindowsUpdate(t *testing.T) {
	s := &falsos{rodando: map[string]bool{"wuauserv": true, "BITS": false}}
	w := winSys(t, s)
	arquivo(t, w.root, "SoftwareDistribution", "DataStore", "novo.edb")
	velho := arquivo(t, w.root, "SoftwareDistribution.patchd", "velho.edb")
	if d, err := pede(t, w, &comandos{}, jobs.QuickFixWinUpdate); err != nil || !strings.Contains(d, "recriada") {
		t.Fatalf("%q %v", d, err)
	}
	if existe(velho) || !existe(filepath.Join(w.root, "SoftwareDistribution.patchd", "DataStore", "novo.edb")) || existe(filepath.Join(w.root, "SoftwareDistribution")) {
		t.Error("a pasta anterior fica guardada no lugar da vez passada")
	}
	if !s.rodando["wuauserv"] || s.rodando["BITS"] {
		t.Errorf("volta só o que estava rodando: %v", s.rodando)
	}
	// Sem a pasta: só religa.
	if d, err := pede(t, w, &comandos{}, jobs.QuickFixWinUpdate); err != nil || !strings.Contains(d, "não existia") {
		t.Errorf("%q %v", d, err)
	}
	// O serviço ocupado: nada muda, e o que parou volta.
	arquivo(t, w.root, "SoftwareDistribution", "x")
	s.rodando["BITS"], s.naoPara = true, "BITS"
	if _, err := pede(t, w, &comandos{}, jobs.QuickFixWinUpdate); err == nil || !existe(filepath.Join(w.root, "SoftwareDistribution", "x")) || !s.rodando["wuauserv"] {
		t.Errorf("ocupado: %v %v", err, s.rodando)
	}
}

// A pasta presa por outro programa: o que importa sai de dentro dela; nem isso, nada muda.
func TestWindowsUpdateComAPastaPresa(t *testing.T) {
	dir := t.TempDir()
	pasta, guardada := filepath.Join(dir, "SoftwareDistribution"), filepath.Join(dir, "SoftwareDistribution.patchd")
	arquivo(t, pasta, "DataStore", "banco.edb")
	arquivo(t, pasta, "Download", "a.cab")
	arquivo(t, pasta, "ReportingEvents.log")
	arquivo(t, guardada, "impede") // a pasta inteira não troca de nome por cima de outra com algo dentro
	if err := setAside(pasta, guardada); err != nil {
		t.Fatal(err)
	}
	if existe(filepath.Join(pasta, "DataStore")) || existe(filepath.Join(pasta, "Download")) || !existe(filepath.Join(guardada, "DataStore", "banco.edb")) || !existe(filepath.Join(guardada, "Download", "a.cab")) || !existe(filepath.Join(pasta, "ReportingEvents.log")) {
		t.Error("o banco e os baixados vão para o lado; o resto fica")
	}
	// Pela metade: volta tudo.
	arquivo(t, pasta, "Download", "novo.cab")
	if err := setAside(pasta, guardada); err == nil {
		t.Error("o Download já está guardado: não dá para guardar outro")
	}
	putBack(pasta, guardada)
	if !existe(filepath.Join(pasta, "DataStore", "banco.edb")) || !existe(filepath.Join(pasta, "Download", "novo.cab")) {
		t.Error("o que saiu voltou, e o novo ficou")
	}
}

// Presa por mais tempo do que a correção espera: o texto diz quem a segura.
func TestWindowsUpdateDizQuemSegura(t *testing.T) {
	w := winSys(t, &falsos{rodando: map[string]bool{}})
	if q := w.heldBy("x"); q != "" {
		t.Errorf("sem saber quem: %q", q)
	}
	w.holders = func(p string) []string {
		switch filepath.Base(p) {
		case "DataStore.edb":
			return []string{"Windows Update"}
		case "edb.log":
			return []string{"Windows Update", "Um programa"}
		}
		return nil
	}
	if q := w.heldBy("x"); q != " por Windows Update, Um programa" {
		t.Errorf("%q", q)
	}
}

func TestWindowsServicosERelogio(t *testing.T) {
	s := &falsos{rodando: map[string]bool{"Dhcp": true, "Dnscache": false, "WlanSvc": false, "W32Time": false}, manual: map[string]bool{"WlanSvc": true, "W32Time": true}}
	w := winSys(t, s)
	if d, err := pede(t, w, &comandos{}, jobs.QuickFixServices); err != nil || d != "1 serviço iniciado: Dnscache" || s.rodando["WlanSvc"] {
		t.Errorf("%q %v", d, err)
	}
	if d, _ := pede(t, w, &comandos{}, jobs.QuickFixServices); d != "nenhum serviço essencial estava parado" {
		t.Errorf("de novo: %q", d)
	}
	linha := w.exe("w32tm.exe") + " /resync /rediscover"
	c := &comandos{erro: map[string]error{linha: errors.New("sem fonte")}, depois: map[string]func(*comandos){linha: func(c *comandos) { c.erro = nil }}}
	if d, err := pede(t, w, c, jobs.QuickFixClock); err != nil || d != "relógio sincronizado" || !s.rodando["W32Time"] || len(c.fez) != 2 {
		t.Errorf("segunda tentativa: %q %v %q", d, err, c.fez)
	}
	c = &comandos{erro: map[string]error{linha: errors.New("sem fonte")}}
	if _, err := pede(t, w, c, jobs.QuickFixClock); err == nil || len(c.fez) != 2 {
		t.Errorf("sem fonte: %v", err)
	}
	delete(s.rodando, "W32Time")
	if _, err := pede(t, w, &comandos{}, jobs.QuickFixClock); err == nil {
		t.Error("sem o serviço de hora")
	}
}

// registroFalso: "chave|nome" → valor.
type registroFalso map[string]any

func (r registroFalso) Dword(k, n string) (uint64, bool) {
	v, ok := r[k+"|"+n].(uint32)
	return uint64(v), ok
}
func (r registroFalso) SetDword(k, n string, v uint32) error { r[k+"|"+n] = v; return nil }
func (r registroFalso) SetString(k, n, v string) error       { r[k+"|"+n] = v; return nil }
func (r registroFalso) Delete(k, n string) error             { delete(r, k+"|"+n); return nil }

type codigo int

func (c codigo) Error() string { return "código" }
func (c codigo) ExitCode() int { return int(c) }

func TestSegurancaNoWindows(t *testing.T) {
	w := winSys(t, &falsos{rodando: map[string]bool{}})
	reg := registroFalso{keyWinlogon + "|DefaultPassword": "x", keyWDigest + "|UseLogonCredential": uint32(1)}
	w.reg = reg
	c := &comandos{}
	for _, id := range []string{jobs.SecurityFixFirewall, jobs.SecurityFixLogon, jobs.SecurityFixNLA, jobs.SecurityFixWDigest, jobs.SecurityFixUAC, jobs.SecurityFixGuest, jobs.SecurityFixSMB1} {
		if d, err := pede(t, w, c, id); err != nil || d == "" {
			t.Errorf("%s: %q %v", id, d, err)
		}
	}
	if _, tem := reg[keyWinlogon+"|DefaultPassword"]; tem || reg[keyWinlogon+"|AutoAdminLogon"] != "0" || reg[keyRDP+"|UserAuthentication"] != uint32(1) ||
		reg[keyWDigest+"|UseLogonCredential"] != uint32(0) || reg[keyUAC+"|EnableLUA"] != uint32(1) || reg[keySMB+"|SMB1"] != uint32(0) {
		t.Errorf("registro: %v", reg)
	}
	if !c.rodou("advfirewall set allprofiles state on") || !c.rodou("/Disable-Feature /FeatureName:SMB1Protocol") {
		t.Errorf("comandos: %q", c.fez)
	}
	// A política de grupo vence: a correção diz isso em vez de fingir que resolveu.
	reg[keyFWGPO+"PublicProfile|EnableFirewall"], reg[keyRDPGPO+"|UserAuthentication"] = uint32(0), uint32(0)
	for _, id := range []string{jobs.SecurityFixFirewall, jobs.SecurityFixNLA} {
		if _, err := pede(t, w, c, id); err == nil || !strings.Contains(err.Error(), "GPO") {
			t.Errorf("%s com GPO: %v", id, err)
		}
	}
	// O DISM que pede reinício (3010) deu certo; outro código, não.
	dism := w.exe("Dism.exe") + " /Online /Disable-Feature /FeatureName:SMB1Protocol /NoRestart /Quiet"
	if _, err := pede(t, w, &comandos{erro: map[string]error{dism: codigo(3010)}}, jobs.SecurityFixSMB1); err != nil {
		t.Errorf("3010: %v", err)
	}
	if _, err := pede(t, w, &comandos{erro: map[string]error{dism: codigo(87)}}, jobs.SecurityFixSMB1); err == nil {
		t.Error("código 87")
	}
}

func TestSegurancaNoMac(t *testing.T) {
	c := &comandos{}
	for _, id := range []string{jobs.SecurityFixFirewall, jobs.SecurityFixGuest, jobs.SecurityFixLogon} {
		if d, err := pede(t, macSystem{}, c, id); err != nil || d == "" {
			t.Errorf("%s: %q %v", id, d, err)
		}
	}
	for _, q := range []string{"socketfilterfw --setglobalstate on", "sysadminctl -guestAccount off", "sysadminctl -autologin off"} {
		if !c.rodou(q) {
			t.Errorf("sem %q: %q", q, c.fez)
		}
	}
}

// As correções de verdade, só no CI (máquina descartável): PATCHD_TEST_CORRECOES=1.
func TestCorrecoesDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") == "" {
		t.Skip("PATCHD_TEST_CORRECOES não definido: muda a máquina em que roda (só no CI)")
	}
	fixes := []string{jobs.QuickFixDNS, jobs.QuickFixServices, jobs.QuickFixPrint, jobs.QuickFixWinUpdate,
		jobs.SecurityFixFirewall, jobs.SecurityFixLogon, jobs.SecurityFixGuest, jobs.SecurityFixNLA, jobs.SecurityFixWDigest, jobs.SecurityFixUAC}
	switch {
	case runtime.GOOS == "darwin" && os.Geteuid() == 0: // no CI, pelo mac-root.sh
		fixes = nil
		for _, q := range jobs.QuickFixesFor("darwin") {
			if q.ID != jobs.QuickFixLock {
				fixes = append(fixes, q.ID)
			}
		}
		fixes = append(fixes, jobs.QuickFixLock) // por último: as outras não precisam da tela bloqueada
	case runtime.GOOS != "windows":
		t.Skip("de verdade, só no Windows e no macOS do CI (o do Linux não roda como root)")
	}
	f := New()
	for _, q := range fixes {
		d, err := f.Fix(t.Context(), jobs.QuickFixParams{Fix: q})
		t.Logf("%s: %q %v", q, d, err)
		// O Windows do CI às vezes está mexendo na pasta do Windows Update bem nessa hora: a correção diz que é preciso reiniciar, e é a resposta certa.
		if err != nil && !(q == jobs.QuickFixWinUpdate && strings.Contains(err.Error(), "está em uso: reinicie")) {
			t.Errorf("%s: %v", q, err)
		}
	}
}
