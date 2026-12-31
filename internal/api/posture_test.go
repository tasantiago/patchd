package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func bp(v bool) *bool { return &v }

// posturaWin: um notebook com Windows, com o que der para mudar no teste.
func posturaWin(muda func(*protocol.Posture)) *protocol.Posture {
	p := &protocol.Posture{CollectedAt: time.Now().UTC(), OS: "windows",
		Volumes:   []protocol.PostureVolume{{Mount: "C:", System: true, Encrypted: bp(true), Detail: "BitLocker"}},
		Firewall:  &protocol.PostureFirewall{Name: "Firewall do Windows", Enabled: bp(true)},
		Antivirus: []protocol.PostureAV{{Name: "Antivírus Exemplo", Active: bp(true), Updated: bp(true)}}, AVKnown: true,
		Admins: []protocol.PostureAdmin{{Name: `PC\Administrador`, Builtin: true}}, AdminsKnown: true,
		RDP: bp(false), SSH: bp(false), AutoLogon: bp(false), Guest: bp(false), SMB1: bp(false), UAC: bp(true), WDigest: bp(false)}
	if muda != nil {
		muda(p)
	}
	return p
}

func checkinCom(t *testing.T, h http.Handler, cred string, p *protocol.Posture) {
	t.Helper()
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now().UTC(), State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Posture: p}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
}

// Do check-in à tela: a postura vai para a tabela dela (não fica no estado), a mudança vira
// evento, a página filtra por conferência, o CSV leva tudo e a política dos Parâmetros vale.
func TestSegurancaDosDispositivos(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{}
	h, st, log := ambientePaginas(t, api.WithSettings(par))
	cred := credencialDe(t, st, maqWin)
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "w", OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "NB-01"},
		Hardware: &protocol.Hardware{Manufacturer: "Exemplo", Model: "Book", ChassisType: "10", Firmware: &protocol.Firmware{SecureBoot: bp(true)}}}); err != nil {
		t.Fatal(err)
	}
	ver := func(caminho, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", caminho, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", caminho, r.Code)
		}
		return r.Body.String()
	}
	if b := ver("/painel/seguranca", sessaoTeste); !strings.Contains(b, "Nenhuma máquina informou ainda") {
		t.Error("parque sem dados")
	}
	if b := ver("/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoTeste); !strings.Contains(b, "ainda não informa a segurança") {
		t.Error("máquina sem dados")
	}

	checkinCom(t, h, cred, posturaWin(nil))
	if hs, _, _ := st.HostState(ctx, maqWin); hs.State == nil || hs.State.Posture != nil {
		t.Errorf("a postura não fica no estado: %+v", hs.State)
	}
	if ev, _ := st.PostureEvents(ctx, store.PostureEventFilter{}); len(ev) != 0 {
		t.Errorf("a primeira não é mudança: %+v", ev)
	}
	if b := ver("/painel/seguranca", sessaoTeste); !strings.Contains(b, "Por conferência") || !strings.Contains(b, "Nenhum computador aqui") {
		t.Error("tudo em ordem")
	}
	// Firewall desligado, um administrador novo (com nome hostil) e o disco aberto.
	checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) {
		p.Firewall.Enabled, p.Firewall.Off = bp(false), []string{"pública"}
		p.Volumes[0].Encrypted = bp(false)
		p.Admins = append(p.Admins, protocol.PostureAdmin{Name: `EXEMPLO\<b>ana</b>`})
	}))
	ev, _ := st.PostureEvents(ctx, store.PostureEventFilter{Worse: true})
	if len(ev) != 3 || !strings.Contains(log.String(), "segurança da máquina piorou") {
		t.Fatalf("eventos: %+v", ev)
	}
	b := ver("/painel/seguranca", sessaoTeste)
	for _, quer := range []string{"NB-01", "desligado: pública", "sem cifra: C:", "novo administrador: EXEMPLO\\&lt;b&gt;ana&lt;/b&gt;", `href="/painel/seguranca?item=firewall&amp;nivel=grave"`, "Sem a lista de administradores esperados"} {
		if !strings.Contains(b, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if strings.Contains(b, "<b>ana") {
		t.Error("escape")
	}
	if b := ver("/painel/seguranca?item=firewall&nivel=grave", sessaoTeste); !strings.Contains(b, "Firewall · grave") || !strings.Contains(b, "NB-01") || strings.Contains(b, "sem cifra: C:</li>") {
		t.Error("filtro da conferência")
	}
	if b := ver("/painel/seguranca?item=smb1&nivel=grave", sessaoTeste); !strings.Contains(b, "Nenhum computador aqui") {
		t.Error("filtro vazio")
	}
	if b := ver("/painel/seguranca?q=nb-01&item=smb1", sessaoTeste); !strings.Contains(b, "NB-01") {
		t.Error("busca")
	}
	csv := ver("/painel/seguranca.csv?item=firewall&nivel=grave", sessaoTeste)
	if !strings.Contains(csv, "logon_automatico") || !strings.Contains(csv, "grave: desligado: pública") || strings.Count(strings.TrimSpace(csv), "\n") != 1 {
		t.Errorf("CSV: %s", csv)
	}
	b = ver("/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoAdmin)
	for _, quer := range []string{"2 problemas graves e 1 ponto de atenção", "O que corrigir", "fora do esperado", "O que mudou", "BitLocker"} {
		if !strings.Contains(b, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}

	// A política: a conta esperada some; a conferência desligada some da página e da aba.
	par[api.PostureAdminsKey], par[api.PostureOffKey] = `EXEMPLO\*`, "firewall"
	b = ver("/painel/seguranca", sessaoTeste)
	if strings.Contains(b, "desligado: pública</li>") || !strings.Contains(b, "desligadas nos Parâmetros: Firewall") || strings.Contains(b, "Sem a lista de administradores") {
		t.Error("política")
	}
	// A mesma postura de novo: nada muda. Um administrador que já estava lá, com a lista
	// encurtada, não vira "novo".
	antes, _ := st.PostureEvents(ctx, store.PostureEventFilter{})
	par[api.PostureAdminsKey] = `OUTRO\*`
	checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) {
		p.Volumes[0].Encrypted, p.Firewall.Enabled = bp(false), bp(false)
		p.Admins = append(p.Admins, protocol.PostureAdmin{Name: `EXEMPLO\<b>ana</b>`})
		p.UAC = bp(false)
	}))
	depois, _ := st.PostureEvents(ctx, store.PostureEventFilter{})
	if len(depois) != len(antes)+1 || depois[0].Check != "uac" {
		t.Errorf("só o UAC mudou: %+v", depois[:len(depois)-len(antes)])
	}
	// Postura de sistema desconhecido, ou sem data: ignorada, e o check-in segue.
	checkinCom(t, h, cred, &protocol.Posture{CollectedAt: time.Now(), OS: "plan9"})
	if p, _, _ := st.Posture(ctx, maqWin); p.Data.OS != "windows" {
		t.Error("sistema desconhecido")
	}
	if r := pagina(h, "GET", "/painel/seguranca", "", nil); r.Code == http.StatusOK {
		t.Error("sem sessão")
	}
}

// Um item novo que inicia sozinho e parece golpe: vira evento com o motivo; pôr na lista dos
// esperados tira da conta; o que já estava lá não vira novidade quando sai da lista.
func TestInicioSuspeitoNoPainel(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, api.WithSettings(par))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	manda := func(itens ...protocol.PostureStartup) {
		checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) { p.StartupKnown, p.Startup = true, itens }))
	}
	eventos := func() []store.PostureEvent {
		ev, _ := st.PostureEvents(ctx, store.PostureEventFilter{})
		return slices.DeleteFunc(ev, func(e store.PostureEvent) bool { return e.Check != posture.Startup })
	}
	ver := func() string {
		return pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoTeste, nil).Body.String()
	}
	a := protocol.PostureStartup{Name: "Atualizador", Source: "Tarefa agendada", Where: `C:\Users\Public\a<b>.exe`, Why: "roda de uma pasta temporária ou de downloads"}
	b := protocol.PostureStartup{Name: "Logon", Source: "Registro (Run)", User: "ana", Where: "powershell -enc AAAA", Why: "chama o powershell com um comando escondido"}
	manda()
	manda(a)
	if ev := eventos(); len(ev) != 1 || !ev[0].Worse || ev[0].Detail != "novo: Atualizador (Tarefa agendada): roda de uma pasta temporária ou de downloads" {
		t.Fatalf("%+v", ev)
	}
	manda(a, b)
	if ev := eventos(); len(ev) != 2 || !slices.ContainsFunc(ev, func(e store.PostureEvent) bool {
		return e.Worse && strings.HasPrefix(e.Detail, "novo: Logon") && !strings.Contains(e.Detail, "Atualizador")
	}) {
		t.Fatalf("só o que entrou: %+v", ev)
	}
	if x := ver(); !strings.Contains(x, "O que inicia sozinho e parece suspeito") || !strings.Contains(x, `C:\Users\Public\a&lt;b&gt;.exe`) || strings.Count(x, "fora do esperado") < 2 {
		t.Error("a aba mostra os itens, escapados")
	}
	par[api.PostureStartupKey] = "Logon, *atualiza*"
	if x := ver(); strings.Contains(x, "fora do esperado") {
		t.Error("na lista, são esperados")
	}
	manda(a)
	delete(par, api.PostureStartupKey)
	n := len(eventos())
	manda(a, protocol.PostureStartup{Name: "x", Where: "x", Why: "y"})
	if ev := eventos(); len(ev) != n+1 || !slices.ContainsFunc(ev, func(e store.PostureEvent) bool { return e.Detail == "novo: x: y" }) {
		t.Errorf("o que já estava lá não é novo: %+v", ev)
	}
}

// Senhas erradas demais: vira evento e aviso com a origem; uma origem nova também, com o nível igual; a
// aba diz de onde vieram; e quem é atacado não perde ponto no Shield (shield_device_internal_test.go).
func TestTentativasDeSenhaNaTela(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	manda := func(l ...protocol.PostureGuess) {
		checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) { p.GuessesKnown, p.Guesses = true, l }))
	}
	eventos := func() []store.PostureEvent {
		ev, _ := st.PostureEvents(ctx, store.PostureEventFilter{Worse: true})
		return ev
	}
	casa := protocol.PostureGuess{How: protocol.GuessService, Count: 50, Accounts: []string{`EXEMPLO\svc.copia`}}
	manda()
	manda(casa)
	if ev := eventos(); len(ev) != 1 || ev[0].Check != posture.Guesses || !strings.HasPrefix(ev[0].Detail, "50 ou mais senhas erradas em 24 h por um serviço") {
		t.Fatalf("%+v", ev)
	}
	manda(casa)
	manda(casa, protocol.PostureGuess{From: "192.0.2.50", How: protocol.GuessNetwork, Count: 20, Accounts: []string{"<ana>"}})
	if ev := eventos(); len(ev) != 2 || strings.Contains(ev[0].Detail, "administrador") || !strings.Contains(ev[0].Detail, "de 192.0.2.50") {
		t.Fatalf("origem nova: %+v", ev)
	}
	b := pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoTeste, nil).Body.String()
	for _, quer := range []string{"De onde vieram as senhas erradas", "192.0.2.50", "este computador", "&lt;ana&gt;", "Tentativas de senha"} {
		if !strings.Contains(b, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	manda()
	if ev := eventos(); len(ev) != 2 {
		t.Errorf("parou: não é piora: %+v", ev)
	}
}

// Sem falar com o domínio, o Windows devolve "DOMINIO\" para cada membro do grupo: não é gente nova, nem quando os nomes voltam.
func TestAdministradoresSemODominio(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	manda := func(nomes ...string) {
		checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) {
			p.Admins = nil
			for _, n := range nomes {
				p.Admins = append(p.Admins, protocol.PostureAdmin{Name: n})
			}
		}))
	}
	eventos := func() []store.PostureEvent {
		ev, _ := st.PostureEvents(context.Background(), store.PostureEventFilter{Worse: true})
		return ev
	}
	manda(`EXEMPLO\ana.souza`, `EXEMPLO\bia.lima`)
	manda(`EXEMPLO\`, `EXEMPLO\`)
	if ev := eventos(); len(ev) != 0 {
		t.Fatalf("sem os nomes, virou alerta: %+v", ev)
	}
	b := pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoTeste, nil).Body.String()
	for _, quer := range []string{`EXEMPLO\ana.souza`, "não conseguiu perguntar ao domínio"} {
		if !strings.Contains(b, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	manda(`EXEMPLO\ana.souza`, `EXEMPLO\bia.lima`)
	if ev := eventos(); len(ev) != 0 {
		t.Fatalf("os nomes voltaram, e virou alerta: %+v", ev)
	}
	manda(`EXEMPLO\ana.souza`, `EXEMPLO\bia.lima`, `EXEMPLO\caio`)
	if ev := eventos(); len(ev) != 1 || ev[0].Detail != `novo administrador: EXEMPLO\caio` {
		t.Fatalf("o novo de verdade: %+v", ev)
	}
}
