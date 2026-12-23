package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
)

func quadroJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 50}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// enviaTela: o envio do agente (estado, quadro opcional).
// quadroCinza: uma imagem de uma cor só, enorme e com poucos bytes.
func quadroCinza(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 1}); err != nil {
		t.Fatal(err)
	}
	if b.Len() > protocol.MaxScreenFrame {
		t.Fatalf("o quadro de prova tem %d bytes: o limite de bytes já o recusaria", b.Len())
	}
	return b.Bytes()
}

func enviaTela(t *testing.T, h http.Handler, cred, sessao, estado string, quadro []byte, cab ...string) (int, protocol.ScreenReply) {
	t.Helper()
	req := httptest.NewRequest("POST", protocol.ScreenPath+sessao, bytes.NewReader(quadro))
	req.Header.Set("Authorization", "Bearer "+cred)
	req.Header.Set(protocol.ScreenHeaderState, estado)
	if quadro != nil {
		req.Header.Set("Content-Type", "image/jpeg")
	}
	for i := 0; i+1 < len(cab); i += 2 {
		req.Header.Set(cab[i], cab[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var rep protocol.ScreenReply
	_ = json.Unmarshal(rec.Body.Bytes(), &rep)
	return rec.Code, rep
}

// A Tela remota: desligada não aparece; ligada, o admin pede com motivo, a auditoria grava
// antes, o job sai assinado, o agente manda o quadro (JPEG conferido), o vídeo chega ao
// navegador como MJPEG, o clique vira coordenada da tela e o fim vai para a auditoria com as
// contagens, sem o texto digitado.
func TestTelaRemota(t *testing.T) {
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	pub, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	h, st, logs := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv))
	agora := time.Now().UTC()
	const outroAdmin = panel.SessionPrefix + "sessao-de-outro-admin"
	if err := st.CreatePanelSession(ctx, identity.Hash(outroAdmin), panel.Session{Username: "EXEMPLO\\bia", Role: panel.RoleAdmin,
		Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 2)
	maq := registra(t, h, tok)
	outra := registra(t, h, tok)
	id := maq.MachineID
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: id, Hostname: "pc-sala-101",
		OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	checkin := func(caps []string) {
		t.Helper()
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Capabilities: caps})
		if r := envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo); r.Code != http.StatusOK {
			t.Fatalf("check-in: %d %s", r.Code, r.Body)
		}
	}
	resumo := func(sessao string) string { return pagina(h, "GET", "/painel/maquinas/"+id, sessao, nil).Body.String() }
	abrir := func(sessao string, f url.Values) *http.Response {
		t.Helper()
		return pagina(h, "POST", "/painel/maquinas/"+id+"/tela", sessao, f).Result()
	}
	valido := url.Values{"motivo": {"chamado 1234, erro ao abrir o sistema"}, "modo": {"controlar"}, "minutos": {"30"}, "largura": {"1280"}}

	// Desligada: sem cartão, e o pedido volta.
	if strings.Contains(resumo(sessaoAdmin), `id="tela-remota"`) {
		t.Error("cartão com a tela desligada")
	}
	if l := abrir(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "tela-erro=desligada") {
		t.Errorf("desligada: %s", l)
	}
	if _, err := params.Apply(ctx, map[string]string{api.ScreenKey: "1"}, "admin"); err != nil {
		t.Fatal(err)
	}
	// Agente anterior: o cartão pede para atualizar; leitura não vê o cartão.
	checkin(nil)
	if b := resumo(sessaoAdmin); !strings.Contains(b, `id="tela-remota"`) || !strings.Contains(b, "atualize o agente") {
		t.Error("agente anterior: sem o aviso")
	}
	if strings.Contains(resumo(sessaoTeste), `id="tela-remota"`) {
		t.Error("leitura vê a tela remota")
	}
	if l := abrir(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "tela-erro=agente") {
		t.Errorf("agente anterior: %s", l)
	}
	checkin([]string{protocol.CapabilityJobs, protocol.CapabilityScreen})
	if b := resumo(sessaoAdmin); !strings.Contains(b, "Pedir para ver a tela") || !strings.Contains(b, `<option value="1280" selected>`) {
		t.Error("sem o formulário")
	}
	for codigo, f := range map[string]url.Values{
		"motivo": {"motivo": {"curto"}, "modo": {"ver"}, "minutos": {"30"}, "largura": {"1280"}},
		"opcoes": {"motivo": valido["motivo"], "modo": {"gravar"}, "minutos": {"30"}, "largura": {"1280"}},
	} {
		if l := abrir(sessaoAdmin, f).Header.Get("Location"); !strings.Contains(l, "tela-erro="+codigo) {
			t.Errorf("%s: %s", codigo, l)
		}
	}
	for _, f := range []url.Values{{"motivo": valido["motivo"], "modo": {"ver"}, "minutos": {"45"}, "largura": {"1280"}},
		{"motivo": valido["motivo"], "modo": {"ver"}, "minutos": {"30"}, "largura": {"777"}}} {
		if l := abrir(sessaoAdmin, f).Header.Get("Location"); !strings.Contains(l, "tela-erro=opcoes") {
			t.Errorf("opções: %s", l)
		}
	}
	if r := abrir(sessaoTeste, valido); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura abriu: %d", r.StatusCode)
	}

	// Aberta: auditoria, job assinado e a página esperando a máquina (recarregando).
	r := abrir(sessaoAdmin, valido)
	loc := r.Header.Get("Location")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/painel/tela/") || len(loc) != len("/painel/tela/")+32 {
		t.Fatalf("abrir: %d %s\n%s", r.StatusCode, loc, logs)
	}
	sessao := strings.TrimPrefix(loc, "/painel/tela/")
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "tela.abrir"})
	if len(ev) != 1 || ev[0].Target != id || !strings.Contains(ev[0].Detail, "ver e controlar, 30 min; motivo: chamado 1234") {
		t.Fatalf("auditoria: %+v", ev)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("jobs: %d", len(env))
	}
	j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
	if err != nil || j.Type != jobs.TypeScreen {
		t.Fatalf("job: %+v %v", j, err)
	}
	p, err := jobs.ParseScreenParams(j.Params)
	if err != nil || p.Session != sessao || p.Mode != jobs.ScreenControl || p.By != "thyago" || p.Width != 1280 || p.CheckWindow(time.Now()) != nil {
		t.Fatalf("parâmetros: %+v %v", p, err)
	}
	b := pagina(h, "GET", loc, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Esperando a máquina") || !strings.Contains(b, `http-equiv="refresh" content="2"`) {
		t.Error("página esperando")
	}
	// Uma por máquina; outro admin não vê a sessão nem o vídeo.
	if l := abrir(sessaoAdmin, valido).Header.Get("Location"); !strings.Contains(l, "/painel/tela/"+sessao) && !strings.Contains(l, "tela-erro=ocupada") {
		t.Errorf("segunda: %s", l)
	}
	if b := resumo(outroAdmin); !strings.Contains(b, "Em uso agora por thyago") {
		t.Error("outro admin não vê que está em uso")
	}
	for _, path := range []string{loc, loc + "/video"} {
		if c := pagina(h, "GET", path, outroAdmin, nil).Code; c != http.StatusNotFound {
			t.Errorf("outro admin em %s: %d", path, c)
		}
	}
	if c := pagina(h, "POST", loc+"/clique", outroAdmin, url.Values{"t.x": {"1"}, "t.y": {"1"}}).Code; c != http.StatusNotFound {
		t.Errorf("outro admin clicou: %d", c)
	}
	// Nem tecla, texto, rolagem ou encerrar: tudo passa pela conferência do dono da sessão.
	for _, c := range []struct {
		acao string
		form url.Values
	}{{"/tecla", url.Values{"tecla": {"enter"}}}, {"/texto", url.Values{"texto": {"olá"}}}, {"/rolar", url.Values{"rolar": {"1"}}}, {"/encerrar", url.Values{}}} {
		if code := pagina(h, "POST", loc+c.acao, outroAdmin, c.form).Code; code != http.StatusNotFound {
			t.Errorf("outro admin em %s: %d", c.acao, code)
		}
	}

	// O agente: outra máquina não fala pela sessão; quadro sem JPEG ou com tamanho errado é recusado.
	if c, _ := enviaTela(t, h, outra.Credential, sessao, protocol.ScreenStateActive, nil); c != http.StatusNotFound {
		t.Errorf("outra máquina: %d", c)
	}
	if c, _ := enviaTela(t, h, maq.Credential, sessao, "talvez", nil); c != http.StatusBadRequest {
		t.Errorf("estado inválido: %d", c)
	}
	q := quadroJPEG(t, 128, 72)
	tam := []string{protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "128x72"}
	if c, _ := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, []byte("<html>não é jpeg</html>"), tam...); c != http.StatusBadRequest {
		t.Errorf("quadro que não é JPEG: %d", c)
	}
	if c, _ := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, q, protocol.ScreenHeaderSize, "1920x1080",
		protocol.ScreenHeaderFrame, "640x360"); c != http.StatusBadRequest {
		t.Errorf("quadro com tamanho errado: %d", c)
	}
	// Poucos bytes, muitos pontos: aberto no fim da sessão, ocuparia centenas de megabytes no servidor.
	if c, _ := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, quadroCinza(t, 8192, 4096), protocol.ScreenHeaderSize, "16384x8192",
		protocol.ScreenHeaderFrame, "8192x4096"); c != http.StatusBadRequest {
		t.Errorf("quadro gigante de uma cor só: %d", c)
	}
	if c, rep := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, q, tam...); c != http.StatusOK || rep.End {
		t.Fatalf("quadro: %d %+v", c, rep)
	}
	b = pagina(h, "GET", loc, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{`type="image" name="t" src="/painel/tela/` + sessao + `/video"`, `>Ctrl&#43;C<`, "Encerrar", "aceita às"} {
		if !strings.Contains(b, quer) {
			t.Errorf("página ativa: faltou %q", quer)
		}
	}
	if strings.Contains(b, "http-equiv") || strings.Contains(b, "<script") {
		t.Error("página ativa recarrega ou tem script")
	}

	// O vídeo: MJPEG pelo servidor de verdade, com o quadro que o agente mandou.
	srv := httptest.NewServer(h)
	defer srv.Close()
	vctx, vcancel := context.WithCancel(ctx)
	req, _ := http.NewRequestWithContext(vctx, "GET", srv.URL+loc+"/video", nil)
	req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	mt, mp, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/x-mixed-replace" || !strings.HasPrefix(mp["boundary"], "quadro") || len(mp["boundary"]) != len("quadro")+32 ||
		resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("vídeo: %s %s", resp.Header.Get("Content-Type"), resp.Header.Get("Content-Encoding"))
	}
	parte, err := multipart.NewReader(resp.Body, mp["boundary"]).NextPart()
	if err != nil || parte.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("parte do vídeo: %v", err)
	}
	if veio, err := io.ReadAll(parte); err != nil || !bytes.Equal(veio, q) {
		t.Fatalf("o quadro não chegou igual: %v", err)
	}
	vcancel()
	resp.Body.Close()

	// Clique (coordenada do quadro 128x72 → tela 1920x1080), tecla, texto, rolagem: 204.
	clique := pagina(h, "POST", loc+"/clique", sessaoAdmin, url.Values{"t.x": {"64"}, "t.y": {"36"}, "botao": {"direito"}})
	if clique.Code != http.StatusNoContent {
		t.Fatalf("clique: %d %s", clique.Code, clique.Body)
	}
	for path, f := range map[string]url.Values{"/tecla": {"tecla": {"enter"}}, "/texto": {"texto": {"Senha#Secreta1"}}, "/rolar": {"rolar": {"-3"}}} {
		if c := pagina(h, "POST", loc+path, sessaoAdmin, f).Code; c != http.StatusNoContent {
			t.Errorf("%s: %d", path, c)
		}
	}
	if c := pagina(h, "POST", loc+"/tecla", sessaoAdmin, url.Values{"tecla": {"ctrl+alt+del"}}).Code; c != http.StatusBadRequest {
		t.Errorf("tecla fora da lista: %d", c)
	}
	_, rep := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, nil)
	if len(rep.Inputs) != 4 || rep.Inputs[0].X != 960 || rep.Inputs[0].Y != 540 || rep.Inputs[0].Button != protocol.ScreenRight {
		t.Fatalf("entradas para o agente: %+v", rep)
	}

	// Encerrar: o agente recebe o fim; a auditoria tem as contagens e não tem o texto.
	if r := pagina(h, "POST", loc+"/encerrar", sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther {
		t.Fatalf("encerrar: %d", r.Code)
	}
	if _, rep := enviaTela(t, h, maq.Credential, sessao, protocol.ScreenStateActive, nil); !rep.End {
		t.Fatalf("o agente não soube do fim: %+v", rep)
	}
	ev, _ = st.AuditEvents(ctx, store.AuditFilter{Action: "tela.encerrar"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "1 clique(s), 1 tecla(s), 14 caractere(s) digitado(s), 1 rolagem(ns)") ||
		!strings.Contains(ev[0].Detail, "pelo admin") || ev[0].Username != "thyago" {
		t.Fatalf("auditoria do fim: %+v", ev)
	}
	todos, _ := st.AuditEvents(ctx, store.AuditFilter{})
	for _, e := range todos {
		if strings.Contains(e.Detail, "Senha#Secreta1") {
			t.Fatalf("o texto digitado foi para a auditoria: %+v", e)
		}
	}
	if b := pagina(h, "GET", loc, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "encerrada (pelo admin)") {
		t.Error("página do fim")
	}
	// Depois do fim, o clique leva à página (e não conta).
	if r := pagina(h, "POST", loc+"/clique", sessaoAdmin, url.Values{"t.x": {"1"}, "t.y": {"1"}}); r.Code != http.StatusSeeOther {
		t.Errorf("clique depois do fim: %d", r.Code)
	}
}

// Só ver: a página não tem o formulário do clique, e o clique é recusado; a pessoa recusou:
// a página diz.
func TestTelaRemotaSoVerERecusada(t *testing.T) {
	ctx := context.Background()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.ScreenKey: "1"}, "admin")
	_, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	agora := time.Now().UTC()
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: maq.MachineID, Hostname: "pc-sala-102",
		OS: "Windows 10 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen}})
	envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo)
	abrir := func() string {
		r := pagina(h, "POST", "/painel/maquinas/"+maq.MachineID+"/tela", sessaoAdmin,
			url.Values{"motivo": {"conferir a mensagem de erro"}, "modo": {"ver"}, "minutos": {"15"}, "largura": {"0"}})
		return strings.TrimPrefix(r.Result().Header.Get("Location"), "/painel/tela/")
	}
	s := abrir()
	q := quadroJPEG(t, 64, 36)
	enviaTela(t, h, maq.Credential, s, protocol.ScreenStateActive, q, protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "64x36")
	b := pagina(h, "GET", "/painel/tela/"+s, sessaoAdmin, nil).Body.String()
	if strings.Contains(b, `type="image"`) || !strings.Contains(b, `<img class="tela-img" src="/painel/tela/`+s+`/video"`) {
		t.Error("só ver com o formulário do clique")
	}
	if r := pagina(h, "POST", "/painel/tela/"+s+"/clique", sessaoAdmin, url.Values{"t.x": {"1"}, "t.y": {"1"}}); r.Code != http.StatusSeeOther {
		t.Errorf("clique no só ver: %d", r.Code)
	}
	pagina(h, "POST", "/painel/tela/"+s+"/encerrar", sessaoAdmin, url.Values{})

	s = abrir()
	enviaTela(t, h, maq.Credential, s, protocol.ScreenStateRefused, nil, protocol.ScreenHeaderDetail, "quem está na máquina disse não\x07")
	b = pagina(h, "GET", "/painel/tela/"+s, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "recusada (por quem está na máquina): quem está na máquina disse não") {
		t.Errorf("recusada: %s", b[strings.Index(b, "<main"):])
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "tela.encerrar"})
	if len(ev) != 2 || !strings.Contains(ev[0].Detail+ev[1].Detail, "recusada (por quem está na máquina)") {
		t.Fatalf("auditoria: %+v", ev)
	}
}
