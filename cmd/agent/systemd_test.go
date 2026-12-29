package main

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/macremove"
)

func TestSystemdQuote(t *testing.T) {
	casos := map[string]string{
		"-checkin-interval":     "-checkin-interval",
		"/var/lib/patchd":       "/var/lib/patchd",
		"/srv/dados com espaço": `"/srv/dados com espaço"`,
		`a"b`:                   `"a\"b"`,
		"100%":                  "100%%",
		"$HOME":                 "$$HOME",
		"":                      `""`,
	}
	for in, quer := range casos {
		if got := systemdQuote(in); got != quer {
			t.Errorf("systemdQuote(%q) = %s, esperado %s", in, got, quer)
		}
	}
}

func TestSystemdUnit(t *testing.T) {
	u := systemdUnit("/usr/local/sbin/patchd-agent", []string{"-checkin-interval", "2m", "-data-dir", "/srv/dados com espaço"})
	for _, quer := range []string{
		`ExecStart=/usr/local/sbin/patchd-agent service run -checkin-interval 2m -data-dir "/srv/dados com espaço"`,
		"Environment=PATCHD_SERVICE_MANAGER=systemd",
		"Restart=always",
		"WantedBy=multi-user.target",
		// Com ProtectSystem=full, o /etc é só leitura: sem isto, o agente não grava a
		// configuração do cache de repositórios.
		"ReadWritePaths=-/etc/apt/apt.conf.d -/etc/dnf",
	} {
		if !strings.Contains(u, quer) {
			t.Errorf("a unidade deveria conter %q:\n%s", quer, u)
		}
	}
	// No mesmo caminho o systemd fica com o ProtectSystem: a linha parecia liberar, e não liberava nada.
	if strings.Contains(u, "ReadWritePaths=-/usr") || strings.Count(u, "\nReadWritePaths=") != 1 {
		t.Errorf("ReadWritePaths sem efeito:\n%s", u)
	}
	// StartLimitIntervalSec é opção da seção [Unit]; na [Service], o systemd a ignora com aviso.
	unit, service, _ := strings.Cut(u, "[Service]")
	if !strings.Contains(unit, "StartLimitIntervalSec=0") || strings.Contains(service, "StartLimit") {
		t.Error("StartLimitIntervalSec precisa estar em [Unit]")
	}
}

func TestLaunchdPlistEXMLValidoComEscape(t *testing.T) {
	p := launchdPlist("/usr/local/sbin/patchd-agent", []string{"-data-dir", "/Library/Application Support/patchd", "-x", "a<b&c"}, "/Library/Application Support/patchd")

	// O plist é XML bem formado e os argumentos chegam intactos depois do escape.
	var doc struct {
		Dict struct {
			Strings []string `xml:"array>string"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal([]byte(p), &doc); err != nil {
		t.Fatalf("plist inválido: %v\n%s", err, p)
	}
	quer := []string{"/usr/local/sbin/patchd-agent", "service", "run", "-data-dir", "/Library/Application Support/patchd", "-x", "a<b&c"}
	if strings.Join(doc.Dict.Strings, "|") != strings.Join(quer, "|") {
		t.Errorf("ProgramArguments = %q", doc.Dict.Strings)
	}
	for _, trecho := range []string{"a&lt;b&amp;c", "<key>PATCHD_SERVICE_MANAGER</key>", "<key>KeepAlive</key>\n\t<true/>",
		"/Library/Application Support/patchd/logs/stderr.log"} {
		if !strings.Contains(p, trecho) {
			t.Errorf("o plist deveria conter %q", trecho)
		}
	}
}

// Remover um programa do Mac nunca desliga o próprio agente, mesmo que o programa traga um serviço com o nome dele.
func TestORemovedorConheceOServicoDoAgente(t *testing.T) {
	if !macremove.Untouchable(launchdLabel) {
		t.Errorf("o removedor levaria embora o serviço %s", launchdLabel)
	}
	if !strings.Contains(launchdPlist("/x", nil, "/y"), "<string>"+launchdLabel+"</string>") {
		t.Error("o serviço não se chama como o launchdLabel diz")
	}
	if macremove.Untouchable("com.exemplo.servico") {
		t.Error("o serviço de um programa comum ficaria para trás")
	}
}

// O temporizador precisa voltar com o computador e repetir; e o motivo só aparece quando o systemd deu um.
func TestTemporizadorEMotivoDoSystemd(t *testing.T) {
	for _, linha := range []string{"OnBootSec=5min\n", "OnUnitActiveSec=5min\n", "WantedBy=timers.target\n"} {
		if !strings.Contains(recoveryTimer, linha) {
			t.Errorf("falta %q em:\n%s", linha, recoveryTimer)
		}
	}
	for resultado, quer := range map[string]string{"oom-kill": "memória", "signal": "sinal", "core-dump": "quebrou"} {
		if veio := systemdWhy(resultado); !strings.Contains(veio, quer) {
			t.Errorf("%s: %q", resultado, veio)
		}
	}
	for _, resultado := range []string{"success", "exit-code", ""} {
		if veio := systemdWhy(resultado); veio != "" {
			t.Errorf("%q não diz nada a quem lê, e veio %q", resultado, veio)
		}
	}
}
