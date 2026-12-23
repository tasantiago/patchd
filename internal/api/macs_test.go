package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/csv"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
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

// docs/macos.md: a página dos Macs diz a situação de cada um e o porquê, e pede a atualização dos marcados.
func TestPaginaDosMacs(t *testing.T) {
	const tahoe, golden, safari = "macOS Tahoe 26.7.5-25G450", "macOS 27.3.1-26C91", "Safari27.3.1TahoeAuto-27.3.1"
	agora := time.Now().UTC()
	st, ctx := store.NewMemory(), context.Background()
	abreSessao(t, st, sessaoTeste, agora)
	_ = st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin,
		Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	_, priv, _ := jobs.GenerateKey()
	h := api.New(st, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), api.WithCompliance(src), api.WithJobKey(priv))

	sistema := protocol.MissingUpdate{ID: tahoe, Title: "macOS Tahoe 26.7.5", Package: "macOS", FixedVersion: "26.7.5", Classification: "update", RestartRequired: true}
	principal := protocol.MissingUpdate{ID: golden, Title: "macOS 27.3.1", Package: "macOS", FixedVersion: "27.3.1", Classification: "upgrade", RestartRequired: true}
	navegador := protocol.MissingUpdate{ID: safari, Title: "Safari", Package: "Safari", FixedVersion: "27.3.1", Classification: "update"}
	sim, nao, passado, futuro := true, false, agora.Add(-48*time.Hour), agora.Add(48*time.Hour)
	silicon := func(owners ...string) protocol.MacState { return protocol.MacState{AppleSilicon: &sim, Owners: owners} }
	com := func(m protocol.MacState, u protocol.MacUpdate) protocol.MacState {
		u.Title, u.Version, u.Since = "macOS Tahoe 26.7.5", "26.7.5", agora
		m.Update = &u
		return m
	}
	type caso struct {
		id, versao, situacao, texto string
		mac                         protocol.MacState
		lista                       []protocol.MissingUpdate // nil: a busca falhou
		semBusca, antigo            bool
		cves                        []protocol.PendingItem
	}
	aprovada := []protocol.PendingItem{{ID: "CVE-2026-1001", FixedIn: "26.7.4", Exploited: true}, {ID: "CVE-2026-1002", FixedIn: "26.7.5"}}
	nova := []protocol.PendingItem{{ID: "CVE-2026-9001", FixedIn: "26.7.5"}}
	casos := []caso{
		{"mac-em-dia", "26.7.5", "Em dia", "Nada a instalar.", silicon("ana.souza"), []protocol.MissingUpdate{principal}, false, false, nil},
		{"mac-falta", "26.7.3", "Falta pedir", "Falta o macOS 26.7.5: 2 CVEs aprovadas, 1 com exploração conhecida. Também falta Safari 27.3.1, sem reiniciar.", silicon("ana.souza"), []protocol.MissingUpdate{navegador, sistema, principal}, false, false, aprovada},
		{"mac-safari", "26.7.5", "Falta pedir", "Falta Safari 27.3.1, sem reiniciar.", silicon("ana.souza"), []protocol.MissingUpdate{navegador}, false, false, nil},
		{"mac-aprovar", "26.7.3", "Espera aprovação", "O macOS 26.7.5 corrige 1 CVE que ainda não foi aprovada em Patch.", silicon("ana.souza"), []protocol.MissingUpdate{sistema}, false, false, nova},
		{"mac-catalogo", "26.7.3", "Espera aprovação", "o catálogo ainda não diz o que ele corrige.", silicon("ana.souza"), []protocol.MissingUpdate{sistema}, false, false, nil},
		{"mac-sem-dono", "26.7.3", "Precisa da TI", "nenhuma conta deste Mac pode autorizar", silicon([]string{}...), []protocol.MissingUpdate{sistema}, false, false, aprovada},
		{"mac-antigo", "26.7.3", "Precisa da TI", "atualize o agente.", protocol.MacState{}, []protocol.MissingUpdate{sistema}, false, true, aprovada},
		{"mac-falhou", "26.7.3", "Precisa da TI", "Não deu", com(silicon("ana.souza"), protocol.MacUpdate{Phase: protocol.MacFailed, Detail: "sem rede"}), []protocol.MissingUpdate{sistema}, false, false, aprovada},
		{"mac-atrasado", "26.7.3", "Passou do prazo", "o prazo passou em", com(silicon("ana.souza"), protocol.MacUpdate{Phase: protocol.MacPerson, Deadline: &passado}), []protocol.MissingUpdate{sistema}, false, false, aprovada},
		{"mac-pessoa", "26.7.3", "Com a pessoa", "É a vez de quem usa o Mac", com(silicon("ana.souza"), protocol.MacUpdate{Phase: protocol.MacPerson, Deadline: &futuro}), []protocol.MissingUpdate{sistema}, false, false, aprovada},
		{"mac-baixando", "26.7.3", "Em andamento", "Baixando, 40%", com(protocol.MacState{AppleSilicon: &nao}, protocol.MacUpdate{Phase: protocol.MacDownloading, Percent: 40}), []protocol.MissingUpdate{sistema}, false, false, aprovada},
		{"mac-pronto", "26.7.5", "Em dia", "Nada a instalar.", com(silicon("ana.souza"), protocol.MacUpdate{Phase: protocol.MacInstalled}), []protocol.MissingUpdate{}, false, false, nil},
		{"mac-busca", "26.7.3", "Sem informação", "A última busca falhou: prazo de 5m0s esgotado.", silicon("ana.souza"), nil, false, false, aprovada},
		{"mac-novo", "26.7.3", "Sem informação", "Ainda não fez a busca de atualizações.", silicon("ana.souza"), nil, true, false, nil},
	}
	silicon0 := casos[5].mac
	silicon0.Owners = []string{}
	casos[5].mac = silicon0
	for i, c := range casos {
		_, _ = st.SaveInventory(ctx, c.id, protocol.InventoryReport{SchemaVersion: 1, Hash: c.id, OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: c.versao, Hostname: c.id}})
		src.itens[c.id] = c.cves
		src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: c.id, Hostname: c.id, OS: "macOS " + c.versao})
		if !c.semBusca {
			s := protocol.ScanResult{Source: "softwareupdate", Missing: c.lista}
			if c.lista == nil {
				s.Error = "prazo de 5m0s esgotado"
			}
			_ = st.SaveScan(ctx, c.id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora, Scans: []protocol.ScanResult{s}})
		}
		var caps []string
		if !c.antigo {
			caps = []string{protocol.CapabilityMacUpdate}
		}
		m := c.mac
		if _, err := st.CheckInAll(ctx, c.id, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: agora, State: &protocol.MachineState{CollectedAt: agora, Mac: &m}}); err != nil {
			t.Fatal(i, err)
		}
	}
	// Um Windows no parque não aparece aqui.
	_, _ = st.SaveInventory(ctx, "pc-sala", protocol.InventoryReport{SchemaVersion: 1, Hash: "w", OS: protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Version: "10.0", Hostname: "PC-SALA"}})
	for _, c := range []store.PatchApproval{{Item: "CVE-2026-1001", FixedIn: "26.7.4"}, {Item: "CVE-2026-1002", FixedIn: "26.7.5"}} {
		c.ApprovedBy, c.ApprovedAt = "thyago", agora
		_, _ = st.ApprovePatch(ctx, c)
	}

	tela := func(q, sessao string) string { return pagina(h, "GET", "/painel/macs"+q, sessao, nil).Body.String() }
	b := tela("", sessaoAdmin)
	linha := func(b, id string) string {
		i := strings.Index(b, `<a href="/painel/maquinas/`+id+`?aba=pendencias#macos">`)
		if i < 0 {
			return ""
		}
		j := strings.Index(b[i:], "</tr>")
		return b[i : i+j]
	}
	for _, c := range casos {
		l := linha(b, c.id)
		if !strings.Contains(l, ">"+c.situacao+"</span> ") || !strings.Contains(l, c.texto) {
			t.Errorf("%s: quero %q e %q em\n%s", c.id, c.situacao, c.texto, l)
		}
	}
	for _, x := range []string{"PC-SALA", "pc-sala"} {
		if strings.Contains(b, x) {
			t.Errorf("sobrou %q", x)
		}
	}
	for _, x := range []string{`<a href="/painel/macs" class="sub-ativo" aria-current="page">Macs</a>`, "aceita a 27.3.1", "26.7.3 → <b>26.7.5</b>", "Apple Silicon", `name="mac" value="mac-falta"`, `name="mac" value="mac-safari"`,
		`<a href="/painel/macs?versao=26.7.3#lista">26.7.3</a></td><td class="num">11</td>`} {
		if !strings.Contains(b, x) {
			t.Errorf("faltou %q", x)
		}
	}
	if n := strings.Count(b, `name="mac" value=`); n != 2 {
		t.Errorf("caixas: %d, quero 2 (só quem falta pedir)", n)
	}
	if strings.Contains(tela("", sessaoTeste), `name="mac"`) {
		t.Error("o leitor ganhou a escolha")
	}
	// Sem a chave dos jobs, o servidor não pede nada: nem a caixa aparece.
	semChave := api.New(st, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), api.WithCompliance(src))
	if b := pagina(semChave, "GET", "/painel/macs", sessaoAdmin, nil).Body.String(); strings.Contains(b, `name="mac"`) || linha(b, "mac-falta") == "" {
		t.Error("sem a chave dos jobs, ofereceu o pedido, ou escondeu os Macs")
	}
	if loc := pagina(semChave, "POST", "/painel/macs/atualizar", sessaoAdmin, url.Values{"mac": {"mac-falta"}}).Header().Get("Location"); !strings.Contains(loc, "erro=sem-chave") {
		t.Errorf("sem a chave: %s", loc)
	}
	// Os filtros.
	b = tela("?situacao=ti", sessaoAdmin)
	if linha(b, "mac-sem-dono") == "" || linha(b, "mac-falta") != "" || !strings.Contains(b, "Macs · precisa da ti") {
		t.Error("filtro pela situação")
	}
	if b = tela("?versao=26.7.5", sessaoAdmin); linha(b, "mac-em-dia") == "" || linha(b, "mac-falta") != "" {
		t.Error("filtro pela versão")
	}
	if b = tela("?q=SAFARI", sessaoAdmin); linha(b, "mac-safari") == "" || linha(b, "mac-falta") != "" {
		t.Error("busca")
	}
	if b = tela("?situacao=inventada&pagina=99", sessaoAdmin); linha(b, "mac-falta") == "" {
		t.Error("filtro que não existe, ou página que não existe, esconde os Macs")
	}
	// O CSV: o mesmo filtro, com quem autoriza.
	w := pagina(h, "GET", "/painel/macs.csv?situacao=ti", sessaoTeste, nil)
	rec, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
	if err != nil {
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff")))
		r.Comma = ';'
		rec, err = r.ReadAll()
	}
	if err != nil || len(rec) != 4 || !strings.Contains(w.Body.String(), "ninguém") || !strings.Contains(w.Header().Get("Content-Disposition"), "patchd-macs-") {
		t.Errorf("CSV: %v %v\n%s", err, w.Header(), w.Body.String())
	}

	// O pedido em lote: só vai quem ainda falta pedir, com o que está aprovado.
	post := func(v url.Values) string {
		return pagina(h, "POST", "/painel/macs/atualizar", sessaoAdmin, v).Header().Get("Location")
	}
	marca := func(quando string, ids ...string) url.Values {
		return url.Values{"quando": {quando}, "prazo": {"7"}, "mac": ids}
	}
	for erro, v := range map[string]url.Values{"nada-marcado": marca("agora"), "quando": marca("ontem", "mac-falta"), "macos-prazo": {"quando": {"agora"}, "prazo": {"90"}, "mac": {"mac-falta"}},
		"muitos": marca("agora", make([]string, 201)...)} {
		if loc := post(v); !strings.Contains(loc, "erro="+erro) {
			t.Errorf("%s: %s", erro, loc)
		}
	}
	if w := pagina(h, "POST", "/painel/macs/atualizar", sessaoTeste, marca("agora", "mac-falta")); w.Code != 403 {
		t.Errorf("o leitor pediu: %d", w.Code)
	}
	if loc := post(marca("janela", "mac-falta")); loc != "/painel/macs?pedidos=0&sem-janela=1" {
		t.Errorf("sem janela: %s", loc)
	}
	if loc := post(marca("agora", "mac-safari")); loc != "/painel/macs?pedidos=0&pequenas=1" {
		t.Errorf("só o que não reinicia, desmarcado: %s", loc)
	}
	v := marca("agora", "mac-falta", "mac-safari", "mac-em-dia", "mac-sem-dono", "pc-sala")
	v.Set("pequenas", "1")
	loc := post(v)
	if loc != "/painel/macs?mudou=2&pedidos=2" {
		t.Fatalf("lote: %s", loc)
	}
	if b = pagina(h, "GET", loc, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Pedido feito para 2 Macs. Cada um o recebe no próximo contato. 2 já não precisavam.") ||
		!strings.Contains(linha(b, "mac-falta"), "Pedido feito; o Mac o recebe no próximo contato.") || strings.Contains(b, `name="mac"`) {
		t.Errorf("depois do lote:\n%s", linha(b, "mac-falta"))
	}
	env, _ := st.DeliverJobs(ctx, "mac-falta", time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d", len(env))
	}
	j, err := jobs.Verify(priv.Public().(ed25519.PublicKey), env[0], "mac-falta", time.Now().UTC(), 0)
	p, _ := jobs.ParseMacUpdateParams(j.Params)
	if err != nil || j.Type != jobs.TypeMacUpdate || strings.Join(p.Labels(), "|") != tahoe+"|"+safari || p.AloneUntil != nil || p.Deadline == nil {
		t.Errorf("job: %+v %+v %v", j, p, err)
	}
	if env, _ = st.DeliverJobs(ctx, "mac-sem-dono", time.Now().UTC()); len(env) != 0 {
		t.Error("quem não pode autorizar ganhou um pedido")
	}
}

// Sem nenhum Mac, a página explica, e o menu não a mostra.
func TestParqueSemMacs(t *testing.T) {
	agora := time.Now().UTC()
	st := store.NewMemory()
	abreSessao(t, st, sessaoTeste, agora)
	h := api.New(st, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if b := pagina(h, "GET", "/painel/macs", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Nenhum Mac no parque") {
		t.Error("faltou explicar")
	}
	if b := pagina(h, "GET", "/painel/parque", sessaoTeste, nil).Body.String(); strings.Contains(b, `href="/painel/macs"`) {
		t.Error("o menu mostra a página sem nenhum Mac")
	}
}

// docs/filevault.md: o disco de cada Mac na página, no filtro e no CSV.
func TestDiscoDosMacs(t *testing.T) {
	ctx, agora := context.Background(), time.Now().UTC()
	h, st, _ := ambientePaginas(t)
	sim, nao := true, false
	espera := protocol.MacFileVault{JobID: 1, Waiting: protocol.FileVaultLogin, Since: agora}
	desfeito := espera
	desfeito.Problem = "alguém o desfez"
	quer := map[string]string{}
	for _, c := range []struct {
		id, disco string
		cifrado   *bool
		fv        *protocol.MacFileVault
		chave     string // o estado dela na guarda
	}{
		{"mac-aberto", "Sem cifra", &nao, nil, ""},
		{"mac-desfeito", "Sem cifra", &nao, &desfeito, ""},
		{"mac-desligou", "Sem cifra", &nao, nil, "ativa"}, // alguém desligou o FileVault depois
		{"mac-espera", "Esperando a pessoa", &nao, &espera, ""},
		{"mac-sem-chave", "Cifrado, sem a chave", &sim, nil, ""},
		{"mac-trocada", "Cifrado, sem a chave", &sim, nil, "invalida"},
		{"mac-guardado", "Cifrado, chave guardada", &sim, nil, "ativa"},
		{"mac-calado", "Sem informação", nil, nil, ""},
	} {
		quer[c.id] = c.disco
		_, _ = st.SaveInventory(ctx, c.id, protocol.InventoryReport{SchemaVersion: 1, Hash: c.id, OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.5", Hostname: c.id}})
		if _, err := st.CheckInAll(ctx, c.id, store.Checkin{AgentVersion: "v1", At: agora, State: &protocol.MachineState{CollectedAt: agora, Mac: &protocol.MacState{FileVault: c.fv}}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SavePosture(ctx, store.MachinePosture{MachineID: c.id, Data: protocol.Posture{CollectedAt: agora, OS: "darwin",
			Volumes: []protocol.PostureVolume{{Mount: "/Volumes/Copia", Encrypted: &sim}, {Mount: "/", System: true, Encrypted: c.cifrado}}}}, nil); err != nil {
			t.Fatal(err)
		}
		if c.chave != "" {
			if _, err := st.AddDiskKey(ctx, store.DiskKey{MachineID: c.id, Escrow: []byte(c.id), EscrowKeyID: "k1", JobID: 1, MadeAt: agora, CreatedAt: agora}); err != nil {
				t.Fatal(err)
			}
			if l, _ := st.DiskKeys(ctx, c.id); c.chave == store.DiskKeyStale {
				_ = st.MarkDiskKeyChecked(ctx, c.id, l[0].ID, false, agora)
			}
		}
	}
	// discos lê, de cada linha da lista, o que a coluna do disco diz.
	reLinha := regexp.MustCompile(`<a href="/painel/maquinas/([a-z-]+)\?aba=seguranca#filevault"><span class="nivel-pill [a-z_]+">([^<]+)</span>`)
	discos := func(q string) map[string]string {
		out := map[string]string{}
		for _, m := range reLinha.FindAllStringSubmatch(pagina(h, "GET", "/painel/macs"+q, sessaoTeste, nil).Body.String(), -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	if got := discos(""); !maps.Equal(got, quer) {
		t.Errorf("a lista: %v", got)
	}
	for filtro, disco := range map[string]string{"sem-cifra": "Sem cifra", "sem-chave": "Cifrado, sem a chave", "esperando": "Esperando a pessoa", "nao-se-sabe": "Sem informação", "guardada": "Cifrado, chave guardada"} {
		so := maps.Clone(quer)
		maps.DeleteFunc(so, func(_, d string) bool { return d != disco })
		if got := discos("?disco=" + filtro); !maps.Equal(got, so) {
			t.Errorf("%s: %v", filtro, got)
		}
		b := pagina(h, "GET", "/painel/macs?disco="+filtro, sessaoTeste, nil).Body.String()
		if n := fmt.Sprintf(`">%s</a></td><td class="num `, disco); !strings.Contains(b, n) || !strings.Contains(b, `/painel/macs.csv?disco=`+filtro) || !strings.Contains(b, "disco: "+strings.ToLower(disco)) {
			t.Errorf("%s: falta o resumo, o CSV ou o nome do filtro", filtro)
		}
		csv := pagina(h, "GET", "/painel/macs.csv?disco="+filtro, sessaoTeste, nil).Body.String()
		if strings.Count(strings.ReplaceAll(csv, "\r", "")+"\n", ";"+disco+"\n") != len(so) || strings.Count(csv, "mac-") != 2*len(so) {
			t.Errorf("%s: o CSV:\n%s", filtro, csv)
		}
	}
	if got := discos("?disco=lixo"); len(got) != len(quer) {
		t.Errorf("filtro desconhecido: %v", got)
	}
}
