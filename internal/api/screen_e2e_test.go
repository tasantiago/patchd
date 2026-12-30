package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// telaDeTeste: uma tela de 1920x1080 que muda de cor a cada entrada.
type telaDeTeste struct {
	mu       sync.Mutex
	cor      uint8
	entradas []protocol.ScreenInput
}

func (t *telaDeTeste) Capture() (*image.RGBA, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = t.cor, 120, 180, 255
	}
	return img, nil
}

func (t *telaDeTeste) Input(in protocol.ScreenInput) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entradas = append(t.entradas, in)
	t.cor += 60
	return nil
}

func (t *telaDeTeste) lista() []protocol.ScreenInput {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]protocol.ScreenInput(nil), t.entradas...)
}

// leQuadro lê a próxima parte do MJPEG.
func leQuadro(t *testing.T, mr *multipart.Reader) image.Image {
	t.Helper()
	parte, err := mr.NextPart()
	if err != nil {
		t.Fatalf("vídeo: %v", err)
	}
	b, err := io.ReadAll(parte)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("quadro: %v", err)
	}
	return img
}

// De ponta a ponta: o painel de verdade (HTTP), o agente de verdade (o cliente, a sessão e o
// auxiliar por canos) com uma tela falsa. O admin pede, o agente pega o job, pergunta (sim),
// manda a tela; o vídeo chega ao "navegador"; o clique na imagem chega à tela na coordenada
// certa, e a tela nova volta pelo vídeo; Encerrar fecha tudo dos dois lados.
func TestTelaRemotaDePontaAPonta(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela", Check: pass}, {Key: api.DarkKey, Group: "Painel", Label: "Escuro", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.ScreenKey: "1", api.DarkKey: "1"}, "admin")
	pub, priv, _ := jobs.GenerateKey()
	src := &complianceFalso{}
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(params), api.WithJobKey(priv), api.WithBIOSEscrow(guarda))
	srv := httptest.NewServer(h)
	defer srv.Close()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	agora := time.Now().UTC()
	src.fleet = protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: maq.MachineID, Hostname: "pc-sala-103",
		OS: "Windows 11 Pro", State: "em_dia", LastSeenAt: agora, EvaluatedAt: agora}}}
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: agora, Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen, protocol.CapabilityLocalAdmin, protocol.CapabilityLocalAdminOn}})
	envia(h, "POST", "/api/v1/agent/checkin", maq.Credential, corpo)
	// A senha do administrador local, já na guarda: o quadro dela aparece na página da sessão.
	senha := adminpw.Generate()
	env0, _ := adminpw.Seal(guardaPub, maq.MachineID, senha)
	gid, _, _ := st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: maq.MachineID, Escrow: env0, EscrowKeyID: machinebox.KeyID(guardaPub), CreatedAt: agora, CreatedBy: "thyago"})
	if ok, err := st.SettleLocalAdmin(ctx, gid, 0, store.BIOSActive, "", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}

	// A conta de fábrica vem desligada no Windows: o agente a liga quando a senha é vista.
	fora := posturaWin(func(p *protocol.Posture) {
		p.Admins = []protocol.PostureAdmin{{Name: "Administrador", Builtin: true, Disabled: true}}
	})
	if err := st.SavePosture(ctx, store.MachinePosture{MachineID: maq.MachineID, Data: *fora}, nil); err != nil {
		t.Fatal(err)
	}

	// O admin pede.
	r := pagina(h, "POST", "/painel/maquinas/"+maq.MachineID+"/tela", sessaoAdmin,
		url.Values{"motivo": {"chamado 1234, configurar a impressora"}, "modo": {"controlar"}, "minutos": {"15"}, "largura": {"1280"}})
	loc := r.Result().Header.Get("Location")
	if !strings.HasPrefix(loc, "/painel/tela/") {
		t.Fatalf("abrir: %d %s", r.Code, loc)
	}

	// O agente pega o job, confere a assinatura e executa (a pessoa aceita).
	env, _ := st.DeliverJobs(ctx, maq.MachineID, time.Now().UTC())
	j, err := jobs.Verify(pub, env[0], maq.MachineID, time.Now().UTC(), 0)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := jobs.ParseScreenParams(j.Params)
	tela := &telaDeTeste{}
	fim := make(chan string, 1)
	cliente := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	run := &telaremota.Runner{
		Ask: func(_ context.Context, p jobs.ScreenParams) (bool, error) {
			if p.By != "thyago" || !strings.Contains(p.Reason, "impressora") {
				t.Errorf("a pergunta não diz quem nem por quê: %+v", p)
			}
			return true, nil
		},
		Open: func(context.Context, jobs.ScreenParams) (telaremota.Source, error) {
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			go func() { _ = telaremota.ServeHelper(inR, outW, tela); _ = outW.Close() }()
			return telaremota.NewHelperSource(inW, outR, inW.Close), nil
		},
		Post: cliente.Screen, Base: ctx, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), FrameEvery: 20 * time.Millisecond,
		Done: func(m string) { fim <- m },
	}
	if det, err := run.Start(ctx, p); err != nil || !strings.Contains(det, "aceita") {
		t.Fatalf("job: %q %v", det, err)
	}

	// O "navegador": a página ativa e o vídeo.
	pegaPagina := func() string {
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+loc, nil)
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	for i := 0; i < 100 && !strings.Contains(pegaPagina(), `type="image"`); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	vctx, vcancel := context.WithCancel(ctx)
	defer vcancel()
	req, _ := http.NewRequestWithContext(vctx, "GET", srv.URL+loc+"/video", nil)
	req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, mp, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	rd := multipart.NewReader(resp.Body, mp["boundary"])
	img := leQuadro(t, rd)
	if b := img.Bounds(); b.Dx() != 1280 || b.Dy() != 720 {
		t.Fatalf("quadro de %v", b)
	}
	r0, _, _, _ := img.At(10, 10).RGBA()

	// O clique no meio da imagem (640,360) chega à tela em (960,540), e a tela nova volta.
	post := func(path string, f url.Values) int {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+loc+path, strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := post("/clique", url.Values{"t.x": {"640"}, "t.y": {"360"}, "botao": {"esquerdo"}}); c != http.StatusNoContent {
		t.Fatalf("clique: %d", c)
	}
	espera := func(n int) {
		t.Helper()
		for i := 0; i < 300 && len(tela.lista()) < n; i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}
	espera(1)
	if l := tela.lista(); len(l) != 1 || l[0].X != 960 || l[0].Y != 540 || l[0].Button != protocol.ScreenLeft {
		t.Fatalf("clique na tela: %+v", l)
	}
	img = leQuadro(t, rd)
	if r1, _, _, _ := img.At(10, 10).RGBA(); r1 == r0 {
		t.Error("a tela mudou e o vídeo não mostrou")
	}
	if c := post("/texto", url.Values{"texto": {"ação"}}); c != http.StatusNoContent {
		t.Fatalf("texto: %d", c)
	}
	espera(2)
	if l := tela.lista(); len(l) != 2 || l[1].Text != "ação" {
		t.Fatalf("texto na tela: %+v", l)
	}

	// No navegador de verdade (opcional: PATCHD_TELA_NAVEGADOR aponta o script do Playwright).
	if script := os.Getenv("PATCHD_TELA_NAVEGADOR"); script != "" {
		antes := len(tela.lista())
		// O agente que liga a conta: responde pouco depois de o pedido aparecer, para o andamento ser visto.
		go func() {
			for ctx.Err() == nil {
				time.Sleep(100 * time.Millisecond)
				l, _ := st.Jobs(ctx, maq.MachineID, 10)
				for _, j := range l {
					if j.Type != jobs.TypeLocalAdminOn || jobs.Final(j.State) {
						continue
					}
					_, _ = st.DeliverJobs(ctx, maq.MachineID, time.Now().UTC())
					time.Sleep(2 * time.Second)
					res, _ := json.Marshal(protocol.JobResult{Status: protocol.JobResultOK, Detail: "conta Administrador ligada", FinishedAt: time.Now()})
					envia(h, "POST", fmt.Sprintf("/api/v1/agent/jobs/%d/result", j.ID), maq.Credential, res)
				}
			}
		}()
		out, err := exec.CommandContext(ctx, "node", script, srv.URL+loc, sessaoAdmin, senha).CombinedOutput() // #nosec G204 -- teste local, script informado por quem roda
		if err != nil {
			t.Fatalf("navegador: %v\n%s", err, out)
		}
		espera(antes + 4)
		l := tela.lista()[antes:]
		// O script clica em (100,50) com o botão direito, aperta Enter e digita "olá".
		// Depois, exibe a senha do administrador e manda digitá-la.
		if len(l) < 4 || l[3].Text != senha {
			t.Fatalf("a senha, pelo navegador: %d entradas\n%s", len(l), out)
		}
		if l[0].X != 150 || l[0].Y != 75 || l[0].Button != protocol.ScreenRight || l[1].Key != "enter" || l[2].Text != "olá" {
			t.Fatalf("pelo navegador: %+v\n%s", l, out)
		}
		t.Logf("navegador: %s", bytes.TrimSpace(out))
	}

	// Encerrar: o agente para, o vídeo acaba.
	if c := post("/encerrar", url.Values{}); c != http.StatusSeeOther && c != http.StatusOK {
		t.Fatalf("encerrar: %d", c)
	}
	select {
	case m := <-fim:
		if !strings.Contains(m, "encerrada pelo servidor") {
			t.Fatalf("fim no agente: %s", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o agente não parou")
	}
	// O vídeo termina, e o último quadro vem escurecido (quem olha vê que acabou). Antes dele podem vir os que ficaram na fila.
	var ultimo image.Image
	for n := 0; ; n++ {
		parte, err := rd.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || n > 100 {
			t.Fatalf("o vídeo não terminou: %v, depois de %d quadros", err, n)
		}
		if ultimo, err = jpeg.Decode(parte); err != nil {
			t.Fatalf("quadro: %v", err)
		}
	}
	if ultimo == nil {
		t.Fatal("o vídeo terminou sem o quadro do fim")
	}
	if r2, _, _, _ := ultimo.At(10, 10).RGBA(); r2 >= 0x6000 || ultimo.Bounds().Dx() != 1280 {
		t.Errorf("o último quadro não veio escurecido: %x %v", r2, ultimo.Bounds())
	}
	if b := pegaPagina(); !strings.Contains(b, "encerrada (pelo admin)") {
		t.Error("a página não mostra o fim")
	}
}
