package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

const (
	chaveUm   = "AAAA-1111-CCCC-2222-EEEE-3333"
	chaveDois = "BBBB-1111-CCCC-2222-EEEE-3333"
)

// macDoFV é o Mac do outro lado: faz check-in, lê os jobs e manda as chaves.
type macDoFV struct {
	t                   *testing.T
	h                   http.Handler
	st                  *store.Memory
	log                 *syncBuffer
	cred                string
	guarda, caixa       []byte
	guardaPub, caixaPub []byte
	par                 parametrosFixos
	estado              protocol.MacState
	ligado              *bool
}

func novoMacDoFV(t *testing.T) *macDoFV { return macDoFVCom(t, true) }

func macDoFVCom(t *testing.T, chaves bool, mais ...api.Option) *macDoFV {
	m := &macDoFV{t: t, par: parametrosFixos{api.LocalAdminKey: "0"}, estado: protocol.MacState{Owners: []string{"ana.souza"}}}
	_, chaveJobs, _ := jobs.GenerateKey()
	m.guarda, _ = machinebox.Generate()
	m.guardaPub, _ = machinebox.Public(m.guarda)
	m.caixa, _ = machinebox.Generate()
	m.caixaPub, _ = machinebox.Public(m.caixa)
	opts := append(mais, api.WithSettings(m.par), api.WithBIOSEscrow(m.guarda))
	if chaves {
		opts = append(opts, api.WithJobKey(chaveJobs))
	}
	m.h, m.st, m.log = ambientePaginas(t, opts...)
	m.cred = credencialDe(t, m.st, maqWin)
	return m
}

func (m *macDoFV) contata(caps ...string) {
	m.t.Helper()
	s := estadoFora("ana.souza")
	s.BoxKey, s.Mac = machinebox.EncodePublic(m.caixaPub), &m.estado
	s.Posture = &protocol.Posture{CollectedAt: time.Now().UTC(), OS: "darwin", Volumes: []protocol.PostureVolume{{Mount: "/Volumes/Copia", Encrypted: new(false)}, {Mount: "/", System: true, Encrypted: m.ligado}, {Mount: "/Volumes/Fotos", Encrypted: new(false)}}}
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), Capabilities: append(slices.Clone(caps), protocol.CapabilityJobs), State: s})
	if r := envia(m.h, "POST", "/api/v1/agent/checkin", m.cred, b); r.Code != http.StatusOK {
		m.t.Fatalf("%d %s", r.Code, r.Body)
	}
}

func (m *macDoFV) aba(sessao string) string {
	b := pagina(m.h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessao, nil).Body.String()
	_, b, ok := strings.Cut(b, `id="filevault"`)
	if !ok {
		return ""
	}
	b, _, _ = strings.Cut(b, `<div class="card"`)
	return b
}

// clica devolve o que a tela respondeu ("" se o pedido saiu).
func (m *macDoFV) clica(onde string, f url.Values) string {
	m.t.Helper()
	r := pagina(m.h, "POST", "/painel/maquinas/"+maqWin+"/filevault/"+onde, sessaoAdmin, f)
	if r.Code != http.StatusSeeOther {
		m.t.Fatalf("%s: %d %s", onde, r.Code, r.Body)
	}
	u, err := url.Parse(local(r))
	if err != nil || u.Fragment != "filevault" {
		m.t.Fatalf("%s: voltou para %s", onde, local(r))
	}
	return u.Query().Get("filevault-erro")
}

// pedido: o último job do FileVault, com o que o Mac abre dele.
func (m *macDoFV) pedido() (id int64, p jobs.FileVaultParams, segredo string) {
	m.t.Helper()
	l, _ := m.st.Jobs(context.Background(), maqWin, 50)
	i := slices.IndexFunc(l, func(j store.JobRow) bool { return j.Type == jobs.TypeFileVault })
	if i < 0 {
		return 0, p, ""
	}
	j, _, _ := m.st.JobForMachine(context.Background(), maqWin, l[i].ID)
	var job jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &job)
	p, err := jobs.ParseFileVaultParams(job.Params)
	if err != nil {
		m.t.Fatal(err)
	}
	if p.Escrow != "" && p.Escrow != base64.StdEncoding.EncodeToString(m.guardaPub) {
		m.t.Error("o pedido leva outra chave de guarda")
	}
	if env, _ := p.Sealed(); env != nil {
		proposito := diskkey.PurposeMachine
		if p.Account != "" {
			proposito = adminpw.PurposeMachine
		}
		b, err := machinebox.Open(m.caixa, proposito, env)
		if err != nil || p.BoxKey != machinebox.KeyID(m.caixaPub) || strings.Contains(j.Payload, string(b)) {
			m.t.Errorf("o Mac não abre o envelope, ou o segredo está legível: %v", err)
		}
		segredo = string(b)
	}
	return j.ID, p, segredo
}

func (m *macDoFV) responde(status, detalhe string) {
	m.t.Helper()
	m.contata(protocol.CapabilityFileVault) // recebe o job
	id, _, _ := m.pedido()
	if c := mandaResultado(m.t, m.h, m.cred, id, protocol.JobResult{Status: status, Detail: detalhe, FinishedAt: time.Now()}); c != http.StatusOK {
		m.t.Fatalf("resultado: %d", c)
	}
}

func (m *macDoFV) entrega(k protocol.DiskKey) *httptest.ResponseRecorder {
	b, _ := json.Marshal(k)
	return envia(m.h, "POST", protocol.DiskKeyPath, m.cred, b)
}

func (m *macDoFV) chave(maquina, key string) protocol.DiskKey {
	m.t.Helper()
	b, err := diskkey.Seal(m.guardaPub, maquina, key)
	if err != nil {
		m.t.Fatal(err)
	}
	return protocol.DiskKey{JobID: 1, KeyID: machinebox.KeyID(m.guardaPub), Sealed: base64.StdEncoding.EncodeToString(b), MadeAt: time.Now()}
}

func (m *macDoFV) confere(onde, b string, tem, naoTem []string) {
	m.t.Helper()
	for _, s := range tem {
		if !strings.Contains(b, s) {
			m.t.Errorf("%s: falta %q em\n%s", onde, s, b)
		}
	}
	for _, s := range naoTem {
		if strings.Contains(b, s) {
			m.t.Errorf("%s: sobra %q", onde, s)
		}
	}
}

func (m *macDoFV) recusa(onde, diz string, f url.Values) {
	m.t.Helper()
	antes, _, _ := m.pedido()
	if e := m.clica(onde, f); !strings.Contains(e, diz) {
		m.t.Errorf("%s: %q, queria %q", onde, e, diz)
	}
	if depois, _, _ := m.pedido(); depois != antes {
		m.t.Errorf("%s: recusou, e mandou o job %d", onde, depois)
	}
}

// Sem MDM: a TI pede, a pessoa liga, a chave chega fechada à guarda, e só sai dela com motivo.
func TestFileVaultPedidoAPessoa(t *testing.T) {
	m := novoMacDoFV(t)
	m.contata()
	if b := m.aba(sessaoAdmin); b != "" {
		t.Errorf("o agente não cuida, e o quadro aparece: %s", b)
	}
	m.recusa("pedir", "não cuida do FileVault", nil)

	m.contata(protocol.CapabilityFileVault)
	m.confere("sem saber", m.aba(sessaoAdmin), []string{"sem informação", "ainda não disse"}, []string{"<form"})
	m.ligado = new(false)
	m.contata(protocol.CapabilityFileVault)
	m.confere("sem cifra", m.aba(sessaoAdmin), []string{"nivel-pill grave", "sem cifra", "/filevault/pedir", "exige depois de 5 recusas"}, []string{"/filevault/ligar", "/filevault/guardar", "/filevault/trocar", "/filevault/cancelar"})
	m.confere("a leitura", m.aba(sessaoTeste), []string{"sem cifra"}, []string{"<form"})
	for _, onde := range []string{"pedir", "1/revelar"} {
		if r := pagina(m.h, "POST", "/painel/maquinas/"+maqWin+"/filevault/"+onde, sessaoTeste, url.Values{"motivo": {"chamado 1234 do suporte"}}); r.Code != http.StatusForbidden {
			t.Errorf("a leitura fez %s: %d", onde, r.Code)
		}
	}
	for _, onde := range []string{"desligar", "x/revelar", "9/revelar"} {
		if r := pagina(m.h, "POST", "/painel/maquinas/"+maqWin+"/filevault/"+onde, sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}}); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", onde, r.Code)
		}
	}
	m.recusa("pedir", "escolha se o macOS exige", url.Values{"exigir": {"6"}})
	m.recusa("ligar", "a conta de suporte não abre o disco", nil)
	m.recusa("cancelar", "não há pedido", nil)
	m.recusa("guardar", "está desligado", nil)
	m.recusa("trocar", "não há chave deste Mac na guarda", nil)
	m.estado.Owners = []string{}
	m.contata(protocol.CapabilityFileVault)
	m.confere("ninguém abre", m.aba(sessaoAdmin), []string{"nenhuma conta dele tem o token seguro"}, []string{"<form"})
	m.recusa("pedir", "nenhuma conta deste Mac tem o token seguro", nil)
	m.estado.Owners = []string{"ana.souza"}
	m.contata(protocol.CapabilityFileVault)

	if e := m.clica("pedir", url.Values{"exigir": {"3"}}); e != "" {
		t.Fatal(e)
	}
	if _, p, _ := m.pedido(); p.Action != jobs.FileVaultOn || p.Force != 3 || p.Escrow == "" || p.Account != "" {
		t.Errorf("%+v", p)
	}
	m.confere("a caminho", m.aba(sessaoAdmin), []string{"sem cifra", "Pedido feito"}, []string{"<form"})
	m.recusa("pedir", "já há um pedido", nil)
	m.responde(protocol.JobResultOK, "o macOS vai perguntar a ana.souza quando entrar de novo na conta")
	m.estado.FileVault = &protocol.MacFileVault{JobID: 1, Waiting: protocol.FileVaultLogin, Since: time.Now()}
	m.contata(protocol.CapabilityFileVault)
	m.confere("esperando", m.aba(sessaoAdmin), []string{"esperando a pessoa", "/filevault/cancelar"}, []string{"/filevault/pedir"})
	m.estado.FileVault.Problem = "o pedido não está mais no macOS: alguém o desfez neste Mac. Peça de novo"
	m.contata(protocol.CapabilityFileVault)
	m.confere("desfeito no Mac", m.aba(sessaoAdmin), []string{"sem cifra", "O agente diz: o pedido não está mais no macOS", "Peça de novo.", "/filevault/pedir"}, []string{"esperando a pessoa"})

	// A pessoa ligou, e o Mac manda a chave duas vezes: não soube que a primeira chegou.
	k := m.chave(maqWin, chaveUm)
	for _, quer := range []string{"stored", "unchanged"} {
		if r := m.entrega(k); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), quer) {
			t.Fatalf("%s: %d %s", quer, r.Code, r.Body)
		}
	}
	m.ligado, m.estado.FileVault = new(true), nil
	m.contata(protocol.CapabilityFileVault)
	b := m.aba(sessaoAdmin)
	m.confere("ligado", b, []string{"nivel-pill ok", "cifrado, chave guardada", "vale agora", "nunca revelada", "/filevault/conferir", "/filevault/trocar", "/filevault/1/revelar"}, []string{"/filevault/pedir", "/filevault/guardar", chaveUm})
	m.confere("a leitura", m.aba(sessaoTeste), []string{"cifrado, chave guardada"}, []string{"<form"})
	m.recusa("pedir", "já está ligado", nil)

	// O que não é uma chave deste Mac não entra. A fechada para uma guarda anterior entra, e a tela diz que não abre.
	outra := m.chave("7aa604f7-0002", chaveDois)
	for nome, ruim := range map[string]protocol.DiskKey{"de outro Mac": outra, "sem o pedido": {KeyID: k.KeyID, Sealed: k.Sealed, MadeAt: k.MadeAt},
		"lixo": {JobID: 1, KeyID: k.KeyID, Sealed: base64.StdEncoding.EncodeToString(make([]byte, 90)), MadeAt: k.MadeAt}} {
		if r := m.entrega(ruim); r.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", nome, r.Code, r.Body)
		}
	}
	if l, _ := m.st.DiskKeys(context.Background(), maqWin); len(l) != 1 {
		t.Fatalf("%d chaves", len(l))
	}

	// Conferir, trocar, e a troca que alguém fez no próprio Mac.
	if e := m.clica("conferir", nil); e != "" {
		t.Fatal(e)
	}
	if _, p, segredo := m.pedido(); p.Action != jobs.FileVaultCheck || p.Guard != 1 || segredo != chaveUm || p.Escrow != "" {
		t.Errorf("%+v %q", p, segredo)
	}
	m.confere("ainda não conferida", b, []string{"ainda não"}, nil)
	m.responde(protocol.JobResultOK, "a chave guardada abre este disco")
	m.confere("conferida", m.aba(sessaoAdmin), nil, []string{"ainda não"})
	if e := m.clica("trocar", nil); e != "" {
		t.Fatal(e)
	}
	if _, p, segredo := m.pedido(); p.Action != jobs.FileVaultRotate || p.Guard != 1 || segredo != chaveUm || p.Escrow == "" {
		t.Errorf("%+v %q", p, segredo)
	}
	if r := m.entrega(m.chave(maqWin, chaveDois)); r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	m.responde(protocol.JobResultOK, "chave trocada; a guarda recebeu a chave")
	m.confere("trocada", m.aba(sessaoAdmin), []string{"/filevault/2/revelar", "anterior", "cifrado, chave guardada"}, nil)
	if e := m.clica("trocar", nil); e != "" {
		t.Fatal(e)
	}
	m.responde(protocol.JobResultRejected, "pedido recusado: "+jobs.ErrStaleDiskKey.Error())
	m.confere("alguém trocou no Mac", m.aba(sessaoAdmin), []string{"não abre mais", "cifrado, sem a chave", "alguém a trocou neste Mac", "/filevault/guardar", "Precisa de uma pessoa no Terminal"}, []string{"/filevault/trocar"})
	m.recusa("conferir", "não há chave deste Mac na guarda", nil)
	if e := m.clica("guardar", nil); e != "" {
		t.Fatal(e)
	}
	if _, p, _ := m.pedido(); p.Action != jobs.FileVaultKeep || p.Account != "" || p.Escrow == "" {
		t.Errorf("%+v", p)
	}
	m.responde(protocol.JobResultOK, "falta uma pessoa")
	m.estado.FileVault = &protocol.MacFileVault{JobID: 9, Waiting: protocol.FileVaultTerminal, Since: time.Now(), Unsent: true}
	m.contata(protocol.CapabilityFileVault)
	m.confere("falta alguém no Terminal", m.aba(sessaoAdmin), []string{"sudo patchd-agent filevault", "/filevault/cancelar", "ainda não chegou à guarda"}, []string{"/filevault/guardar"})

	// Revelar: com motivo, na trilha, e nunca no log.
	revelar := func(n string, motivo string) *httptest.ResponseRecorder {
		return pagina(m.h, "POST", "/painel/maquinas/"+maqWin+"/filevault/"+n+"/revelar", sessaoAdmin, url.Values{"motivo": {motivo}})
	}
	if r := revelar("2", "x"); strings.Contains(r.Body.String(), chaveDois) || !strings.Contains(local(r), "informe+o+motivo") {
		t.Errorf("sem motivo: %d %s", r.Code, local(r))
	}
	r := revelar("2", "chamado 1234 do suporte")
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), chaveDois) || r.Header().Get("Cache-Control") != "no-store" || !strings.Contains(r.Body.String(), "não é a que vale agora") {
		t.Errorf("revelar: %d %s", r.Code, r.Body)
	}
	if ev, _ := m.st.AuditEvents(context.Background(), store.AuditFilter{Action: "filevault.revelar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "chamado 1234") || strings.Contains(ev[0].Detail, chaveDois) {
		t.Errorf("trilha: %+v", ev)
	}
	m.confere("revelada", m.aba(sessaoAdmin), []string{"revelada 1 vez(es), a última por thyago"}, []string{"será trocada"}) // a que não vale mais não se troca
	outraGuarda, _ := machinebox.Generate()
	outraPub, _ := machinebox.Public(outraGuarda)
	env, _ := diskkey.Seal(outraPub, maqWin, chaveUm)
	velha := protocol.DiskKey{JobID: 1, KeyID: machinebox.KeyID(outraPub), Sealed: base64.StdEncoding.EncodeToString(env), MadeAt: time.Now().Add(48 * time.Hour)}
	if r := m.entrega(velha); r.Code != http.StatusOK {
		t.Fatalf("de uma guarda anterior: %d %s", r.Code, r.Body)
	}
	if l, _ := m.st.DiskKeys(context.Background(), maqWin); l[0].MadeAt.After(time.Now()) {
		t.Errorf("o relógio adiantado do Mac entrou na guarda: %s", l[0].MadeAt)
	}
	if b := m.aba(sessaoAdmin); strings.Contains(b, "/filevault/3/revelar") {
		t.Error("oferece revelar a que não abre")
	}
	if r := revelar("3", "chamado 1234 do suporte"); !strings.Contains(local(r), "n%C3%A3o+tem") {
		t.Errorf("revelou a de outra guarda: %s", local(r))
	}
	m.recusa("conferir", "uma chave de guarda que o servidor não tem", nil)
	for _, s := range []string{chaveUm, chaveDois} {
		if strings.Contains(m.log.String(), s) {
			t.Error("a chave foi para o log")
		}
	}
}

// Com a conta de suporte de que o patchd cuida, tudo se faz a distância.
func TestFileVaultComAContaDeSuporte(t *testing.T) {
	ctx := context.Background()
	m := novoMacDoFV(t)
	m.par[api.LocalAdminMacKey] = "suporte"
	senha := adminpw.Generate()
	env, _ := adminpw.Seal(m.guardaPub, maqWin, senha)
	n, _, err := m.st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: maqWin, Account: "suporte", Escrow: env, EscrowKeyID: machinebox.KeyID(m.guardaPub), CreatedAt: time.Now(), CreatedBy: "x"})
	if err != nil {
		t.Fatal(err)
	}
	m.ligado = new(false)
	m.estado.Owners = []string{"ana.souza", "suporte"}
	m.contata(protocol.CapabilityFileVault)
	m.recusa("ligar", "a senha dela não está na guarda", nil) // ainda não confirmada
	if _, err := m.st.SettleLocalAdmin(ctx, n, 0, store.BIOSActive, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	m.confere("com a conta", m.aba(sessaoAdmin), []string{"/filevault/ligar", "Com a conta suporte", "/filevault/pedir"}, nil)
	for _, passo := range []struct{ botao, acao string }{{"ligar", jobs.FileVaultOn}, {"guardar", jobs.FileVaultKeep}} {
		if e := m.clica(passo.botao, nil); e != "" {
			t.Fatal(passo.botao, e)
		}
		if _, p, segredo := m.pedido(); p.Action != passo.acao || p.Account != "suporte" || segredo != senha || p.Force != 0 {
			t.Errorf("%s: %+v", passo.botao, p)
		}
		m.responde(protocol.JobResultOK, "feito")
		m.ligado = new(true)
		m.contata(protocol.CapabilityFileVault)
		m.confere(passo.botao, m.aba(sessaoAdmin), []string{"cifrado, sem a chave", "A conta suporte autoriza, a distância"}, nil)
	}
	// A conta perde o token, ou a TI escolhe outra: não há mais como fazer a distância.
	m.par[api.LocalAdminMacKey] = "ti"
	m.estado.Owners = []string{"ana.souza", "suporte", "ti"}
	m.contata(protocol.CapabilityFileVault)
	m.confere("outra conta", m.aba(sessaoAdmin), []string{"Precisa de uma pessoa no Terminal"}, nil)
	m.par[api.LocalAdminMacKey] = "suporte"
	m.estado.Owners = []string{"ana.souza"}
	m.contata(protocol.CapabilityFileVault)
	m.confere("sem o token", m.aba(sessaoAdmin), []string{"Precisa de uma pessoa no Terminal"}, nil)
	if strings.Contains(m.log.String(), senha) {
		t.Error("a senha foi para o log")
	}
}

func TestFileVaultSemAsChavesDoServidor(t *testing.T) {
	m := macDoFVCom(t, false)
	m.ligado = new(false)
	m.contata(protocol.CapabilityFileVault)
	m.confere("sem a chave de jobs", m.aba(sessaoAdmin), []string{"sem cifra", "Ainda não dá para pedir por aqui: o servidor está sem a chave de jobs"}, []string{"<form"})
	m.recusa("pedir", "sem a chave de jobs", nil)
}

// O Mac reinstalado vira outro registro, e a mescla junta os dois: a chave de antes continua abrindo.
func TestFileVaultDepoisDaMescla(t *testing.T) {
	ctx := context.Background()
	m := novoMacDoFV(t)
	if r := m.entrega(m.chave(maqWin, chaveUm)); r.Code != http.StatusOK {
		t.Fatal(r.Body)
	}
	const novo = "dddddddd-0004"
	if _, err := m.st.SaveInventory(ctx, novo, protocol.InventoryReport{SchemaVersion: 1, Hash: novo, OS: protocol.OSInfo{Family: "darwin", Hostname: "mac-ana"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.st.MergeMachines(ctx, maqWin, novo, "o mesmo Mac, reinstalado", store.AuditEvent{Username: "ana", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r := pagina(m.h, "POST", "/painel/maquinas/"+novo+"/filevault/1/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 1234 do suporte"}})
	if !strings.Contains(r.Body.String(), chaveUm) || !strings.Contains(r.Body.String(), "mac-ana") {
		t.Errorf("a chave se perdeu na mescla: %d %s", r.Code, local(r))
	}
}

// Um agente com defeito não enche a guarda; a chave repetida, que o servidor já tem, continua sendo confirmada.
func TestChavesDemaisNumDia(t *testing.T) {
	m := novoMacDoFV(t)
	primeira := m.chave(maqWin, chaveUm)
	for i := range 21 {
		k := primeira
		if i > 0 {
			k = m.chave(maqWin, chaveUm)
		}
		quer := http.StatusOK
		if i == 20 {
			quer = http.StatusTooManyRequests
		}
		if r := m.entrega(k); r.Code != quer {
			t.Fatalf("a %dª: %d %s", i+1, r.Code, r.Body)
		}
	}
	if r := m.entrega(primeira); r.Code != http.StatusOK {
		t.Errorf("a repetida: %d", r.Code)
	}
	// As de outros dias não contam.
	m = novoMacDoFV(t)
	for i := range 25 {
		if _, err := m.st.AddDiskKey(context.Background(), store.DiskKey{MachineID: maqWin, Escrow: []byte{byte(i)}, EscrowKeyID: "k", JobID: 1, MadeAt: time.Now().AddDate(0, 0, -2), CreatedAt: time.Now().AddDate(0, 0, -2)}); err != nil {
			t.Fatal(err)
		}
	}
	if r := m.entrega(m.chave(maqWin, chaveUm)); r.Code != http.StatusOK {
		t.Errorf("a de hoje: %d %s", r.Code, r.Body)
	}
}

// Só a conferência que deu certo conta como conferida: nem a que falhou, nem uma troca.
func TestConferenciaDaChave(t *testing.T) {
	m := novoMacDoFV(t)
	m.ligado = new(true)
	m.contata(protocol.CapabilityFileVault)
	if r := m.entrega(m.chave(maqWin, chaveUm)); r.Code != http.StatusOK {
		t.Fatal(r.Body)
	}
	for _, c := range []struct {
		botao, fim, detalhe string
		conferida           bool
	}{
		{"conferir", protocol.JobResultFailed, "o macOS não respondeu", false},
		{"trocar", protocol.JobResultOK, "chave trocada; a chave vai para a guarda no próximo contato com o servidor", false},
		{"conferir", protocol.JobResultOK, "a chave guardada abre este disco", true},
	} {
		if e := m.clica(c.botao, nil); e != "" {
			t.Fatal(c.botao, e)
		}
		m.responde(c.fim, c.detalhe)
		if l, _ := m.st.DiskKeys(context.Background(), maqWin); (l[0].CheckedAt != nil) != c.conferida || l[0].State != store.DiskKeyActive {
			t.Errorf("%s, %s: %+v", c.botao, c.fim, l[0])
		}
	}
}
