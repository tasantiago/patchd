package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

func (n navegador) inventarioCom(m pcDeTeste, sistema, nome, serie string, programas ...string) {
	n.t.Helper()
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v1", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "windows", Name: sistema, Version: "25H2", Hostname: nome},
		Hardware: &protocol.Hardware{Manufacturer: "Fabricante", Model: "Modelo 1", SerialNumber: serie}}
	for _, p := range programas {
		inv.Software = append(inv.Software, protocol.Software{Name: p, Version: "1.0", Scope: "machine", Source: "registry"})
	}
	inv.Hash, _ = inv.ContentHash()
	b, _ := json.Marshal(inv)
	if r := envia(n.h, "POST", "/api/v1/agent/inventory", m.cred, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
		n.t.Fatalf("inventário de %s: %d %s", nome, r.Code, r.Body)
	}
}

// prontaParaEntregar: um computador que foi formatado e voltou, com a ficha dele.
func (n navegador) prontaParaEntregar(st *store.Memory) (p string, nova pcDeTeste) {
	n.t.Helper()
	velha := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventarioCom(velha, "Windows 10 Pro", "PC-041200", "ABC1200", "Editor de textos", "Leitor de PDF", "Sistema antigo <x>")
	p = n.fichaPronta(url.Values{"maquina": {velha.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}, "sala": {"SALA 712"}, "pessoa": {"Rui Lima"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	nova = n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "WIN-7H2K9QX1P3L")
	n.inventarioCom(nova, "Windows 11 Pro", "WIN-7H2K9QX1P3L", "ABC1200", "Editor de textos")
	return p, nova
}

func TestProvisionamentoEntrega(t *testing.T) {
	ctx := context.Background()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	espera := n.fichaPronta(url.Values{"tombo": {"77"}, "nome": {"PC-77"}})
	if r := pagina(h, "GET", espera+"/entrega", sessaoTeste, nil); r.Code != http.StatusSeeOther {
		t.Errorf("relatório antes de o computador voltar: %d", r.Code)
	}
	p, nova := n.prontaParaEntregar(st)
	src.fleet.Machines = []protocol.ComplianceStatus{{MachineID: nova.id, Hostname: "WIN-7H2K9QX1P3L", OS: "Windows 11 Pro", State: "faltando", Pending: 2, Exploited: 1, PendingUnit: "CVEs"}}
	if err := st.SavePosture(ctx, store.MachinePosture{MachineID: nova.id, Data: *posturaWin(func(p *protocol.Posture) { p.Volumes[0].Encrypted = bp(false) }), SeenAt: time.Now()}, nil); err != nil {
		t.Fatal(err)
	}
	// O que a pessoa procura primeiro: as impressoras e as pastas de rede de antes que ainda não estão neste.
	antes, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{MachineID: nova.id})
	diagnostico := func(id string, job int64, d protocol.Diagnosis) {
		t.Helper()
		d.CollectedAt = time.Now().UTC()
		if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: job, MachineID: id, ReceivedAt: time.Now(), Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	diagnostico(antes[0].MachineID, 1, protocol.Diagnosis{Printing: &protocol.DiagPrinting{Printers: []protocol.DiagPrinter{{Name: "Andar 7 <cor>", Default: true}, {Name: "Microsoft Print to PDF"}, {Name: "Sala 712"}}},
		Shares: []protocol.DiagShare{{Person: `EXEMPLO\rui.lima`, Drive: "M:", Path: `\\arquivos.exemplo.local\protocolo`}, {Person: `EXEMPLO\ana.souza`, Drive: "P:", Path: `\\ARQUIVOS.exemplo.local\protocolo\`}, {Path: `\\arquivos.exemplo.local\geral`}}})
	diagnostico(nova.id, 2, protocol.Diagnosis{Printing: &protocol.DiagPrinting{Printers: []protocol.DiagPrinter{{Name: "sala 712"}}}, Shares: []protocol.DiagShare{{Path: `\\arquivos.exemplo.local\geral`}}})
	b := n.ver(sessaoN1, p+"/entrega")
	n.tem("para refazer", b, "Para refazer com a pessoa", "(2)", "Impressora Andar 7 &lt;cor&gt; (a padrão)", `Pasta de rede M: \\arquivos.exemplo.local\protocolo`)
	for _, x := range []string{"Print to PDF", "Sala 712</li>", `\geral</li>`} {
		if strings.Contains(b, x) {
			t.Errorf("para refazer: aparece %q, que é virtual ou já está nele", x)
		}
	}
	n.tem("a ficha leva ao relatório", n.ver(sessaoN1, p), `href="`+p+`/entrega"`, "Conferir e entregar")
	b = n.ver(sessaoN1, p+"/entrega")
	n.tem("relatório", b, "está como WIN-7H2K9QX1P3L; a ficha pede PC-041200", "2 CVEs faltando, 1 com exploração conhecida", "Windows 11 Pro 25H2", "Segurança: ", "Ele tinha antes, e não tem agora", "Leitor de PDF", "Sistema antigo &lt;x&gt;",
		"Registrar a entrega", "a entrega sai assim mesmo", "Formatação autorizada", "Voltou formatado")
	if strings.Contains(b, "<li>Editor de textos</li>") {
		t.Error("o programa que ele tem aparece como perdido")
	}
	if strings.Contains(n.ver(sessaoTeste, p+"/entrega"), "Registrar a entrega") {
		t.Error("a leitura vê o formulário da entrega")
	}
	certo := func() url.Values {
		return url.Values{"recebeu": {"Rui Lima"}, "setor": {"PROTOCOLO"}, "sala": {"SALA 900"}, "predio": {"PREDIO SEDE"}, "pessoa": {"Rui Lima"}, "observacao": {"vai com o monitor"}, "ciente": {"sim"}}
	}
	if c, _, _ := n.manda(sessaoTeste, p+"/entregar", certo()); c != http.StatusForbidden {
		t.Errorf("a leitura entregou: %d", c)
	}
	for _, x := range []struct{ k, v, quer string }{{"recebeu", "x", "diga quem recebeu"}, {"ciente", "", "não estão conformes"}, {"sala", strings.Repeat("a", 201), "a sala"}} {
		f := certo()
		f.Set(x.k, x.v)
		if c, _, b := n.manda(sessaoN1, p+"/entregar", f); c != http.StatusUnprocessableEntity || !strings.Contains(b, x.quer) {
			t.Errorf("%s: %d, sem %q", x.k, c, x.quer)
		}
	}
	if _, loc, _ := n.manda(sessaoN1, espera+"/entregar", certo()); !strings.Contains(loc, "não está pronta para entregar") {
		t.Errorf("entregar a que não voltou: %s", loc)
	}
	if c, loc, b := n.manda(sessaoN1, p+"/entregar", certo()); c != http.StatusSeeOther || !strings.HasSuffix(loc, "/entrega?feito=entregue") {
		t.Fatalf("entregar: %d %s %s", c, loc, b)
	}
	// Depois de entregue, o relatório não muda com o computador.
	src.fleet.Machines[0].State = "em_dia"
	n.inventarioCom(nova, "Windows 11 Pro", "PC-041200", "ABC1200", "Leitor de PDF")
	b = n.ver(sessaoTeste, p+"/entrega?feito=entregue")
	n.tem("entregue", b, "Entrega registrada", "a Rui Lima", "está como WIN-7H2K9QX1P3L", "2 CVEs faltando", "vai com o monitor", "Sala 900", "Foi entregue assim", "Leitor de PDF", "Impressora Andar 7")
	n.tem("a ficha", n.ver(sessaoTeste, p), "Entregue em", "a Rui Lima", "Relatório de entrega", "sem estar conforme")
	if c, loc, _ := n.manda(sessaoN1, p+"/entregar", certo()); c != http.StatusSeeOther || !strings.Contains(loc, "não está pronta") {
		t.Errorf("entregar duas vezes: %s", loc)
	}
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{MachineID: nova.id}); len(l) != 1 || l[0].State != provision.Delivered || l[0].Room != "SALA 900" {
		t.Errorf("ficha: %+v", l)
	}
	if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.entregar"}); len(l) != 1 || !strings.Contains(l[0].Detail, "recebeu Rui Lima") {
		t.Errorf("auditoria: %+v", l)
	}
	n.tem("linha do tempo", n.ver(sessaoAdmin, "/painel/maquinas/"+nova.id+"?aba=tempo"), "Entregue a Rui Lima")
}

// Tudo no lugar: a entrega não pede ciência de nada.
func TestProvisionamentoEntregaConforme(t *testing.T) {
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src))
	n := navegador{t, h}
	p, nova := n.prontaParaEntregar(st)
	n.inventarioCom(nova, "Windows 11 Pro", "PC-041200", "ABC1200", "Editor de textos")
	src.fleet.Machines = []protocol.ComplianceStatus{{MachineID: nova.id, State: "em_dia"}}
	if err := st.SavePosture(context.Background(), store.MachinePosture{MachineID: nova.id, Data: *posturaWin(func(*protocol.Posture) {}), SeenAt: time.Now()}, nil); err != nil {
		t.Fatal(err)
	}
	b := n.ver(sessaoAdmin, p+"/entrega")
	if !strings.Contains(b, "Tudo conforme") || strings.Contains(b, `name="ciente"`) {
		i := strings.Index(b, "Conferência</h2>")
		t.Fatalf("não está conforme: %.2500s", b[max(i, 0):])
	}
	if _, loc, _ := n.manda(sessaoAdmin, p+"/entregar", url.Values{"recebeu": {"Rui Lima"}}); !strings.HasSuffix(loc, "feito=entregue") {
		t.Errorf("entregar: %s", loc)
	}
}

// No Fedora e no RHEL, a edição da imagem é o grupo de programas do instalador: não é o nome do sistema, e não deixa a entrega pendente.
func TestProvisionamentoEntregaLinux(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", url.Values{"nome": {"Fedora 45"}, "sistema": {"linux"}, "instalador": {"kickstart"}, "edicao": {"workstation-product-environment"}, "arquitetura": {"amd64"}, "em-uso": {"sim"}}); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p := n.fichaPronta(url.Values{"serie": {"FED1"}, "nome": {"lab-01"}})
	m := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "FED1", "lab-01")
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v1", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "linux", Name: "Fedora Linux", Version: "45", Hostname: "lab-01"}}
	inv.Hash, _ = inv.ContentHash()
	b, _ := json.Marshal(inv)
	if r := envia(h, "POST", "/api/v1/agent/inventory", m.cred, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
		t.Fatalf("inventário: %d %s", r.Code, r.Body)
	}
	s := n.ver(sessaoAdmin, p+"/entrega")
	n.tem("entrega", s, "Fedora Linux 45")
	if strings.Contains(s, "a imagem da ficha é") {
		t.Error("o grupo de programas foi comparado com o nome do sistema")
	}
	// Voltou com outra distribuição: a mesma família não basta.
	outra := inv
	outra.OS.ID, outra.OS.Name, outra.OS.Version, outra.CollectedAt = "debian", "Debian GNU/Linux", "13", time.Now().UTC()
	outra.Hash, _ = outra.ContentHash()
	b, _ = json.Marshal(outra)
	if r := envia(h, "POST", "/api/v1/agent/inventory", m.cred, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
		t.Fatalf("inventário: %d %s", r.Code, r.Body)
	}
	n.tem("outra distribuição", n.ver(sessaoAdmin, p+"/entrega"), "Debian GNU/Linux 13; a imagem da ficha é Fedora")
	// O que o agente não soube dizer não é conforme; e, no Linux, o SELinux e o AppArmor desligados aparecem.
	for _, c := range []struct{ mac, diz, nao string }{{"", "o agente não soube dizer", "conferências em ordem"}, {"nenhum", "Segurança: SELinux ou AppArmor", "não soube dizer"}, {"SELinux", "1 conferência em ordem", "Segurança: SELinux"}} {
		if err := st.SavePosture(context.Background(), store.MachinePosture{MachineID: m.id, Data: protocol.Posture{OS: "linux", MAC: c.mac}, SeenAt: time.Now()}, nil); err != nil {
			t.Fatal(err)
		}
		if s := n.ver(sessaoAdmin, p+"/entrega"); !strings.Contains(s, c.diz) || strings.Contains(s, c.nao) {
			t.Errorf("com %q, a entrega não diz %q, ou diz %q", c.mac, c.diz, c.nao)
		}
	}
}

// O domínio na conferência: só quando a imagem pede um, e pelo que o último diagnóstico do computador viu.
func TestProvisionamentoEntregaNoDominio(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("dominio", "exemplo.local")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p, nova := n.prontaParaEntregar(st)
	n.tem("sem diagnóstico", n.ver(sessaoAdmin, p+"/entrega"), "faça o diagnóstico do computador para conferir se ele está no exemplo.local")
	sim, nao := true, false
	for i, c := range []struct {
		viu protocol.DiagDomain
		diz string
	}{
		{protocol.DiagDomain{}, "fora do domínio; a imagem pede o exemplo.local"},
		{protocol.DiagDomain{Joined: true, Name: "outro.local", SecureChannel: &sim}, "no domínio outro.local; a imagem pede o exemplo.local"},
		{protocol.DiagDomain{Joined: true, Name: "exemplo.local", SecureChannel: &nao}, "no domínio exemplo.local, e o controlador não o reconhece"},
		{protocol.DiagDomain{Joined: true, Name: "EXEMPLO.local", SecureChannel: &sim}, "EXEMPLO.local"},
	} {
		if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: int64(i + 1), MachineID: nova.id, Data: protocol.Diagnosis{Domain: &c.viu}, ReceivedAt: time.Now().Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
		n.tem(c.diz, n.ver(sessaoAdmin, p+"/entrega"), c.diz)
	}
	// A ficha foi autorizada com o domínio: tirá-lo da imagem depois não muda o que se confere nela.
	img.Set("id", "1")
	img.Set("dominio", "")
	if c, loc, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("tirar o domínio: %d %s %s", c, loc, b)
	}
	n.tem("o que foi autorizado", n.ver(sessaoAdmin, p+"/entrega"), "EXEMPLO.local")
}

// Sem domínio na imagem, a conferência não fala dele.
func TestProvisionamentoEntregaSemDominio(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p, nova := n.prontaParaEntregar(st)
	sim := true
	if err := st.SaveDiagnosis(context.Background(), store.MachineDiagnosis{JobID: 1, MachineID: nova.id, Data: protocol.Diagnosis{Domain: &protocol.DiagDomain{Joined: true, Name: "exemplo.local", SecureChannel: &sim}}, ReceivedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(n.ver(sessaoAdmin, p+"/entrega"), "exemplo.local") {
		t.Error("a conferência fala do domínio sem que a imagem peça")
	}
}
