package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/window"
)

// entregaViva: o servidor com a entrega automática ligada e computadores registrados, com o que falta em cada um.
type entregaViva struct {
	t     *testing.T
	h     http.Handler
	st    *store.Memory
	log   *syncBuffer
	src   *complianceFalso
	par   parametrosFixos
	motor *campaign.Engine
	maqs  map[string]maquinaDeTeste
}

type maquinaDeTeste struct{ ID, Credencial string }

func novaEntrega(t *testing.T) *entregaViva {
	t.Helper()
	_, priv, _ := jobs.GenerateKey()
	e := &entregaViva{t: t, src: &complianceFalso{itens: map[string][]protocol.PendingItem{}, terceiros: map[string][]protocol.ThirdPartyItem{}},
		par: parametrosFixos{api.DeliveryKey: delivery.ModeContact, api.DeliveryServersKey: delivery.ModeWindow}, motor: &campaign.Engine{Key: priv}, maqs: map[string]maquinaDeTeste{}}
	e.h, e.st, e.log = ambientePaginas(t, api.WithJobKey(priv), api.WithCompliance(e.src), api.WithSettings(e.par), api.WithDelivery(e.motor))
	e.motor.Store = e.st
	return e
}

func (e *entregaViva) maquina(nome string, l *protocol.LinuxState, itens ...protocol.PendingItem) string {
	e.t.Helper()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = e.st.CreateEnrollmentToken(context.Background(), hash, nome, time.Now().Add(time.Hour), 1)
	m := registra(e.t, e.h, tok)
	agora := time.Now().UTC()
	_, _ = e.st.SaveInventory(context.Background(), m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: nome, OS: protocol.OSInfo{Family: "linux", ID: "ubuntu", Name: "Ubuntu", Version: "24.04", Hostname: nome}})
	_ = e.st.SaveHostState(context.Background(), m.MachineID, &protocol.MachineState{Linux: l}, "192.0.2.10")
	e.src.fleet.Machines = append(e.src.fleet.Machines, protocol.ComplianceStatus{MachineID: m.MachineID, Hostname: nome, OS: "Ubuntu 24.04", State: "faltando", Pending: len(itens), PendingUnit: "pacotes", LastSeenAt: agora, EvaluatedAt: agora})
	e.src.itens[m.MachineID] = itens
	e.maqs[nome] = maquinaDeTeste{m.MachineID, m.Credential}
	return m.MachineID
}

// contato: o check-in do agente; devolve os jobs que vieram na resposta.
func (e *entregaViva) contato(nome string) []jobs.Job {
	e.t.Helper()
	body, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "0.91.0", Capabilities: []string{protocol.CapabilityJobs}})
	r := envia(e.h, "POST", "/api/v1/agent/checkin", e.maqs[nome].Credencial, body)
	if r.Code != http.StatusOK {
		e.t.Fatalf("contato: %d %s", r.Code, r.Body)
	}
	var resp protocol.CheckinResponse
	if err := json.Unmarshal(r.Body.Bytes(), &resp); err != nil {
		e.t.Fatal(err)
	}
	var out []jobs.Job
	for _, env := range resp.Jobs {
		var j jobs.Job
		_ = json.Unmarshal([]byte(env.Payload), &j)
		out = append(out, j)
	}
	return out
}

// revisa: o que o servidor faz de minuto em minuto, parar as entregas que falham em muitos computadores.
func revisa(t *testing.T, st *store.Memory) {
	t.Helper()
	if _, _, err := delivery.Review(t.Context(), st, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func (e *entregaViva) pede(caminho string, form url.Values) string {
	e.t.Helper()
	relogioAnda() // aprovar e retomar no mesmo instante contam como a mesma aprovação
	r := pagina(e.h, "POST", caminho, sessaoAdmin, form)
	if r.Code != http.StatusSeeOther && r.Code != http.StatusOK {
		e.t.Fatalf("%s: %d %s", caminho, r.Code, r.Body)
	}
	return local(r)
}

func (e *entregaViva) ve(caminho string) string {
	e.t.Helper()
	r := pagina(e.h, "GET", caminho, sessaoAdmin, nil)
	if r.Code != http.StatusOK {
		e.t.Fatalf("%s: %d", caminho, r.Code)
	}
	return r.Body.String()
}

var (
	itemCurl = protocol.PendingItem{ID: "curl", Severity: "high", Exploited: true, Installed: "8.5.0-2ubuntu10.6", FixedIn: "8.5.0-2ubuntu10.7", Packages: []string{"curl", "libcurl4t64"}}
	itemBash = protocol.PendingItem{ID: "bash", Severity: "low", Installed: "5.2-1", FixedIn: "5.2-3", Packages: []string{"bash"}}
	mesa     = &protocol.LinuxState{Desktop: "GNOME"}
)

const paginaCurl = "/painel/patch/item?fix=8.5.0-2ubuntu10.7&id=curl"

// O pedido de 24/12: assim que a atualização é aprovada, ela já vai para o agente na próxima comunicação.
func TestAprovadoVaiNaRespostaDoContato(t *testing.T) {
	e := novaEntrega(t)
	id := e.maquina("pc-42", mesa, itemCurl, itemBash)
	e.maquina("pc-43", mesa, itemCurl)
	e.maquina("srv-1", &protocol.LinuxState{}, itemCurl)
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Fatalf("nada aprovado: %+v", j)
	}
	// A página do item pergunta, já marcada.
	b := e.ve(paginaCurl)
	if !strings.Contains(b, `<input type="checkbox" name="entregar" value="1" checked>`) || !strings.Contains(b, "nas estações, no próximo contato de cada uma; nos servidores, na janela de manutenção do prédio") {
		t.Errorf("a pergunta:\n%s", b)
	}
	if l := e.pede("/painel/patch/aprovar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "entrega": {"perguntou"}, "entregar": {"1"}}); l != paginaCurl+"&aprovado=1" {
		t.Fatal(l)
	}
	if b := e.ve(paginaCurl + "&aprovado=1"); !strings.Contains(b, "Item aprovado. Vai sozinha aos 3 computadores que precisam: nas estações, no próximo contato de cada uma") ||
		!strings.Contains(b, "vai no próximo contato") || !strings.Contains(b, `value="parar">Parar a entrega`) {
		t.Errorf("depois de aprovar:\n%s", b)
	}
	js := e.contato("pc-42")
	if len(js) != 1 || js[0].Type != jobs.TypeUpdate {
		t.Fatalf("o contato seguinte: %+v", js)
	}
	p, err := jobs.ParseUpdateParams(js[0].Params)
	if err != nil || strings.Join(p.Names(), ",") != "curl,libcurl4t64" || p.Packages[0].MinVersion != itemCurl.FixedIn {
		t.Fatalf("o que foi: %+v %v", p, err)
	}
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Errorf("em dobro: %+v", j)
	}
	if j := e.contato("srv-1"); len(j) != 0 {
		t.Errorf("o servidor recebeu no meio do dia: %+v", j)
	}
	// Quem criou, o registro e a auditoria.
	l, _ := e.st.Jobs(t.Context(), id, 5)
	if len(l) != 1 || l[0].CreatedBy != store.DeliveryAuthor || l[0].State != jobs.StateDelivered {
		t.Errorf("job: %+v", l)
	}
	if ev, _ := e.st.AuditEvents(t.Context(), store.AuditFilter{Limit: 50}); !strings.Contains(fmt.Sprintf("%+v", ev), "entrega.automatica") {
		t.Errorf("auditoria: %+v", ev)
	}
	// A página conta quem recebeu, quem espera e por que o servidor não.
	b = e.ve(paginaCurl)
	for _, s := range []string{`<span class="job entregue">enviada</span>`, "vai no próximo contato", "é um servidor, e o prédio dele não tem janela de manutenção ativa", "<b>1</b> está com ela agora", "<b>2</b> esperam"} {
		if !strings.Contains(b, s) {
			t.Errorf("faltou %q\n%s", s, b)
		}
	}
	// Instalada: sai da lista e entra na conta.
	if ok, _ := e.st.FinishJob(t.Context(), l[0].ID, jobs.StateDone, "atualizado", time.Now()); !ok {
		t.Fatal("encerrar")
	}
	e.src.itens[id] = []protocol.PendingItem{itemBash}
	// A lista do parque fica um minuto guardada: até lá, o computador aparece com o resultado.
	if b := e.ve(paginaCurl); !strings.Contains(b, `<span class="job concluido">instalada</span></a> <small class="muted">falta a avaliação confirmar`) {
		t.Errorf("instalada:\n%s", b)
	}
	// Na página do servidor, o motivo.
	if b := e.ve("/painel/maquinas/" + e.maqs["srv-1"].ID + "?aba=pendencias"); !strings.Contains(b, "1 correção aprovada vai sozinha, mas por enquanto não: é um servidor") {
		t.Errorf("página do servidor:\n%s", b)
	}
	if b := e.ve("/painel/maquinas/" + e.maqs["pc-43"].ID + "?aba=pendencias"); !strings.Contains(b, "1 correção aprovada vai sozinha, nas estações, no próximo contato de cada uma") {
		t.Errorf("página da estação:\n%s", b)
	}
}

func TestSoAprovarNaoEntrega(t *testing.T) {
	e := novaEntrega(t)
	e.maquina("pc-42", mesa, itemCurl, itemBash)
	// Desmarcada, a aprovação espera uma campanha ou um pedido.
	e.pede("/painel/patch/aprovar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "entrega": {"perguntou"}})
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Fatalf("só aprovado: %+v", j)
	}
	if b := e.ve(paginaCurl); !strings.Contains(b, "Só vai quando alguém pede") || !strings.Contains(b, `value="ligar">Entregar sozinha`) {
		t.Errorf("a página:\n%s", b)
	}
	// Quem só lê não liga; o administrador liga, e o contato seguinte leva.
	if r := pagina(e.h, "POST", "/painel/patch/entrega", sessaoTeste, url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "acao": {"ligar"}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if l := e.pede("/painel/patch/entrega", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "acao": {"ligar"}}); l != paginaCurl+"&entrega=ligada" {
		t.Fatal(l)
	}
	if b := e.ve(paginaCurl + "&entrega=ligada"); !strings.Contains(b, "Entrega ligada: nas estações, no próximo contato de cada uma") {
		t.Errorf("a mensagem:\n%s", b)
	}
	if j := e.contato("pc-42"); len(j) != 1 {
		t.Fatalf("ligada: %+v", j)
	}
	// Parada: continua aprovada, e não vai a mais ninguém.
	e.maquina("pc-43", mesa, itemCurl)
	e.pede("/painel/patch/entrega", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "acao": {"parar"}})
	if j := e.contato("pc-43"); len(j) != 0 {
		t.Errorf("parada: %+v", j)
	}
	if ap, _ := e.st.PatchApprovals(t.Context()); len(ap) != 1 || ap[0].DeliverSince != nil {
		t.Errorf("aprovação: %+v", ap)
	}
	if l := e.pede("/painel/patch/entrega", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "acao": {"apagar"}}); l != paginaCurl {
		t.Errorf("ação que não existe: %s", l)
	}
}

// Atualizar o servidor não manda nada para o parque: o que já estava aprovado só vai depois de alguém conferir e ligar.
func TestOQueJaEstavaAprovadoEsperaAlguemLigar(t *testing.T) {
	e := novaEntrega(t)
	e.maquina("pc-42", mesa, itemCurl, itemBash)
	for _, it := range []protocol.PendingItem{itemCurl, itemBash} {
		if ok, _ := e.st.ApprovePatch(t.Context(), store.PatchApproval{Item: it.ID, FixedIn: it.FixedIn, ApprovedBy: "rui.lima"}); !ok {
			t.Fatal("aprovar")
		}
	}
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Fatalf("as de antes foram sozinhas: %+v", j)
	}
	if b := e.ve("/painel/patch"); !strings.Contains(b, "2 itens já aprovados não vão sozinhos") {
		t.Errorf("a faixa:\n%s", b)
	}
	if r := pagina(e.h, "GET", "/painel/patch", sessaoTeste, nil).Body.String(); strings.Contains(r, `action="/painel/patch/entrega"><input type="hidden" name="todas" value="1">2 itens`) && strings.Contains(r, "Conferir e entregar também") {
		t.Error("quem só lê vê o botão")
	}
	r := pagina(e.h, "POST", "/painel/patch/entrega", sessaoAdmin, url.Values{"todas": {"1"}})
	b := r.Body.String()
	_, resto, _ := strings.Cut(b, `name="resumo" value="`)
	resumo, _, _ := strings.Cut(resto, `"`)
	if r.Code != http.StatusOK || resumo == "" || !strings.Contains(b, "2 correções já aprovadas passam a ir sozinhas, em 1 computador") {
		t.Fatalf("conferência: %d\n%s", r.Code, b)
	}
	// Outra lista não passa: confere de novo.
	if b := pagina(e.h, "POST", "/painel/patch/entrega", sessaoAdmin, url.Values{"todas": {"1"}, "confirmar": {"1"}, "resumo": {"outro"}}).Body.String(); !strings.Contains(b, "A lista mudou desde a conferência") {
		t.Errorf("resumo velho:\n%s", b)
	}
	if l := e.pede("/painel/patch/entrega", url.Values{"todas": {"1"}, "confirmar": {"1"}, "resumo": {resumo}}); l != "/painel/patch?status=aprovados&entregues=2" {
		t.Fatal(l)
	}
	if b := e.ve("/painel/patch?status=aprovados&entregues=2"); !strings.Contains(b, "2 correções passam a ir sozinhas") || !strings.Contains(b, "vai sozinho</a>") {
		t.Errorf("a lista:\n%s", b)
	}
	if j := e.contato("pc-42"); len(j) != 1 {
		t.Errorf("ligadas: %+v", j)
	}
}

// O lote pergunta uma vez; com a entrega desligada em Parâmetros, nada é perguntado, e nada vai.
func TestLoteELigaDesligaNosParametros(t *testing.T) {
	e := novaEntrega(t)
	e.maquina("pc-42", mesa, itemCurl, itemBash)
	conferir := url.Values{"filtro": {"1"}}
	b := pagina(e.h, "POST", "/painel/patch/aprovar-lote", sessaoAdmin, conferir).Body.String()
	_, resto, _ := strings.Cut(b, `name="resumo" value="`)
	resumo, _, _ := strings.Cut(resto, `"`)
	if !strings.Contains(b, `name="entregar" value="1" checked`) || resumo == "" || !strings.Contains(b, "Com a entrega marcada, abaixo, aprovar já manda instalar em cada computador que precisa.") {
		t.Fatalf("conferência do lote:\n%s", b)
	}
	l := e.pede("/painel/patch/aprovar-lote", url.Values{"filtro": {"1"}, "confirmar": {"1"}, "resumo": {resumo}, "entrega": {"perguntou"}, "entregar": {"1"}})
	if !strings.Contains(l, "vai=1") || !strings.Contains(e.ve(l), "Vai sozinho a cada computador que precisa: nas estações") {
		t.Errorf("depois do lote: %s", l)
	}
	e.par[api.DeliveryKey], e.par[api.DeliveryServersKey] = delivery.ModeManual, delivery.ModeManual
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Errorf("desligada nos parâmetros: %+v", j)
	}
	if b := e.ve(paginaCurl); !strings.Contains(b, "A entrega automática está desligada em") {
		t.Errorf("a página, desligada:\n%s", b)
	}
	if b := e.ve("/painel/patch"); strings.Contains(b, "vai sozinho a cada computador") {
		t.Error("a faixa apareceu com tudo desligado")
	}
	e.par[api.DeliveryKey] = delivery.ModeContact
	if j := e.contato("pc-42"); len(j) != 1 {
		t.Fatalf("ligada de novo: %+v", j)
	}
	if p, _ := jobs.ParseUpdateParams(e.ultimo("pc-42").Params); strings.Join(p.Names(), ",") != "curl,libcurl4t64,bash" {
		t.Errorf("o lote inteiro num job, a explorada na frente: %v", p.Names())
	}
}

func (e *entregaViva) ultimo(nome string) jobs.Job {
	e.t.Helper()
	l, _ := e.st.Jobs(context.Background(), e.maqs[nome].ID, 1)
	if len(l) == 0 {
		e.t.Fatal("sem job")
	}
	row, _, _ := e.st.JobForMachine(context.Background(), e.maqs[nome].ID, l[0].ID)
	var j jobs.Job
	_ = json.Unmarshal([]byte(row.Payload), &j)
	return j
}

// O servidor espera a janela do prédio dele: o pedido fica pronto e só vale quando ela abrir. Revogar a aprovação o cancela.
func TestServidorRecebeNaJanelaDoPredio(t *testing.T) {
	e := novaEntrega(t)
	abre := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Minute)
	predioComJanela(t, e.st, window.Window{Days: window.AllDays, Start: time.Duration(abre.Hour())*time.Hour + time.Duration(abre.Minute())*time.Minute, Duration: time.Hour, Location: time.UTC})
	id := e.maquina("srv-9001", &protocol.LinuxState{}, itemCurl)
	e.pede("/painel/patch/aprovar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}})
	if j := e.contato("srv-9001"); len(j) != 0 {
		t.Fatalf("fora da janela, nada vai: %+v", j)
	}
	l, _ := e.st.Jobs(t.Context(), id, 5)
	if len(l) != 1 || l[0].State != jobs.StatePending || l[0].NotBefore == nil || !l[0].NotBefore.Equal(abre) || !l[0].NotAfter.Equal(abre.Add(time.Hour)) {
		t.Fatalf("o pedido espera a janela: %+v", l)
	}
	if b := e.ve(paginaCurl); !strings.Contains(b, `<span class="job pendente">espera</span></a> <small class="muted">na janela, a partir de `) {
		t.Errorf("a página:\n%s", b)
	}
	e.pede("/painel/patch/revogar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}})
	if l, _ := e.st.Jobs(t.Context(), id, 5); len(l) != 1 || l[0].State != jobs.StateCanceled || l[0].Detail != store.DeliveryChanged {
		t.Errorf("revogada: %+v", l)
	}
}

// O Windows que já instalou e só falta reiniciar: não recebe de novo, e o painel diz o que falta.
func TestWindowsQueSoFaltaReiniciar(t *testing.T) {
	e := novaEntrega(t)
	falta := protocol.PendingItem{ID: "CVE-2026-50001", Severity: "critical", Exploited: true, Installed: "26300.9600", FixedIn: "26300.9711 (KB5127648)"}
	id := e.maquina("pc-51", nil, falta)
	e.src.fleet.Machines[0].OS, e.src.fleet.Machines[0].PendingUnit = "Windows 11 25H2", "CVEs"
	sim, nao, ligou := true, false, time.Now().Add(-26*time.Hour)
	busca := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now(), Reboot: &protocol.RebootStatus{Pending: &nao, LastBoot: &ligou}, Scans: []protocol.ScanResult{{
		Source: "wua-default", Missing: []protocol.MissingUpdate{{ID: "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c", KBs: []string{"5127648"}, Source: "wua-default"}}}}}
	e.motor.Scan = func(context.Context, string) (protocol.PatchScanReport, bool, error) { return busca, true, nil }
	e.pede("/painel/patch/aprovar", url.Values{"id": {falta.ID}, "fix": {falta.FixedIn}})
	js := e.contato("pc-51")
	if len(js) != 1 || js[0].Type != jobs.TypeWinUpdate {
		t.Fatalf("o contato: %+v", js)
	}
	if ok, _ := e.st.FinishJob(t.Context(), js[0].ID, jobs.StateDone, "instalada(s): KB5127648; o Windows pede reinício para concluir (peça pelo painel: Reiniciar)", time.Now()); !ok {
		t.Fatal("encerrar")
	}
	busca.Reboot.Pending = &sim
	// Nem retomando a entrega: o que já está lá não vai outra vez.
	e.pede("/painel/patch/entrega", url.Values{"id": {falta.ID}, "fix": {falta.FixedIn}, "acao": {"retomar"}})
	if js := e.contato("pc-51"); len(js) != 0 {
		t.Errorf("em dobro: %+v", js)
	}
	item := "/painel/patch/item?" + url.Values{"id": {falta.ID}, "fix": {falta.FixedIn}}.Encode()
	if b := e.ve(item); !strings.Contains(b, `<span class="job concluido">instalada</span></a> <small class="muted">falta o computador reiniciar</small>`) || !strings.Contains(b, "<b class=\"v-verde\">1</b> já instalou") {
		t.Errorf("a página do item:\n%s", b)
	}
	if b := e.ve("/painel/maquinas/" + id + "?aba=pendencias"); !strings.Contains(b, "1 correção aprovada já está instalada, e falta o computador reiniciar.") {
		t.Errorf("a página do computador:\n%s", b)
	}
}

// Cinco computadores não conseguem: a entrega para sozinha, a página e a lista dizem, e o botão retoma.
func TestEntregaParadaApareceERetoma(t *testing.T) {
	e := novaEntrega(t)
	for i := range 6 {
		e.maquina(fmt.Sprintf("pc-%d", i), mesa, itemCurl)
	}
	e.pede("/painel/patch/aprovar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}})
	for i := range 5 {
		if j := e.contato(fmt.Sprintf("pc-%d", i)); len(j) != 1 {
			t.Fatalf("pc-%d: %+v", i, j)
		} else if ok, _ := e.st.FinishJob(t.Context(), j[0].ID, jobs.StateFailed, "o agente informou falha: dependência quebrada", time.Now()); !ok {
			t.Fatal("encerrar")
		}
	}
	revisa(t, e.st)
	if b := e.ve(paginaCurl); !strings.Contains(b, "<strong>Parada:</strong> a entrega parou sozinha: 5 dos últimos 5 computadores não conseguiram") || !strings.Contains(b, `value="retomar">Retomar a entrega`) || strings.Contains(b, "Vai sozinha a cada") {
		t.Errorf("a página:\n%s", b)
	}
	if b := e.ve("/painel/patch"); !strings.Contains(b, `Entrega parada: <a href="/painel/patch/item?fix=8.5.0-2ubuntu10.7&amp;id=curl">curl 8.5.0-2ubuntu10.7</a>`) {
		t.Errorf("a lista:\n%s", b)
	}
	if l := e.pede("/painel/patch/entrega", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "acao": {"retomar"}}); !strings.HasSuffix(l, "&entrega=retomada") {
		t.Fatal(l)
	}
	if j := e.contato("pc-5"); len(j) != 1 {
		t.Errorf("retomada: %+v", j)
	}
	if b := e.ve(paginaCurl); strings.Contains(b, "<strong>Parada:</strong>") {
		t.Error("continua parada na página")
	}
}

// O programa de terceiros: a página pergunta, a versão vai sozinha a quem tem uma mais antiga, e dá para parar e retomar.
func TestProgramaAprovadoVaiSozinho(t *testing.T) {
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}, terceiros: map[string][]protocol.ThirdPartyItem{}}
	par := parametrosFixos{api.DeliveryKey: delivery.ModeContact, api.DeliveryServersKey: delivery.ModeManual}
	motor := &campaign.Engine{Key: priv, ThirdParty: planoDeTerceiros{}}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithCompliance(src), api.WithSettings(par), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithDelivery(motor))
	motor.Store = st
	e := &entregaViva{t: t, h: h, st: st, src: src, par: par, motor: motor, maqs: map[string]maquinaDeTeste{}}
	id := e.maquina("pc-win", nil)
	src.fleet.Machines[0].OS = "Windows 11 Pro 25H2"
	src.terceiros[id] = []protocol.ThirdPartyItem{{AppID: "google-chrome", Program: "Google Chrome", Name: "Google Chrome", State: "DESATUALIZADO", Installed: "150.0.1", Reference: "155.0.8059.40"}}
	_, _ = st.SaveThirdPartyPackage(t.Context(), store.ThirdPartyPackage{AppID: "google-chrome", WingetID: "Google.Chrome", Version: "155.0.8059.40", Architecture: "x64", Type: "wix", URL: "https://exemplo.local/x",
		SHA256: strings.Repeat("a", 64), Size: 170 << 20, Arguments: "/quiet /norestart"})
	const prog = "/painel/patch/programa?app=google-chrome"
	if b := e.ve(prog); !strings.Contains(b, `name="entregar" value="1" checked`) || !strings.Contains(b, "nos servidores, só quando alguém pede") {
		t.Errorf("a pergunta:\n%s", b)
	}
	v := url.Values{"app": {"google-chrome"}, "version": {"155.0.8059.40"}}
	l := e.pede("/painel/patch/terceiros/aprovar", url.Values{"app": v["app"], "version": v["version"], "entrega": {"perguntou"}, "entregar": {"1"}})
	if b := e.ve(l); !strings.Contains(b, "Vai sozinho a cada computador que precisa: nas estações, no próximo contato de cada uma") || !strings.Contains(b, "Vai sozinha desde") {
		t.Errorf("aprovada: %s\n%s", l, b)
	}
	j := e.contato("pc-win")
	if len(j) != 1 || j[0].Type != jobs.TypeThirdParty {
		t.Fatalf("o contato: %+v", j)
	}
	muda := func(acao, quer string) {
		t.Helper()
		if l := e.pede("/painel/patch/terceiros/entrega", url.Values{"app": v["app"], "version": v["version"], "acao": {acao}}); l != prog+"&entrega="+quer {
			t.Errorf("%s: %s", acao, l)
		}
	}
	muda("parar", "parada")
	if b := e.ve(prog + "&entrega=parada"); !strings.Contains(b, "Entrega parada: a correção continua aprovada") || !strings.Contains(b, "Só vai quando alguém pede.") {
		t.Errorf("parada:\n%s", b)
	}
	muda("ligar", "ligada")
	muda("retomar", "retomada")
	// A campanha de todos os programas também não segura o que já vai sozinho, e o botão deixa só ela levar.
	todos := formCampanha("tipo", campaign.TypeThirdPartyAll)
	if b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, todos).Body.String(); !strings.Contains(b, "já vai sozinha:</strong> google-chrome 155.0.8059.40.") {
		t.Errorf("a campanha:\n%s", b)
	}
	todos.Set("parar", "1")
	if b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, todos).Body.String(); !strings.Contains(b, "A entrega dessa atualização parou") || strings.Contains(b, "já vai sozinha") {
		t.Errorf("parada pela campanha:\n%s", b)
	}
	if ap, _ := st.ThirdPartyApprovals(t.Context()); len(ap) != 1 || ap[0].DeliverSince != nil {
		t.Errorf("continua aprovada, e sem entrega: %+v", ap)
	}
	muda("ligar", "ligada")
	if l := e.pede("/painel/patch/terceiros/entrega", url.Values{"app": {""}, "acao": {"ligar"}}); l != "/painel/patch?aba=terceiros" {
		t.Errorf("sem programa: %s", l)
	}
	if r := pagina(h, "POST", "/painel/patch/terceiros/entrega", sessaoTeste, url.Values{"app": v["app"], "version": v["version"], "acao": {"parar"}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	// Revogar tira a entrega junto.
	e.pede("/painel/patch/terceiros/revogar", v)
	if ap, _ := st.ThirdPartyApprovals(t.Context()); len(ap) != 0 {
		t.Errorf("revogada: %+v", ap)
	}
}

// planoDeTerceiros: todo programa aprovado está pronto, e todo computador precisa.
type planoDeTerceiros struct{}

func (planoDeTerceiros) Ready(context.Context, string, string) (string, error) { return "", nil }
func (planoDeTerceiros) Job(_ context.Context, _, app, version string) (*jobs.ThirdPartyParams, string, error) {
	return &jobs.ThirdPartyParams{App: app, Version: version, SHA256: strings.Repeat("a", 64), Size: 10, Installer: "msi", Args: []string{"/quiet"}, Signer: "Google LLC"}, "", nil
}

// Pelo robô, quem aprova lê antes de confirmar que aprovar já manda instalar, e a trilha registra.
func TestRoboDizQueAprovarEntrega(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	r := novoRobo(t, api.WithSettings(parametrosFixos{api.DeliveryKey: delivery.ModeContact, api.DeliveryServersKey: delivery.ModeManual}), api.WithDelivery(&campaign.Engine{Key: priv}))
	const vai = "Vai sozinho a cada computador que precisa: nas estações, no próximo contato de cada uma; nos servidores, só quando alguém pede."
	btn := tgBotao(r.diz(t, "/pendencias"), "curl")
	if s := tgTexto(r.toca(t, btn)); !strings.Contains(s, "Aprovar como thyago?\n"+vai) {
		t.Fatalf("a confirmação:\n%s", s)
	}
	if s := tgTexto(r.confirma(t, btn)); !strings.Contains(s, "Aprovado por thyago. "+vai) {
		t.Fatalf("o resultado:\n%s", s)
	}
	if ap, _ := r.st.PatchApprovals(t.Context()); len(ap) != 1 || ap[0].DeliverSince == nil {
		t.Errorf("aprovação: %+v", ap)
	}
	if ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: "patch.aprovar"}); len(ev) != 1 || !strings.HasSuffix(ev[0].Detail, "via Telegram · vai sozinha") {
		t.Errorf("trilha: %+v", ev)
	}
}

// Os programas dos Macs: a página pergunta, diz que vai sozinho, e tem o parar, o retomar e o ligar de cada um.
func TestProgramaDeMacVaiSozinho(t *testing.T) {
	const nova = "159.0.8154.113"
	pub, priv, _ := jobs.GenerateKey()
	_ = pub
	p := novoParqueDeMacs(t, api.WithSettings(parametrosFixos{api.DeliveryKey: delivery.ModeContact, api.DeliveryServersKey: delivery.ModeWindow}), api.WithDelivery(&campaign.Engine{Key: priv}))
	for i := range 6 {
		p.poe(t, fmt.Sprintf("mac-%d", i), "macOS 26.7.3", "Google Chrome 158.0.8000.1")
	}
	p.fabricante("google-chrome", nova)
	ver := func(caminho string) string {
		t.Helper()
		return pagina(p.h, "GET", caminho, sessaoAdmin, nil).Body.String()
	}
	pede := func(acao string, form url.Values) string {
		t.Helper()
		r := pagina(p.h, "POST", "/painel/macs/programas/"+acao, sessaoAdmin, form)
		if r.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d %s", acao, r.Code, r.Body)
		}
		return ver(local(r))
	}
	desde := func() *time.Time {
		l, _ := p.st.ThirdPartyApprovals(t.Context())
		if len(l) != 1 || l[0].AppID != "google-chrome/macos" {
			t.Fatalf("aprovações: %+v", l)
		}
		return l[0].DeliverSince
	}
	if b := ver("/painel/macs/programas"); !strings.Contains(b, "os que têm uma menor recebem a atualização sozinhos, no próximo contato de cada um.") || !strings.Contains(b, `name="entregar" value="1" checked`) {
		t.Errorf("a pergunta:\n%s", b)
	}
	b := pede("aprovar", url.Values{"sel": {marca("google-chrome", nova)}, "entrega": {"perguntou"}, "entregar": {"1"}})
	if desde() == nil || !strings.Contains(b, "1 programa aprovado para os Macs. Vai sozinho a cada Mac que precisa: no próximo contato de cada um.") || !strings.Contains(soTexto(linha(b, "google-chrome")), "recebem sozinhos, no próximo contato de cada um") || !strings.Contains(soTexto(linha(b, "google-chrome")), "UTC Parar a entrega Revogar") {
		t.Errorf("aprovado:\n%s", soTexto(b))
	}
	if b := pede("entrega", url.Values{"parar": {marca("google-chrome", nova)}}); desde() != nil || !strings.Contains(b, "Entrega parada: a correção continua aprovada") || !strings.Contains(soTexto(linha(b, "google-chrome")), "Entregar sozinha Revogar") {
		t.Errorf("parada:\n%s", soTexto(b))
	} else if strings.Contains(linha(b, "google-chrome"), "sozinhos") {
		t.Error("parada, e a linha diz que recebem sozinhos")
	}
	if b := pede("entrega", url.Values{"ligar": {marca("google-chrome", nova)}}); desde() == nil || !strings.Contains(b, "Entrega ligada: no próximo contato de cada um.") {
		t.Errorf("ligada:\n%s", soTexto(b))
	}
	if b := pede("entrega", url.Values{"apagar": {marca("google-chrome", nova)}}); desde() == nil || !strings.Contains(b, "Nenhum programa marcado.") {
		t.Errorf("pedido que não existe:\n%s", soTexto(b))
	}
	// Cinco Macs não conseguem: a linha diz, e o botão retoma.
	raw, _ := json.Marshal(jobs.ThirdPartyParams{App: "google-chrome", Version: nova, SHA256: strings.Repeat("a", 64), Size: 10, Installer: "installomator", Args: []string{"googlechromepkg"}})
	for i := range 5 {
		rec, err := jobs.Issue(t.Context(), p.st, priv, jobs.Request{MachineID: fmt.Sprintf("mac-%d", i), Type: jobs.TypeThirdParty, TTL: time.Hour, By: store.DeliveryAuthor, Params: raw}, time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if ok, _ := p.st.FinishJob(t.Context(), rec.ID, jobs.StateFailed, "o Installomator não baixou", time.Now().Add(time.Minute)); !ok {
			t.Fatal("encerrar")
		}
	}
	revisa(t, p.st)
	if l := soTexto(linha(ver("/painel/macs/programas"), "google-chrome")); !strings.Contains(l, "a entrega parou sozinha: 5 dos últimos 5 computadores não conseguiram (o Installomator não baixou)") || !strings.Contains(l, "Retomar Parar a entrega Revogar") || strings.Contains(l, "sozinhos") {
		t.Errorf("a parada: %s", l)
	}
	antes := *desde()
	relogioAnda()
	if b := pede("entrega", url.Values{"retomar": {marca("google-chrome", nova)}}); !desde().After(antes) || !strings.Contains(b, "Entrega retomada") {
		t.Errorf("retomada:\n%s", soTexto(b))
	}
	// Quem só lê vê o que acontece, sem os botões.
	leitura := pagina(p.h, "GET", "/painel/macs/programas", sessaoTeste, nil).Body.String()
	if l := soTexto(linha(leitura, "google-chrome")); !strings.Contains(l, "recebem sozinhos") || strings.Contains(leitura, "Parar a entrega") {
		t.Errorf("leitura: %s", l)
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/entrega", sessaoTeste, url.Values{"parar": {marca("google-chrome", nova)}}); r.Code != http.StatusForbidden || desde() == nil {
		t.Errorf("leitura parou: %d", r.Code)
	}
}

// Uma campanha não segura o que já vai sozinho, nem com piloto: a conferência diz o quê, e um botão deixa só a campanha levar.
func TestCampanhaDizOQueNaoSegura(t *testing.T) {
	e := novaEntrega(t)
	ids := parquePorPredio(t, e.st)
	e.maquina("pc-42", mesa, itemCurl, itemBash)
	sede, forum := fmt.Sprint(ids["PREDIO SEDE"]), fmt.Sprint(ids["FORUM GERAL"])
	confere := func(sessao string, kv ...string) *httptest.ResponseRecorder {
		t.Helper()
		f := formCampanha(append([]string{"sem_local", "", "sem_local_ok", "", "predio", sede + "|" + forum}, kv...)...)
		return pagina(e.h, "POST", "/painel/campanhas/nova", sessao, f)
	}
	pacotes := []string{"tipo", "update", "fontes", "curl bash"}
	piloto := append([]string{"piloto", "predio", "piloto_predio", forum}, pacotes...)
	const botao = `<button form="criar" type="submit" name="parar" value="1">Parar a entrega e levar só por campanha</button>`
	nada := func(quando string, r *httptest.ResponseRecorder) {
		t.Helper()
		if b := r.Body.String(); r.Code != http.StatusOK || !strings.Contains(b, "Conferir a campanha") || strings.Contains(b, "já vai sozinha") || strings.Contains(b, botao) {
			t.Errorf("%s: %d\n%s", quando, r.Code, b)
		}
	}
	e.pede("/painel/patch/aprovar", url.Values{"id": {"bash"}, "fix": {itemBash.FixedIn}, "entrega": {"perguntou"}}) // só aprovar
	nada("nada vai sozinho", confere(sessaoAdmin, piloto...))
	e.pede("/painel/patch/aprovar", url.Values{"id": {"curl"}, "fix": {itemCurl.FixedIn}, "entrega": {"perguntou"}, "entregar": {"1"}})
	b := confere(sessaoAdmin, piloto...).Body.String()
	if !strings.Contains(b, "Uma atualização desta campanha já vai sozinha:</strong> curl 8.5.0-2ubuntu10.7.") || !strings.Contains(b, botao) ||
		!strings.Contains(b, "Cada computador que precisa recebe sem esperar a campanha, nem o piloto dela: nas estações, no próximo contato de cada uma; nos servidores, na janela de manutenção do prédio.") ||
		!strings.Contains(b, `<form class="lote" id="criar" method="post" action="/painel/campanhas/nova">`) {
		t.Errorf("com piloto:\n%s", b)
	}
	if b := confere(sessaoAdmin, pacotes...).Body.String(); !strings.Contains(b, "recebe sem esperar a campanha: nas estações") {
		t.Errorf("sem piloto:\n%s", b)
	}
	nada("outro pacote", confere(sessaoAdmin, "tipo", "update", "fontes", "bash"))
	nada("outro tipo", confere(sessaoAdmin))
	if b := confere(sessaoAdmin, "tipo", campaign.TypeOSAll).Body.String(); !strings.Contains(b, "já vai sozinha:</strong> curl 8.5.0-2ubuntu10.7.") {
		t.Errorf("todas do sistema:\n%s", b)
	}
	// A que todos já instalaram não conta: não há a quem ela vá.
	agora := time.Now()
	vim := store.PatchApproval{Item: "vim", FixedIn: "9.1-7", ApprovedBy: "rui.lima", DeliverSince: &agora}
	_, _ = e.st.ApprovePatch(t.Context(), vim)
	nada("já instalada em todos", confere(sessaoAdmin, "tipo", "update", "fontes", "vim"))
	// Desligada em Parâmetros, nada vai sozinho.
	e.par[api.DeliveryKey], e.par[api.DeliveryServersKey] = delivery.ModeManual, delivery.ModeManual
	nada("entrega desligada", confere(sessaoAdmin, piloto...))
	e.par[api.DeliveryKey], e.par[api.DeliveryServersKey] = delivery.ModeContact, delivery.ModeWindow

	// O botão: a entrega para, nada é criado, e a conferência volta com o que foi escolhido.
	parar := append([]string{"parar", "1"}, piloto...)
	if r := confere(sessaoTeste, parar...); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	r := confere(sessaoAdmin, parar...)
	nada("parada", r)
	if b := r.Body.String(); !strings.Contains(b, "A entrega dessa atualização parou: agora ela só vai por campanha, ou quando alguém pedir.") || !strings.Contains(b, `name="fontes" value="curl bash"`) ||
		!strings.Contains(b, `name="piloto_predio" value="`+forum+`"`) {
		t.Errorf("depois de parar:\n%s", b)
	}
	if l, _ := e.st.Campaigns(t.Context(), 10); len(l) != 0 {
		t.Errorf("parar não cria: %+v", l)
	}
	ap, _ := e.st.PatchApprovals(t.Context())
	for _, a := range ap {
		if a.Item != "vim" && a.DeliverSince != nil {
			t.Errorf("continua aprovada, e sem entrega: %+v", a)
		}
	}
	if len(ap) != 3 {
		t.Errorf("as três continuam aprovadas: %+v", ap)
	}
	if j := e.contato("pc-42"); len(j) != 0 {
		t.Errorf("parada, nada vai sozinho: %+v", j)
	}
	if l, _ := e.st.AuditEvents(t.Context(), store.AuditFilter{Action: "patch.entrega", Limit: 5}); len(l) != 1 || l[0].Detail != "curl 8.5.0-2ubuntu10.7 · parada, para ir por campanha" {
		t.Errorf("auditoria: %+v", l)
	}
	if r := confere(sessaoAdmin, parar...); strings.Contains(r.Body.String(), "parou") {
		t.Error("de novo: não havia mais o que parar")
	}

	// Sem a avaliação do parque, avisa por todas as aprovadas com entrega, e a campanha continua possível.
	e = novaEntrega(t)
	e.src.err = errors.New("banco fora")
	_, _ = e.st.ApprovePatch(t.Context(), vim)
	r = pagina(e.h, "POST", "/painel/campanhas/nova", sessaoAdmin, formCampanha("tipo", campaign.TypeOSAll))
	if b := r.Body.String(); r.Code != http.StatusOK || !strings.Contains(b, "já vai sozinha:</strong> vim 9.1-7.") || !strings.Contains(b, `name="confirmar" value="1"`) {
		t.Errorf("sem a avaliação: %d\n%s", r.Code, b)
	}
}

// As correções que foram no mesmo pedido param juntas: a lista as mostra numa linha só, e um botão retoma todas.
func TestParadasJuntasRetomamJuntas(t *testing.T) {
	e := novaEntrega(t)
	for i := range 6 {
		e.maquina(fmt.Sprintf("pc-%d", i), mesa, itemCurl, itemBash)
	}
	for _, it := range []protocol.PendingItem{itemCurl, itemBash} {
		e.pede("/painel/patch/aprovar", url.Values{"id": {it.ID}, "fix": {it.FixedIn}})
	}
	for i := range 5 {
		j := e.contato(fmt.Sprintf("pc-%d", i))
		if len(j) != 1 {
			t.Fatalf("pc-%d: %+v", i, j)
		}
		_, _ = e.st.FinishJob(t.Context(), j[0].ID, jobs.StateFailed, "dependência quebrada", time.Now())
	}
	revisa(t, e.st)
	b := e.ve("/painel/patch")
	if !strings.Contains(soTexto(b), "2 entregas paradas: bash 5.2-3 , curl 8.5.0-2ubuntu10.7 . Pararam juntas, e uma só pode ter segurado as outras. A entrega parou sozinha: 5 dos últimos 5 computadores não conseguiram (dependência quebrada). Retomar as 2") {
		t.Errorf("a faixa:\n%s", soTexto(b))
	}
	// Uma terceira não é segurada por elas, e a aba do computador diz as duas coisas.
	vim := protocol.PendingItem{ID: "vim", FixedIn: "9.1-7", Packages: []string{"vim"}}
	id := e.maquina("pc-novo", mesa, itemCurl, itemBash, vim)
	agora := time.Now()
	_, _ = e.st.ApprovePatch(t.Context(), store.PatchApproval{Item: "vim", FixedIn: "9.1-7", ApprovedBy: "rui.lima", DeliverSince: &agora})
	if b := soTexto(e.ve("/painel/maquinas/" + id + "?aba=pendencias")); !strings.Contains(b, "1 correção aprovada vai sozinha, nas estações, no próximo contato de cada uma; nos servidores, na janela de manutenção do prédio. A entrega de 2 correções aprovadas parou sozinha, porque falhou em muitos computadores.") {
		t.Errorf("a aba do computador:\n%s", b)
	}
	if b := soTexto(e.ve(paginaCurl)); !strings.Contains(b, "espera alguém retomar a entrega") {
		t.Errorf("a página da parada:\n%s", b)
	}
	// Só quem administra retoma, e só o que a faixa mostrou.
	m := regexp.MustCompile(`name="paradas" value="([0-9a-f]+)"`).FindStringSubmatch(b)
	if m == nil {
		t.Fatal("sem o botão")
	}
	if b := pagina(e.h, "GET", "/painel/patch", sessaoTeste, nil).Body.String(); !strings.Contains(b, "2 entregas paradas") || strings.Contains(b, `name="paradas"`) {
		t.Error("quem só lê vê a parada, sem o botão")
	}
	if r := pagina(e.h, "POST", "/painel/patch/entrega", sessaoTeste, url.Values{"paradas": {m[1]}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if l := e.pede("/painel/patch/entrega", url.Values{"paradas": {"00ff"}}); l != "/painel/patch?erro=paradas" || !strings.Contains(e.ve(l), "As entregas paradas mudaram desde que a página abriu.") {
		t.Errorf("outra lista: %s", l)
	}
	l := e.pede("/painel/patch/entrega", url.Values{"paradas": {m[1]}})
	if b := e.ve(l); l != "/painel/patch?retomadas=2" || !strings.Contains(b, "2 entregas retomadas: os computadores em que não deu certo tentam de novo, nas estações") || strings.Contains(b, "entregas paradas") {
		t.Errorf("retomadas: %s\n%s", l, soTexto(b))
	}
	if j := e.contato("pc-5"); len(j) != 1 {
		t.Errorf("volta a ir: %+v", j)
	}
	if l, _ := e.st.AuditEvents(t.Context(), store.AuditFilter{Action: "patch.entrega", Limit: 5}); len(l) != 1 || l[0].Detail != "bash 5.2-3, curl 8.5.0-2ubuntu10.7 · retomada" {
		t.Errorf("auditoria: %+v", l)
	}
}

// No Windows, um KB fecha muitas CVEs: parar, ligar e retomar na página de uma vale para ele inteiro.
func TestEntregaDoKBInteiro(t *testing.T) {
	e := novaEntrega(t)
	const build = "26200.7462 (KB5127648)"
	itens := []protocol.PendingItem{{ID: "CVE-2026-1", FixedIn: build, Severity: "Critical"}, {ID: "CVE-2026-2", FixedIn: build}, {ID: "CVE-2026-3", FixedIn: build}}
	e.maquina("pc-win", nil, itens...)
	e.src.fleet.Machines[0].OS, e.src.fleet.Machines[0].PendingUnit = "Windows 11 Pro 25H2", "CVEs"
	pag := func(cve string) string {
		return "/painel/patch/item?" + url.Values{"id": {cve}, "fix": {build}}.Encode()
	}
	for _, it := range itens[:2] {
		e.pede("/painel/patch/aprovar", url.Values{"id": {it.ID}, "fix": {build}})
	}
	ligadas := func() (n int) {
		l, _ := e.st.PatchApprovals(t.Context())
		for _, a := range l {
			if a.DeliverSince != nil {
				n++
			}
		}
		return n
	}
	muda := func(cve, acao string) {
		t.Helper()
		e.pede("/painel/patch/entrega", url.Values{"id": {cve}, "fix": {build}, "acao": {acao}})
	}
	if b := soTexto(e.ve(pag("CVE-2026-1"))); !strings.Contains(b, "Vale para a correção inteira: KB5127648, com 2 CVEs aprovadas.") || ligadas() != 2 {
		t.Errorf("a página de uma CVE: %d\n%s", ligadas(), b)
	}
	if muda("CVE-2026-1", "parar"); ligadas() != 0 {
		t.Errorf("parar numa deixou %d mandando", ligadas())
	}
	if muda("CVE-2026-2", "ligar"); ligadas() != 2 {
		t.Errorf("ligar: %d", ligadas())
	}
	// A que ninguém aprovou mostra que a correção vai pelas outras, e dá para parar dali.
	if b := soTexto(e.ve(pag("CVE-2026-3"))); !strings.Contains(b, "aguardando aprovação") || !strings.Contains(b, "KB5127648, com 2 CVEs aprovadas.") || !strings.Contains(b, "Vai sozinha a cada computador que precisa") || !strings.Contains(b, "Parar a entrega") {
		t.Errorf("a não aprovada:\n%s", b)
	}
	e.pede("/painel/patch/revogar", url.Values{"id": {"CVE-2026-1"}, "fix": {build}})
	if b := soTexto(e.ve(pag("CVE-2026-1") + "&revogado=1")); !strings.Contains(b, "Aprovação revogada: o item volta a aguardar aprovação. A correção continua indo, por outra CVE aprovada dela: para segurar, use Parar a entrega, abaixo.") {
		t.Errorf("revogar uma:\n%s", b)
	}
	if muda("CVE-2026-3", "parar"); ligadas() != 0 {
		t.Errorf("parar pela não aprovada: %d", ligadas())
	}
	e.pede("/painel/patch/revogar", url.Values{"id": {"CVE-2026-2"}, "fix": {build}})
	if b := soTexto(e.ve(pag("CVE-2026-2") + "&revogado=1")); strings.Contains(b, "continua indo") || strings.Contains(b, "Vale para a correção inteira") {
		t.Errorf("revogadas todas:\n%s", b)
	}
}
