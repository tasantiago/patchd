package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/canal"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Perguntas ao parque pelo painel: a pergunta vira um job por máquina do alvo; as respostas
// (o detalhe do resultado) aparecem agrupadas, com a espera e o CSV. Só admin.
func TestPerguntasAoParquePeloPainel(t *testing.T) {
	ctx := context.Background()
	pub, priv, _ := jobs.GenerateKey()
	hub := canal.New()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithChannel(hub))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "t", time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	maqs := []protocol.EnrollResponse{registra(t, h, tok), registra(t, h, tok), registra(t, h, tok)}
	for i, m := range maqs {
		st.SaveInventory(ctx, m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "h" + m.MachineID, OS: protocol.OSInfo{Hostname: "pc-" + strconv.Itoa(1000+i)}})
	}
	// Só a primeira no PREDIO SEDE (o tombo 1000 no nome).
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "1000", Building: "PREDIO SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	bs, _ := st.Buildings(ctx)
	if len(bs) != 1 {
		t.Fatal(bs)
	}
	sede := fmt.Sprintf("predio:%d", bs[0].ID)

	b := pagina(h, "GET", "/painel/perguntas", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, `<form class="formulario pergunta" method="post" action="/painel/perguntas">`) || !strings.Contains(b, "Registro (Windows): qual o valor?") ||
		!strings.Contains(b, `<optgroup label="Sobre cada usuário da máquina">`) || !strings.Contains(b, `class="muted dica dica-extensoes"`) ||
		!strings.Contains(b, "máquina(s) no canal em tempo real agora") {
		t.Fatalf("tela:\n%s", b)
	}
	if r := pagina(h, "GET", "/painel/perguntas", sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura vê as perguntas: %d", r.Code)
	}
	pergunta := func(f url.Values) string {
		t.Helper()
		return local(pagina(h, "POST", "/painel/perguntas", sessaoAdmin, f))
	}
	if l := pergunta(url.Values{"sensor": {"registro"}, "arg": {`HKLM\SAM\SAM`}, "alvo": {"todas"}}); !strings.Contains(l, "erro=pergunta") || !strings.Contains(l, "SAM") {
		t.Errorf("SAM: %s", l)
	}
	for _, ruim := range []string{"7", "predio:999"} {
		if l := pergunta(url.Values{"sensor": {"arquivo"}, "arg": {`C:\x.dll`}, "alvo": {ruim}}); !strings.Contains(l, "erro=alvo") {
			t.Errorf("alvo %s: %s", ruim, l)
		}
	}
	// O prédio: só uma máquina.
	if b := pagina(h, "GET", "/painel/perguntas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<option value="`+sede+`">Predio Sede · 1 máq.</option>`) {
		t.Errorf("o prédio no formulário:\n%s", b)
	}
	if l := pergunta(url.Values{"sensor": {"processo"}, "arg": {"firefox.exe"}, "alvo": {sede}}); l != "/painel/perguntas/1" {
		t.Fatalf("prédio: %s", l)
	}
	if q, _, _ := st.Question(ctx, 1); q.Machines != 1 || q.Target != "prédio Predio Sede" {
		t.Errorf("pergunta 1: %+v", q)
	}
	// Todas: três jobs, que acordam o canal (o aviso fica guardado para a próxima espera).
	l := pergunta(url.Values{"sensor": {"arquivo"}, "arg": {`%ProgramFiles%\App\app.dll`}, "alvo": {"todas"}})
	if l != "/painel/perguntas/2" {
		t.Fatalf("todas: %s", l)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "pergunta.criar"})
	if len(ev) != 2 || !strings.Contains(ev[0].Detail, `Arquivo: %ProgramFiles%\App\app.dll · todas as máquinas · 5 máquina(s)`) {
		t.Errorf("auditoria: %+v", ev)
	}
	b = pagina(h, "GET", "/painel/perguntas/2", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "aguardando resposta") || !strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, "0 de 5") {
		t.Fatalf("antes das respostas:\n%s", b)
	}

	// As máquinas respondem: duas com a versão, uma com agente antigo (recusa).
	responde := func(m protocol.EnrollResponse, status, detail string) {
		t.Helper()
		env, _ := st.DeliverJobs(ctx, m.MachineID, time.Now())
		for _, e := range env {
			j, err := jobs.Verify(pub, e, m.MachineID, time.Now(), 0)
			if err != nil || j.Type != jobs.TypeQuery {
				continue
			}
			p, _ := jobs.ParseQueryParams(j.Params)
			if p.Sensor != jobs.SensorFile {
				continue
			}
			corpo, _ := json.Marshal(protocol.JobResult{Status: status, Detail: detail, FinishedAt: time.Now().UTC()})
			if r := envia(h, "POST", protocol.JobResultPath+strconv.FormatInt(j.ID, 10)+"/result", m.Credential, corpo); r.Code >= 300 {
				t.Fatalf("resultado: %d %s", r.Code, r.Body)
			}
		}
	}
	versao, _ := json.Marshal(jobs.QueryAnswer{Value: "2.1.3", Extra: "1234 bytes; sha256 ab"})
	responde(maqs[0], protocol.JobResultOK, string(versao))
	responde(maqs[1], protocol.JobResultOK, string(versao))
	responde(maqs[2], protocol.JobResultRejected, `tipo de job desconhecido "pergunta"`)
	b = pagina(h, "GET", "/painel/perguntas/2", sessaoAdmin, nil).Body.String()
	// As 2 máquinas do ambiente de teste (sem agente aqui) continuam aguardando.
	for _, quer := range []string{"3 de 5", "2 aguardando", `<span class="nivel-ok">2.1.3</span>`, "2 máquina(s) · 40%", "agente sem as perguntas (atualize o agente)",
		"1234 bytes; sha256 ab", ">pc-1000<"} {
		if !strings.Contains(b, quer) {
			t.Errorf("respostas: faltou %q", quer)
		}
	}
	r := pagina(h, "GET", "/painel/perguntas/2/csv", sessaoAdmin, nil)
	if r.Code != 200 || !strings.HasPrefix(r.Header().Get("Content-Type"), "text/csv") || strings.Count(r.Body.String(), "2.1.3") != 2 {
		t.Errorf("CSV: %d\n%s", r.Code, r.Body)
	}
	if b := pagina(h, "GET", "/painel/perguntas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "3 de 5") || !strings.Contains(b, "0 de 1") {
		t.Errorf("lista:\n%s", b)
	}
}

// As perguntas por usuário (extensões dos navegadores): só vão a quem anuncia a capacidade; a
// resposta é uma lista por máquina, que a tela junta por extensão, com filtro, a página de
// quem tem cada uma e o CSV de uma linha por item.
func TestPerguntaDeExtensoesPorUsuario(t *testing.T) {
	ctx := context.Background()
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "t", time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	maqs := []protocol.EnrollResponse{registra(t, h, tok), registra(t, h, tok), registra(t, h, tok)}
	for i, m := range maqs {
		st.SaveInventory(ctx, m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "h" + m.MachineID, OS: protocol.OSInfo{Hostname: "pc-" + strconv.Itoa(i)}})
	}
	pergunta := func(f url.Values) string {
		t.Helper()
		return local(pagina(h, "POST", "/painel/perguntas", sessaoAdmin, f))
	}
	// Nenhum agente anunciou a capacidade: a pergunta não sai.
	if l := pergunta(url.Values{"sensor": {"extensoes"}, "arg": {""}, "alvo": {"todas"}}); !strings.Contains(l, "erro=agente") {
		t.Fatalf("sem agente capaz: %s", l)
	}
	if b := pagina(h, "GET", "/painel/perguntas?erro=agente", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Atualize os agentes") {
		t.Error("o erro não explica o que fazer")
	}
	// Duas máquinas com agente novo; a terceira (e as do ambiente) ficam de fora.
	for _, m := range maqs[:2] {
		if err := st.SetMachineCapabilities(ctx, m.MachineID, []string{protocol.CapabilityJobs, protocol.CapabilityUserQueries}); err != nil {
			t.Fatal(err)
		}
	}
	if l := pergunta(url.Values{"sensor": {"arquivo-usuario"}, "arg": {`C:\Users\ana\x.exe`}, "alvo": {"todas"}}); !strings.Contains(l, "erro=pergunta") {
		t.Errorf("caminho fora da pasta do usuário: %s", l)
	}
	l := pergunta(url.Values{"sensor": {"extensoes"}, "arg": {""}, "alvo": {"todas"}})
	if l != "/painel/perguntas/1" {
		t.Fatalf("pergunta: %s", l)
	}
	q, _, _ := st.Question(ctx, 1)
	if q.Machines != 2 || q.Skipped != 3 || q.Sensor != jobs.SensorExtensions {
		t.Fatalf("pergunta gravada: %+v", q)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "pergunta.criar"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "Extensões dos navegadores: todas · todas as máquinas · 2 máquina(s) · 3 de fora") {
		t.Errorf("auditoria: %+v", ev)
	}
	b := pagina(h, "GET", "/painel/perguntas/1", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"3 de fora: o agente delas é anterior a esta pergunta", "Ainda sem achados", "aguardando resposta", `http-equiv="refresh"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("antes das respostas: faltou %q", quer)
		}
	}

	responde := func(m protocol.EnrollResponse, res protocol.JobResult) {
		t.Helper()
		env, _ := st.DeliverJobs(ctx, m.MachineID, time.Now())
		for _, e := range env {
			j, err := jobs.Verify(pub, e, m.MachineID, time.Now(), 0)
			if err != nil || j.Type != jobs.TypeQuery {
				t.Fatalf("job: %v %+v", err, j)
			}
			res.FinishedAt = time.Now().UTC()
			corpo, _ := json.Marshal(res)
			if r := envia(h, "POST", protocol.JobResultPath+strconv.FormatInt(j.ID, 10)+"/result", m.Credential, corpo); r.Code >= 300 {
				t.Fatalf("resultado: %d %s", r.Code, r.Body)
			}
		}
	}
	const bloq, solta = "cjpalhdlnbpafiamejdnhcphjbkeiagm", "abcdefghijklmnopabcdefghijklmnop"
	com, _ := json.Marshal(jobs.QueryAnswer{Value: "com extensões", Extra: "3 extensão(ões) de 2 usuário(s)"})
	responde(maqs[0], protocol.JobResult{Status: protocol.JobResultOK, Detail: string(com), Items: []protocol.AnswerItem{
		{Key: bloq, Name: "Bloqueador Origem", Version: "1.60.0", User: "ana", Source: "Chrome", Where: "Default", Note: "acesso a todos os sites"},
		{Key: bloq, Name: "Bloqueador Origem", Version: "1.59.0", User: "bruno", Source: "Edge", Where: "Default", Note: "acesso a todos os sites"},
		{Key: solta, Name: "=Ladra <b>de</b> Senhas", Version: "0.1", User: "bruno", Source: "Chrome", Where: "Profile 1",
			Note: "sem compactação (modo de desenvolvedor); pasta C:\\Users\\bruno\\ext"},
		{User: "sem-chave-nem-nome"},
	}})
	responde(maqs[1], protocol.JobResult{Status: protocol.JobResultOK, Detail: string(com), Items: []protocol.AnswerItem{
		{Key: bloq, Name: "Bloqueador Origem", Version: "1.60.0", User: "carla", Source: "Chrome", Where: "Default"},
		{Key: "uBlock0@raymondhill.net", Name: "uBlock Origin", Version: "1.61.2", User: "carla", Source: "Firefox", Where: "abc.default-release"},
	}})
	b = pagina(h, "GET", "/painel/perguntas/1", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"3 extensão(ões) diferente(s), em 3 usuário(s) de 2 máquina(s)", "Extensões encontradas", ">Bloqueador Origem</a>",
		"1.59.0, 1.60.0", "Chrome, Edge", `/painel/perguntas/1/item?k=` + bloq, "=Ladra &lt;b&gt;de&lt;/b&gt; Senhas", "Máquinas, pela resposta",
		`<span class="nivel-ok">com extensões</span>`, "uma linha por extensão de cada usuário"} {
		if !strings.Contains(b, quer) {
			t.Errorf("tela da pergunta: faltou %q", quer)
		}
	}
	if strings.Contains(b, `http-equiv="refresh"`) || strings.Contains(b, "sem-chave-nem-nome") {
		t.Error("a tela ainda se atualiza depois de todos responderem, ou guardou item sem chave")
	}
	if i, j := strings.Index(b, ">Bloqueador Origem</a>"), strings.Index(b, ">uBlock Origin</a>"); i < 0 || j < i {
		t.Error("a ordem padrão é a das mais comuns primeiro")
	}
	// O filtro acha pelo usuário e pela observação; a ordem das raras inverte.
	b = pagina(h, "GET", "/painel/perguntas/1?q=desenvolvedor", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Ladra") || strings.Contains(b, ">uBlock Origin</a>") || !strings.Contains(b, "1 com “desenvolvedor”") {
		t.Errorf("filtro pela observação:\n%s", b)
	}
	b = pagina(h, "GET", "/painel/perguntas/1?q=CARLA", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, ">uBlock Origin</a>") || strings.Contains(b, "Ladra") {
		t.Error("filtro pelo usuário")
	}
	if b = pagina(h, "GET", "/painel/perguntas/1?q=100%25", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Nada com “100%”") {
		t.Error("o % do filtro não é curinga")
	}
	b = pagina(h, "GET", "/painel/perguntas/1?ordem=raras", sessaoAdmin, nil).Body.String()
	if i, j := strings.Index(b, ">Bloqueador Origem</a>"), strings.Index(b, ">uBlock Origin</a>"); i < 0 || j < 0 || j > i {
		t.Error("as raras primeiro")
	}
	// Quem tem a extensão.
	r := pagina(h, "GET", "/painel/perguntas/1/item?k="+bloq, sessaoAdmin, nil)
	b = r.Body.String()
	for _, quer := range []string{"<h1>Bloqueador Origem</h1>", "3 usuário(s) em 2 máquina(s)", ">pc-0<", ">pc-1<", "<td>bruno</td>", "<td>Edge</td>",
		"https://chromewebstore.google.com/detail/" + bloq, `rel="noopener noreferrer"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("página do item: faltou %q", quer)
		}
	}
	if b = pagina(h, "GET", "/painel/perguntas/1/item?k=uBlock0%40raymondhill.net", sessaoAdmin, nil).Body.String(); !strings.Contains(b,
		"https://addons.mozilla.org/firefox/addon/uBlock0@raymondhill.net/") || strings.Contains(b, "chromewebstore") {
		t.Error("o ID do Firefox aponta para a loja da Mozilla")
	}
	for _, path := range []string{"/painel/perguntas/1/item?k=nao-existe", "/painel/perguntas/1/item", "/painel/perguntas/9/item?k=x"} {
		if r := pagina(h, "GET", path, sessaoAdmin, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
	if r := pagina(h, "GET", "/painel/perguntas/1/item?k="+bloq, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura vê quem tem a extensão: %d", r.Code)
	}
	// O CSV: uma linha por item, com o nome que começa por "=" neutralizado.
	r = pagina(h, "GET", "/painel/perguntas/1/csv", sessaoAdmin, nil)
	csv := r.Body.String()
	if r.Code != 200 || strings.Count(csv, "\r\n") != 6 || !strings.Contains(csv, "maquina;nome;usuario;item;id;versao;navegador;perfil;observacao;resposta_da_maquina") ||
		!strings.Contains(csv, ";pc-0;bruno;'=Ladra <b>de</b> Senhas;"+solta+";0.1;Chrome;Profile 1;") || !strings.Contains(csv, ";com extensões\r\n") {
		t.Errorf("CSV: %d\n%s", r.Code, csv)
	}
	// O resultado repetido não duplica os itens; e o job de outra máquina não grava nos desta.
	qjobs, _ := st.QuestionJobs(ctx, 1)
	for _, j := range qjobs {
		outra := maqs[0].MachineID
		if j.MachineID == outra {
			outra = maqs[1].MachineID
		}
		if err := st.SaveQuestionItems(ctx, j.JobID, outra, []protocol.AnswerItem{{Key: "x", Name: "x"}}); err != nil {
			t.Fatal(err)
		}
		if j.MachineID == maqs[1].MachineID { // o mesmo resultado, de novo
			if err := st.SaveQuestionItems(ctx, j.JobID, j.MachineID, []protocol.AnswerItem{
				{Key: bloq, Name: "Bloqueador Origem", Version: "1.60.0", User: "carla", Source: "Chrome", Where: "Default"},
				{Key: "uBlock0@raymondhill.net", Name: "uBlock Origin", Version: "1.61.2", User: "carla", Source: "Firefox", Where: "abc.default-release"},
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if tot, _ := st.QuestionItemTotals(ctx, 1); tot.Items != 5 || tot.Keys != 3 || tot.Machines != 2 || tot.Users != 3 {
		t.Errorf("totais: %+v", tot)
	}
	// Uma pergunta comum não guarda itens, mesmo que o agente os mande.
	if l := pergunta(url.Values{"sensor": {"processo"}, "arg": {"firefox.exe"}, "alvo": {"todas"}}); l != "/painel/perguntas/2" {
		t.Fatalf("pergunta comum: %s", l)
	}
	rodando, _ := json.Marshal(jobs.QueryAnswer{Value: "rodando"})
	responde(maqs[0], protocol.JobResult{Status: protocol.JobResultOK, Detail: string(rodando), Items: []protocol.AnswerItem{{Key: "k", Name: "intruso"}}})
	if tot, _ := st.QuestionItemTotals(ctx, 2); tot.Items != 0 {
		t.Errorf("pergunta comum guardou itens: %+v", tot)
	}
	if r := pagina(h, "GET", "/painel/perguntas/2/item?k=k", sessaoAdmin, nil); r.Code != http.StatusNotFound {
		t.Errorf("item de pergunta comum: %d", r.Code)
	}
}

// A pergunta das pastas compartilhadas: só vai ao agente que a anuncia (Windows novo); a tela
// junta os compartilhamentos pelo nome, com o tipo e as permissões, e o filtro acha os abertos
// a todos.
func TestPerguntaDasPastasCompartilhadas(t *testing.T) {
	ctx := context.Background()
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "t", time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	maqs := []protocol.EnrollResponse{registra(t, h, tok), registra(t, h, tok), registra(t, h, tok)}
	for i, m := range maqs {
		st.SaveInventory(ctx, m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "h" + m.MachineID, OS: protocol.OSInfo{Hostname: "pc-" + strconv.Itoa(i)}})
	}
	pergunta := func(f url.Values) string {
		t.Helper()
		return local(pagina(h, "POST", "/painel/perguntas", sessaoAdmin, f))
	}
	if b := pagina(h, "GET", "/painel/perguntas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<option value="compartilhamentos"`) ||
		!strings.Contains(b, "sem as administrativas (C$, ADMIN$, IPC$, print$)") {
		t.Error("a pergunta não aparece no formulário")
	}
	// O agente que só conhece as perguntas por usuário não recebe esta.
	for _, m := range maqs {
		caps := []string{protocol.CapabilityJobs, protocol.CapabilityUserQueries}
		if m.MachineID != maqs[2].MachineID {
			caps = append(caps, protocol.CapabilityShareQueries)
		}
		if err := st.SetMachineCapabilities(ctx, m.MachineID, caps); err != nil {
			t.Fatal(err)
		}
	}
	if l := pergunta(url.Values{"sensor": {"compartilhamentos"}, "arg": {""}, "alvo": {"todas"}}); l != "/painel/perguntas/1" {
		t.Fatalf("pergunta: %s", l)
	}
	if q, _, _ := st.Question(ctx, 1); q.Machines != 2 || q.Skipped != 3 || q.Sensor != jobs.SensorShares || q.Arg != "" {
		t.Fatalf("pergunta gravada: %+v", q)
	}
	responde := func(m protocol.EnrollResponse, res protocol.JobResult) {
		t.Helper()
		env, _ := st.DeliverJobs(ctx, m.MachineID, time.Now())
		for _, e := range env {
			j, err := jobs.Verify(pub, e, m.MachineID, time.Now(), 0)
			if err != nil || j.Type != jobs.TypeQuery {
				t.Fatalf("job: %v %+v", err, j)
			}
			res.FinishedAt = time.Now().UTC()
			corpo, _ := json.Marshal(res)
			if r := envia(h, "POST", protocol.JobResultPath+strconv.FormatInt(j.ID, 10)+"/result", m.Credential, corpo); r.Code >= 300 {
				t.Fatalf("resultado: %d %s", r.Code, r.Body)
			}
		}
	}
	aberta, _ := json.Marshal(jobs.QueryAnswer{Value: "com pasta aberta a todos com alteração", Extra: "2 pasta(s) compartilhada(s)"})
	nenhuma, _ := json.Marshal(jobs.QueryAnswer{Value: "nenhuma pasta compartilhada"})
	responde(maqs[0], protocol.JobResult{Status: protocol.JobResultOK, Detail: string(aberta), Items: []protocol.AnswerItem{
		{Key: "publico", Name: "Publico", Source: "visível", Where: `D:\Publico`, Note: "aberto a todos com alteração · Todos: alteração"},
		{Key: "projetos$", Name: "Projetos$", Source: "oculto ($)", Where: `E:\Projetos`, Note: "Administradores: total"},
	}})
	responde(maqs[1], protocol.JobResult{Status: protocol.JobResultOK, Detail: string(nenhuma)})
	b := pagina(h, "GET", "/painel/perguntas/1", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"Pastas compartilhadas <code>todas</code>", "2 nome(s) de compartilhamento diferente(s), em 1 máquina(s)", "<th>Permissões mais comuns</th>",
		">Publico</a>", "<td>oculto ($)</td>", `<span class="nivel-ok">com pasta aberta a todos com alteração</span>`,
		`<span class="nivel-ok">nenhuma pasta compartilhada</span>`, "uma linha por compartilhamento de cada máquina", "As permissões são as do compartilhamento"} {
		if !strings.Contains(b, quer) {
			t.Errorf("tela: faltou %q", quer)
		}
	}
	if b := pagina(h, "GET", "/painel/perguntas/1?q=aberto+a+todos", sessaoAdmin, nil).Body.String(); !strings.Contains(b, ">Publico</a>") || strings.Contains(b, ">Projetos$</a>") {
		t.Error("o filtro dos abertos a todos")
	}
	b = pagina(h, "GET", "/painel/perguntas/1/item?k=publico", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"<h1>Publico</h1>", "<th>Permissões</th>", `<code class="quebra">D:\Publico</code>`, ">pc-0<", "1 máquina(s)"} {
		if !strings.Contains(b, quer) {
			t.Errorf("página do compartilhamento: faltou %q", quer)
		}
	}
	csv := pagina(h, "GET", "/painel/perguntas/1/csv", sessaoAdmin, nil).Body.String()
	if !strings.Contains(csv, "maquina;nome;usuario;compartilhamento;chave;versao;tipo;caminho;permissoes;resposta_da_maquina") ||
		!strings.Contains(csv, `;pc-0;;Publico;publico;;visível;D:\Publico;`) || !strings.Contains(csv, ";nenhuma pasta compartilhada\r\n") {
		t.Errorf("CSV:\n%s", csv)
	}
}

// Investigar uma máquina só: os botões na aba Segurança (do admin, do que o agente responde), e a
// tela do que inicia sozinho.
func TestInvestigarUmaMaquina(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	checkinCom(t, h, cred, posturaWin(nil))
	aba := "/painel/maquinas/" + maqWin + "?aba=seguranca"
	ver := func(u, sessao string) string { return pagina(h, "GET", u, sessao, nil).Body.String() }
	if strings.Contains(ver(aba, sessaoAdmin), "Investigar") {
		t.Error("o agente anterior não responde: sem os botões")
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityAutostartQueries, protocol.CapabilityUserQueries})
	b := ver(aba, sessaoAdmin)
	if !strings.Contains(b, `value="inicializacao"`) || !strings.Contains(b, `value="extensoes"`) || strings.Contains(b, `value="compartilhamentos"`) || !strings.Contains(b, `value="maquina:`+maqWin+`"`) {
		t.Error("só o que o agente responde, para esta máquina")
	}
	if strings.Contains(ver(aba, sessaoTeste), "Investigar") {
		t.Error("a leitura não pergunta")
	}
	pergunta := func(alvo string) string {
		return local(pagina(h, "POST", "/painel/perguntas", sessaoAdmin, url.Values{"sensor": {"inicializacao"}, "arg": {""}, "alvo": {alvo}}))
	}
	for _, alvo := range []string{"maquina:", "maquina:nao-existe", "maquina:../x"} {
		if l := pergunta(alvo); !strings.Contains(l, "erro=alvo") {
			t.Errorf("%s: %s", alvo, l)
		}
	}
	if l := pergunta("maquina:" + maqWin); l != "/painel/perguntas/1" {
		t.Fatal(l)
	}
	l, _ := st.Jobs(ctx, "", 10)
	if len(l) != 1 || l[0].MachineID != maqWin {
		t.Fatalf("só esta máquina: %+v", l)
	}
	ans, _ := json.Marshal(jobs.QueryAnswer{Value: "com item que merece atenção", Extra: "2 item(ns)"})
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: string(ans), FinishedAt: time.Now(), Items: []protocol.AnswerItem{
		{Key: "x", Name: "Atualizador <x>", User: "ana", Source: "Registro (Run)", Where: `powershell.exe -File C:\x.ps1`, Note: "atenção · chama o powershell com um comando"},
		{Key: "~/nuvem.exe", Name: "Nuvem", Source: "Tarefa agendada", Where: `C:\nuvem.exe`}}})
	b = ver("/painel/perguntas/1", sessaoAdmin)
	for _, quer := range []string{"a máquina vm", "O que inicia sozinho", "2 item(ns) diferente(s), em 1 máquina(s)", "Atualizador &lt;x&gt;", "Atenção não é vírus", `<span class="nivel-atencao">com item que merece atenção</span>`, "uma linha por item de cada máquina"} {
		if !strings.Contains(b, quer) {
			t.Errorf("tela sem %q", quer)
		}
	}
	if b := ver("/painel/perguntas/1?q=aten%C3%A7%C3%A3o", sessaoAdmin); !strings.Contains(b, "Atualizador") || strings.Contains(b, ">Nuvem</a>") {
		t.Error("o filtro do que merece atenção")
	}
	if b := ver("/painel/perguntas/1/item?k=x", sessaoAdmin); !strings.Contains(b, `powershell.exe -File C:\x.ps1`) || !strings.Contains(b, "<th>O que roda</th>") {
		t.Error("o item")
	}
	if s := ver("/painel/perguntas/1/csv", sessaoAdmin); !strings.Contains(s, "usuario;item;chave;versao;onde;comando;observacao") {
		t.Errorf("CSV:\n%s", s)
	}
}

// Os certificados digitais do parque: a tela com a validade e a situação, o item, o CSV e o filtro.
func TestPerguntaCertificados(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityCertQueries})
	ver := func(u string) string { return pagina(h, "GET", u, sessaoAdmin, nil).Body.String() }
	if l := local(pagina(h, "POST", "/painel/perguntas", sessaoAdmin, url.Values{"sensor": {"certificados"}, "arg": {""}, "alvo": {"todas"}})); l != "/painel/perguntas/1" {
		t.Fatal(l)
	}
	l, _ := st.Jobs(ctx, "", 10)
	if len(l) != 1 || l[0].MachineID != maqWin {
		t.Fatalf("só quem responde: %+v", l)
	}
	ans, _ := json.Marshal(jobs.QueryAnswer{Value: jobs.CertsExpired, Extra: "2 certificado(s)"})
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: string(ans), FinishedAt: time.Now(), Items: []protocol.AnswerItem{
		{Key: "ana <de> souza", Name: "ANA <DE> SOUZA", User: `EXEMPLO\ana.souza`, Source: "ICP-Brasil", Where: "AC Exemplo", Version: "10/12/2026", Note: "vencido"},
		{Key: "pc", Name: "pc", Source: "do computador", Where: "AC Interna", Version: "10/12/2027", Note: "válido"}}})
	b := ver("/painel/perguntas/1")
	for _, quer := range []string{"Certificados digitais", "2 certificado(s) diferente(s), em 1 máquina(s)", "ANA &lt;DE&gt; SOUZA", "<td>10/12/2026</td>", "uma linha por certificado de cada máquina",
		`<span class="nivel-atencao">com certificado vencido</span>`} {
		if !strings.Contains(b, quer) {
			t.Errorf("tela sem %q", quer)
		}
	}
	if b := ver("/painel/perguntas/1?q=vencido"); !strings.Contains(b, "SOUZA</a>") || strings.Contains(b, ">pc</a>") {
		t.Error("o filtro dos vencidos")
	}
	if b := ver("/painel/perguntas/1/item?k=pc"); !strings.Contains(b, "<th>Emitido por</th>") || !strings.Contains(b, "<td>do computador</td>") {
		t.Error("o item")
	}
	if s := ver("/painel/perguntas/1/csv"); !strings.Contains(s, "certificado;chave;valido_ate;tipo;emitido_por;situacao") {
		t.Errorf("CSV:\n%s", s)
	}
}
