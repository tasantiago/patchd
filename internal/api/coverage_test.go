package api_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// comTrend é a memória com os endpoints da Trend, que só o PostgreSQL guarda.
type comTrend struct {
	*store.Memory
	eps []visionone.EndpointRow
}

func (c *comTrend) VisionOneEndpoints(context.Context) ([]visionone.EndpointRow, error) {
	return c.eps, nil
}

const semAgente = "/painel/inventario/sem-agente"

// bancoDoParque é o que estes testes pedem ao banco, seja ele a memória ou o PostgreSQL.
type bancoDoParque interface {
	api.Store
	CreatePanelSession(context.Context, []byte, panel.Session) error
	NoteRefusedEnrollment(context.Context, identity.RefusedEnrollment) error
	AuditEvents(context.Context, store.AuditFilter) ([]store.AuditEvent, error)
}

// nosDoisBancos roda o teste com a memória e com o PostgreSQL de verdade (pulado sem PATCHD_TEST_DATABASE_URL): as consultas têm de dizer o mesmo.
func nosDoisBancos(t *testing.T, teste func(t *testing.T, h http.Handler, st bancoDoParque), opts ...api.Option) {
	t.Helper()
	t.Run("memoria", func(t *testing.T) {
		st := &comTrend{Memory: store.NewMemory()}
		h := parqueConferido(t, st, func(_ string, ha time.Duration, grava func()) {
			st.SetClock(func() time.Time { return time.Now().UTC().Add(-ha) })
			grava()
			st.SetClock(time.Now)
		}, func(eps []visionone.EndpointRow) error { st.eps = eps; return nil }, opts...)
		teste(t, h, st)
	})
	t.Run("postgres", func(t *testing.T) {
		st, pool := postgresComConexao(t)
		h := parqueConferido(t, st, func(id string, ha time.Duration, grava func()) {
			grava()
			if _, err := pool.Exec(context.Background(), `UPDATE machines SET last_seen_at = $2, state_at = $2 WHERE id = $1`, id, time.Now().Add(-ha)); err != nil {
				t.Fatal(err)
			}
		}, func(eps []visionone.EndpointRow) error {
			for i := range eps {
				eps[i].AgentGUID = "guid-" + strconv.Itoa(i)
			}
			r := visionone.SyncResult{Endpoints: eps}
			r.Status.Endpoints.OK = true
			return st.SaveVisionOneSync(context.Background(), r)
		}, opts...)
		teste(t, h, st)
	})
}

// parqueConferido monta um parque com um de cada: um que fala, um ligado com o agente parado, um em silêncio, e os que as outras fontes viram sem ele.
func parqueConferido(t *testing.T, st bancoDoParque, falouHa func(id string, ha time.Duration, grava func()), trend func([]visionone.EndpointRow) error, opts ...api.Option) http.Handler {
	t.Helper()
	ctx, agora := context.Background(), time.Now().UTC()
	for cookie, s := range map[string]panel.Session{sessaoTeste: {Username: "consulta", Role: panel.RoleRead, Source: panel.SourceLocal}, sessaoAdmin: {Username: "thyago", Role: panel.RoleAdmin, Source: panel.SourceAD}} {
		s.CreatedAt, s.ExpiresAt, s.LastSeenAt = agora, agora.Add(time.Hour), agora
		if err := st.CreatePanelSession(ctx, identity.Hash(cookie), s); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []struct {
		id, nome, mac string
		ha            time.Duration
		vizinhos      []protocol.Neighbor
	}{
		{"60ef97e4-0001", "PC-FALA", "aa:00:00:00:00:01", 0, []protocol.Neighbor{
			{IP: "192.0.2.50", MAC: "aa:00:00:00:00:50", Name: "novo-01.exemplo.local", Ports: []int{135, 445, 3389}, Source: protocol.NeighborARP, SeenAt: agora.Add(-time.Hour)},
			{IP: "192.0.2.60", MAC: "aa:00:00:00:00:60", Name: "imp-01", Ports: []int{9100, 631}, Source: protocol.NeighborARP, SeenAt: agora.Add(-time.Hour)},
			{IP: "192.0.2.11", MAC: "aa:00:00:00:00:02", Source: protocol.NeighborARP, SeenAt: agora.Add(-2 * time.Hour)}}},
		{"7aa604f7-0002", "PC-PAROU", "aa:00:00:00:00:02", 5 * 24 * time.Hour, nil},
		{"7aa604f7-0003", "PC-EM-CASA", "aa:00:00:00:00:03", 4 * 24 * time.Hour, nil},
		{"7aa604f7-0004", "PC-QUIETO", "aa:00:00:00:00:04", 40 * 24 * time.Hour, nil},
	} {
		falouHa(m.id, m.ha, func() {
			if _, err := st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: m.nome}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveHostState(ctx, m.id, &protocol.MachineState{Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: m.mac, Up: true}}, Neighbors: m.vizinhos}, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	h1, h3 := agora.Add(-time.Hour), agora.Add(-3*time.Hour)
	if err := trend([]visionone.EndpointRow{
		{Name: "PC-FALA", MachineID: "60ef97e4-0001", Via: visionone.ViaName, EPPLastConnected: &h1},
		{Name: "PC-EM-CASA", MachineID: "7aa604f7-0003", Via: visionone.ViaName, EPPLastConnected: &h1},
		{Name: "NOVO-01", IPs: []string{"172.17.0.1", "192.0.2.50"}, OSName: "Windows 11 Pro", EDRLastConnected: &h3},
		{Name: `<script>x</script>`, OSName: "Windows 10", EPPLastConnected: &h3},
		{Name: "NUNCA-FALOU"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:9", TokenID: 0, Reason: identity.RefusedExpired, Hostname: "NOVO-02", OSFamily: "windows", Address: "192.0.2.61", LastAt: agora}); err != nil {
		t.Fatal(err)
	}
	return api.New(st, slog.New(slog.DiscardHandler), opts...)
}

// enviaLista manda a lista como o navegador: colada ou num arquivo.
func enviaLista(h http.Handler, cookie, texto, arquivo, conteudo string) *httptest.ResponseRecorder {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	_ = mw.WriteField("texto", texto)
	if arquivo != "" {
		w, _ := mw.CreateFormFile("arquivo", arquivo)
		_, _ = io.WriteString(w, conteudo)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", semAgente+"/lista", &b)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: cookie})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A página diz quem está sem o agente e quem o tem parado, sem lista nenhuma; com a lista, também quem só ela conhece.
func TestSemOAgente(t *testing.T) { nosDoisBancos(t, semOAgente) }

func semOAgente(t *testing.T, h http.Handler, st bancoDoParque) {
	b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
	if f := faltando(b, `<span class="kpi-val ">16%</span>`, `<span class="kpi-val v-laranja">2</span>`, `<span class="kpi-val v-vermelho">3</span>`, `<span class="kpi-val v-cinza">1</span>`,
		`<a href="/painel/maquinas/7aa604f7-0002"><b>PC-PAROU</b></a>`, "PC-FALA o viu na rede há 2 h", "Confira o serviço e a conexão com o servidor",
		`<b>PC-EM-CASA</b>`, "a Trend falou com ele há 1 h", "Confira o acesso ao servidor ou ao relé",
		"<b>NOVO-01</b>", "PC-FALA o viu na rede há 1 h<br>a Trend falou com ele há 3 h", `href="/painel/descoberta?q=192.0.2.50#resultados">Instalar pela rede`,
		"<b>NOVO-02</b>", "tentou se registrar agora (token vencido)", ">Renovar o token</a>", "&lt;script&gt;x&lt;/script&gt;",
		"Conferir com uma lista do AD", "Get-ADComputer", "<h2>Descobrir quem está sem o agente</h2>"); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	for _, nao := range []string{"imp-01", "<script>x", "NUNCA-FALOU", "PC-QUIETO", `id="lista"`} {
		if strings.Contains(b, nao) {
			t.Errorf("não devia ter %q", nao)
		}
	}
	// Quem só consulta vê a página, sem os atalhos de quem administra.
	b = pagina(h, "GET", semAgente, sessaoTeste, nil).Body.String()
	if !strings.Contains(b, "<b>NOVO-02</b>") || strings.Contains(b, "Renovar o token</a>") || strings.Contains(b, "/sem-agente/lista") || strings.Contains(b, "Instalar pela rede") {
		t.Errorf("leitura:\n%s", b)
	}
	// Os filtros.
	if b := pagina(h, "GET", semAgente+"?ver=silencio", sessaoTeste, nil).Body.String(); !strings.Contains(b, "<b>PC-QUIETO</b>") || strings.Contains(b, "PC-PAROU") {
		t.Errorf("em silêncio:\n%s", b)
	}
	if b := pagina(h, "GET", semAgente+"?q=novo-02", sessaoTeste, nil).Body.String(); !strings.Contains(b, "<b>NOVO-02</b>") || strings.Contains(b, "<b>NOVO-01</b>") {
		t.Errorf("a busca:\n%s", b)
	}

	// A lista: só de quem administra.
	if r := enviaLista(h, sessaoTeste, "PC-FALA", "", ""); r.Code != http.StatusForbidden {
		t.Errorf("leitura envia: %d", r.Code)
	}
	for texto, quer := range map[string]string{"": "a lista está vazia", "Pessoa;Setor\nAna;Compras": "não achei a coluna do computador"} {
		if r := enviaLista(h, sessaoAdmin, texto, "", ""); r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), quer) {
			t.Errorf("%q: %d", texto, r.Code)
		}
	}
	velho, novo := time.Now().AddDate(0, 0, -200).Format("2006-01-02"), time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	csv := "Name,Enabled,OperatingSystem,LastLogonDate\nPC-FALA,True,,\nPC-PAROU,True,,\nSO-NA-LISTA,True,Windows 10 Pro," + novo + "\nVELHO-01,True,," + velho + "\nDESATIVADO,False,,\n"
	if r := enviaLista(h, sessaoAdmin, "", `C:\ad\computadores.csv`, csv); r.Code != http.StatusSeeOther || local(r) != semAgente+"?lista=nova" {
		t.Fatalf("a lista: %d %s", r.Code, local(r))
	}
	b = pagina(h, "GET", semAgente+"?lista=nova", sessaoAdmin, nil).Body.String()
	if f := faltando(b, "Lista conferida.", "por thyago · <code>computadores.csv</code>", "<b>4</b> na lista: <b>2</b> têm o agente", `<b>1</b> não têm</a>`, `<b>1</b> parecem fora de uso</a>`,
		`<b>2</b> têm o agente e não estão nela</a>`, "1 conta(s) desabilitada(s)", "Colunas usadas: Name, OperatingSystem, LastLogonDate, Enabled", "<b>SO-NA-LISTA</b>", "só está na lista, usado por último em"); len(f) > 0 {
		t.Errorf("com a lista, faltou %q em\n%s", f, b)
	}
	if strings.Contains(b, "<b>VELHO-01</b>") || strings.Contains(b, "DESATIVADO") || strings.Contains(b, "Quase nenhum computador") {
		t.Error("o fora de uso e o desabilitado não pedem ninguém")
	}
	for ver, quer := range map[string]string{"fora-de-uso": "<b>VELHO-01</b>", "fora-da-lista": "<b>PC-EM-CASA</b>"} {
		if b := pagina(h, "GET", semAgente+"?ver="+ver, sessaoTeste, nil).Body.String(); !strings.Contains(b, quer) {
			t.Errorf("%s:\n%s", ver, b)
		}
	}
	ev, err := st.AuditEvents(context.Background(), store.AuditFilter{Action: "cobertura.lista"})
	if err != nil || len(ev) != 1 || ev[0].Target != "computadores.csv" || ev[0].Detail != "4 computador(es) · 0 linha(s) sem computador · 0 repetida(s) · 1 conta(s) desabilitada(s)" {
		t.Errorf("auditoria: %+v %v", ev, err)
	}

	// O CSV: tudo, ou o filtro da tela.
	c := pagina(h, "GET", semAgente+".csv", sessaoTeste, nil).Body.String()
	for _, tr := range []string{"computador;situacao;sistema;ip;quem_viu", "PC-PAROU;agente sem contato;Windows 11 Pro", "NOVO-02;sem o agente;Windows;192.0.2.61;", "PC-QUIETO;em silêncio", "VELHO-01;sem o agente, parece fora de uso", "PC-EM-CASA;com o agente, fora da lista"} {
		if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(c, `"`, ""), ",", ";"), strings.ReplaceAll(tr, ",", ";")) {
			t.Errorf("CSV: faltou %q em\n%s", tr, c)
		}
	}
	if c := pagina(h, "GET", semAgente+".csv?ver=silencio", sessaoTeste, nil).Body.String(); strings.Contains(c, "NOVO-02") || !strings.Contains(c, "PC-QUIETO") {
		t.Errorf("CSV com filtro:\n%s", c)
	}

	// Uma lista com a coluna errada levanta a dúvida; apagar a tira.
	if r := enviaLista(h, sessaoAdmin, strings.Repeat("Fulano\n", 1)+"Beltrano\nSicrano\nA1\nA2\nA3\nA4\nA5\nA6\nA7\nA8", "", ""); r.Code != http.StatusSeeOther {
		t.Fatal(r.Code)
	}
	if b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Quase nenhum computador da lista está no patchd") {
		t.Error("a coluna errada")
	}
	if r := pagina(h, "POST", semAgente+"/lista/apagar", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura apaga: %d", r.Code)
	}
	if l := local(pagina(h, "POST", semAgente+"/lista/apagar", sessaoAdmin, url.Values{})); l != semAgente+"?lista=apagada" {
		t.Errorf("apagar: %s", l)
	}
	if b := pagina(h, "GET", semAgente+"?lista=apagada", sessaoAdmin, nil).Body.String(); strings.Contains(b, `id="lista"`) || !strings.Contains(b, "Lista apagada.") {
		t.Error("a lista apagada")
	}
}

// O DNS reverso guardou o nome do dono anterior do endereço. Vale o que o vizinho diz de si; sem isso, a página não chama de parado o computador
// desligado que deixou o nome lá.
func TestSemOAgenteComODNSVelho(t *testing.T) {
	nosDoisBancos(t, func(t *testing.T, h http.Handler, st bancoDoParque) {
		agora := time.Now().UTC()
		if err := st.SaveHostState(context.Background(), "60ef97e4-0001", &protocol.MachineState{Neighbors: []protocol.Neighbor{
			{IP: "192.0.2.70", MAC: "ac:00:00:00:00:70", Name: "pc-quieto.exemplo.local", Ports: []int{135, 445}, Source: protocol.NeighborARP, SeenAt: agora.Add(-time.Hour)},
			{IP: "192.0.2.71", MAC: "ac:00:00:00:00:71", Name: "pc-parou.exemplo.local", Ports: []int{135, 445}, Source: protocol.NeighborARP, SeenAt: agora.Add(-time.Hour),
				Detail: &protocol.NeighborDetail{NetBIOS: "PC-CHEGOU"}},
		}}, ""); err != nil {
			t.Fatal(err)
		}
		b := pagina(h, "GET", semAgente, sessaoTeste, nil).Body.String()
		if !strings.Contains(b, "<b>PC-CHEGOU</b>") || strings.Contains(b, "PC-QUIETO") || strings.Contains(b, "pc-quieto") || strings.Contains(b, "PC-PAROU") || strings.Contains(b, "pc-parou") {
			t.Errorf("quem deixou o nome no DNS não está ligado:\n%s", b)
		}
		if b := pagina(h, "GET", semAgente+"?ver=silencio", sessaoTeste, nil).Body.String(); !strings.Contains(b, "<b>PC-QUIETO</b>") {
			t.Errorf("em silêncio:\n%s", b)
		}
	})
}

// "Instalar pela rede" leva à Descoberta: ela tem de mostrar o computador, com o nome dele no comando, mesmo que ele tenha herdado o endereço ou o
// nome de um que tem o agente.
func TestInstalarPelaRedeLevaAoComputador(t *testing.T) {
	atalho := regexp.MustCompile(`href="(/painel/descoberta\?q=([^"#]+))#resultados">Instalar pela rede`)
	nosDoisBancos(t, func(t *testing.T, h http.Handler, st bancoDoParque) {
		ctx, agora := context.Background(), time.Now().UTC()
		if err := st.SaveHostState(ctx, "7aa604f7-0004", &protocol.MachineState{Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: "aa:00:00:00:00:04", IPv4: []string{"192.0.2.72/24"}}}}, ""); err != nil {
			t.Fatal(err)
		}
		vizinho := func(ip, dns, disse string) protocol.Neighbor {
			n := protocol.Neighbor{IP: ip, MAC: "ac:00:00:00:00:" + ip[len(ip)-2:], Name: dns, Ports: []int{135, 445}, Source: protocol.NeighborARP, SeenAt: agora.Add(-time.Hour)}
			if disse != "" {
				n.Detail = &protocol.NeighborDetail{NetBIOS: disse}
			}
			return n
		}
		if err := st.SaveHostState(ctx, "60ef97e4-0001", &protocol.MachineState{Neighbors: []protocol.Neighbor{
			vizinho("192.0.2.71", "pc-parou.exemplo.local", "PC-CHEGOU"), // herdou o nome do PC-PAROU no DNS
			vizinho("192.0.2.72", "", "PC-HERDOU"),                       // herdou o endereço do PC-QUIETO, calado há 40 dias
			vizinho("192.0.2.73", "", ""),
			vizinho("192.0.2.74", "pc-quieto.exemplo.local", ""), // pode ser o PC-QUIETO com outra placa: nem sem o agente, nem parado
		}}, ""); err != nil {
			t.Fatal(err)
		}
		b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
		nomes := map[string]string{"192.0.2.71": "PC-CHEGOU", "192.0.2.72": "PC-HERDOU", "192.0.2.73": "192.0.2.73"}
		links := atalho.FindAllStringSubmatch(b, -1)
		if len(links) != len(nomes) {
			t.Errorf("atalhos: %v", links)
		}
		for _, l := range links {
			d := pagina(h, "GET", l[1], sessaoAdmin, nil).Body.String()
			if !strings.Contains(d, "<code>"+l[2]+"</code>") || nomes[l[2]] == "" || !strings.Contains(d, "$pc = &#39;"+nomes[l[2]]+"&#39;") {
				t.Errorf("%s não leva ao computador:\n%s", l[1], d)
			}
		}
		if d := pagina(h, "GET", "/painel/descoberta?q=192.0.2.74", sessaoAdmin, nil).Body.String(); strings.Contains(d, "<code>192.0.2.74</code>") {
			t.Error("o que pode ser o PC-QUIETO não se oferece para instalar")
		}
	})
}

// Num servidor novo, sem fonte nenhuma, a página diz por onde começar.
func TestSemOAgenteSemNada(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
	if f := faltando(b, "Nada a mostrar ainda.", "<details class=\"card recolhido\" open>", `<span class="kpi-val ">100%</span>`); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
}

// Dispensar tira da conta quem não precisa do agente, um a um ou pelo começo do nome, e dá para voltar atrás.
func TestDispensarDoAgente(t *testing.T) { nosDoisBancos(t, dispensarDoAgente) }

func dispensarDoAgente(t *testing.T, h http.Handler, st bancoDoParque) {
	b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
	if f := faltando(b, `<input type="hidden" name="nome" value="novo-01"><button class="sec" type="submit"`, `<a href="?ver=dispensados">0 dispensados</a>`); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	dispensa := func(cookie, nome, motivo, volta string) *httptest.ResponseRecorder {
		return pagina(h, "POST", semAgente+"/dispensar", cookie, url.Values{"nome": {nome}, "motivo": {motivo}, "volta": {volta}})
	}
	if r := dispensa(sessaoTeste, "novo-01", "", ""); r.Code != http.StatusForbidden {
		t.Errorf("leitura dispensa: %d", r.Code)
	}
	if l := local(dispensa(sessaoAdmin, "novo-01", "", "")); l != semAgente+"?dispensado=novo-01&ver=faltam" {
		t.Errorf("um: %s", l)
	}
	for _, ruim := range []string{"", "*", "a*", "nome com espaço", "<b>x</b>"} {
		if r := dispensa(sessaoAdmin, ruim, "", ""); r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), "Nada foi dispensado: escreva o nome do computador") {
			t.Errorf("%q: %d", ruim, r.Code)
		}
	}
	if l := local(dispensa(sessaoAdmin, "NOVO-*", " cuidado pela\ninfraestrutura ", "dispensados")); l != semAgente+"?dispensado=novo-%2A&ver=dispensados" {
		t.Errorf("pelo começo: %s", l)
	}
	b = pagina(h, "GET", semAgente+"?ver=dispensados&dispensado=novo-%2A", sessaoAdmin, nil).Body.String()
	if f := faltando(b, "novo-* não conta mais como sem o agente.", `<h2>Dispensados do agente</h2><span class="muted">2 computadores</span>`, `<td><code>novo-*</code></td><td class="num">2</td><td class="col-texto">cuidado pela infraestrutura</td>`,
		`<td><code>novo-01</code></td><td class="num">0</td>`, "<b>NOVO-01</b>", "<b>NOVO-02</b>", "Voltar a contar"); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	b = pagina(h, "GET", semAgente+"?dispensado=%3Cb%3E", sessaoTeste, nil).Body.String()
	if strings.Contains(b, "<b>NOVO-01</b>") || !strings.Contains(b, `<span class="kpi-val v-vermelho">1</span>`) || !strings.Contains(b, "2 dispensados</a>") || strings.Contains(b, "não conta mais") {
		t.Errorf("na lista:\n%s", b)
	}
	if c := pagina(h, "GET", semAgente+".csv?ver=dispensados", sessaoTeste, nil).Body.String(); !strings.Contains(c, "sem o agente, dispensado") {
		t.Errorf("CSV:\n%s", c)
	}
	// Quem só consulta vê os dispensados, e não os botões.
	if b := pagina(h, "GET", semAgente+"?ver=dispensados", sessaoTeste, nil).Body.String(); !strings.Contains(b, "<code>novo-*</code>") || strings.Contains(b, "/contar") || strings.Contains(b, "/dispensar") {
		t.Errorf("leitura:\n%s", b)
	}
	if r := pagina(h, "POST", semAgente+"/contar", sessaoTeste, url.Values{"nome": {"novo-*"}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura volta: %d", r.Code)
	}
	if l := local(pagina(h, "POST", semAgente+"/contar", sessaoAdmin, url.Values{"nome": {"novo-*"}})); l != semAgente+"?ver=dispensados&volta=novo-%2A" {
		t.Errorf("voltar a contar: %s", l)
	}
	if b := pagina(h, "GET", semAgente+"?volta=novo-%2A", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "novo-* voltou a contar.") || !strings.Contains(b, "<b>NOVO-02</b>") || !strings.Contains(b, "1 dispensado</a>") {
		t.Errorf("de volta:\n%s", b)
	}
	ev, err := st.AuditEvents(context.Background(), store.AuditFilter{Actions: []string{"cobertura.dispensar", "cobertura.contar"}, Limit: 10})
	if err != nil || len(ev) != 3 || ev[0].Target != "novo-*" || ev[1].Detail != "cuidado pela infraestrutura" {
		t.Errorf("auditoria: %+v %v", ev, err)
	}
}

// A página inicial aponta o agente parado a todos, e quem está sem ele a quem administra. A do computador diz quem o viu ligado e o que fazer.
func TestAgenteParadoNasOutrasPaginas(t *testing.T) {
	agora := time.Now().UTC()
	parque := protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{
		{MachineID: "60ef97e4-0001", Hostname: "PC-FALA", OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora},
		{MachineID: "7aa604f7-0002", Hostname: "PC-PAROU", OS: "Windows 11 Pro", State: "sem_dado_recente", LastSeenAt: agora.Add(-5 * 24 * time.Hour)},
		{MachineID: "7aa604f7-0004", Hostname: "PC-QUIETO", OS: "Windows 11 Pro", State: "sem_dado_recente", LastSeenAt: agora.Add(-40 * 24 * time.Hour)}}}
	nosDoisBancos(t, agenteParadoNasOutrasPaginas, api.WithCompliance(&complianceFalso{fleet: parque}))
}

func agenteParadoNasOutrasPaginas(t *testing.T, h http.Handler, _ bancoDoParque) {
	inicio := func(cookie string) string { return pagina(h, "GET", "/painel/", cookie, nil).Body.String() }
	if f := faltando(inicio(sessaoAdmin), "Agente sem contato", `href="/painel/inventario/sem-agente?ver=parados"`, "Computadores sem o agente", `href="/painel/inventario/sem-agente?ver=faltam"`); len(f) > 0 {
		t.Errorf("a página inicial de quem administra: faltou %q", f)
	}
	if b := inicio(sessaoTeste); !strings.Contains(b, "Agente sem contato") || strings.Contains(b, "Computadores sem o agente") {
		t.Error("a página inicial de quem consulta")
	}
	b := pagina(h, "GET", "/painel/maquinas/7aa604f7-0002", sessaoTeste, nil).Body.String()
	if !strings.Contains(b, "🔌 Agente sem contato há pelo menos 24 h. Depois, PC-FALA o viu na rede há 2 h. Confira o serviço e a conexão com o servidor.") {
		t.Errorf("a página do computador:\n%s", b)
	}
	for _, id := range []string{"60ef97e4-0001", "7aa604f7-0004"} { // o que fala, e o que ninguém viu
		if b := pagina(h, "GET", "/painel/maquinas/"+id, sessaoTeste, nil).Body.String(); strings.Contains(b, "🔌 Agente sem contato") {
			t.Errorf("%s não está parado", id)
		}
	}
}

// O antivírus tirou a Central: a página diz de quem, desde quando e o que fazer; a do computador e a inicial apontam para lá.
func TestCentralQueSumiu(t *testing.T) {
	agora := time.Now().UTC()
	parque := protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: "60ef97e4-0001", Hostname: "PC-FALA", OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora}}}
	nosDoisBancos(t, centralQueSumiu, api.WithCompliance(&complianceFalso{fleet: parque}))
}

func centralQueSumiu(t *testing.T, h http.Handler, st bancoDoParque) {
	agora := time.Now().UTC()
	if b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String(); strings.Contains(b, "Sem a Central") || strings.Contains(b, `id="sem-central"`) {
		t.Error("com a Central no lugar, não há o que dizer")
	}
	if err := st.SaveHostState(context.Background(), "60ef97e4-0001", &protocol.MachineState{Central: &protocol.CentralGone{Since: agora.Add(-3 * time.Hour), Reason: "o arquivo contém um <vírus>"}}, ""); err != nil {
		t.Fatal(err)
	}
	b := pagina(h, "GET", semAgente, sessaoTeste, nil).Body.String()
	if f := faltando(b, `<span class="kpi-rot">Sem a Central</span><span class="kpi-val v-vermelho">1</span>`, `<div class="card" id="sem-central">`, `<a href="/painel/maquinas/60ef97e4-0001"><b>PC-FALA</b></a>`,
		"sumiu há 3 h; o Windows não deixou pôr de volta: o arquivo contém um &lt;vírus&gt;", "não publique para mais gente", "abra o instalador por cima"); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	if b := pagina(h, "GET", semAgente+"?ver=sem-central", sessaoTeste, nil).Body.String(); !strings.Contains(b, "PC-FALA") || strings.Contains(b, `id="faltam"`) {
		t.Error("o filtro")
	}
	if c := pagina(h, "GET", semAgente+".csv?ver=sem-central", sessaoTeste, nil).Body.String(); !strings.Contains(c, "com o agente, sem a Central") {
		t.Errorf("CSV:\n%s", c)
	}
	if b := pagina(h, "GET", "/painel/maquinas/60ef97e4-0001", sessaoTeste, nil).Body.String(); !strings.Contains(b, "🛡️ O arquivo da Central sumiu há 3 h; o Windows não deixou pôr de volta: o arquivo contém um &lt;vírus&gt;. Em geral foi o antivírus") {
		t.Errorf("a página do computador:\n%s", b)
	}
	if b := pagina(h, "GET", "/painel/", sessaoTeste, nil).Body.String(); !strings.Contains(b, "A Central sumiu do computador") || !strings.Contains(b, `href="/painel/inventario/sem-agente?ver=sem-central"`) {
		t.Error("a página inicial")
	}
}

// O filtro aberto pelo robô e o CSV devem mostrar os mesmos computadores, mesmo com mais de um sinal.
func TestCoberturaPorSinal(t *testing.T) {
	nosDoisBancos(t, func(t *testing.T, h http.Handler, st bancoDoParque) {
		const filtro = "?ver=parados&sinal="
		le := func(path, cookie string) string {
			t.Helper()
			resp := pagina(h, "GET", semAgente+path, cookie, nil)
			if resp.Code != http.StatusOK {
				t.Fatal(resp.Code)
			}
			return resp.Body.String()
		}
		for sinal, nome := range map[string]string{"rede": "PC-PAROU", "trend": "PC-EM-CASA"} {
			b := le(filtro+sinal, sessaoTeste)
			if f := faltando(b, `value="`+sinal+`" selected`, "Visto na rede (1)", "Só na Trend (1)", "Como recuperar a comunicação", "1 de 2", `name="sinal"`, `name="ver" value="parados"`, `formaction="/painel/inventario/sem-agente.csv"`); len(f) != 0 {
				t.Errorf("faltou %q", f)
			}
			for _, list := range []string{b, le(".csv"+filtro+sinal, sessaoTeste)} {
				if !strings.Contains(list, nome) || strings.Contains(list, "PC-PAROU") && strings.Contains(list, "PC-EM-CASA") {
					t.Errorf("filtro %s", sinal)
				}
			}
		}
		if c := le(".csv"+filtro+"trend&q=PAROU", sessaoTeste); strings.Contains(c, "PC-") {
			t.Error("a busca deve respeitar o sinal", c)
		}
		err := st.NoteRefusedEnrollment(context.Background(), identity.RefusedEnrollment{Computer: "hw:7", Reason: identity.RefusedExpired, Hostname: "PC-PAROU", OSFamily: "windows", LastAt: time.Now(), Address: "192.0.2.11"})
		if err != nil {
			t.Fatal(err)
		}
		if c := le(".csv"+filtro+"rede", sessaoTeste); strings.Contains(c, "PC-PAROU") {
			t.Error("registro recusado tem prioridade sobre o sinal da rede")
		}
		if c := le(".csv"+filtro+"registro", sessaoTeste); strings.Count(c, "PC-PAROU") != 1 || !strings.Contains(c, "tentou se registrar") || !strings.Contains(c, "o viu na rede") {
			t.Error(c)
		}
		if !strings.Contains(le(filtro+"registro", sessaoAdmin), ">Ver recusas</a>") || strings.Contains(le(filtro+"registro", sessaoTeste), ">Ver recusas</a>") {
			t.Error("somente o administrador deve receber o atalho de registros recusados")
		}
	})
}

// Um quadro cheio tem páginas, e a visão geral mostra o começo e leva ao resto. Antes, os quadros paravam nas 300 linhas, e o "Em silêncio" nem dizia que havia mais.
func TestSemOAgenteTemPaginas(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	list := store.CoverageList{By: "ana.souza", At: time.Now()}
	for i := range 205 {
		list.Items = append(list.Items, coverage.Item{Name: fmt.Sprintf("LISTA-%03d", i)})
	}
	if err := st.SaveCoverageList(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	b := pagina(h, "GET", semAgente, sessaoTeste, nil).Body.String()
	if n := strings.Count(b, "<b>LISTA-"); n != 20 || !strings.Contains(b, `<a href="?ver=faltam#faltam">Ver todos os 205 →</a>`) {
		t.Errorf("a visão geral mostra %d linhas, ou não leva às outras", n)
	}
	b = pagina(h, "GET", semAgente+"?ver=faltam&q=lista&pagina=3", sessaoTeste, nil).Body.String()
	if n := strings.Count(b, "<b>LISTA-"); n != 5 || !strings.Contains(b, "201 a 205 de 205") || !strings.Contains(b, `?pagina=2&amp;q=lista&amp;ver=faltam#faltam">‹ anterior`) || strings.Contains(b, "próxima ›") {
		t.Errorf("a última página tem %d linhas, ou perdeu a busca", n)
	}
}
