package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// docs/macos.md: na aba Pendências de um Mac, a lista da Apple com a aprovação de cada versão, quem pode
// autorizar, em que pé está a encomenda e o botão que a faz.
func TestAtualizacoesDoMacOSPeloPainel(t *testing.T) {
	const maq = "92fc3b93-0007"
	const tahoe, safari, golden = "macOS Tahoe 26.7.5-25G450", "Safari27.3.1TahoeAuto-27.3.1", "macOS 27.3.1-26C91"
	agora := time.Now().UTC()
	st := store.NewMemory()
	ctx := context.Background()
	abreSessao(t, st, sessaoTeste, agora)
	_ = st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin,
		Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	_, _ = st.SaveInventory(ctx, maq, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.3", Hostname: "mac-ana"}})
	src := &complianceFalso{
		fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{
			{MachineID: maq, Hostname: "mac-ana", OS: "macOS 26.7.3", State: "faltando", Pending: 3, PendingUnit: "CVEs", LastSeenAt: agora, EvaluatedAt: agora}}},
		itens: map[string][]protocol.PendingItem{maq: {
			{ID: "CVE-2026-1001", FixedIn: "26.7.4", Exploited: true}, {ID: "CVE-2026-1002", FixedIn: "26.7.4"}, {ID: "CVE-2026-2001", FixedIn: "26.7.5"},
		}},
	}
	_, priv, _ := jobs.GenerateKey()
	h := api.New(st, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), api.WithCompliance(src), api.WithJobKey(priv))
	busca := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora, Scans: []protocol.ScanResult{{Source: "softwareupdate", Missing: []protocol.MissingUpdate{
		{ID: safari, Title: "Safari", Package: "Safari", FixedVersion: "27.3.1", Classification: "update", SizeBytes: 254666 << 10},
		{ID: tahoe, Title: "macOS Tahoe 26.7.5", Package: "macOS", FixedVersion: "26.7.5", Classification: "update", RestartRequired: true, SizeBytes: 2940709 << 10},
		{ID: golden, Title: "macOS 27.3.1", Package: "macOS", FixedVersion: "27.3.1", Classification: "upgrade", RestartRequired: true},
	}}}}
	_ = st.SaveScan(ctx, maq, busca)
	estado := func(m *protocol.MacState, caps ...string) {
		t.Helper()
		if _, err := st.CheckInAll(ctx, maq, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: time.Now().UTC(),
			State: &protocol.MachineState{CollectedAt: time.Now().UTC(), Mac: m}}); err != nil {
			t.Fatal(err)
		}
	}
	sim, nao := true, false
	aba := "/painel/maquinas/" + maq + "?aba=pendencias"
	tela := func(sessao string) string { return pagina(h, "GET", aba, sessao, nil).Body.String() }
	post := func(v url.Values) string {
		return pagina(h, "POST", "/painel/maquinas/"+maq+"/macos/atualizar", sessaoAdmin, v).Header().Get("Location")
	}
	marca := func(quando string, itens ...string) url.Values {
		return url.Values{"quando": {quando}, "prazo": {"7"}, "item": itens}
	}

	// 1. O agente anterior: a lista aparece, com o motivo de não ter botão.
	estado(nil)
	b := tela(sessaoAdmin)
	if !strings.Contains(b, "Atualizações do macOS") || !strings.Contains(b, "atualize o agente") || strings.Contains(b, "/macos/atualizar\"><button") || strings.Contains(b, `name="item"`) {
		t.Error("agente anterior: faltou o aviso, ou sobrou a escolha")
	}
	if loc := post(marca("agora", tahoe)); !strings.HasSuffix(loc, "erro=macos-agente") {
		t.Errorf("POST com o agente anterior: %s", loc)
	}

	// 2. Nada aprovado: só o que não é do sistema pode ir.
	estado(&protocol.MacState{AppleSilicon: &sim, Owners: []string{"ana.souza", "suporte"}}, protocol.CapabilityMacUpdate)
	b = tela(sessaoAdmin)
	for _, tr := range []string{"Safari 27.3.1", "macOS Tahoe 26.7.5", "espera aprovação", "só mostrada", "o patchd não troca a versão", "2,8 GiB",
		"Podem: ana.souza, suporte.", `value="` + safari + `" aria-label="atualizar Safari 27.3.1">`} {
		if !strings.Contains(b, tr) {
			t.Errorf("sem aprovação: faltou %q", tr)
		}
	}
	if strings.Contains(b, `value="`+tahoe+`"`) || strings.Contains(b, `value="`+golden+`"`) || strings.Contains(b, "sozinho") {
		t.Error("sem aprovação: o sistema ganhou caixa, ou o Apple Silicon ganhou o reinício sozinho")
	}
	for _, v := range []url.Values{marca("agora", tahoe), marca("agora", golden), marca("agora"), marca("agora", "--all")} {
		if loc := post(v); !strings.HasSuffix(loc, "erro=macos-nada") {
			t.Errorf("%v: %s", v["item"], loc)
		}
	}

	// 3. Aprovada a correção que a 26.7.5 traz: vai marcada; o leitor não vê o formulário.
	for _, c := range []store.PatchApproval{{Item: "CVE-2026-1001", FixedIn: "26.7.4"}, {Item: "CVE-2026-2001", FixedIn: "26.7.5"}} {
		c.ApprovedBy, c.ApprovedAt = "thyago", agora
		_, _ = st.ApprovePatch(ctx, c)
	}
	b = tela(sessaoAdmin)
	if !strings.Contains(b, `value="`+tahoe+`" aria-label="atualizar macOS Tahoe 26.7.5" checked>`) || !strings.Contains(b, `<td class="num">2 <span class="expl">1 explorada(s)</span></td>`) {
		t.Error("aprovada: faltou a caixa marcada, ou a conta das CVEs")
	}
	if b := tela(sessaoTeste); strings.Contains(b, `name="item"`) || !strings.Contains(b, "macOS Tahoe 26.7.5") {
		t.Error("o leitor vê a lista, sem a escolha")
	}
	for erro, v := range map[string]url.Values{"quando": marca("ontem", tahoe), "macos-prazo": {"quando": {"agora"}, "prazo": {"90"}, "item": {tahoe}}, "sem-janela": marca("janela", tahoe)} {
		if loc := post(v); !strings.HasSuffix(loc, "erro="+erro) {
			t.Errorf("%s: %s", erro, loc)
		}
	}
	loc := post(marca("agora", safari, tahoe, golden))
	if !strings.Contains(loc, "criado=1&job=") {
		t.Fatalf("POST: %s", loc)
	}
	env, _ := st.DeliverJobs(ctx, maq, time.Now().UTC())
	j, err := jobs.Verify(priv.Public().(ed25519.PublicKey), env[0], maq, time.Now().UTC(), 0)
	p, _ := jobs.ParseMacUpdateParams(j.Params)
	if err != nil || j.Type != jobs.TypeMacUpdate || strings.Join(p.Labels(), "|") != safari+"|"+tahoe || p.Updates[1].Version != "26.7.5" || p.AloneUntil != nil || p.Start != nil ||
		p.Deadline == nil || p.Deadline.Sub(agora) < 6*24*time.Hour || p.Deadline.Sub(agora) > 8*24*time.Hour {
		t.Errorf("job: %+v %+v %v", j, p, err)
	}
	if loc := post(marca("agora", tahoe)); !strings.Contains(loc, "erro=macos-aberto&job=") {
		t.Errorf("segundo pedido: %s", loc)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "atualizar o macOS · "+safari+", "+tahoe) {
		t.Errorf("auditoria: %+v", ev)
	}

	// 4. O andamento que o Mac conta no check-in.
	_, _ = st.FinishJob(ctx, j.ID, jobs.StateDone, "encomenda aceita", time.Now().UTC())
	prazo, passou := agora.Add(48*time.Hour), agora.Add(-time.Minute)
	for quer, u := range map[string]protocol.MacUpdate{
		"espera o Mac na tomada, espaço no disco (8,0 GiB livres; precisa de 15,0 GiB)": {Phase: protocol.MacWaiting, Blockers: []string{protocol.MacBlockBattery, protocol.MacBlockSpace}, Free: 8 << 30, Need: 15 << 30},
		"baixando, 45%": {Phase: protocol.MacDownloading, Percent: 45},
		"é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora); já está baixada; prazo: ":                                                                                             {Phase: protocol.MacPerson, Downloaded: true, Deadline: &prazo},
		"é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora); o prazo passou em ":                                                                                                   {Phase: protocol.MacPerson, Deadline: &passou},
		"é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora); já lembrada 3 vezes pela Central. Antes, falta uma pessoa que possa autorizar (a conta de quem está usando não pode)": {Phase: protocol.MacPerson, Reminded: 3, Blockers: []string{protocol.MacBlockAccount}},
		"é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS (agora); já lembrada uma vez pela Central</":                                                                                   {Phase: protocol.MacPerson, Reminded: 1},
		"instalada (agora)": {Phase: protocol.MacInstalled},
		"não deu (agora). Instalar Safari 27.3.1: o macOS respondeu: Error downloading Safari": {Phase: protocol.MacFailed, Detail: "instalar Safari 27.3.1: o macOS respondeu: Error downloading Safari"},
	} {
		u.JobID, u.Title, u.Since = j.ID, "macOS Tahoe 26.7.5", time.Now().UTC()
		estado(&protocol.MacState{AppleSilicon: &nao, Owners: []string{}, Update: &u}, protocol.CapabilityMacUpdate)
		if b := tela(sessaoAdmin); !strings.Contains(b, "<b>macOS Tahoe 26.7.5:</b> "+quer) {
			i := max(strings.Index(b, "<b>macOS Tahoe 26.7.5:</b>"), 0)
			t.Errorf("andamento %s: faltou %q em %q", u.Phase, quer, b[i:min(i+260, len(b))])
		}
	}

	// 5. No Mac com Intel, quem pede pode deixar instalar e reiniciar sozinho.
	if b := tela(sessaoAdmin); !strings.Contains(b, `name="sozinho"`) || !strings.Contains(b, "Mac com Intel") {
		t.Error("Intel: faltou a escolha")
	}
	v := marca("agora", tahoe)
	v.Set("sozinho", "1")
	post(v)
	env, _ = st.DeliverJobs(ctx, maq, time.Now().UTC())
	if j, _ = jobs.Verify(priv.Public().(ed25519.PublicKey), env[0], maq, time.Now().UTC(), j.ID); j.ID == 0 {
		t.Fatal("o segundo job não veio")
	}
	if p, _ = jobs.ParseMacUpdateParams(j.Params); p.AloneUntil == nil || p.AloneUntil.Sub(agora) > 7*time.Hour {
		t.Errorf("sozinho: %+v", p)
	}

	// 6. Nenhuma conta pode autorizar: é um problema da TI, e aparece como tal. E a busca que falhou é dita.
	estado(&protocol.MacState{AppleSilicon: &sim, Owners: []string{}}, protocol.CapabilityMacUpdate)
	if b := tela(sessaoAdmin); !strings.Contains(b, `<p class="aviso erro">Apple Silicon, e nenhuma conta deste Mac pode autorizar`) {
		t.Error("sem dono do volume: faltou o aviso")
	}
	busca.Scans[0] = protocol.ScanResult{Source: "softwareupdate", Error: "prazo de 5m0s esgotado"}
	_ = st.SaveScan(ctx, maq, busca)
	if b := tela(sessaoAdmin); !strings.Contains(b, "a última busca deste Mac falhou: prazo de 5m0s esgotado") || strings.Contains(b, "A lista da Apple não mostra nada") {
		t.Error("busca falhando: faltou o aviso")
	}
}
