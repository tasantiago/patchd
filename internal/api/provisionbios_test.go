package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// docs/provisionamento.md, "A BIOS": com o pen drive bloqueado na BIOS, a ficha avisa e libera antes de alguém ir até o computador; na volta, a senha da placa está
// na guarda do registro de antes, e a entrega a traz e aplica o padrão, com um clique.
func TestABIOSNaFicha(t *testing.T) {
	ctx := t.Context()
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	_, jobPriv, _ := jobs.GenerateKey()
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	h, st, _ := ambientePaginas(t, api.WithBIOSEscrow(guarda), api.WithJobKey(jobPriv), api.WithPublicURL("https://patchd.exemplo:8443"),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	n := navegador{t, h}
	sim, nao, seq := true, false, 0
	bios := func(m pcDeTeste, usb, wol string) {
		t.Helper()
		seq++
		if _, err := st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: "b" + strconv.Itoa(seq), OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "PC-041200"},
			Hardware: &protocol.Hardware{Manufacturer: "HP", Model: "HP ProDesk 600 G5", SerialNumber: "ABC1200", BIOSVersion: "R07 Ver. 02.09.00", BIOSDate: "20210310", Sources: []string{},
				Firmware: &protocol.Firmware{Mode: protocol.FirmwareUEFI, Interface: protocol.FirmwareHP, AdminPassword: &sim, SureAdmin: &nao, Settings: []protocol.BIOSSetting{
					{Name: "Wake On LAN", Kind: protocol.BIOSKindEnum, Value: wol, Possible: []string{"Disable", "Boot to Network", "Boot to Hard Drive"}},
					{Name: "USB Storage Boot", Kind: protocol.BIOSKindEnum, Value: usb, Possible: []string{"Disable", "Enable"}}}}}}); err != nil {
			t.Fatal(err)
		}
		e := estadoTeste()
		e.BoxKey = machinebox.EncodePublic(caixaPub)
		if err := st.SaveHostState(ctx, m.id, e, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	// pediu: o último job da máquina, com a senha aberta pela caixa dela.
	pediu := func(m pcDeTeste) (int64, map[string]string, string) {
		t.Helper()
		l, _ := st.Jobs(ctx, m.id, 1)
		if len(l) == 0 {
			return 0, nil, ""
		}
		j, _, _ := st.JobForMachine(ctx, m.id, l[0].ID)
		var full jobs.Job
		_ = json.Unmarshal([]byte(j.Payload), &full)
		p, err := jobs.ParseBIOSSettingsParams(full.Params)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, c := range p.Changes {
			out[c.Name] = c.Value
		}
		sealed, _ := base64.StdEncoding.DecodeString(p.Password)
		pw, err := machinebox.Open(caixa, machinebox.PurposeBIOSConfig, sealed)
		if err != nil {
			t.Fatalf("a senha não abre na caixa da máquina: %v", err)
		}
		return j.ID, out, string(pw)
	}

	velho := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", "3f2504e0-4f89-41d3-9a0c-0305e82c3301", "ABC1200", "PC-041200")
	bios(velho, "Disable", "Boot to Hard Drive")
	const senha = "abcdefghjkmn"
	pw := senha
	if biospw.Check(pw) != nil {
		pw, _ = biospw.Generate()
	}
	env, err := biospw.Seal(guardaPub, velho.id, pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.InheritBIOSPassword(ctx, store.BIOSPassword{MachineID: velho.id, Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), CreatedAt: time.Now(), CreatedBy: "ti"}); err != nil || !ok {
		t.Fatal(ok, err)
	}

	img := imagemWindows()
	n.manda(sessaoAdmin, "/painel/imagens", img)
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "maquina": {velho.id}})
	acao := func(s, a string) (int, string) {
		c, loc, _ := n.manda(s, p+"/bios", url.Values{"acao": {a}})
		return c, loc
	}
	if _, loc := acao(sessaoAdmin, "liberar"); !strings.Contains(loc, "erro=") {
		t.Errorf("sem autorização, não muda nada: %s", loc)
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	if b := n.ver(sessaoAdmin, p); !strings.Contains(b, "não inicia por pen drive") || !strings.Contains(b, "Liberar o pen drive na BIOS") {
		t.Fatal("a ficha não avisou do pen drive bloqueado")
	}
	if c, _ := acao(sessaoTeste, "liberar"); c != http.StatusForbidden {
		t.Errorf("quem só lê mudou a BIOS: %d", c)
	}
	if _, loc := acao(sessaoAdmin, "liberar"); !strings.HasSuffix(loc, "?feito=bios") {
		t.Fatalf("liberar: %s", loc)
	}
	job, mudou, usada := pediu(velho)
	if len(mudou) != 1 || mudou["USB Storage Boot"] != "Enable" || usada != pw {
		t.Errorf("o pedido: %v, senha certa: %v", mudou, usada == pw)
	}
	n.tem("a caminho", n.ver(sessaoAdmin, p), "está a caminho deste computador")
	_, _ = st.DeliverJobs(ctx, velho.id, time.Now().UTC())
	_, _ = st.FinishJob(ctx, job, jobs.StateDone, "gravada", time.Now().UTC())
	n.tem("gravado, à espera do reinício", n.ver(sessaoAdmin, p), "passa a valer quando este computador reiniciar")
	bios(velho, "Enable", "Boot to Hard Drive")
	if b := n.ver(sessaoAdmin, p); strings.Contains(b, `id="bios"`) {
		t.Error("liberado, não há mais o que dizer")
	}

	// Formatado: volta com um registro novo, a mesma placa, a mesma senha.
	novo := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000002", "3f2504e0-4f89-41d3-9a0c-0305e82c3301", "ABC1200", "PC-041200")
	n.inventarioCom(novo, "Windows 11 Pro", "PC-041200", "ABC1200")
	bios(novo, "Enable", "Disable")
	e := p + "/entrega"
	b := n.ver(sessaoAdmin, e)
	n.tem("a entrega", b, "a senha está na guarda do registro de antes; inicia por pen drive; não liga pela rede", "Aplicar o padrão")
	if b := n.ver(sessaoAdmin, "/painel/maquinas/60ef97e4-0001?aba=bios"); strings.Contains(b, `id="bios-antes"`) {
		t.Error("a máquina que não foi formatada não tem senha a trazer")
	}
	if _, loc := acao(sessaoAdmin, "padrao"); !strings.HasSuffix(loc, "?feito=bios") {
		t.Fatalf("aplicar: %s", loc)
	}
	job, mudou, usada = pediu(novo)
	if len(mudou) != 2 || mudou["USB Storage Boot"] != "Disable" || mudou["Wake On LAN"] != "Boot to Hard Drive" || usada != pw {
		t.Errorf("o padrão: %v, senha certa: %v", mudou, usada == pw)
	}
	if l, _ := st.BIOSPasswords(ctx, novo.id); len(l) != 1 || l[0].State != store.BIOSActive || !strings.Contains(l[0].Result, "registro de antes") {
		t.Errorf("a guarda do registro novo: %+v", l)
	}
	if l, _ := st.BIOSPasswords(ctx, velho.id); len(l) != 1 || l[0].State != store.BIOSActive {
		t.Errorf("a do antigo é a história, e não muda: %+v", l)
	}
	n.tem("o ajuste a caminho", n.ver(sessaoAdmin, e), "(o ajuste está a caminho)")
	_, _ = st.DeliverJobs(ctx, novo.id, time.Now().UTC())
	_, _ = st.FinishJob(ctx, job, jobs.StateDone, "gravada", time.Now().UTC())
	n.tem("gravado", n.ver(sessaoAdmin, e), "pen drive bloqueado a partir do próximo reinício")
	bios(novo, "Disable", "Boot to Hard Drive")
	b = n.ver(sessaoAdmin, e)
	n.tem("no padrão", b, "senha guardada; pen drive bloqueado; liga pela rede")
	if strings.Contains(b, "Aplicar o padrão") {
		t.Error("não há mais o que aplicar")
	}
	if _, loc := acao(sessaoAdmin, "padrao"); !strings.Contains(loc, "erro=") {
		t.Errorf("de novo, sem nada a mudar: %s", loc)
	}
	// A mínima do modelo.
	if err := st.SetBIOSMinimum(ctx, store.BIOSMinimum{Model: "hp prodesk 600 g5", Name: "HP ProDesk 600 G5", Version: "R07 Ver. 02.19.00", Released: time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC), SetBy: "ti", SetAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	n.tem("abaixo da mínima", n.ver(sessaoAdmin, e), "abaixo da mínima deste modelo, R07 Ver. 02.19.00")
	for _, ac := range []string{"bios.senha.herdar", "bios.config.job"} {
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: ac, Limit: 5}); len(ev) == 0 || strings.Contains(ev[0].Detail, pw) {
			t.Errorf("trilha de %s: %+v", ac, ev)
		}
	}
	if c, _ := acao(sessaoAdmin, "apagar"); c != http.StatusBadRequest {
		t.Errorf("ação inventada: %d", c)
	}
}
