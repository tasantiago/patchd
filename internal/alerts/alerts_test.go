package alerts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

type caixa struct {
	mu    sync.Mutex
	falha error
	msgs  []string // assunto + "\n" + corpo
}

func (c *caixa) Send(_ context.Context, subject, body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.falha != nil {
		return c.falha
	}
	c.msgs = append(c.msgs, subject+"\n"+body)
	return nil
}

func (c *caixa) achar(prefix string) []string {
	var out []string
	for _, m := range c.msgs {
		if strings.HasPrefix(m, prefix) {
			out = append(out, m)
		}
	}
	return out
}

func TestParseKinds(t *testing.T) {
	if k, err := ParseKinds(""); err != nil || len(k) != 3 {
		t.Errorf("vazio: %v %v", k, err)
	}
	if k, err := ParseKinds(" Pedidos, fontes,pedidos "); err != nil || strings.Join(k, ",") != "pedidos,fontes" {
		t.Errorf("lista: %v %v", k, err)
	}
	if _, err := ParseKinds("pedidos,tudo"); err == nil {
		t.Error("tipo desconhecido aceito")
	}
}

// Aula 18.6: os três avisos, sem repetir; falha do SMTP volta na passada seguinte.
func TestPassadas(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	cx := &caixa{}
	agora := time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, PublicURL: "https://patchd.exemplo:8443/", Now: func() time.Time { return agora }}

	// Nada acontecendo: nada sai.
	if n, err := w.Step(ctx); n != 0 || err != nil || len(cx.msgs) != 0 {
		t.Fatalf("vazio: %d %v %v", n, err, cx.msgs)
	}

	// Dois pedidos esperando a TI; um já decidido não conta.
	for _, id := range []string{"7aa604f7-0002-4000-8000-000000000002", "60ef97e4-0001"} {
		_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Hostname: "estacao-" + id[:4]}})
	}
	pede := func(maq, conta string) int64 {
		id, err := st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: maq, Account: conta, AppID: "7zip", Action: "instalar", Version: "24.08"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pede("7aa604f7-0002-4000-8000-000000000002", `EXEMPLO\fulano`)
	pede("60ef97e4-0001", `EXEMPLO\beltrano`)
	decidido := pede("60ef97e4-0001", `EXEMPLO\ciclano`)
	_ = st.DecideSelfServiceRequest(ctx, decidido, store.RequestRefused, "thyago", "", 0, agora)

	// Campanhas: uma que o servidor pausou, uma pausada pelo admin e uma em andamento.
	pausa := func(nome, detalhe string) {
		id, _ := st.CreateCampaign(ctx, campaign.Campaign{Name: nome, Type: "thirdparty", App: "7zip", Version: "24.08", CreatedBy: "ana.souza"})
		c, _, _ := st.Campaign(ctx, id)
		c.State, c.Detail = campaign.StatePaused, detalhe
		if ok, err := st.SaveCampaign(ctx, c, campaign.StateRunning); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	pausa("7-Zip outubro", "grupo de implantação 0: 1 job(s) sem sucesso (estacao-60ef); retome (campaign resume) para aceitar e seguir")
	pausa("manual", "pausada por thyago")
	_, _ = st.CreateCampaign(ctx, campaign.Campaign{Name: "andando", Type: "update", Sources: []string{"curl"}})

	// Fontes: a da política falhando (erro), o catálogo offline falhando (só atenção) e uma boa.
	falha := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora, Scans: []protocol.ScanResult{
		{Source: "wua-default", Error: "0x80244007\nSOAP"}, {Source: "wua-offline", Error: "sem catálogo"}}}
	_ = st.SaveScan(ctx, "60ef97e4-0001", falha)
	_ = st.SaveScan(ctx, "7aa604f7-0002-4000-8000-000000000002", protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora,
		Scans: []protocol.ScanResult{{Source: "wua-default", Missing: []protocol.MissingUpdate{}}}})

	n, err := w.Step(ctx)
	if err != nil || n != 3 {
		t.Fatalf("primeira passada: %d %v\n%s", n, err, strings.Join(cx.msgs, "\n----\n"))
	}
	p := cx.achar("2 pedido(s) aguardando a TI\n")
	if len(p) != 1 || !strings.Contains(p[0], `instalar 7zip (24.08) · EXEMPLO\fulano · máquina 7aa604f7`) || strings.Contains(p[0], "ciclano") ||
		!strings.Contains(p[0], "https://patchd.exemplo:8443/painel/autoatendimento") {
		t.Errorf("pedidos:\n%s", p)
	}
	c := cx.achar("Campanha pausada: ")
	if len(c) != 1 || !strings.HasPrefix(c[0], "Campanha pausada: 7-Zip outubro\n") || !strings.Contains(c[0], "1 job(s) sem sucesso") || !strings.Contains(c[0], "Quem criou: ana.souza, em ") || !strings.Contains(c[0], "/painel/campanhas/1") {
		t.Errorf("campanhas:\n%s", c)
	}
	f := cx.achar("1 máquina(s) com a busca falhando\n")
	if len(f) != 1 || !strings.Contains(f[0], "estacao-60ef · wua-default · nenhuma resposta guardada · 0x80244007 SOAP") || strings.Contains(f[0], "wua-offline") ||
		!strings.Contains(f[0], "/painel/patch?aba=geral") {
		t.Errorf("fontes:\n%s", f)
	}

	// Segunda passada, nada novo: nada sai.
	if n, err := w.Step(ctx); n != 0 || err != nil || len(cx.msgs) != 3 {
		t.Errorf("repetiu: %d %v %d", n, err, len(cx.msgs))
	}

	// Um pedido novo: o e-mail fala só dele, com o total da fila.
	pede("60ef97e4-0001", `EXEMPLO\novo`)
	// A fonte voltou e falhou de novo: aviso novo (a última resposta mudou).
	ok := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora.Add(time.Minute), Scans: []protocol.ScanResult{{Source: "wua-default", Missing: []protocol.MissingUpdate{}}}}
	_ = st.SaveScan(ctx, "60ef97e4-0001", ok)
	falha.ScannedAt = agora.Add(2 * time.Minute)
	_ = st.SaveScan(ctx, "60ef97e4-0001", falha)

	// SMTP fora: nada é marcado, e a passada devolve o erro.
	cx.falha = errors.New("conectar ao SMTP: recusada")
	if n, err := w.Step(ctx); n != 0 || err == nil || !strings.Contains(err.Error(), "recusada") {
		t.Fatalf("smtp fora: %d %v", n, err)
	}
	cx.falha = nil
	if n, err := w.Step(ctx); n != 2 || err != nil {
		t.Fatalf("depois do smtp voltar: %d %v", n, err)
	}
	p = cx.achar("1 pedido(s) aguardando a TI\n")
	if len(p) != 1 || !strings.Contains(p[0], `EXEMPLO\novo`) || strings.Contains(p[0], "fulano") || !strings.Contains(p[0], "(3 no total na fila)") {
		t.Errorf("pedido novo:\n%s", p)
	}
	if f := cx.achar("1 máquina(s) com a busca falhando\n"); len(f) != 2 || !strings.Contains(f[1], "última resposta em") {
		t.Errorf("fonte de novo:\n%s", f)
	}

	// Só os tipos pedidos; sem URL pública, sem link.
	cx2 := &caixa{}
	w2 := &Watcher{Store: store.NewMemory(), Mail: cx2, Kinds: []string{KindSources}, Now: w.Now}
	_ = w2.Store.(*store.Memory).SaveScan(ctx, "x", falha)
	_, _ = w2.Store.(*store.Memory).CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "x", Account: "a", AppID: "7zip", Action: "instalar"})
	if n, _ := w2.Step(ctx); n != 1 || len(cx2.achar("1 máquina")) != 1 || strings.Contains(cx2.msgs[0], "https://") {
		t.Errorf("só fontes: %d %v", n, cx2.msgs)
	}

	// A pausa antiga (mais de 7 dias) não avisa.
	w3 := &Watcher{Store: st, Mail: &caixa{}, Kinds: []string{KindCampaigns}, Now: func() time.Time { return agora.Add(8 * 24 * time.Hour) }}
	pausa("outra", "etapa 1: PREDIO SEDE sem janela de manutenção ativa; defina em Automação › Prédios e implantação e retome")
	if n, _ := w3.Step(ctx); n != 0 {
		t.Errorf("pausa de 8 dias atrás avisou")
	}
}

// A prévia não manda nem marca.
func TestPrevia(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	_, _ = st.CreateSelfServiceRequest(ctx, store.SelfServiceRequest{MachineID: "x", Account: "a", AppID: "7zip", Action: "instalar"})
	cx := &caixa{}
	w := &Watcher{Store: st, Mail: cx, Now: time.Now}
	for range 2 {
		if l, err := w.Preview(ctx); err != nil || len(l) != 1 || l[0].Kind != KindRequests || l[0].Subject != "1 pedido(s) aguardando a TI" {
			t.Fatalf("prévia: %+v %v", l, err)
		}
	}
	if len(cx.msgs) != 0 {
		t.Error("a prévia mandou")
	}
}

// O aviso de segurança: as ações sensíveis da auditoria num e-mail, sem repetir; a
// conferência da trilha só quando quebrou; as outras ações não. Fora do padrão.
func TestAvisoDeSeguranca(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	cx := &caixa{}
	agora := time.Now().UTC()
	for _, e := range []store.AuditEvent{
		{At: agora.Add(-time.Hour), Username: "thyago", Remote: "10.0.0.7", Action: "tela.abrir", Target: "pc-sala-101",
			Detail: "controlar a tela por 30 min; motivo: chamado 1234"},
		{At: agora.Add(-time.Hour), Username: "thyago", Action: "patch.aprovar", Target: "CVE-2026-1"},
		{At: agora.Add(-time.Hour), Username: "thyago", Action: "auditoria.conferir", Detail: "íntegra: 10 eventos"},
		{At: agora.Add(-time.Hour), Username: "ana", Action: "auditoria.conferir", Detail: "QUEBRADA no evento 7: o conteúdo não bate"},
		{At: agora.Add(-72 * time.Hour), Username: "velho", Action: "terminal.abrir"}, // fora da janela
	} {
		if err := st.RecordAudit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	// No padrão (parâmetro vazio), nada de segurança.
	w := &Watcher{Store: st, Mail: cx, Now: func() time.Time { return agora }}
	if _, err := w.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if len(cx.achar("patchd: 2 ação")) != 0 {
		t.Fatalf("segurança no padrão: %v", cx.msgs)
	}
	if k, _ := ParseKinds(""); slices.Contains(k, KindSecurity) {
		t.Fatal("seguranca no padrão")
	}
	if k, err := ParseKinds("seguranca"); err != nil || len(k) != 1 {
		t.Fatalf("seguranca: %v %v", k, err)
	}
	// Ligado: um e-mail com as duas sensíveis (a senha temporária e a trilha quebrada).
	w.Kinds, w.PublicURL = []string{KindSecurity}, "https://patchd.exemplo:8443"
	if n, err := w.Step(ctx); err != nil || n != 1 {
		t.Fatalf("passada: %d %v", n, err)
	}
	m := cx.achar("patchd: 2 ação(ões) sensível(is) na auditoria")
	if len(m) != 1 || !strings.Contains(m[0], "tela remota pedida") || !strings.Contains(m[0], "thyago (10.0.0.7)") ||
		!strings.Contains(m[0], "alvo: pc-sala-101") || !strings.Contains(m[0], "QUEBRA") || strings.Contains(m[0], "CVE-2026-1") ||
		strings.Contains(m[0], "íntegra") || strings.Contains(m[0], "velho") || !strings.Contains(m[0], "/painel/configuracao?aba=auditoria") {
		t.Fatalf("e-mail: %v", cx.msgs)
	}
	// Sem repetir.
	if n, _ := w.Step(ctx); n != 0 {
		t.Fatalf("repetiu: %d", n)
	}
	// Uma nova sensível: outro e-mail, só com ela.
	_ = st.RecordAudit(ctx, store.AuditEvent{At: agora, Username: "ana", Action: "bios.senha.revelar", Target: "pc-sala-102"})
	if n, _ := w.Step(ctx); n != 1 || len(cx.achar("patchd: 1 ação(ões) sensível(is)")) != 1 {
		t.Fatalf("nova: %v", cx.msgs)
	}
}

// O aviso de sugestões de programa: só as novas (ninguém respondeu), uma vez cada, com o nome
// entre aspas e sem o texto do usuário; fora do padrão.
func TestAvisoDeSugestoes(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	a, _ := st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "x", Account: `EXEMPLO\ana`, Name: "Editor de diagramas",
		Detail: "texto do usuário que não vai no e-mail"})
	b, _ := st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "x", Account: `EXEMPLO\bia`, Name: "Leitor 3D"})
	_ = st.AnswerSelfServiceSuggestion(ctx, b, protocol.SuggestionReviewing, "thyago", "", time.Now())
	// No padrão, não manda.
	cx := &caixa{}
	if n, err := (&Watcher{Store: st, Mail: cx, Now: time.Now}).Step(ctx); err != nil || len(cx.achar("1 sugestão")) != 0 {
		t.Fatalf("padrão: %d %v %v", n, err, cx.msgs)
	}
	if k, _ := ParseKinds("sugestoes"); !slices.Equal(k, []string{KindSuggestions}) {
		t.Errorf("parse: %v", k)
	}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindSuggestions}, PublicURL: "https://patchd.exemplo.local/", Now: time.Now}
	if n, err := w.Step(ctx); err != nil || n != 1 {
		t.Fatalf("passada: %d %v", n, err)
	}
	m := cx.achar("1 sugestão(ões) de programa")
	if len(m) != 1 || !strings.Contains(m[0], `nº 1 · "Editor de diagramas" · EXEMPLO\ana`) || strings.Contains(m[0], "Leitor 3D") ||
		strings.Contains(m[0], "texto do usuário") || !strings.Contains(m[0], "https://patchd.exemplo.local/painel/autoatendimento#sugestoes") {
		t.Fatalf("e-mail: %v", cx.msgs)
	}
	// A mesma não sai de novo; a nova seguinte, sim.
	if n, _ := w.Step(ctx); n != 0 {
		t.Errorf("repetiu: %d", n)
	}
	_, _ = st.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: "x", Account: `EXEMPLO\caio`, Name: "Gerador de QR"})
	if n, _ := w.Step(ctx); n != 1 || !strings.Contains(cx.msgs[len(cx.msgs)-1], "Gerador de QR") || strings.Contains(cx.msgs[len(cx.msgs)-1], "Editor") {
		t.Errorf("a nova seguinte: %d %v", n, cx.msgs)
	}
	_ = a
}

// O aviso de desempenho: os alertas que abriram (com o nome da máquina, a medida e o pico), uma
// vez cada; o reconhecido e o velho não avisam. Fora do padrão do e-mail; no do Telegram.
func TestAvisoDeDesempenho(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Now().UTC().Truncate(time.Minute)
	if _, err := st.SaveInventory(ctx, "perf-0001", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Hostname: "nb-ti-05"}}); err != nil {
		t.Fatal(err)
	}
	p := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 3}
	var lote []protocol.PerfSample
	for i := range 4 {
		lote = append(lote, protocol.PerfSample{At: agora.Add(time.Duration(i-10) * time.Minute), CPU: 97 + float64(i%2), Mem: 40,
			Disks: map[string]float64{"C:": 4}})
	}
	if ch, err := st.SavePerf(ctx, "perf-0001", lote, p, agora); err != nil || len(ch) != 2 {
		t.Fatalf("abrir: %+v %v", ch, err)
	}
	cx := &caixa{}
	w := &Watcher{Store: st, Mail: cx, Kinds: []string{KindPerf}, PublicURL: "https://patchd.exemplo:8443", Now: func() time.Time { return agora }}
	if n, err := w.Step(ctx); err != nil || n != 1 || len(cx.msgs) != 1 {
		t.Fatalf("passada: %d %v %+v", n, err, cx.msgs)
	}
	m := cx.msgs[0]
	for _, quer := range []string{"2 alerta(s) de desempenho", "nb-ti-05 · CPU · 98% (pico 98%)", "nb-ti-05 · Disco C: · 4% livre", "https://patchd.exemplo:8443/painel/alertas"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q:\n%s", quer, m)
		}
	}
	if n, _ := w.Step(ctx); n != 0 {
		t.Error("o mesmo alerta avisou de novo")
	}
	// Fora do padrão do e-mail; no do Telegram.
	if slices.Contains(DefaultKinds, KindPerf) || !slices.Contains(TelegramDefaultKinds, KindPerf) || !slices.Contains(TelegramDefaultKinds, KindSecurity) {
		t.Error("padrões")
	}
	// O reconhecido não avisa.
	st2 := store.NewMemory()
	_, _ = st2.SaveInventory(ctx, "perf-0002", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{Hostname: "pc"}})
	_, _ = st2.SavePerf(ctx, "perf-0002", lote, p, agora)
	l, _ := st2.PerfAlerts(ctx, store.PerfAlertFilter{OpenOnly: true})
	for _, a := range l {
		_, _ = st2.AckPerfAlert(ctx, a.ID, "thyago", "", agora)
	}
	cx2 := &caixa{}
	w2 := &Watcher{Store: st2, Mail: cx2, Kinds: []string{KindPerf}, Now: func() time.Time { return agora }}
	if n, _ := w2.Step(ctx); n != 0 {
		t.Errorf("reconhecido avisou: %+v", cx2.msgs)
	}
}
