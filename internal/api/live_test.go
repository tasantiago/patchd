package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/srvhealth"
	"github.com/tasantiago/patchd/internal/store"
)

// Monitoramento › Ao vivo (Fase 8, D3): os mostradores, os números e os gráficos com os dados do
// parque; a recarga sem JavaScript (meta refresh) no intervalo escolhido, ou pausada; os dois
// perfis veem; sem estilo inline (a CSP recusa).
func TestPaginaAoVivo(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Minute)
	var amostras []protocol.PerfSample
	for i := 5; i >= 1; i-- {
		amostras = append(amostras, protocol.PerfSample{At: agora.Add(-time.Duration(i) * time.Minute), CPU: 40, Mem: 60, Disks: map[string]float64{"C:": 5}})
	}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC(), Perf: amostras})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	r := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil)
	if r.Code != http.StatusOK {
		t.Fatalf("leitura: %d", r.Code)
	}
	b := r.Body.String()
	for _, quer := range []string{
		`<meta http-equiv="refresh" content="30">`, `aria-current="true">a cada 30 s</a>`,
		`aria-label="Online agora: 100% (3 de 3 falaram nos últimos 1 h 11 min (o intervalo de check-in))"`, `aria-label="CPU média: 40% (de 1 máquinas, a medida mais recente de cada (até 1 h 11 min))"`,
		`class="gauge g-critico"`,                                  // disco: a única máquina com 5% livre (o limite é 10%)
		`aria-label="Em dia: 33% (1 de 3 equipamentos avaliados)"`, // a conformidade falsa do ambiente de teste
		"Máquinas com medida, por minuto (últimas 3 h)", "os minutos mais recentes vão sendo preenchidos", "CPU e memória médias do parque", `class="lc-linha s1"`,
		"Jobs terminados por hora", "Nenhum job terminou nas últimas 24 horas.",
		`<span class="kpi-rot">Alertas abertos</span>`, `href="/painel/inventario/acesso-remoto"`,
		"CPU mais alta agora", "Menos disco livre agora", `href="/painel/maquinas/` + m.MachineID + `?aba=desempenho"`, "5% livre",
	} {
		if !strings.Contains(b, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if strings.Contains(b, "style=") {
		t.Error("estilo inline na página (a CSP recusa)")
	}
	// Outro intervalo, e pausada: sem meta refresh.
	if b := pagina(h, "GET", "/painel/ao-vivo?a=15", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `content="15"`) {
		t.Error("intervalo de 15 s não aplicado")
	}
	if b := pagina(h, "GET", "/painel/ao-vivo?a=7", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `content="30"`) {
		t.Error("intervalo fora da lista não voltou ao padrão")
	}
	if b := pagina(h, "GET", "/painel/ao-vivo?a=15&pausa=1", sessaoAdmin, nil).Body.String(); strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, "Recarga pausada") {
		t.Error("pausada ainda recarrega")
	}
	if r := pagina(h, "GET", "/painel/ao-vivo", "", nil); r.Code != http.StatusSeeOther && r.Code != http.StatusFound && r.Code != http.StatusUnauthorized {
		t.Errorf("sem sessão: %d", r.Code)
	}
}

// Modo TV: a mesma página sem o menu (uma tela da equipe), com a recarga, e os links mantendo
// o modo.
func TestPaginaAoVivoModoTV(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	b := pagina(h, "GET", "/painel/ao-vivo?tv=1&a=60", sessaoTeste, nil).Body.String()
	for _, quer := range []string{`<body class="tv">`, `content="60"`, `href="/painel/ao-vivo?a=15&amp;tv=1"`, "sair do modo TV", `class="aovivo aovivo-tv"`, `class="gauge `} {
		if !strings.Contains(b, quer) {
			t.Errorf("modo TV sem %q", quer)
		}
	}
	if strings.Contains(b, `aria-label="menu lateral"`) || strings.Contains(b, "style=") {
		t.Error("modo TV com o menu ou com estilo inline")
	}
	if b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String(); !strings.Contains(b, `href="/painel/ao-vivo?tv=1&amp;a=30">modo TV</a>`) {
		t.Error("a página normal sem o link do modo TV")
	}
}

// A saúde do servidor no Ao vivo: só o admin vê; do último minuto medido; um monitor parado há
// mais de 3 minutos não mostra o retrato velho.
func TestPaginaAoVivoSaudeDoServidor(t *testing.T) {
	m := srvhealth.New(nil, nil, nil)
	m.AddPoint(srvhealth.Point{At: time.Now().Add(-time.Minute), CPUPct: 35, MemPct: 92, PoolInUse: 3, PoolMax: 10, DiskFreePct: srvhealth.Unknown})
	h, _, _ := ambientePaginas(t, api.WithServerHealth(m))
	b := pagina(h, "GET", "/painel/ao-vivo", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"<h2>O servidor</h2>", `aria-label="CPU do servidor: 35% (o processo do patchd)"`,
		`aria-label="Conexões do banco: 30% (3 de 10 em uso, pico do minuto)"`, `aria-label="Disco do servidor: sem dado"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("admin sem %q", quer)
		}
	}
	if i := strings.Index(b, "Memória do servidor"); i < 0 || !strings.Contains(b[max(0, i-400):i], "g-critico") {
		t.Error("memória a 92% fora da faixa crítica")
	}
	if b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String(); strings.Contains(b, "O servidor") {
		t.Error("o perfil de leitura vê a saúde do servidor")
	}
	velho := srvhealth.New(nil, nil, nil)
	velho.AddPoint(srvhealth.Point{At: time.Now().Add(-10 * time.Minute), CPUPct: 35})
	h, _, _ = ambientePaginas(t, api.WithServerHealth(velho))
	if b := pagina(h, "GET", "/painel/ao-vivo", sessaoAdmin, nil).Body.String(); strings.Contains(b, "<h2>O servidor</h2>") {
		t.Error("mostrou o retrato de 10 minutos atrás")
	}
}

// D8: a grade "Por prédio" com os mostradores de cada prédio do patrimônio; o prédio sem
// máquina não entra, as máquinas sem prédio são contadas; sem patrimônio, a seção não aparece.
func TestPaginaAoVivoPorPredio(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	if b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String(); strings.Contains(b, "<h2>Por prédio</h2>") {
		t.Error("seção dos prédios sem patrimônio")
	}
	parquePorPredio(t, st)
	r := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil)
	if r.Code != http.StatusOK {
		t.Fatalf("leitura: %d", r.Code)
	}
	b := r.Body.String()
	for _, quer := range []string{
		"<h2>Por prédio</h2>", `<a href="/painel/inventario?predio=PREDIO&#43;SEDE">PREDIO SEDE</a>`,
		`aria-label="PREDIO SEDE · Online agora: 100% (5 de 5)"`, `aria-label="FORUM GERAL · Online agora: 100% (2 de 2)"`,
		`aria-label="PREDIO SEDE · Em dia: sem dado"`, // nenhuma das máquinas do prédio foi avaliada
		"máquina(s) sem prédio",
	} {
		if !strings.Contains(b, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if strings.Contains(b, "ANEXO VAZIO") {
		t.Error("prédio sem máquina na grade")

	}
	if strings.Contains(b, "style=") {
		t.Error("estilo inline na página (a CSP recusa)")
	}
}

// D9: Ao vivo › Personalizar. A escolha grava o cookie da conta (os blocos ocultos) e volta para o endereço limpo
// (com o intervalo e o modo TV); a página mostra só os blocos escolhidos; outra conta não é
// afetada; "nenhum" avisa; "Mostrar tudo" restaura; cookie forjado vale como padrão; a opção do
// admin ("O servidor") não aparece para o perfil de leitura, que também não a apaga ao gravar.
func TestAoVivoPersonalizar(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	grava := func(path, sessao string, pref *http.Cookie) (*httptest.ResponseRecorder, *http.Cookie) {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessao})
		if pref != nil {
			req.AddCookie(pref)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var got *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if strings.HasPrefix(c.Name, "patchd_aovivo-ocultos_") {
				got = c
			}
		}
		return rec, got
	}
	r, pref := grava("/painel/ao-vivo?personalizar=1&bloco=mostradores&bloco=jobs&bloco=fora-da-lista&a=15&tv=1", sessaoTeste, nil)
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/painel/ao-vivo?a=15&tv=1" {
		t.Fatalf("gravar: %d %q", r.Code, r.Header().Get("Location"))
	}
	if pref == nil || pref.Value != "numeros,graficos,predios,listas,alertas,terminados" || !pref.HttpOnly || pref.Path != "/painel/" || pref.SameSite != http.SameSiteStrictMode || pref.MaxAge <= 0 {
		t.Fatalf("preferência: %v", pref)
	}
	r, _ = grava("/painel/ao-vivo", sessaoTeste, pref)
	b := r.Body.String()
	for _, quer := range []string{`aria-label="Online agora:`, "Jobs terminados por hora", `value="mostradores" checked`, `value="numeros">`} {
		if !strings.Contains(b, quer) {
			t.Errorf("página personalizada sem %q", quer)
		}
	}
	for _, nao := range []string{`class="kpi-rot"`, "Máquinas com medida", "CPU mais alta agora", `value="servidor"`} {
		if strings.Contains(b, nao) {
			t.Errorf("página personalizada com %q", nao)
		}
	}
	// Outra conta, com o mesmo cookie: o nome é outro, a página vem inteira.
	if b, _ := grava("/painel/ao-vivo", sessaoAdmin, pref); !strings.Contains(b.Body.String(), `class="kpi-rot"`) || !strings.Contains(b.Body.String(), `value="servidor" checked`) {
		t.Error("a preferência de uma conta mudou a página de outra")
	}
	// O admin esconde tudo (o servidor inclusive) e restaura.
	_, nada := grava("/painel/ao-vivo?personalizar=1", sessaoAdmin, nil)
	if nada == nil || nada.Value != "mostradores,numeros,graficos,predios,servidor,listas,alertas,terminados,jobs" {
		t.Fatalf("nenhum bloco: %v", nada)
	}
	if b, _ := grava("/painel/ao-vivo", sessaoAdmin, nada); !strings.Contains(b.Body.String(), "Todos os blocos estão ocultos") || strings.Contains(b.Body.String(), `aria-label="Online agora:`) {
		t.Error("nenhum bloco: sem o aviso, ou com mostrador")
	}
	if b, _ := grava("/painel/ao-vivo?tv=1", sessaoAdmin, nada); !strings.Contains(b.Body.String(), `<body class="tv">`) || !strings.Contains(b.Body.String(), "Todos os blocos estão ocultos") {
		t.Error("nenhum bloco no modo TV")
	}
	if _, tudo := grava("/painel/ao-vivo?personalizar=restaurar&a=60&pausa=1", sessaoAdmin, nada); tudo == nil || tudo.Value != "none" {
		t.Errorf("restaurar: %v", tudo)
	}
	// O perfil de leitura grava sem a opção do servidor: o "desligado" de antes continua.
	velho := *pref
	velho.Value = "servidor"
	if _, novo := grava("/painel/ao-vivo?personalizar=1&bloco=jobs", sessaoTeste, &velho); novo == nil || novo.Value != "mostradores,numeros,graficos,predios,servidor,listas,alertas,terminados" {
		t.Errorf("leitura apagou a escolha do servidor: %v", novo)
	}
	// O cookie guarda os ocultos: um bloco que não existia quando a conta personalizou (os
	// alertas, depois de uma atualização) aparece, em vez de nascer escondido.
	antigo := *pref
	antigo.Value = "numeros"
	if b, _ := grava("/painel/ao-vivo", sessaoTeste, &antigo); !strings.Contains(b.Body.String(), `value="alertas" checked`) || strings.Contains(b.Body.String(), `class="kpi-rot"`) {
		t.Error("bloco novo escondido para quem já tinha personalizado, ou o oculto voltou")
	}
	// Cookie forjado: a página inteira.
	forjado := *pref
	forjado.Value = "mostradores,<script>"
	if b, _ := grava("/painel/ao-vivo", sessaoTeste, &forjado); !strings.Contains(b.Body.String(), `class="kpi-rot"`) {
		t.Error("cookie forjado não voltou ao padrão")
	}
}

// D10: os alertas abertos mais novos, com a máquina, a medida, o valor e há quanto tempo; o
// bloco some com o Personalizar.
func TestPaginaAoVivoAlertasAbertos(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Minute)
	var amostras []protocol.PerfSample
	for i := 30; i >= 1; i-- {
		amostras = append(amostras, protocol.PerfSample{At: agora.Add(-time.Duration(i) * time.Minute), CPU: 99, Mem: 30, Disks: map[string]float64{"C:": 50}})
	}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC(), Perf: amostras})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d", r.Code)
	}
	if n, _, _ := st.PerfAlertCounts(ctx); n == 0 {
		t.Fatal("nenhum alerta aberto pela CPU em 99%")
	}
	b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String()
	for _, quer := range []string{"<h2>Alertas abertos agora</h2>", `<td>CPU</td><td class="num">99%</td>`, `<span class="nivel-erro">aberto</span>`,
		`href="/painel/maquinas/` + m.MachineID + `?aba=desempenho"`, `value="alertas" checked`} {
		if !strings.Contains(b, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if !strings.Contains(b, "<td class=\"nowrap\">há ") {
		t.Error("sem o há quanto tempo")
	}
}

// D11: os jobs que acabaram de terminar (30 min), do mais recente para o mais velho, com o
// estado na cor dele e o link para as tarefas da máquina; o terminado antes da janela fica fora.
func TestPaginaAoVivoJobsTerminados(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	m := registra(t, h, tok)
	agora := time.Now().UTC()
	for i, c := range []struct {
		estado string
		ha     time.Duration
	}{{jobs.StateDone, 20 * time.Minute}, {jobs.StateFailed, 2 * time.Minute}, {jobs.StateDone, 2 * time.Hour}} {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: m.MachineID, Type: jobs.TypeRescan, CreatedBy: "teste", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":1,"type":"rescan"}`, Signature: "s"}}); err != nil {
			t.Fatalf("job %d: %v", i, err)
		}
		if ok, err := st.FinishJob(ctx, id, c.estado, "", agora.Add(-c.ha)); err != nil || !ok {
			t.Fatalf("encerrar %d: %v %v", i, ok, err)
		}
	}
	b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String()
	i := strings.Index(b, "<h2>Acabaram de terminar</h2>")
	if i < 0 {
		t.Fatal("sem a lista dos jobs terminados")
	}
	lista := b[i:]
	lista = lista[:strings.Index(lista, "</section>")]
	if strings.Count(lista, "<tr><td>") != 2 {
		t.Errorf("queria 2 jobs na janela de 30 min: %s", lista)
	}
	falhou, concluiu := strings.Index(lista, `<span class="nivel-erro">falhou</span>`), strings.Index(lista, `<span class="nivel-ok">concluído</span>`)
	if falhou < 0 || concluiu < 0 || falhou > concluiu {
		t.Errorf("ordem ou estado errado (o que falhou, há 2 min, primeiro): %s", lista)
	}
	for _, quer := range []string{"há 2 min", "há 20 min", "buscar atualizações", `href="/painel/maquinas/` + m.MachineID + `?aba=tarefas"`} {
		if !strings.Contains(lista, quer) {
			t.Errorf("lista sem %q", quer)
		}
	}
}

// D12: a aba Desempenho da máquina mostra os mostradores da medida mais recente (até o
// intervalo de check-in, B9g) e oferece a recarga sozinha (meta refresh de 60 s, com "parar"); sem amostra recente, só
// o aviso.
func TestAbaDesempenhoAgora(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	agora := time.Now().UTC().Truncate(time.Minute)
	const recente, velha = "60ef97e4-0001", "aaaa0000-0004" // as duas que a conformidade de teste conhece
	if _, err := st.SavePerf(ctx, recente, []protocol.PerfSample{{At: agora.Add(-time.Minute), CPU: 42, Mem: 95, Disks: map[string]float64{"C:": 60, "D:": 4}}},
		protocol.DefaultMonitorPolicy, agora); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, velha, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-velha", OS: protocol.OSInfo{Hostname: "vm-velha"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePerf(ctx, velha, []protocol.PerfSample{{At: agora.Add(-2 * time.Hour), CPU: 1, Mem: 1}}, protocol.DefaultMonitorPolicy, agora); err != nil {
		t.Fatal(err)
	}
	aba := "/painel/maquinas/" + recente + "?aba=desempenho"
	r := pagina(h, "GET", aba, sessaoTeste, nil)
	b := r.Body.String()
	if r.Code != http.StatusOK {
		t.Fatalf("aba: %d", r.Code)
	}
	for _, quer := range []string{`aria-label="CPU: 42%`, `aria-label="Memória: 95%`, `aria-label="Disco mais cheio: 96%`,
		"D: ocupado (4% livre)", `href="` + strings.ReplaceAll(aba, "?", "?") + `&amp;periodo=24h&amp;ao-vivo=1">atualizar sozinha</a>`} {
		if !strings.Contains(b, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	if strings.Contains(b, `http-equiv="refresh"`) || strings.Contains(b, "style=") {
		t.Error("recarga sem pedir, ou estilo inline")
	}
	b = pagina(h, "GET", aba+"&periodo=7d&ao-vivo=1", sessaoTeste, nil).Body.String()
	if !strings.Contains(b, `<meta http-equiv="refresh" content="60">`) || !strings.Contains(b, `href="`+aba+`&amp;periodo=7d">parar</a>`) {
		t.Error("recarga sozinha: sem o meta refresh de 60 s ou sem o parar no período de agora")
	}
	rv := pagina(h, "GET", "/painel/maquinas/"+velha+"?aba=desempenho", sessaoTeste, nil)
	b = rv.Body.String()
	if rv.Code != http.StatusOK {
		t.Fatalf("aba da máquina com amostra velha: %d", rv.Code)
	}
	if strings.Contains(b, `aria-label="CPU:`) || !strings.Contains(b, "sem mostradores") {
		t.Error("amostra velha mostrada como agora, ou sem o aviso")
	}
}
