package api_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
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

// parqueConferido monta um parque com um de cada: um que fala, um ligado com o agente parado, um em silêncio, e os que as outras fontes viram sem ele.
func parqueConferido(t *testing.T) (http.Handler, *comTrend) {
	t.Helper()
	ctx, agora := context.Background(), time.Now().UTC()
	st := &comTrend{Memory: store.NewMemory()}
	abreSessao(t, st.Memory, sessaoTeste, agora)
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin, Source: panel.SourceAD, CreatedAt: agora,
		ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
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
		st.SetClock(func() time.Time { return agora.Add(-m.ha) })
		if _, err := st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: m.nome}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveHostState(ctx, m.id, &protocol.MachineState{Interfaces: []protocol.NetInterface{{Name: "eth0", MAC: m.mac, Up: true}}, Neighbors: m.vizinhos}, ""); err != nil {
			t.Fatal(err)
		}
	}
	st.SetClock(time.Now)
	h1, h3 := agora.Add(-time.Hour), agora.Add(-3*time.Hour)
	st.eps = []visionone.EndpointRow{
		{Name: "PC-FALA", MachineID: "60ef97e4-0001", Via: visionone.ViaName, EPPLastConnected: &h1},
		{Name: "PC-EM-CASA", MachineID: "7aa604f7-0003", Via: visionone.ViaName, EPPLastConnected: &h1},
		{Name: "NOVO-01", IPs: []string{"172.17.0.1", "192.0.2.50"}, OSName: "Windows 11 Pro", EDRLastConnected: &h3},
		{Name: `<script>x</script>`, OSName: "Windows 10", EPPLastConnected: &h3},
		{Name: "NUNCA-FALOU"},
	}
	if err := st.NoteRefusedEnrollment(ctx, identity.RefusedEnrollment{Computer: "hw:9", TokenID: 0, Reason: identity.RefusedExpired, Hostname: "NOVO-02", OSFamily: "windows", Address: "192.0.2.61", LastAt: agora}); err != nil {
		t.Fatal(err)
	}
	return api.New(st, slog.New(slog.DiscardHandler)), st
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
func TestSemOAgente(t *testing.T) {
	h, st := parqueConferido(t)
	b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
	if f := faltando(b, `<span class="kpi-val ">16%</span>`, `<span class="kpi-val v-laranja">2</span>`, `<span class="kpi-val v-vermelho">3</span>`, `<span class="kpi-val v-cinza">1</span>`,
		`<a href="/painel/maquinas/7aa604f7-0002"><b>PC-PAROU</b></a>`, "PC-FALA o viu na rede há 2 h", "Está na rede: abra o instalador por cima",
		`<b>PC-EM-CASA</b>`, "a Trend falou com ele há 1 h", "Fora dela, o agente só fala pelo relé",
		"<b>novo-01</b>", "PC-FALA o viu na rede há 1 h<br>a Trend falou com ele há 3 h", `href="/painel/descoberta?q=192.0.2.50#resultados">Instalar pela rede`,
		"<b>NOVO-02</b>", "tentou se registrar agora (token vencido)", ">Renovar o token</a>", "&lt;script&gt;x&lt;/script&gt;",
		"Conferir com uma lista do AD", "Get-ADComputer"); len(f) > 0 {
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
	if b := pagina(h, "GET", semAgente+"?q=novo-02", sessaoTeste, nil).Body.String(); !strings.Contains(b, "<b>NOVO-02</b>") || strings.Contains(b, "<b>novo-01</b>") {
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
	for _, tr := range []string{"computador;situacao;sistema;ip;quem_viu", "PC-PAROU;ligado, com o agente parado;Windows 11 Pro", "NOVO-02;sem o agente;Windows;192.0.2.61;", "PC-QUIETO;em silêncio", "VELHO-01;sem o agente, parece fora de uso", "PC-EM-CASA;com o agente, fora da lista"} {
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

// Num servidor novo, sem fonte nenhuma, a página diz por onde começar.
func TestSemOAgenteSemNada(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	b := pagina(h, "GET", semAgente, sessaoAdmin, nil).Body.String()
	if f := faltando(b, "Nada a mostrar ainda.", "<details class=\"card recolhido\" open>", `<span class="kpi-val ">100%</span>`); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
}
