package telaremota

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// telaFalsa: uma tela de 1920x1080 que muda quando recebe um clique.
type telaFalsa struct {
	mu       sync.Mutex
	cor      uint8
	entradas []protocol.ScreenInput
	fim      bool // a pessoa clicou em Encerrar
	falha    error
	demora   time.Duration // de cada entrada
}

func (t *telaFalsa) Capture() (*image.RGBA, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fim {
		return nil, ErrEndedByUser
	}
	if t.falha != nil {
		return nil, t.falha
	}
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = t.cor, 100, 200, 255
	}
	return img, nil
}

func (t *telaFalsa) Input(in protocol.ScreenInput) error {
	time.Sleep(t.demora)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entradas = append(t.entradas, in)
	t.cor += 40
	return nil
}

func (t *telaFalsa) lista() []protocol.ScreenInput {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]protocol.ScreenInput(nil), t.entradas...)
}

func TestReducaoECores(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for x := range 4 { // colunas 0,1 pretas; 2,3 brancas
		for y := range 2 {
			c := uint8(0)
			if x >= 2 {
				c = 255
			}
			src.Set(x, y, color.RGBA{c, c, c, 255})
		}
	}
	d := Scale(src, 2)
	if d.Bounds().Dx() != 2 || d.Bounds().Dy() != 1 || d.RGBAAt(0, 0).R != 0 || d.RGBAAt(1, 0).R != 255 {
		t.Fatalf("redução: %v %v %v", d.Bounds(), d.RGBAAt(0, 0), d.RGBAAt(1, 0))
	}
	if Scale(src, 4) != src || Scale(src, 9) != src {
		t.Error("ampliou ou copiou à toa")
	}
	// 1920 → 1280: proporção mantida.
	if d := Scale(image.NewRGBA(image.Rect(0, 0, 1920, 1080)), 1280); d.Bounds().Dx() != 1280 || d.Bounds().Dy() != 720 {
		t.Fatalf("1280: %v", d.Bounds())
	}
	img := FromBGRA([]byte{10, 20, 30, 0, 1, 2, 3, 0}, 2, 1)
	if c := img.RGBAAt(0, 0); c != (color.RGBA{30, 20, 10, 255}) {
		t.Fatalf("BGRA: %v", c)
	}
	if c := img.RGBAAt(1, 0); c != (color.RGBA{3, 2, 1, 255}) {
		t.Fatalf("BGRA: %v", c)
	}
	// Curto (o Windows entregou menos): não estoura.
	_ = FromBGRA([]byte{1, 2}, 2, 2)
}

// Uma tela "difícil" (ruído, como uma foto) sai com menos qualidade para caber no limite.
func TestCodificadorReduzAQualidadeDoQuadroGrande(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	x := uint32(2463534242)
	for i := range img.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		img.Pix[i] = uint8(x) // #nosec G115 -- ruído de teste
	}
	f, _, err := NewEncoder().Encode(img, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Ruído puro não cabe nem na menor qualidade: sai na menor, e não na primeira.
	var q60 bytes.Buffer
	_ = jpeg.Encode(&q60, img, &jpeg.Options{Quality: Quality})
	if len(f.JPEG) >= q60.Len() {
		t.Fatalf("o quadro grande não ficou menor: %d (na qualidade %d: %d)", len(f.JPEG), Quality, q60.Len())
	}
	if len(f.JPEG) > protocol.MaxScreenFrame {
		t.Fatalf("o quadro passou do limite do servidor: %d", len(f.JPEG))
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.JPEG)); err != nil || cfg.Width != f.W || cfg.Height != f.H {
		t.Fatalf("tamanho informado e o do JPEG: %+v %dx%d", cfg, f.W, f.H)
	}
	// Uma tela comum fica na qualidade normal.
	lisa := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	g, _, _ := NewEncoder().Encode(lisa, 0)
	var normal bytes.Buffer
	_ = jpeg.Encode(&normal, lisa, &jpeg.Options{Quality: Quality})
	if len(g.JPEG) != normal.Len() {
		t.Fatalf("a tela comum perdeu qualidade: %d e %d", len(g.JPEG), normal.Len())
	}
}

func TestCodificadorSoMandaOQueMudou(t *testing.T) {
	tela := &telaFalsa{}
	enc := NewEncoder()
	img, _ := tela.Capture()
	f, mudou, err := enc.Encode(img, 1280)
	if err != nil || !mudou || f.W != 1280 || f.H != 720 || f.ScreenW != 1920 || f.ScreenH != 1080 {
		t.Fatalf("primeiro: %+v %v %v", f, mudou, err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.JPEG))
	if err != nil || cfg.Width != 1280 || cfg.Height != 720 {
		t.Fatalf("JPEG: %+v %v", cfg, err)
	}
	if _, mudou, _ := enc.Encode(img, 1280); mudou {
		t.Error("a mesma tela saiu de novo")
	}
	if f, mudou, _ := enc.Encode(img, 1024); !mudou || f.W != 1024 {
		t.Error("outra largura não saiu")
	}
	img.Pix[0]++
	if _, mudou, _ := enc.Encode(img, 1024); !mudou {
		t.Error("a tela mudou e não saiu")
	}
	enc.Reset()
	if _, mudou, _ := enc.Encode(img, 1024); !mudou {
		t.Error("depois do Reset não saiu")
	}
	if f, _, _ := NewEncoder().Encode(img, 0); f.W != 1920 {
		t.Errorf("a da tela: %d", f.W)
	}
	if f, _, _ := NewEncoder().Encode(image.NewRGBA(image.Rect(0, 0, 3840, 2160)), 0); f.W != MaxWidth || f.H != 1080 {
		t.Errorf("4K: %dx%d", f.W, f.H)
	}
}

// auxiliar: o ServeHelper de um lado dos canos e o HelperSource do outro.
func auxiliar(t *testing.T, dev Device) (*HelperSource, chan error) {
	t.Helper()
	inR, inW := io.Pipe()   // agente → auxiliar
	outR, outW := io.Pipe() // auxiliar → agente
	done := make(chan error, 1)
	go func() {
		err := ServeHelper(inR, outW, dev)
		_ = outW.Close()
		done <- err
	}()
	return NewHelperSource(inW, outR, func() error { return inW.Close() }), done
}

func TestAuxiliarPorStdio(t *testing.T) {
	ctx := context.Background()
	tela := &telaFalsa{}
	h, done := auxiliar(t, tela)
	f, err := h.Frame(ctx, 1280)
	if err != nil || !f.Changed || f.W != 1280 || f.ScreenW != 1920 || len(f.JPEG) == 0 {
		t.Fatalf("quadro: %+v %v", f.Encoded.W, err)
	}
	if f, err := h.Frame(ctx, 1280); err != nil || f.Changed || f.ScreenW != 1920 || f.ScreenH != 1080 {
		t.Fatalf("igual: %+v %v", f, err)
	}
	clique := protocol.ScreenInput{Kind: protocol.ScreenClick, X: 100, Y: 200, Button: protocol.ScreenLeft}
	if err := h.Input(ctx, clique); err != nil {
		t.Fatal(err)
	}
	if err := h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenKey, Key: "rm -rf"}); err == nil {
		t.Error("o auxiliar aceitou tecla fora da lista")
	}
	if l := tela.lista(); len(l) != 1 || l[0] != clique {
		t.Fatalf("entradas: %+v", l)
	}
	if f, _ := h.Frame(ctx, 1280); !f.Changed {
		t.Error("depois do clique a tela mudou e o quadro não veio")
	}
	tela.mu.Lock()
	tela.falha = errors.New("tela bloqueada")
	tela.mu.Unlock()
	if _, err := h.Frame(ctx, 1280); err == nil || err.Error() != "tela bloqueada" {
		t.Fatalf("falha: %v", err)
	}
	tela.mu.Lock()
	tela.falha, tela.fim = nil, true
	tela.mu.Unlock()
	if _, err := h.Frame(ctx, 1280); !errors.Is(err, ErrEndedByUser) {
		t.Fatalf("a pessoa encerrou: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("o auxiliar terminou com erro: %v", err)
	}
	if _, err := h.Frame(ctx, 1280); !errors.Is(err, ErrEndedByUser) {
		t.Fatalf("depois do fim: %v", err)
	}
	_ = h.Close()
}

func TestAuxiliarRecusaMensagemGrande(t *testing.T) {
	var b bytes.Buffer
	b.Write([]byte{'c', 0xff, 0xff, 0xff, 0xff})
	if err := ServeHelper(&b, io.Discard, &telaFalsa{}); err == nil || !strings.Contains(err.Error(), "limite") {
		t.Fatalf("mensagem gigante: %v", err)
	}
	b.Reset()
	b.Write([]byte{'z', 0, 0, 0, 0})
	if err := ServeHelper(&b, io.Discard, &telaFalsa{}); err == nil {
		t.Fatal("mensagem desconhecida aceita")
	}
}

// servidorFalso: guarda os envios e devolve as entradas da fila.
type servidorFalso struct {
	mu      sync.Mutex
	envios  []Upload
	fila    []protocol.ScreenInput
	fim     bool
	sumiu   bool
	recusa  int // quantos avisos de fim ainda recusa
	quadros int
}

func (s *servidorFalso) post(_ context.Context, _ string, up Upload) (protocol.ScreenReply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sumiu {
		return protocol.ScreenReply{}, ErrSessionGone
	}
	if up.State == protocol.ScreenStateEnded && s.recusa > 0 {
		s.recusa--
		return protocol.ScreenReply{}, errors.New("o servidor recusou o envio: 429")
	}
	s.envios = append(s.envios, up)
	if up.JPEG != nil {
		s.quadros++
	}
	r := protocol.ScreenReply{Inputs: s.fila, End: s.fim}
	s.fila = nil
	return r, nil
}

// primeiroDetalhe: o que o servidor soube no primeiro envio com a tela aberta.
func (s *servidorFalso) primeiroDetalhe() *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.envios {
		if e.State == protocol.ScreenStateActive {
			return &e.Detail
		}
	}
	return nil
}

func (s *servidorFalso) encerra() { s.mu.Lock(); s.fim = true; s.mu.Unlock() }

func (s *servidorFalso) estados() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.envios {
		out = append(out, e.State)
	}
	return out
}

func parametros(modo string) jobs.ScreenParams {
	return jobs.ScreenParams{Session: strings.Repeat("ab", 16), Mode: modo, Until: time.Now().Add(time.Minute), By: "EXEMPLO\\ana.souza",
		Reason: "chamado 1234", Width: 1280}
}

func novoRunner(t *testing.T, tela *telaFalsa, srv *servidorFalso, aceita bool) (*Runner, chan string) {
	done := make(chan string, 1)
	return &Runner{
		Ask: func(context.Context, jobs.ScreenParams) (bool, error) { return aceita, nil },
		Open: func(context.Context, jobs.ScreenParams) (Source, error) {
			h, _ := auxiliar(t, tela)
			return h, nil
		},
		Post: srv.post, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), FrameEvery: 5 * time.Millisecond,
		Done: func(r string) { done <- r },
	}, done
}

func espera(t *testing.T, cond func() bool) {
	t.Helper()
	for range 300 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("tempo esgotado")
}

func TestSessaoNoAgente(t *testing.T) {
	ctx := context.Background()
	tela, srv := &telaFalsa{}, &servidorFalso{}
	r, done := novoRunner(t, tela, srv, true)
	det, err := r.Start(ctx, parametros(jobs.ScreenControl))
	if err != nil || !strings.Contains(det, "aceita") {
		t.Fatalf("%q %v", det, err)
	}
	// Uma de cada vez.
	if _, err := r.Start(ctx, parametros(jobs.ScreenControl)); !errors.Is(err, jobs.ErrRefused) {
		t.Fatalf("segunda sessão: %v", err)
	}
	espera(t, func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.quadros >= 1 })
	srv.mu.Lock()
	primeiro := srv.envios[0]
	srv.fila = []protocol.ScreenInput{{Kind: protocol.ScreenClick, X: 5, Y: 6, Button: protocol.ScreenDouble}, {Kind: protocol.ScreenKey, Key: "fora"}}
	srv.mu.Unlock()
	if primeiro.State != protocol.ScreenStateActive || primeiro.W != 1280 || primeiro.ScreenW != 1920 {
		t.Fatalf("primeiro envio: %+v", primeiro)
	}
	// O clique chega à tela (a tecla fora da lista, não); a tela muda e sai um quadro novo.
	espera(t, func() bool { return len(tela.lista()) == 1 })
	espera(t, func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.quadros >= 2 })
	// Só um quadro por mudança: com a tela parada, os envios vão sem quadro.
	srv.mu.Lock()
	q := srv.quadros
	srv.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	srv.mu.Lock()
	if srv.quadros != q {
		t.Errorf("tela parada mandou %d quadros", srv.quadros-q)
	}
	srv.fim = true
	srv.mu.Unlock()
	select {
	case motivo := <-done:
		if !strings.Contains(motivo, "encerrada pelo servidor") {
			t.Fatalf("fim: %s", motivo)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a sessão não acabou com o fim do servidor")
	}
	// Livre para outra.
	srv.mu.Lock()
	srv.fim = false
	srv.mu.Unlock()
	if _, err := r.Start(ctx, parametros(jobs.ScreenView)); err != nil {
		t.Fatalf("depois do fim: %v", err)
	}
	srv.mu.Lock()
	srv.sumiu = true
	srv.mu.Unlock()
	if motivo := <-done; !strings.Contains(motivo, "o servidor encerrou") {
		t.Fatalf("sumiu: %s", motivo)
	}
}

// A exceção das TVs e dos painéis (docs/excecoes.md): sem a pergunta só com a conta autorizada na tela; com outra, sem ninguém ou sem exceção, pergunta.
func TestSessaoSemPergunta(t *testing.T) {
	for nome, c := range map[string]struct {
		autorizada, naTela string
		err                error
		pergunta           bool
	}{
		"a conta autorizada":   {`EXEMPLO\painel`, `exemplo\Painel`, nil, false},
		"outra conta":          {`EXEMPLO\painel`, `EXEMPLO\ana.souza`, nil, true},
		"nome parecido":        {`EXEMPLO\painel`, `EXEMPLO\painel2`, nil, true},
		"ninguém na tela":      {`EXEMPLO\painel`, "", errors.New("ninguém"), true},
		"sem exceção":          {"", `EXEMPLO\painel`, nil, true},
		"sem exceção, sem uso": {"", "", nil, true},
	} {
		srv, perguntou := &servidorFalso{}, false
		r, done := novoRunner(t, &telaFalsa{}, srv, true)
		r.Ask = func(context.Context, jobs.ScreenParams) (bool, error) { perguntou = true; return true, nil }
		r.User = func() (string, error) { return c.naTela, c.err }
		p := parametros(jobs.ScreenView)
		p.NoAsk = c.autorizada
		como, err := r.Start(context.Background(), p)
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if perguntou != c.pergunta || strings.Contains(como, "sem perguntar") == c.pergunta {
			t.Errorf("%s: perguntou=%v, %q", nome, perguntou, como)
		}
		espera(t, func() bool { return srv.primeiroDetalhe() != nil })
		if quer := protocol.ScreenUnasked + c.naTela; !c.pergunta && *srv.primeiroDetalhe() != quer || c.pergunta && *srv.primeiroDetalhe() != "" {
			t.Errorf("%s: o servidor soube %q", nome, *srv.primeiroDetalhe())
		}
		srv.encerra()
		<-done
	}
}

func TestSessaoSoVerNaoAplicaEntrada(t *testing.T) {
	tela, srv := &telaFalsa{}, &servidorFalso{fila: []protocol.ScreenInput{{Kind: protocol.ScreenClick, X: 1, Y: 1, Button: protocol.ScreenLeft}}}
	r, done := novoRunner(t, tela, srv, true)
	if _, err := r.Start(context.Background(), parametros(jobs.ScreenView)); err != nil {
		t.Fatal(err)
	}
	espera(t, func() bool { return len(srv.estados()) >= 3 })
	if l := tela.lista(); len(l) != 0 {
		t.Fatalf("só ver aplicou: %+v", l)
	}
	tela.mu.Lock()
	tela.fim = true // a pessoa encerra
	tela.mu.Unlock()
	if motivo := <-done; !strings.Contains(motivo, "quem está na máquina encerrou") {
		t.Fatalf("fim: %s", motivo)
	}
	if e := srv.estados(); e[len(e)-1] != protocol.ScreenStateEnded {
		t.Fatalf("o servidor não soube: %v", e)
	}
}

// Um texto longo numa tela lenta: chega inteiro e na ordem, antes do que veio depois dele, e o servidor continua recebendo quadros enquanto isso.
func TestTextoLongoVaiEmPedacos(t *testing.T) {
	defer func(d time.Duration) { inputTurn = d }(inputTurn)
	inputTurn = time.Millisecond // um quadro depois de cada pedaço
	texto := strings.Repeat("Ação à distância 😀. ", 9)
	tela, srv := &telaFalsa{demora: 5 * time.Millisecond}, &servidorFalso{fila: []protocol.ScreenInput{{Kind: protocol.ScreenText, Text: texto}, {Kind: protocol.ScreenKey, Key: "enter"}}}
	r, done := novoRunner(t, tela, srv, true)
	if _, err := r.Start(t.Context(), parametros(jobs.ScreenControl)); err != nil {
		t.Fatal(err)
	}
	chegou := func() bool { l := tela.lista(); return len(l) > 0 && l[len(l)-1].Kind == protocol.ScreenKey }
	for fim := time.Now().Add(time.Minute); !chegou() && time.Now().Before(fim); { // num Mac lento, cada quadro leva meio segundo
		time.Sleep(10 * time.Millisecond)
	}
	lido := ""
	for _, in := range tela.lista() {
		lido += in.Text
		if n := len([]rune(in.Text)); n > inputPiece {
			t.Errorf("um pedaço de %d letras", n)
		}
	}
	srv.mu.Lock()
	quadros := srv.quadros
	srv.fim = true
	srv.mu.Unlock()
	if lido != texto || quadros < 3 {
		t.Errorf("%d quadros durante a digitação; chegou %q", quadros, lido)
	}
	<-done
	curto := protocol.ScreenInput{Kind: protocol.ScreenText, Text: strings.Repeat("ã", inputPiece)}
	if l := pieces(curto); len(l) != 1 || l[0] != curto {
		t.Errorf("um texto curto vai inteiro: %+v", l)
	}
}

// O servidor que não ouviu o fim da primeira vez mostraria aberta uma sessão sem ninguém do outro lado: o agente insiste, mas não para sempre.
func TestOFimChegaAoServidor(t *testing.T) {
	defer func(d time.Duration) { tellPause = d }(tellPause)
	tellPause = time.Millisecond
	for recusas, chega := range map[int]bool{0: true, 3: true, 50: false} {
		tela, srv := &telaFalsa{fim: true}, &servidorFalso{recusa: recusas}
		r, done := novoRunner(t, tela, srv, true)
		if _, err := r.Start(t.Context(), parametros(jobs.ScreenView)); err != nil {
			t.Fatal(err)
		}
		<-done
		if e := srv.estados(); (len(e) > 0 && e[len(e)-1] == protocol.ScreenStateEnded) != chega || srv.recusa > 0 && srv.recusa != 50-4 {
			t.Errorf("com %d recusas: %v, faltam %d", recusas, e, srv.recusa)
		}
	}
}

func TestSessaoRecusadaOuForaDoPrazo(t *testing.T) {
	tela, srv := &telaFalsa{}, &servidorFalso{}
	r, _ := novoRunner(t, tela, srv, false)
	det, err := r.Start(context.Background(), parametros(jobs.ScreenControl))
	if err != nil || !strings.Contains(det, "recusada") || len(srv.envios) != 1 || srv.envios[0].State != protocol.ScreenStateRefused {
		t.Fatalf("recusada: %q %v %+v", det, err, srv.envios)
	}
	p := parametros(jobs.ScreenControl)
	p.Until = time.Now().Add(-time.Second)
	if _, err := r.Start(context.Background(), p); !errors.Is(err, jobs.ErrRefused) {
		t.Fatalf("vencida: %v", err)
	}
	// Erro ao perguntar (ninguém logado): o servidor recebe o erro.
	srv2 := &servidorFalso{}
	r2, _ := novoRunner(t, tela, srv2, true)
	r2.Ask = func(context.Context, jobs.ScreenParams) (bool, error) {
		return false, errors.New("ninguém logado na máquina")
	}
	if _, err := r2.Start(context.Background(), parametros(jobs.ScreenControl)); err == nil || srv2.envios[0].State != protocol.ScreenStateError ||
		srv2.envios[0].Detail != "ninguém logado na máquina" {
		t.Fatalf("erro: %v %+v", err, srv2.envios)
	}
	// E fica livre.
	r2.Ask = func(context.Context, jobs.ScreenParams) (bool, error) { return false, nil }
	if _, err := r2.Start(context.Background(), parametros(jobs.ScreenControl)); err != nil {
		t.Fatal(err)
	}
}
