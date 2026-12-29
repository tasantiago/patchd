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
	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// bancadaSenha: um servidor com a guarda ligada, e computadores que vão e voltam da formatação.
type bancadaSenha struct {
	navegador
	st                       *store.Memory
	guarda, guardaPub, caixa []byte
}

func novaBancadaSenha(t *testing.T, opcoes ...api.Option) *bancadaSenha {
	b := &bancadaSenha{}
	b.guarda, _ = machinebox.Generate()
	b.guardaPub, _ = machinebox.Public(b.guarda)
	b.caixa, _ = machinebox.Generate()
	_, jobPriv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, append([]api.Option{api.WithBIOSEscrow(b.guarda), api.WithJobKey(jobPriv)}, opcoes...)...)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	b.navegador, b.st = navegador{t, h}, st
	return b
}

// fala: o agente manda o inventário, com o que a BIOS diz da senha (nil: não diz), pela rota de verdade.
func (b *bancadaSenha) fala(m pcDeTeste, nome, serie, marca string, senha *bool) {
	b.t.Helper()
	e := estadoTeste()
	pub, _ := machinebox.Public(b.caixa)
	e.BoxKey = machinebox.EncodePublic(pub)
	if err := b.st.SaveHostState(b.t.Context(), m.id, e, "192.0.2.1"); err != nil {
		b.t.Fatal(err)
	}
	hw := &protocol.Hardware{Manufacturer: marca, Model: "Modelo 7", SerialNumber: serie, Sources: []string{}}
	if marca == "LENOVO" {
		hw.Firmware = &protocol.Firmware{Mode: protocol.FirmwareUEFI, Interface: protocol.FirmwareLenovo, AdminPassword: senha}
	}
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v1", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Version: "25H2", Hostname: nome}, Hardware: hw}
	inv.Hash, _ = inv.ContentHash()
	body, _ := json.Marshal(inv)
	if r := envia(b.h, "POST", "/api/v1/agent/inventory", m.cred, body); r.Code != http.StatusCreated && r.Code != http.StatusOK {
		b.t.Fatalf("inventário: %d %s", r.Code, r.Body)
	}
}

func (b *bancadaSenha) autorizada(f url.Values) string {
	b.t.Helper()
	p := b.fichaPronta(f)
	b.autoriza(sessaoAdmin, p, url.Values{"confirma": {f.Get("tombo")}, "prazo": {"3"}, "ciente": {"sim"}})
	return p
}

// senha: quem atende pede a senha da ficha, e a lê na tela.
func (b *bancadaSenha) senha(p string) string {
	b.t.Helper()
	r := pagina(b.h, "POST", p+"/bios-senha", sessaoN1, url.Values{})
	m := senhaNaPagina.FindStringSubmatch(r.Body.String())
	if r.Code != http.StatusOK || m == nil || r.Header().Get("Cache-Control") != "no-store" {
		b.t.Fatalf("a senha não apareceu: %d %s %s", r.Code, r.Header().Get("Location"), r.Header().Get("Cache-Control"))
	}
	return strings.ReplaceAll(m[1], " ", "")
}

// gravacoes: os jobs de senha da máquina, do mais novo para o mais antigo, com a de hoje e a nova que cada um leva.
func (b *bancadaSenha) gravacoes(id string) (out []struct {
	id          int64
	antes, nova string
}) {
	b.t.Helper()
	l, _ := b.st.Jobs(b.t.Context(), id, 50)
	for _, j := range l {
		if j.Type != jobs.TypeBIOSPassword {
			continue
		}
		full, _, _ := b.st.JobForMachine(b.t.Context(), id, j.ID)
		var job jobs.Job
		_ = json.Unmarshal([]byte(full.Payload), &job)
		p, err := jobs.ParseBIOSPasswordParams(job.Params)
		if err != nil {
			b.t.Fatal(err)
		}
		abre := func(purpose, s string) string {
			sealed, _ := base64.StdEncoding.DecodeString(s)
			pw, err := machinebox.Open(b.caixa, purpose, sealed)
			if err != nil {
				b.t.Fatalf("não abre na caixa da máquina: %v", err)
			}
			return string(pw)
		}
		out = append(out, struct {
			id          int64
			antes, nova string
		}{j.ID, abre(machinebox.PurposeBIOSCurrent, p.Current), abre(machinebox.PurposeBIOS, p.New)})
	}
	return out
}

func (b *bancadaSenha) termina(m pcDeTeste, job int64, estado, detalhe string) {
	b.t.Helper()
	_, _ = b.st.DeliverJobs(b.t.Context(), m.id, time.Now().UTC())
	if _, err := b.st.FinishJob(b.t.Context(), job, estado, detalhe, time.Now().UTC()); err != nil {
		b.t.Fatal(err)
	}
}

const (
	instalacaoAntes  = "a1b2c3d4-0000-4000-8000-000000000001"
	instalacaoDepois = "a1b2c3d4-0000-4000-8000-000000000002"
)

// docs/bios-senha.md, seção 15: a BIOS sem senha, a ficha gera uma fácil, o técnico a digita, e a rotação parte dela.
func TestSenhaDaBIOSDigitadaNaBancada(t *testing.T) {
	b, ctx, sim, nao := novaBancadaSenha(t), t.Context(), true, false
	velho := b.registraComo(b.st, instalacaoAntes, uuidA, "ABC1200", "PC-041200")
	b.fala(velho, "PC-041200", "ABC1200", "LENOVO", &nao)
	p := b.fichaPronta(url.Values{"maquina": {velho.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	if s := b.ver(sessaoN1, p); strings.Contains(s, "senha-bios") {
		t.Error("antes de autorizar não há o que digitar")
	}
	if _, loc, _ := b.manda(sessaoN1, p+"/bios-senha", nil); !strings.Contains(loc, "erro=") {
		t.Errorf("antes de autorizar: %s", loc)
	}
	b.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	b.tem("a ficha oferece", b.ver(sessaoN1, p), "está sem senha", "Gerar a senha para digitar")
	if s := b.ver(sessaoTeste, p); strings.Contains(s, "bios-senha") {
		t.Error("quem só lê não vê o botão")
	}
	if c, _, _ := b.manda(sessaoTeste, p+"/bios-senha", nil); c != http.StatusForbidden {
		t.Errorf("quem só lê: %d", c)
	}

	facil := b.senha(p)
	if biospw.Check(facil) != nil || b.senha(p) != facil {
		t.Fatalf("a senha não segura: %q", facil)
	}
	r := pagina(b.h, "POST", p+"/bios-senha", sessaoN1, url.Values{}).Body.String()
	b.tem("só a marca dele", r, "Supervisor Password", "F1")
	if strings.Contains(r, "System Password") {
		t.Error("mostrou a da Dell num Lenovo")
	}
	s := b.ver(sessaoN1, p)
	b.tem("gerada", s, "Senha gerada por ana.souza", "Ver a senha de novo")
	if strings.Contains(s, facil) || strings.Contains(s, biospw.Grouped(facil)) {
		t.Fatal("a ficha mostra a senha sem ninguém pedir")
	}
	ev, _ := b.st.AuditEvents(ctx, store.AuditFilter{Action: "bios.senha.ficha", Limit: 9})
	if len(ev) != 3 || ev[2].Username != "ana.souza" || !strings.Contains(ev[2].Detail, "gerada") || !strings.Contains(ev[0].Detail, "mostrada de novo") {
		t.Errorf("trilha: %+v", ev)
	}
	// Digitada antes de formatar, com o agente de antes ainda vivo: nada muda até ele voltar.
	b.fala(velho, "PC-041200", "ABC1200", "LENOVO", &sim)
	if l, _ := b.st.BIOSPasswords(ctx, velho.id); len(l) != 0 {
		t.Errorf("o registro que vai sumir não recebe a senha: %+v", l)
	}

	// Voltou, e ninguém a digitou direito: a ficha e a entrega dizem, e nada é pedido.
	novo := b.registraComo(b.st, instalacaoDepois, uuidA, "ABC1200", "PC-041200")
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &nao)
	b.tem("sem senha na volta", b.ver(sessaoN1, p), "a BIOS continua sem senha")
	b.tem("a entrega leva à ficha", b.ver(sessaoN1, p+"/entrega"), "sem senha de administrador", p+"#senha-bios")
	if l := b.gravacoes(novo.id); len(l) != 0 {
		t.Fatalf("sem senha na BIOS não há troca: %+v", l)
	}

	// Digitada: entra na guarda como a de hoje, e a definitiva sai na hora, com ela como a atual.
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &sim)
	g := b.gravacoes(novo.id)
	if len(g) != 1 || g[0].antes != facil || g[0].nova == facil || biospw.Check(g[0].nova) != nil {
		t.Fatalf("a troca: %+v", g)
	}
	l, _ := b.st.BIOSPasswords(ctx, novo.id)
	if len(l) != 2 || l[1].State != store.BIOSActive || l[1].Reveals != 1 || l[1].CreatedBy != "ana.souza" || l[0].State != store.BIOSPending || l[0].CreatedBy != "ana.souza" {
		t.Fatalf("a guarda: %+v", l)
	}
	if pw, err := biospw.Open(b.guarda, novo.id, l[1].Escrow); err != nil || pw != facil {
		t.Error("a da guarda é a digitada:", err)
	}
	b.tem("a caminho", b.ver(sessaoN1, p), "a definitiva a substitui em seguida")
	b.fala(novo, "PC-041200-B", "ABC1200", "LENOVO", &sim) // outro inventário no meio
	if n := len(b.gravacoes(novo.id)); n != 1 {
		t.Errorf("uma troca só: %d", n)
	}
	b.termina(novo, g[0].id, jobs.StateDone, "gravada")
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &sim)
	s = b.ver(sessaoN1, p)
	b.tem("trocada", s, "já foi trocada pela definitiva")
	if strings.Contains(s, "Ver a senha de novo") {
		t.Error("não há mais o que ver")
	}
	if _, loc, _ := b.manda(sessaoN1, p+"/bios-senha", nil); !strings.Contains(loc, "erro=") {
		t.Errorf("a senha velha continua aparecendo: %s", loc)
	}
	b.tem("a entrega", b.ver(sessaoN1, p+"/entrega"), "senha guardada")
	if abertas, _ := b.st.OpenProvisionBIOS(ctx, ""); len(abertas) != 0 {
		t.Errorf("trocada, a ficha não espera mais: %+v", abertas)
	}
	if ev, _ := b.st.AuditEvents(ctx, store.AuditFilter{Limit: 200}); len(ev) == 0 {
		t.Fatal("sem trilha")
	} else {
		adotou := false
		for _, e := range ev {
			adotou = adotou || e.Action == "bios.senha.adotar" && e.Target == novo.id
			for _, pw := range []string{facil, g[0].nova} {
				if strings.Contains(e.Detail, pw) || strings.Contains(e.Detail, biospw.Grouped(pw)) {
					t.Fatalf("a senha está na trilha: %s", e.Action)
				}
			}
		}
		if !adotou {
			t.Error("falta bios.senha.adotar")
		}
	}
}

// Digitou outra coisa: a placa recusa uma vez, ninguém insiste, e a troca automática do parque não para por isso.
func TestSenhaDaBIOSDigitadaErrada(t *testing.T) {
	b, sim := novaBancadaSenha(t), true
	p := b.autorizada(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	b.tem("o patchd não o conhece", b.ver(sessaoN1, p), "A BIOS está sem senha?")
	facil := b.senha(p)
	b.tem("sem saber a marca, mostra as três", pagina(b.h, "POST", p+"/bios-senha", sessaoN1, url.Values{}).Body.String(), "HP", "Dell", "Lenovo", "F10", "F2")
	novo := b.registraComo(b.st, instalacaoDepois, uuidA, "ABC1200", "PC-041200")
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &sim)
	g := b.gravacoes(novo.id)
	if len(g) != 1 || g[0].antes != facil {
		t.Fatalf("a troca: %+v", g)
	}
	b.termina(novo, g[0].id, jobs.StateFailed, "acesso negado: a senha atual não confere")
	for i := range 3 {
		b.fala(novo, "PC-041200-"+strconv.Itoa(i), "ABC1200", "LENOVO", &sim)
	}
	if n := len(b.gravacoes(novo.id)); n != 1 {
		t.Errorf("errar de novo trava a placa: %d tentativas", n)
	}
	b.tem("a ficha diz", b.ver(sessaoN1, p), "A BIOS recusou a troca", "Ver a senha de novo")
	b.tem("a entrega também", b.ver(sessaoAdmin, p+"/entrega"), "recusou a troca da senha", p+"#senha-bios")
	if b.senha(p) != facil {
		t.Error("ainda é preciso vê-la, para acertar na tela")
	}
	if hs, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoPassword); len(hs) != 0 {
		t.Errorf("um erro de digitação parou o parque: %+v", hs)
	}
}

// Com as trocas automáticas paradas, a senha digitada vai para a guarda e espera; ficha cancelada e refeita usa a mesma senha.
func TestSenhaDaBIOSParadaEFichaRefeita(t *testing.T) {
	b, ctx, sim, nao := novaBancadaSenha(t), t.Context(), true, false
	velho := b.registraComo(b.st, instalacaoAntes, uuidA, "ABC1200", "PC-041200")
	b.fala(velho, "PC-041200", "ABC1200", "LENOVO", &nao)
	f := url.Values{"maquina": {velho.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}}
	p := b.autorizada(f)
	facil := b.senha(p)
	b.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"não vai mais ser formatado hoje"}})
	b.tem("cancelada, ainda dá para ver", b.ver(sessaoN1, p), "Ver a senha de novo")
	p2 := b.autorizada(f)
	if p2 == p || b.senha(p2) != facil {
		t.Fatal("a BIOS pode ter a senha da ficha de antes: é ela que vale")
	}
	b.tem("a de antes diz para onde foi", b.ver(sessaoN1, p), "passou para outra")

	if _, err := b.st.HoldBIOSAuto(ctx, store.BIOSAutoPassword, biosauto.Stop{Scope: biosauto.All, Reason: "três falhas"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	novo := b.registraComo(b.st, instalacaoDepois, uuidA, "ABC1200", "PC-041200")
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &sim)
	if l, _ := b.st.BIOSPasswords(ctx, novo.id); len(l) != 1 || l[0].State != store.BIOSActive || len(b.gravacoes(novo.id)) != 0 {
		t.Errorf("parado: guarda e espera: %+v", l)
	}
	if _, err := b.st.ResumeBIOSAuto(ctx, store.BIOSAutoPassword, biosauto.All, "ana", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b.fala(novo, "PC-041200-B", "ABC1200", "LENOVO", &sim)
	if g := b.gravacoes(novo.id); len(g) != 1 || g[0].antes != facil {
		t.Errorf("solto, segue: %+v", g)
	}
}

// Onde não cabe: computador que já tem senha, máquina virtual, servidor sem a guarda. E a senha perdida do registro de antes não volta como se valesse.
func TestSenhaDaBIOSOndeNaoCabe(t *testing.T) {
	sim, nao := true, false
	for nome, c := range map[string]struct {
		marca string
		senha *bool
	}{"já tem senha": {"LENOVO", &sim}, "máquina virtual": {"QEMU", nil}} {
		b := novaBancadaSenha(t)
		m := b.registraComo(b.st, instalacaoAntes, uuidA, "ABC1200", "PC-041200")
		b.fala(m, "PC-041200", "ABC1200", c.marca, c.senha)
		p := b.autorizada(url.Values{"maquina": {m.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
		if strings.Contains(b.ver(sessaoN1, p), `id="senha-bios"`) {
			t.Errorf("%s: a ficha ofereceu", nome)
		}
		if _, loc, _ := b.manda(sessaoN1, p+"/bios-senha", nil); !strings.Contains(loc, "erro=") {
			t.Errorf("%s: %s", nome, loc)
		}
	}
	h, _, _ := ambientePaginas(t)
	n := navegador{t, h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	if strings.Contains(n.ver(sessaoAdmin, p), `id="senha-bios"`) {
		t.Error("sem a guarda, a ficha ofereceu")
	}

	b := novaBancadaSenha(t)
	velho := b.registraComo(b.st, instalacaoAntes, uuidA, "ABC1200", "PC-041200")
	b.fala(velho, "PC-041200", "ABC1200", "LENOVO", &nao)
	env, _ := biospw.Seal(b.guardaPub, velho.id, "abcd2345efgh")
	if _, ok, err := b.st.InheritBIOSPassword(t.Context(), store.BIOSPassword{MachineID: velho.id, Escrow: env, EscrowKeyID: machinebox.KeyID(b.guardaPub), CreatedAt: time.Now(), CreatedBy: "ti"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	p = b.autorizada(url.Values{"maquina": {velho.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	novo := b.registraComo(b.st, instalacaoDepois, uuidA, "ABC1200", "PC-041200")
	b.fala(novo, "PC-041200", "ABC1200", "LENOVO", &nao)
	b.tem("a que se perdeu", b.ver(sessaoAdmin, p), "Gerar a senha para digitar")
	if _, loc, _ := b.manda(sessaoAdmin, "/painel/maquinas/"+novo.id+"/bios/herdar", nil); !strings.HasSuffix(loc, "bios-config-erro=herdar") {
		t.Errorf("trouxe uma senha que não está mais na BIOS: %s", loc)
	}
}
