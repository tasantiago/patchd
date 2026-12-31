package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
)

func TestParadoOuNaoInstalado(t *testing.T) {
	sim, nao := true, false
	defender := protocol.PostureAV{Name: "Microsoft Defender", Active: &sim}
	tres := []string{"SvcA", "SvcB", "SvcC"}
	for _, c := range []struct {
		nome     string
		m        antivirusMiss
		s        antivirusSigns
		kind     string
		tem, nem string
	}{
		{"nada", antivirusMiss{Family: "windows", Required: tres, Missing: tres}, antivirusSigns{}, store.AntivirusAbsent, "SvcA, SvcB, SvcC (0 de 3 rodando). Nenhum sinal", "ativo"},
		{"só o Defender", antivirusMiss{Family: "windows", Required: tres, Missing: tres}, antivirusSigns{Windows: []protocol.PostureAV{defender}}, store.AntivirusAbsent, "ativo agora: Microsoft Defender", "Instalado"},
		{"um rodando", antivirusMiss{Family: "windows", Required: tres, Missing: tres[1:]}, antivirusSigns{}, store.AntivirusStopped, "SvcB, SvcC (1 de 3 rodando)", "SvcA"},
		{"o Windows lista", antivirusMiss{Family: "windows", Required: tres, Missing: tres}, antivirusSigns{Windows: []protocol.PostureAV{{Name: "Antivírus Exemplo", Active: &nao}}}, store.AntivirusStopped, "Antivírus Exemplo, desligado", "Nenhum"},
		{"a Trend", antivirusMiss{Family: "linux", Required: tres[:1], Missing: tres[:1]}, antivirusSigns{Trend: true}, store.AntivirusStopped, "Fora de execução: SvcA. Instalado: a Trend", "rodando"},
		{"o inventário", antivirusMiss{Family: "linux", Required: tres[:1], Missing: tres[:1]}, antivirusSigns{Program: "Exemplo Agent"}, store.AntivirusStopped, "o inventário tem Exemplo Agent", "Nenhum"},
		{"o Defender cadastrado", antivirusMiss{Family: "windows", Required: []string{"windefend"}, Missing: []string{"windefend"}}, antivirusSigns{Windows: []protocol.PostureAV{{Name: "Microsoft Defender", Active: &nao}}}, store.AntivirusStopped, "Defender, desligado", "Nenhum"},
	} {
		kind, detail := c.m.judge(c.s)
		if kind != c.kind || !strings.Contains(detail, c.tem) || strings.Contains(detail, c.nem) {
			t.Errorf("%s: %s, %q", c.nome, kind, detail)
		}
	}
}

func TestAlertasDoAntivirusNoPainel(t *testing.T) {
	st, pool := shieldPG(t)
	ctx, agora := t.Context(), time.Now().UTC()
	poe := func(id, host, software string) {
		t.Helper()
		var inv int64
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at) VALUES ($1, $2)`, id, agora); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ($1, 'h', 1, $2, $3, $4) RETURNING id`,
			id, agora, host, software).Scan(&inv); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $2 WHERE id = $1`, id, inv); err != nil {
			t.Fatal(err)
		}
	}
	le := func(id, family string, at time.Time, names ...string) {
		t.Helper()
		raw, _ := json.Marshal(protocol.MachineState{CollectedAt: at, Services: &protocol.RunningServices{Family: family, Names: append([]string{"Spooler"}, names...)}})
		if _, err := pool.Exec(ctx, `UPDATE machines SET state = $2, state_at = $3 WHERE id = $1`, id, raw, at); err != nil {
			t.Fatal(err)
		}
	}
	const vazio = `{"software":[]}`
	for i, sw := range []string{vazio, `{"software":[{"name":"Trend Micro Apex One Security Agent"}]}`, vazio, vazio, vazio, vazio, vazio} {
		poe(fmt.Sprintf("av-%d", i), fmt.Sprintf("PC-%d", i), sw)
	}
	relogio := agora.Add(-time.Hour)
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return relogio }}
	passa := func(abre, fecha int) {
		t.Helper()
		if o, c, err := a.antivirusPass(ctx); o != abre || c != fecha || err != nil {
			t.Fatalf("abriu %d, fechou %d, %v; quero %d e %d", o, c, err, abre, fecha)
		}
	}
	h := New(st, slog.New(slog.DiscardHandler), WithCompliance(complianceUmaMaquina{}))
	cookies := map[string]string{}
	for _, role := range []string{panel.RoleAdmin, panel.RoleSupport, panel.RoleRead} {
		cookies[role] = panel.SessionPrefix + "av-" + role
		if err := st.CreatePanelSession(ctx, identity.Hash(cookies[role]), panel.Session{Username: "u-" + role, Role: role, Source: panel.SourceLocal,
			CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	req := func(method, path, role string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: cookies[role]})
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	tem := func(corpo string, quer ...string) {
		t.Helper()
		for _, q := range quer {
			if !strings.Contains(corpo, q) {
				t.Errorf("sem %q", q)
			}
		}
	}

	passa(0, 0) // nada cadastrado: ninguém entra
	tem(req("GET", antivirusURL, panel.RoleRead, nil).Body.String(), "Nenhum serviço de antivírus cadastrado")

	pol := shield.Default() // o Shield continua desligado
	pol.AntivirusServices.Windows = []string{"SvcExemploA", "SvcExemploB"}
	if _, err := st.SaveShieldPolicy(ctx, pol, "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	a.shieldPolicyStale()
	h = New(st, slog.New(slog.DiscardHandler), WithCompliance(complianceUmaMaquina{}))
	if _, err := st.AddShieldException(ctx, store.ShieldException{MachineID: "av-5", Criterion: shield.CritAntivirus, Reason: "equipamento de laboratório", ExpiresAt: agora.Add(48 * time.Hour), CreatedBy: "ana"}, agora); err != nil {
		t.Fatal(err)
	}
	todos := func(at time.Time) {
		le("av-0", "windows", at)
		le("av-1", "windows", at, "svcexemploa")
		le("av-2", "windows", at, "SVCEXEMPLOA", "SvcExemploB")
		le("av-3", "linux", at) // sem serviço cadastrado para Linux
		le("av-5", "windows", at)
	}
	todos(relogio) // av-4: nunca informou; av-6: leitura velha
	le("av-6", "windows", agora.Add(-72*time.Hour))
	passa(0, 0)
	tem(req("GET", antivirusURL, panel.RoleRead, nil).Body.String(), "Nenhum alerta aqui", "À espera da segunda leitura</dt><dd>2 ")
	relogio = agora
	todos(agora)
	passa(2, 0)
	relogio = agora.Add(time.Second)
	passa(0, 0)

	b := req("GET", antivirusURL, panel.RoleSupport, nil).Body.String()
	tem(b, `href="/painel/alertas/antivirus?tipo=ausente"><span class="kpi-rot">Não instalado</span><span class="kpi-val v-vermelho">1</span>`,
		`href="/painel/alertas/antivirus?tipo=parado"><span class="kpi-rot">Instalado, mas parado</span><span class="kpi-val v-laranja">1</span>`, "2 abertos · 2 sem reconhecimento", ">PC-0</a>", "Não instalado", ">PC-1</a>", "Instalado, mas parado", "o inventário tem Trend Micro Apex One Security Agent", "SvcExemploA, SvcExemploB",
		"Com todos rodando</dt><dd>1<", "Sem leitura há 48 h</dt><dd>2 ", "1 com Linux", "Com exceção no Shield</dt><dd>1<", "Antivírus (2)", `form="antivirus-lote"`, "/painel/resumo/sem-antivirus/xlsx")
	for _, nao := range []string{">PC-2<", ">PC-3<", ">PC-4<", ">PC-5<", ">PC-6<", "Quase todos"} {
		if strings.Contains(b, nao) {
			t.Errorf("com %q", nao)
		}
	}
	if b := req("GET", antivirusURL+"?tipo=ausente", panel.RoleRead, nil).Body.String(); strings.Contains(b, ">PC-1</a>") || !strings.Contains(b, ">PC-0</a>") || strings.Contains(b, "antivirus-lote") {
		t.Error("filtro, ou a leitura com o botão")
	}
	h = New(st, slog.New(slog.DiscardHandler), WithCompliance(complianceUmaMaquina{})) // o menu guarda os números por alguns segundos
	tem(req("GET", "/painel/alertas", panel.RoleRead, nil).Body.String(), "Antivírus (2)", `não reconhecidos">2<`)
	csv := req("GET", "/painel/resumo/sem-antivirus/csv", panel.RoleRead, nil)
	tem(csv.Body.String(), "PC-0;", "Não instalado", "PC-1;")

	if r := req("POST", antivirusURL+"/reconhecer", panel.RoleRead, url.Values{"quais": {"todos"}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura reconhece: %d", r.Code)
	}
	if l := req("POST", antivirusURL+"/reconhecer", panel.RoleSupport, url.Values{"quais": {"marcados"}}).Header().Get("Location"); l != antivirusURL+"?erro=vazio" {
		t.Error(l)
	}
	if l := req("POST", antivirusURL+"/reconhecer", panel.RoleSupport, url.Values{"quais": {"todos"}, "tipo": {"ausente"}, "nota": {"chamado 4700"}}).Header().Get("Location"); l != antivirusURL+"?reconhecidos=1&tipo=ausente" {
		t.Error(l)
	}
	tem(req("GET", antivirusURL, panel.RoleSupport, nil).Body.String(), "2 abertos · 1 sem reconhecimento", "chamado 4700")
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "alerta.antivirus.reconhecer"}); len(ev) != 1 {
		t.Errorf("trilha: %+v", ev)
	}

	le("av-0", "windows", agora, "SvcExemploA", "SvcExemploB")
	passa(0, 1)
	tem(req("GET", antivirusURL+"?estado=todos", panel.RoleRead, nil).Body.String(), "voltou a rodar em")

	// Um nome errado no cadastro põe o parque inteiro na lista: a tela diz onde olhar.
	for i := range 25 {
		id := fmt.Sprintf("lote-%02d", i)
		poe(id, "LOTE-"+id, vazio)
		le(id, "windows", agora)
	}
	tem(req("GET", antivirusURL, panel.RoleRead, nil).Body.String(), "Quase todos aparecem sem os serviços")
}
