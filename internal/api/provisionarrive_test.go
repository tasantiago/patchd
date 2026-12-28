package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// pcDeTeste é um computador de verdade para o servidor: registra-se e manda inventário.
type pcDeTeste struct {
	id, cred string
}

func (n navegador) registraComo(st *store.Memory, instalacao, uuid, serie, nome string) pcDeTeste {
	n.t.Helper()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(context.Background(), hash, "teste", time.Now().Add(time.Hour), 1); err != nil {
		n.t.Fatal(err)
	}
	b, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v1", Evidence: protocol.IdentityEvidence{OSFamily: "windows", InstallID: instalacao, HardwareUUID: uuid, Serial: serie, Hostname: nome}})
	r := envia(n.h, "POST", "/api/v1/enroll", tok, b)
	if r.Code != http.StatusCreated && r.Code != http.StatusOK {
		n.t.Fatalf("registro de %s: %d %s", nome, r.Code, r.Body)
	}
	var out protocol.EnrollResponse
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		n.t.Fatal(err)
	}
	return pcDeTeste{out.MachineID, out.Credential}
}

func (n navegador) inventario(m pcDeTeste, sistema, nome, serie string) {
	n.t.Helper()
	inv := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v1", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "windows", Name: sistema, Hostname: nome},
		Hardware: &protocol.Hardware{Manufacturer: "Fabricante", Model: "Modelo 1", SerialNumber: serie}}
	inv.Hash, _ = inv.ContentHash()
	b, _ := json.Marshal(inv)
	if r := envia(n.h, "POST", "/api/v1/agent/inventory", m.cred, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
		n.t.Fatalf("inventário de %s: %d %s", nome, r.Code, r.Body)
	}
}

const (
	uuidA = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	uuidB = "7d444840-9dc0-11d1-b245-5ffdce74fad2"
	uuidC = "9b2e1c5a-6d3f-4c8e-8a17-2f6b0c4d9e11"
)

// O ciclo inteiro: o computador do parque ganha a ficha, é autorizado, volta com outra instalação, a ficha percebe, e o histórico conta.
func TestProvisionamentoCiclo(t *testing.T) {
	ctx := context.Background()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "41200", Building: "PREDIO SEDE", Unit: "PROTOCOLO"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	velha := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventario(velha, "Windows 10 Pro", "PC-041200", "ABC1200")
	p := n.fichaPronta(url.Values{"maquina": {velha.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}})
	n.tem("antes", n.ver(sessaoTeste, p), "PC-041200 · Windows 10 Pro · Fabricante Modelo 1")
	ficha := func() provision.Order {
		t.Helper()
		l, err := st.ProvisionOrders(ctx, store.ProvisionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return l[len(l)-1]
	}
	// O computador de antes continua falando, e um vizinho entra: nenhum dos dois é a volta.
	n.inventario(velha, "Windows 10 Pro", "PC-041200", "ABC1200")
	n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000002", uuidB, "ABC1201", "PC-041201")
	// Nem a mesma instalação, que perdeu a credencial e se registrou outra vez.
	n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	if o := ficha(); o.State != provision.Prepared {
		t.Fatalf("reconheceu quem não foi formatado: %+v", o)
	}
	if _, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}}); !strings.HasSuffix(loc, "feito=autorizada") {
		t.Fatal(loc)
	}
	// Formatado, com o nome provisório do instalador.
	nova := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "WIN-7H2K9QX1P3L")
	o := ficha()
	if o.State != provision.Installed || o.NewMachineID != nova.id || o.InstalledAt == nil {
		t.Fatalf("não reconheceu a volta: %+v", o)
	}
	n.inventario(nova, "Windows 11 Pro", "WIN-7H2K9QX1P3L", "ABC1200")
	b := n.ver(sessaoAdmin, p)
	n.tem("voltou", b, "O computador voltou", "pronto para entregar", "Ele está na rede como WIN-7H2K9QX1P3L, e a ficha pede PC-041200", "Windows 11 Pro", "/mesclar?origem="+velha.id, "Formatação autorizada")
	if strings.Contains(b, "/pronto") || strings.Contains(b, `id="formatar"`) {
		t.Error("a ficha ainda espera o computador")
	}
	if b := n.ver(sessaoN1, p); strings.Contains(b, "/mesclar") {
		t.Error("o atendimento vê a mescla, que é do administrador")
	}
	n.inventario(nova, "Windows 11 Pro", "PC-041200", "ABC1200")
	if b := n.ver(sessaoAdmin, p); strings.Contains(b, "Ele está na rede como") {
		t.Error("renomeado, o aviso do nome continua")
	}
	src.fleet.Machines = []protocol.ComplianceStatus{{MachineID: nova.id, Hostname: "PC-041200", OS: "Windows 11 Pro", State: "em_dia"}}
	n.tem("linha do tempo", n.ver(sessaoAdmin, "/painel/maquinas/"+nova.id+"?aba=tempo"), "Voltou formatado: Windows 11 Pro 25H2")

	// O histórico: a da ficha uma vez só, embora a identidade do equipamento também a mostre; e a que ninguém registrou.
	n.inventario(n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000004", uuidB, "ABC1201", "PC-041201"), "Windows 11 Pro", "PC-041201", "ABC1201")
	b = n.ver(sessaoTeste, "/painel/provisionamento/historico")
	n.tem("histórico", b, "2 formatações", "1 sem ficha", "Windows 11 Pro 25H2", "PC-041201", "PC-041200 · Windows 10 Pro")
	if strings.Contains(b, "três vezes") {
		t.Error("ninguém foi formatado três vezes")
	}
	n.tem("só as sem ficha", n.ver(sessaoTeste, "/painel/provisionamento/historico?como=fora"), "1 formatação", "PC-041201")
	n.tem("pelo tombo", n.ver(sessaoTeste, "/painel/provisionamento/historico?q=041200&dias=30"), "1 formatação", p)
	n.tem("nada", n.ver(sessaoTeste, "/painel/provisionamento/historico?q=xyz"), "Nenhuma formatação com esse filtro")
	r := pagina(h, "GET", "/painel/provisionamento/historico.csv?como=ficha", sessaoTeste, nil)
	if c := r.Body.String(); r.Code != http.StatusOK || strings.Count(strings.TrimSpace(c), "\n") != 1 || !strings.Contains(c, "ficha 1") || !strings.Contains(c, "thyago") {
		t.Errorf("planilha: %d %s", r.Code, c)
	}
	for i := range 2 {
		n.inventario(n.registraComo(st, "a1b2c3d4-0000-4000-8000-00000000001"+string(rune('0'+i)), uuidB, "ABC1201", "PC-041201"), "Windows 11 Pro", "PC-041201", "ABC1201")
	}
	n.tem("volta sempre", n.ver(sessaoTeste, "/painel/provisionamento/historico"), "4 formatações", "Formatados três vezes ou mais:", "PC-041201</a> (3)")
}

// Sem a ficha perceber (série genérica, nome provisório), quem atende aponta; e a ficha que ninguém autorizou diz isso.
func TestProvisionamentoApontar(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "nome": {"PC-041200"}})
	m := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "Default string", "WIN-7H2K9QX1P3L")
	n.inventario(m, "Windows 11 Pro", "WIN-7H2K9QX1P3L", "Default string")
	n.tem("esperando", n.ver(sessaoN1, p), "a ficha não percebeu", p+"/pronto")
	if c, _, _ := n.manda(sessaoTeste, p+"/pronto", url.Values{"computador": {"WIN-7H2K9QX1P3L"}}); c != http.StatusForbidden {
		t.Errorf("a leitura apontou: %d", c)
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/pronto", url.Values{"computador": {"PC-041200"}}); !strings.Contains(loc, "não há nenhum computador com esse nome") {
		t.Errorf("computador que não existe: %s", loc)
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/pronto", url.Values{"computador": {"win-7h2k9qx1p3l"}}); !strings.HasSuffix(loc, "feito=pronto") {
		t.Errorf("apontar: %s", loc)
	}
	n.tem("apontado", n.ver(sessaoN1, p), "O computador voltou", "ninguém tinha autorizado a formatação", "ana.souza")
	if _, loc, _ := n.manda(sessaoN1, p+"/pronto", url.Values{"computador": {"win-7h2k9qx1p3l"}}); !strings.Contains(loc, "não estava esperando") {
		t.Errorf("apontar duas vezes: %s", loc)
	}
	if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.pronto"}); len(l) != 1 || l[0].Target != m.id {
		t.Errorf("auditoria: %+v", l)
	}
	// Renomeado, ele seria reconhecido sozinho; e a imagem copiada sem gerar identidade nova é avisada.
	q := n.fichaPronta(url.Values{"serie": {"CLONE77"}, "nome": {"PC-041300"}})
	n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidC, "CLONE77", "PC-041300")
	n.tem("clonada", n.ver(sessaoAdmin, q), "Imagem clonada", "sysprep no Windows")
}

// Os programas do setor: a ficha começa com os grupos em que o computador já estava, e ele volta para eles, com o registro novo.
func TestProvisionamentoProgramasDoSetor(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	velha := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventario(velha, "Windows 10 Pro", "PC-041200", "ABC1200")
	for _, p := range []store.StandardizationPolicy{{Name: "Financeiro", Description: "os do setor", Enabled: true, Machines: []string{velha.id}}, {Name: "RH", Enabled: true, ADGroups: []string{"GG_RH"}},
		{Name: "Básico", Enabled: true, AllMachines: true}, {Name: "Rascunho"}} {
		p.Apps = []string{"7zip"}
		if _, err := st.SaveStandardizationPolicy(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens", imagemWindows()); c != http.StatusSeeOther {
		t.Fatal(c)
	}
	b := n.ver(sessaoAdmin, "/painel/provisionamento/nova?maquina="+velha.id)
	n.tem("nova", b, "Os programas do setor", `name="grupo" value="1" checked`, `name="grupo" value="2">`, "os do setor")
	if strings.Contains(b, "Básico") || strings.Contains(b, "Rascunho") {
		t.Error("oferece o que já vale para todos, ou o que não está ativo")
	}
	p := n.fichaPronta(url.Values{"maquina": {velha.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}, "grupo": {"1", "3", "999"}})
	n.tem("a ficha", n.ver(sessaoTeste, p), "Programas do setor", "Financeiro")
	n.tem("alterar", n.ver(sessaoAdmin, p+"/alterar"), `name="grupo" value="1" checked`, `name="grupo" value="2">`)
	if _, loc, _ := n.manda(sessaoAdmin, p, url.Values{"imagem": {"1"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}, "grupo": {"1", "2"}}); !strings.HasSuffix(loc, "feito=alterada") {
		t.Fatal(loc)
	}
	n.tem("a história", n.ver(sessaoTeste, p), "programas do setor", "Financeiro, RH")
	// A próxima ficha do mesmo setor já vem com os dele.
	n.tem("o vizinho", n.ver(sessaoAdmin, "/painel/provisionamento/lote"), "A lista")
	_, _, b = n.manda(sessaoAdmin, "/painel/provisionamento/lote", url.Values{"lista": {"Tombo;Série;Nome;Setor\n70001;SN70001;PC-070001;Protocolo"}})
	n.tem("lote", b, "programas do setor: Financeiro, RH")

	nova := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "PC-041200")
	l, _ := st.StandardizationPolicies(ctx)
	for _, g := range l {
		if quer := g.Name == "Financeiro" || g.Name == "RH"; slices.Contains(g.Machines, nova.id) != quer {
			t.Errorf("%s: %v", g.Name, g.Machines)
		}
	}
	if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.grupos"}); len(e) != 1 || e[0].Username != "patchd" || !strings.Contains(e[0].Detail, "Financeiro, RH") || e[0].Target != nova.id {
		t.Errorf("auditoria: %+v", e)
	}
}

// A instalação refeita com o mesmo pen drive é da mesma ficha: a primeira tentativa não vira, no histórico, uma formatação sem ficha.
func TestProvisionamentoRefeitaNoHistorico(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if id, err := st.CreateProvisionToken(context.Background(), 1, hash, "ficha 1", time.Now().Add(time.Hour), 3); id == 0 || err != nil {
		t.Fatal(id, err)
	}
	for _, instalacao := range []string{"a1b2c3d4-0000-4000-8000-000000000002", "a1b2c3d4-0000-4000-8000-000000000003"} {
		relogioAnda()
		b, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v1", Evidence: protocol.IdentityEvidence{OSFamily: "windows", InstallID: instalacao, HardwareUUID: uuidA, Serial: "ABC1200", Hostname: "PC-041200"}})
		if r := envia(h, "POST", "/api/v1/enroll", tok, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
			t.Fatalf("registro: %d %s", r.Code, r.Body)
		}
	}
	n.tem("a ficha", n.ver(sessaoAdmin, p), "a instalação foi refeita")
	b := n.ver(sessaoAdmin, "/painel/provisionamento/historico")
	n.tem("histórico", b, "1 formatação")
	if strings.Contains(b, "sem ficha</span>") {
		t.Error("a primeira tentativa aparece como formatação sem ficha")
	}
}

// Atualizado por cima, sem formatar: o registro é o mesmo, só quem atende sabe que acabou, e a história diz que não houve formatação.
func TestProvisionamentoSemFormatar(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	pc := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventario(pc, "Windows 10 Pro", "PC-041200", "ABC1200")
	p := n.fichaPronta(url.Values{"maquina": {pc.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	n.inventario(pc, "Windows 11 Pro", "PC-041200", "ABC1200")
	if l, _ := st.ProvisionOrders(t.Context(), store.ProvisionFilter{}); l[0].State != provision.Authorized {
		t.Fatalf("o servidor tomou o registro de antes pela volta: %s", l[0].State)
	}
	if _, loc, _ := n.manda(sessaoAdmin, p+"/pronto", url.Values{"computador": {"PC-041200"}}); !strings.HasSuffix(loc, "feito=pronto") {
		t.Fatalf("apontar: %s", loc)
	}
	n.tem("a história", n.ver(sessaoAdmin, p), "foi atualizado, e não formatado")
}
