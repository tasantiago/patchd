package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/srvhealth"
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
		`aria-label="Online agora: 100% (3 de 3 falaram nos últimos 5 min)"`, `aria-label="CPU média: 40% (de 1 máquinas, últimos 10 min)"`,
		`class="gauge g-critico"`,                                  // disco: a única máquina com 5% livre (o limite é 10%)
		`aria-label="Em dia: 33% (1 de 3 equipamentos avaliados)"`, // a conformidade falsa do ambiente de teste
		"Máquinas mandando dados, por minuto", "CPU e memória médias do parque", `class="lc-linha s1"`,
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
	if b := pagina(h, "GET", "/painel/ao-vivo", sessaoTeste, nil).Body.String(); strings.Contains(b, "Por prédio") {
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
