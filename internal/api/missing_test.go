package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func estadoFora(pessoa string) *protocol.MachineState {
	return &protocol.MachineState{CollectedAt: time.Now().UTC(), Disks: []protocol.Disk{},
		Interfaces: []protocol.NetInterface{
			{Name: "Wi-Fi", MAC: "02:00:5e:10:00:01", LocalMAC: true, IPv4: []string{"203.0.113.40/24"}, Up: true},
			{Name: "Ethernet", MAC: "00:00:5e:00:53:01", IPv4: []string{"192.0.2.77/24"}, Up: true},
			{Name: "Ethernet 2", MAC: "00:00:5e:00:53:02", IPv4: []string{"198.51.100.200/24"}, Up: false}},
		Users: []protocol.LoggedUser{{Account: `EXEMPLO\` + pessoa, DisplayName: "Fulano de Tal", Session: protocol.SessionConsole, Active: true}, {Account: `EXEMPLO\outra`, Session: protocol.SessionConsole}}}
}

// fala faz um check-in; rele: pela porta do relé.
func fala(t *testing.T, h http.Handler, cred string, st *protocol.MachineState, rele bool) {
	t.Helper()
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now().UTC(), State: st})
	if rele {
		dentro := h
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dentro.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context())))
		})
	}
	if r := envia(h, "POST", "/api/v1/agent/checkin", cred, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
}

// Marcar (N1), a página com o roteiro e o que estava protegido, os sinais de dentro e de fora, não
// aposentar com o caso aberto, encerrar.
func TestComputadorDesaparecido(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	pos := posturaWin(func(p *protocol.Posture) { p.Volumes[0].Encrypted = bp(false) })
	est := estadoFora("fulano")
	est.Posture = pos
	fala(t, h, cred, est, false)

	ver := func(sessao, p string) string {
		t.Helper()
		r := pagina(h, "GET", p, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, r.Code)
		}
		return r.Body.String()
	}
	manda := func(sessao, p string, f url.Values) (int, string) {
		t.Helper()
		r := pagina(h, "POST", p, sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	tem := func(onde, s string, quer ...string) {
		t.Helper()
		for _, q := range quer {
			if !strings.Contains(s, q) {
				t.Errorf("%s: sem %q", onde, q)
			}
		}
	}
	maq := "/painel/maquinas/" + maqWin
	if !strings.Contains(ver(sessaoN1, maq), `id="desaparecido"`) || strings.Contains(ver(sessaoTeste, maq), `id="desaparecido"`) {
		t.Error("marca quem atende, não a leitura")
	}
	tem("lista vazia", ver(sessaoTeste, "/painel/desaparecidos"), "Nenhum computador desaparecido")
	if c, _ := manda(sessaoTeste, maq+"/desaparecido", url.Values{"tipo": {"roubado"}}); c != http.StatusForbidden {
		t.Errorf("leitura marca: %d", c)
	}
	if _, loc := manda(sessaoN1, maq+"/desaparecido", url.Values{"tipo": {"abduzido"}}); !strings.Contains(loc, "roubado, perdido") {
		t.Error(loc)
	}
	if _, loc := manda(sessaoN1, maq+"/desaparecido", url.Values{"tipo": {"perdido"}, "nota": {strings.Repeat("ã", 1001)}}); !strings.Contains(loc, "o texto") {
		t.Error(loc)
	}
	if _, loc := manda(sessaoN1, "/painel/maquinas/nao-existe/desaparecido", url.Values{"tipo": {"perdido"}}); !strings.Contains(loc, "não está mais no parque") {
		t.Error(loc)
	}
	if _, loc := manda(sessaoN1, maq+"/desaparecido", url.Values{"tipo": {"roubado"}, "nota": {"levado do <carro>\r\nna noite de 21/12"}}); loc != "/painel/desaparecidos/1?feito=aberto" {
		t.Fatal(loc)
	}
	if _, loc := manda(sessaoAdmin, maq+"/desaparecido", url.Values{"tipo": {"perdido"}}); !strings.Contains(loc, "já está marcado") {
		t.Error(loc)
	}
	p := ver(sessaoTeste, "/painel/desaparecidos/1")
	tem("página", p, "levado do &lt;carro&gt;", "Troque a senha de Fulano de Tal (EXEMPLO\\fulano)", "O disco não estava todo cifrado", "Registre o boletim", "00:00:5e:00:53:01", "Nenhum sinal", "Não aposente")
	if strings.Contains(p, "02:00:5e:10:00:01") || strings.Contains(p, "Encerrar o caso") {
		t.Error("o endereço físico aleatório não identifica o equipamento; e a leitura não encerra")
	}
	tem("máquina", ver(sessaoTeste, maq+"?aba=hardware"), "Marcado como roubado ou furtado", "Nenhum sinal desde então")
	tem("linha do tempo", ver(sessaoTeste, maq+"?aba=tempo"), "Marcado como roubado ou furtado")

	// Os sinais: o mesmo lugar conta; de fora, o endereço do relé não aparece.
	fala(t, h, cred, estadoFora("fulano"), true)
	fala(t, h, cred, estadoFora("fulano"), true)
	fala(t, h, cred, nil, false)
	l, _ := st.MissingSightings(ctx, store.SightingFilter{CaseID: 1})
	if len(l) != 2 || l[1].Contacts != 2 || !l[1].Relay || l[1].Addr != "" || l[1].Net != "192.0.2.77" || l[1].People != `Fulano de Tal (EXEMPLO\fulano)` || l[0].Relay || l[0].Addr == "" || l[0].People != "" {
		t.Fatalf("sinais: %+v", l)
	}
	tem("sinais", ver(sessaoTeste, "/painel/desaparecidos/1"), "fora da rede, pelo relé (placas: 192.0.2.77) · usando: Fulano de Tal", "dentro da rede, ", "log do HAProxy")
	tem("lista", ver(sessaoTeste, "/painel/desaparecidos"), "2 lugar(es)", "Roubado ou furtado")

	// Aposentar cortaria o sinal.
	if _, loc := manda(sessaoAdmin, maq+"/aposentar", url.Values{"motivo": {"foi roubado"}}); !strings.HasSuffix(loc, "erro=desaparecida") {
		t.Error(loc)
	}
	b := ver(sessaoAdmin, maq+"?erro=desaparecida")
	tem("aposentar", b, "Não foi aposentado")
	if strings.Contains(b, maq+"/aposentar") || strings.Contains(b, `id="desaparecido"`) {
		t.Error("com o caso aberto, nem aposentar nem marcar de novo")
	}

	if _, loc := manda(sessaoN1, "/painel/desaparecidos/1/encerrar", url.Values{"nota": {" "}}); !strings.Contains(loc, "erro=") {
		t.Error(loc)
	}
	if c, _ := manda(sessaoTeste, "/painel/desaparecidos/1/encerrar", url.Values{"nota": {"achei"}}); c != http.StatusForbidden {
		t.Errorf("leitura encerra: %d", c)
	}
	for range 2 { // a segunda não muda nada
		if _, loc := manda(sessaoN1, "/painel/desaparecidos/1/encerrar", url.Values{"nota": {"devolvido pela portaria"}}); !strings.HasSuffix(loc, "feito=encerrado") {
			t.Error(loc)
		}
	}
	fala(t, h, cred, estadoFora("beltrano"), false)
	if l, _ := st.MissingSightings(ctx, store.SightingFilter{CaseID: 1}); len(l) != 2 {
		t.Errorf("encerrado não guarda mais: %+v", l)
	}
	tem("encerrado", ver(sessaoTeste, "/painel/desaparecidos/1"), "devolvido pela portaria", "Encerrado em")
	tem("lista", ver(sessaoTeste, "/painel/desaparecidos"), "Nenhum computador desaparecido", "devolvido pela portaria")
	for _, a := range []string{"desaparecido.abrir", "desaparecido.encerrar"} {
		if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: a}); len(ev) != 1 || ev[0].Username != "ana.souza" || ev[0].Target != maqWin {
			t.Errorf("trilha de %s: %+v", a, ev)
		}
	}
	for _, x := range []string{"0", "2", "abc", "-1", "99999999999999999999"} {
		if r := pagina(h, "GET", "/painel/desaparecidos/"+x, sessaoTeste, nil); r.Code != http.StatusNotFound {
			t.Errorf("caso %s: %d", x, r.Code)
		}
		if c, _ := manda(sessaoN1, "/painel/desaparecidos/"+x+"/encerrar", url.Values{"nota": {"achei"}}); c != http.StatusNotFound {
			t.Errorf("encerrar %s: %d", x, c)
		}
	}
}

// Aposentar em lote deixa a desaparecida de fora, e diz.
func TestLoteNaoAposentaDesaparecida(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	credencialDe(t, st, maqWin)
	ultimoContato(t, st, time.Now().Add(-40*24*time.Hour))
	if _, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: maqWin, Kind: store.MissingLost, OpenedAt: time.Now(), OpenedBy: "ana"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r := pagina(h, "POST", "/painel/inventario/aposentar", sessaoAdmin, url.Values{"q": {maqWin}, "campo": {"todos"}, "n": {"1"}, "motivo": {"sem contato há 40 dias"}})
	loc := r.Header().Get("Location")
	if !strings.Contains(loc, "aposentadas=0") || !strings.Contains(loc, "desaparecidas=1") {
		t.Fatalf("%d %s", r.Code, loc)
	}
	if b := pagina(h, "GET", loc, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "1 marcada(s) como desaparecida(s)") {
		t.Error("a tela não diz por que ela ficou")
	}
}

// Pelo robô: marcar com o texto e o código, o detalhe e o resumo dizem, encerrar.
func TestDesaparecidoNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	fala(t, r.h, cred, estadoFora("fulano"), false)
	menu := r.toca(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Perdido ou roubado"))
	if s := tgTexto(menu); !strings.Contains(s, "O que houve com") {
		t.Fatalf("%s", s)
	}
	b := tgBotao(menu, "Perdido")
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "esquecido no táxi hoje cedo")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Marcado por thyago") || !strings.Contains(s, "/painel/desaparecidos/1") || !strings.Contains(s, "troque a senha") {
		t.Errorf("%s", s)
	}
	l, _ := r.st.MissingCases(ctx, store.MissingFilter{Open: true})
	if len(l) != 1 || l[0].Kind != store.MissingLost || l[0].Note != "esquecido no táxi hoje cedo" || l[0].OpenedBy != "thyago" {
		t.Fatalf("%+v", l)
	}
	if s := tgTexto(r.diz(t, "/resumo")); !strings.Contains(s, "1 computador desaparecido") {
		t.Errorf("resumo: %s", s)
	}
	det := r.diz(t, "/maquina 92fc3b93")
	if s := tgTexto(det); !strings.Contains(s, "Marcado como perdido") {
		t.Errorf("detalhe: %s", s)
	}
	b = tgBotao(det, "Encontrado")
	r.toca(t, b)
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	r.diz(t, "devolvido pelo taxista")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1))); !strings.Contains(s, "Caso encerrado por thyago") {
		t.Errorf("%s", s)
	}
	if l, _ := r.st.MissingCases(ctx, store.MissingFilter{Open: true}); len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

// O check-in da desaparecida com cada consulta falhando: o que é do caso nunca o derruba, e o
// contato seguinte guarda o sinal.
func TestSinalComOBancoFalhandoPostgres(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	cred, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: maqWin, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: maqWin, Kind: store.MissingStolen, OpenedAt: agora, OpenedBy: "t"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: agora, State: estadoFora("fulano")})
	log := &syncBuffer{}
	doCaso := 0
	n := comFalhas(func() http.Handler { return api.New(st, slog.New(slog.NewTextHandler(log, nil))) }, func() *http.Request {
		r := httptest.NewRequest("POST", "/api/v1/agent/checkin", strings.NewReader(string(corpo)))
		r.Header.Set("Authorization", "Bearer "+cred)
		r.Header.Set("Content-Type", "application/json")
		return r
	}, func(w *httptest.ResponseRecorder, sql string) {
		if strings.Contains(sql, "missing_") {
			doCaso++
			if w.Code != http.StatusOK {
				t.Errorf("%d com a falha em %.80s", w.Code, sql)
			}
		}
	})
	if doCaso != 2 || strings.Count(log.String(), `msg="desaparecidos: `) != 2 {
		t.Errorf("falhas do caso: %d de %d\n%s", doCaso, n, log.String())
	}
	l, err := st.MissingSightings(ctx, store.SightingFilter{Open: true})
	if err != nil || len(l) != 1 || l[0].People != `Fulano de Tal (EXEMPLO\fulano)` {
		t.Errorf("%+v %v", l, err)
	}
}
