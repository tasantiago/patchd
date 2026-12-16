package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O pedido de permissão do terminal pelo Telegram e a permissão no comando.
func TestParametrosDaPerguntaDoTerminal(t *testing.T) {
	agora := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	bom := TerminalAskParams{Session: strings.Repeat("cd", 16), Until: agora.Add(TerminalAskFor), By: "thyago", Reason: "chamado 1234: impressora sumiu"}
	raw, _ := json.Marshal(bom)
	p, err := ParseTerminalAskParams(raw)
	if err != nil || p != bom || !KnownType(TypeTerminalAsk) {
		t.Fatalf("%+v %v", p, err)
	}
	if err := checkParams(Job{Type: TypeTerminalAsk, Params: raw}); err != nil {
		t.Fatalf("checkParams: %v", err)
	}
	for nome, mexe := range map[string]func(*TerminalAskParams){
		"sessão curta":  func(p *TerminalAskParams) { p.Session = "abc" },
		"sessão maiúsc": func(p *TerminalAskParams) { p.Session = strings.Repeat("CD", 16) },
		"sem prazo":     func(p *TerminalAskParams) { p.Until = time.Time{} },
		"sem quem":      func(p *TerminalAskParams) { p.By = "" },
		"motivo linha":  func(p *TerminalAskParams) { p.Reason = "a\nb" },
		"motivo longo":  func(p *TerminalAskParams) { p.Reason = strings.Repeat("x", 201) },
	} {
		p := bom
		mexe(&p)
		raw, _ := json.Marshal(p)
		if _, err := ParseTerminalAskParams(raw); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if _, err := ParseTerminalAskParams(json.RawMessage(`{"session":"` + bom.Session + `","extra":1}`)); err == nil {
		t.Error("campo desconhecido aceito")
	}
	// O prazo, pelo relógio de quem executa.
	if err := bom.CheckWindow(agora); err != nil {
		t.Errorf("janela boa: %v", err)
	}
	if err := bom.CheckWindow(agora.Add(TerminalAskFor)); err == nil {
		t.Error("prazo vencido aceito")
	}
	longo := bom
	longo.Until = agora.Add(2 * time.Hour)
	if err := longo.CheckWindow(agora); err == nil {
		t.Error("janela de 2 h aceita")
	}

	// O comando com a permissão: o mesmo formato da sessão; vazio continua valendo (o painel).
	c := CommandParams{Shell: ShellPowerShell, Command: "Get-Service spooler", TimeoutSec: 60, Consent: bom.Session}
	raw, _ = json.Marshal(c)
	if got, err := ParseCommandParams(raw); err != nil || got != c {
		t.Fatalf("comando com permissão: %+v %v", got, err)
	}
	c.Consent = "nao-hex"
	if err := c.Validate(); err == nil {
		t.Error("permissão inválida aceita")
	}
	c.Consent = ""
	raw, _ = json.Marshal(c)
	if strings.Contains(string(raw), "consent") {
		t.Errorf("o comando do painel mudou de formato: %s", raw)
	}
}

// A remoção de pacote do Linux: o método pacote sai da origem do inventário; os protegidos e
// as instalações de usuário não; a regularização do Windows não aceita o método pacote.
func TestRemocaoDePacoteDoLinux(t *testing.T) {
	p, err := UninstallParamsFor(protocol.Software{Name: "vlc", Version: "3.0.21-1", Scope: "machine", Source: protocol.SourceDpkg})
	if err != nil || p.Method != protocol.UninstallPackage || p.Key != protocol.SourceDpkg || p.Name != "vlc" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err := UninstallParamsFor(protocol.Software{Name: "gimp", Scope: "machine", Source: protocol.SourceRPM}); err != nil || p.Method != protocol.UninstallPackage {
		t.Errorf("rpm: %+v %v", p, err)
	}
	for _, nome := range []string{"linux-image-6.8.0-31-generic", "systemd", "sudo", "openssh-server", "kernel-core", "patchd-agent", "libc6", "linux-generic", "linux-headers-generic", "sssd", "libpam-sss", "gdm3", "ubuntu-desktop", "wpasupplicant"} {
		if _, err := UninstallParamsFor(protocol.Software{Name: nome, Scope: "machine", Source: protocol.SourceDpkg}); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	for nome, e := range map[string]ReplaceEntry{
		"origem estranha": {Name: "vlc", Key: "pkgutil", Method: protocol.UninstallPackage},
		"nome com hífen":  {Name: "-rf", Key: protocol.SourceDpkg, Method: protocol.UninstallPackage},
		"nome com espaço": {Name: "vlc x", Key: protocol.SourceDpkg, Method: protocol.UninstallPackage},
		"com productcode": {Name: "vlc", Key: protocol.SourceDpkg, Method: protocol.UninstallPackage, ProductCode: "{12345678-1234-1234-1234-123456789012}"},
	} {
		if err := (UninstallParams{ReplaceEntry: e}).Validate(); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	// A regularização (terceiros, Windows) não remove pacote.
	if err := (ReplaceEntry{Name: "vlc", Key: protocol.SourceDpkg, Method: protocol.UninstallPackage}).Validate(); err == nil {
		t.Error("a regularização aceitou o método pacote")
	}
}
