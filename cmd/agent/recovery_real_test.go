package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/recovery"
	"github.com/tasantiago/patchd/internal/store"
)

const registroDaRecuperacao = "recuperacao.json"

// olha é uma olhada da recuperação. No Windows, o serviço dela olha a cada minuto; no Linux e no Mac, o temporizador leva cinco, e aqui ela é chamada à mão.
func (d *deVerdade) olha(t *testing.T) {
	if runtime.GOOS == "windows" {
		time.Sleep(3 * time.Second)
		return
	}
	d.roda(t, append([]string{recoveryPath(), "service", "recovery"}, d.opcoes()...)...)
}

// opcoes são as do serviço instalado: o install guarda a CA na pasta de dados, porque o serviço do Linux não enxerga o /tmp dos outros.
func (d *deVerdade) opcoes() []string {
	return []string{"-data-dir", d.dados, "-ca-file", filepath.Join(d.dados, credential.ServerCAFile)}
}

func (d *deVerdade) registro(t *testing.T) (r recovery.Record, bruto map[string]any) {
	b, err := os.ReadFile(filepath.Join(d.dados, registroDaRecuperacao))
	if err != nil {
		return r, nil
	}
	if err := errors.Join(json.Unmarshal(b, &r), json.Unmarshal(b, &bruto)); err != nil {
		t.Logf("registro: %v", err) // apanhado no meio da troca
		return recovery.Record{}, nil
	}
	return r, bruto
}

// volta espera a recuperação ver o problema, adianta o relógio dele em dez minutos e espera o agente de pé.
func (d *deVerdade) volta(t *testing.T, quando string) {
	t.Helper()
	diario := func() string {
		b, _ := os.ReadFile(filepath.Join(d.dados, "logs", "recovery.log"))
		_, mais := d.estado(t)
		return string(b) + "\n" + mais
	}
	fim := time.Now().Add(4 * time.Minute)
	for adiantou := false; ; time.Sleep(time.Second) {
		if time.Now().After(fim) {
			t.Fatalf("%s: não voltou: %s", quando, diario())
		}
		d.olha(t)
		r, bruto := d.registro(t)
		if adiantou && r.Open == nil {
			break
		}
		if r.Open == nil || adiantou {
			continue
		}
		t.Logf("%s: viu %q", quando, r.Open.Problem)
		bruto["open"].(map[string]any)["since"] = r.Open.Since.Add(-10 * time.Minute)
		delete(bruto, "last")
		b, _ := json.Marshal(bruto)
		if err := os.WriteFile(filepath.Join(d.dados, registroDaRecuperacao), b, 0o600); err != nil {
			t.Fatal(err)
		}
		adiantou = true
	}
	d.dePe(t, quando)
	for range 8 { // e continua: o que abre e fecha em seguida também aparece de pé por um instante
		time.Sleep(time.Second)
		if ok, mais := d.estado(t); !ok {
			t.Fatalf("%s: voltou e caiu: %s", quando, mais)
		}
	}
	if !igual(t, d.agente, installedPath()) {
		t.Errorf("%s: o executável que voltou não é o publicado", quando)
	}
}

func igual(t *testing.T, a, b string) bool {
	x, err1 := fileSHA256(a)
	y, err2 := fileSHA256(b)
	if err := errors.Join(err1, err2); err != nil {
		t.Error(err)
	}
	return x == y
}

func some(t *testing.T, path string) {
	t.Helper()
	var err error
	for range 40 { // o processo leva um instante para soltar o arquivo
		if err = os.Remove(path); err == nil || errors.Is(err, fs.ErrNotExist) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal(err)
}

// Alguém para, desativa, apaga o serviço, apaga o programa: o agente volta. Em pausa, não volta. E a desinstalação tira tudo.
func TestRecuperacaoDeVerdade(t *testing.T) {
	d := esteComputador(t, time.Now().Add(time.Hour), 1)
	d.roda(t, d.agente, "install", "-server", d.url, "-enroll-token-file", d.token, "-ca-file", d.ca, "-data-dir", d.dados)
	d.entrou(t, "instalado")
	for fim := time.Now().Add(90 * time.Second); ; time.Sleep(time.Second) {
		existe, _, err := recoveryState(d.opcoes())
		if runtime.GOOS == "linux" { // o temporizador é a última coisa que ela liga
			existe = existe && exec.CommandContext(t.Context(), "systemctl", "is-active", "--quiet", recoveryName+".timer").Run() == nil
		}
		if _, e := os.Stat(recoveryPath()); e == nil && err == nil && existe {
			break
		}
		if time.Now().After(fim) {
			_, mais := d.estado(t)
			t.Fatalf("a recuperação não foi posta: %v %s", err, mais)
		}
	}
	if !igual(t, d.agente, recoveryPath()) {
		t.Error("a cópia guardada não é o executável publicado")
	}

	var para, apaga [][]string // parar e desativar; apagar o serviço
	switch runtime.GOOS {
	case "windows":
		para = [][]string{{"sc.exe", "config", serviceName, "start=", "disabled"}, {"sc.exe", "stop", serviceName}}
		apaga = [][]string{{"sc.exe", "stop", serviceName}, {"sc.exe", "delete", serviceName}}
	case "linux":
		para = [][]string{{"systemctl", "disable", "--now", serviceName}}
		apaga = para
	case "darwin":
		para = [][]string{{"/bin/launchctl", "disable", "system/" + launchdLabel}, {"/bin/launchctl", "bootout", "system/" + launchdLabel}}
		apaga = para[1:]
	}
	faz := func(cmds [][]string) {
		for _, c := range cmds {
			d.roda(t, c...)
		}
	}
	caiu := func() {
		t.Helper()
		for fim := time.Now().Add(45 * time.Second); ; time.Sleep(500 * time.Millisecond) {
			if ok, _ := d.estado(t); !ok {
				return
			} else if time.Now().After(fim) {
				t.Fatal("o serviço não parou")
			}
		}
	}

	faz(para)
	caiu()
	d.volta(t, "parado e desativado")

	faz(apaga)
	caiu()
	some(t, installedPath())
	if runtime.GOOS != "windows" {
		out, err := exec.CommandContext(t.Context(), "sh", "-c", "rm -v /etc/systemd/system/patchd-agent.service /Library/LaunchDaemons/"+launchdLabel+".plist 2>/dev/null; systemctl daemon-reload 2>/dev/null").CombinedOutput()
		t.Logf("%v %s", err, out)
	}
	d.volta(t, "sem o serviço e sem o programa")

	// Quem para de propósito.
	d.roda(t, installedPath(), "service", "pause", "1h")
	faz(para)
	caiu()
	for range 4 {
		d.olha(t)
	}
	if r, _ := d.registro(t); r.Open != nil {
		t.Errorf("em pausa: %+v", r.Open)
	}
	if ok, _ := d.estado(t); ok {
		t.Error("a pausa não valeu")
	}
	d.roda(t, installedPath(), "service", "resume")

	// O servidor soube das duas vezes, e da pausa não.
	for fim := time.Now().Add(2 * time.Minute); ; time.Sleep(2 * time.Second) {
		l, err := d.st.Recoveries(t.Context(), store.RecoveryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(l) == 2 && l[0].FixedAt != nil && l[1].FixedAt != nil {
			t.Logf("no servidor: %+v / %+v", l[1].RecoveryIncident, l[0].RecoveryIncident)
			if !l[0].Ours || !l[1].Ours || l[0].Problem != protocol.RecoveryNoProgram && l[0].Problem != protocol.RecoveryNoService {
				t.Errorf("o que o servidor sabe não é o que houve: %+v", l)
			}
			break
		}
		if time.Now().After(fim) {
			b, _ := os.ReadFile(filepath.Join(d.dados, "logs", "recovery.log"))
			t.Fatalf("o servidor não soube: %+v\n%s", l, b)
		}
		d.olha(t)
	}

	d.roda(t, d.agente, "service", "uninstall")
	for _, p := range []string{installedPath(), recoveryPath()} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("depois de desinstalar, ficou %s (%v)", p, err)
		}
	}
	if existe, _, err := recoveryState(nil); existe || err != nil {
		t.Errorf("depois de desinstalar, a recuperação continua: %v", err)
	}
	if runtime.GOOS == "windows" {
		if out, _ := exec.CommandContext(t.Context(), "sc.exe", "query", recoveryName).CombinedOutput(); !strings.Contains(string(out), "1060") {
			t.Errorf("o serviço da recuperação continua: %s", out)
		}
	}
}
