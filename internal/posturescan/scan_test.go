package posturescan

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A coleta de verdade no sistema do teste (no CI: Linux, Windows e macOS), no log.
func TestPosturaDeVerdade(t *testing.T) {
	p := New().Collect(t.Context())
	raw, _ := json.MarshalIndent(p, "", " ")
	t.Logf("%s", raw)
	if p.CollectedAt.IsZero() || p.OS != runtime.GOOS {
		t.Errorf("%+v", p)
	}
	if !p.AdminsKnown || len(p.Admins) == 0 {
		t.Errorf("sem os administradores: %v", p.Errors)
	}
	if runtime.GOOS == "windows" {
		for _, a := range p.Admins {
			if a.SID == "" || a.Name == "" || strings.HasSuffix(a.Name, `\`) {
				t.Errorf("administrador sem o nome ou sem o SID: %+v", a)
			}
		}
		if p.Firewall == nil || p.Firewall.Enabled == nil || p.RDP == nil || p.UAC == nil || p.SMB1 == nil || p.Guest == nil || !p.GuessesKnown || len(p.Errors) > 0 {
			t.Errorf("faltou leitura: %v", p.Errors)
		}
	}
	if runtime.GOOS == "darwin" && (p.Firewall == nil || p.SIP == nil || len(p.Volumes) == 0) {
		t.Errorf("faltou leitura: %v", p.Errors)
	}
}

func TestGuardaAColeta(t *testing.T) {
	n, agora := 0, time.Now()
	s := New()
	s.now = func() time.Time { return agora }
	s.collect = func(context.Context, platform.Runner, *protocol.Posture) []error {
		n++
		return []error{errors.New("x")}
	}
	a, b := s.Report(t.Context()), s.Report(t.Context())
	if n != 1 || a != b || a.Errors[0] != "x" {
		t.Errorf("%d coletas", n)
	}
	agora = agora.Add(Every)
	s.Report(t.Context())
	s.Refresh()
	s.Report(t.Context())
	if n != 3 {
		t.Errorf("%d coletas", n)
	}
	// O agente parando no meio: fica a anterior, sem trocar por uma coleta pela metade.
	agora = agora.Add(Every)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	antes := s.last
	if s.Report(ctx) != antes {
		t.Error("a interrompida não vale")
	}
}

func TestPassosFalhamSozinhos(t *testing.T) {
	fez := 0
	errs := steps(map[string]func() error{"a": func() error { panic("x") }, "b": func() error { return errAbsent }, "c": func() error { fez++; return nil }, "d": func() error { return errors.New("y") }})
	if len(errs) != 2 || fez != 1 {
		t.Errorf("%v %d", errs, fez)
	}
}

func TestProductState(t *testing.T) {
	for estado, quer := range map[int64][2]bool{397568: {true, true}, 397584: {true, false}, 393472: {false, true}, 393488: {false, false}, 266240: {true, true}} {
		on, fresh := avState(estado)
		if on != quer[0] || fresh != quer[1] {
			t.Errorf("%d (%#x): %v %v", estado, estado, on, fresh)
		}
	}
}

func TestContasDoLinux(t *testing.T) {
	passwd := "root:x:0:0::/root:/bin/bash\ntoor:x:0:0::/root:/bin/bash\nana:x:1000:27:Ana:/home/ana:/bin/bash\nbia:x:1001:1001::/home/bia:/bin/bash\n"
	group := "root:x:0:\nsudo:x:27:bia,\nusers:x:100:caio\n"
	var got []string
	for _, a := range linuxAdmins(passwd, group) {
		s := a.Name
		if a.Builtin {
			s += "*"
		}
		got = append(got, s)
	}
	if strings.Join(got, " ") != "root* toor bia ana" {
		t.Errorf("%q", got)
	}
	if l := emptyPasswords("root:*:1::\nana::1::\nbia:$6$segredo:1::\n::\n"); len(l) != 1 || l[0] != "ana" {
		t.Errorf("%q", l)
	}
}

func TestTextosDoMac(t *testing.T) {
	if b := macFirewall("Firewall is enabled. (State = 1)"); b == nil || !*b {
		t.Error("firewall ligado")
	}
	if b := macFirewall("Firewall is disabled. (State = 0)"); b == nil || *b {
		t.Error("firewall desligado")
	}
	if macFirewall("?") != nil {
		t.Error("não sei")
	}
	l := macAdmins("GroupMembership: root ana _mbsetupuser\n")
	if len(l) != 3 || !l[0].Builtin || l[1].Builtin || !l[2].Builtin {
		t.Errorf("%+v", l)
	}
	if b := onOff("System Integrity Protection status: disabled.", "enabled", "disabled"); b == nil || *b {
		t.Error("SIP")
	}
}

type roteiro map[string]string

func (r roteiro) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l := strings.Join(append([]string{name}, args...), " ")
	if s, ok := r[l]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("sem resposta: " + l)
}

func TestColetaDoMac(t *testing.T) {
	var p protocol.Posture
	errs := collectMac(t.Context(), roteiro{
		"/usr/bin/fdesetup status": "FileVault is Off.\n",
		"/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate": "Firewall is enabled. (State = 1)",
		"/usr/bin/csrutil status":                               "System Integrity Protection status: enabled.",
		"/usr/sbin/spctl --status":                              "assessments disabled",
		"/usr/bin/dscl . -read /Groups/admin GroupMembership":   "GroupMembership: root ana",
		"/usr/bin/defaults read " + macLogin + " autoLoginUser": "ana\n",
	}, &p)
	if len(errs) != 0 || *p.Volumes[0].Encrypted || !*p.Firewall.Enabled || !*p.SIP || *p.Gatekeeper || len(p.Admins) != 2 || !*p.AutoLogon || *p.Guest || *p.SSH {
		t.Errorf("%v %+v", errs, p)
	}
	p = protocol.Posture{}
	if errs := collectMac(t.Context(), roteiro{}, &p); len(errs) != 5 || p.SIP != nil || p.Firewall != nil || p.AdminsKnown {
		t.Errorf("tudo falhando: %d %v", len(errs), errs)
	}
}

func TestConfiguracoes(t *testing.T) {
	ini := "# x\n[daemon]\nAutomaticLoginEnable = True\n[outra]\nUser=ana\n[Autologin]\nUser=\n"
	if !isTrue(iniValue(ini, "daemon", "automaticloginenable")) || iniValue(ini, "Autologin", "User") != "" || iniValue(ini, "", "User") != "" {
		t.Error("ini")
	}
	if sshdOption("port 22\npermitrootlogin prohibit-password\n", "PermitRootLogin") != "prohibit-password" {
		t.Error("sshd -T")
	}
	mi := "1 0 8:1 / / rw - ext4 /dev/sda1 rw\n2 1 0:5 / /dev rw shared:1 - devtmpfs udev rw\n3 1 253:0 / / rw - ext4 /dev/mapper/raiz rw\n"
	if mountSource(mi, "/") != "/dev/mapper/raiz" || mountSource(mi, "/home") != "" {
		t.Error("mountinfo")
	}
}

func FuzzTextos(f *testing.F) {
	f.Add("a:b:0:0:::")
	f.Fuzz(func(_ *testing.T, s string) {
		linuxAdmins(s, s)
		emptyPasswords(s)
		sshdOption(s, "x")
		iniValue(s, "a", "b")
		mountSource(s, "/")
		macAdmins(s)
		macFirewall(s)
	})
}
