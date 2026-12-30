package chatwin

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// centralFalsa responde como a Central.
type centralFalsa struct {
	mu     sync.Mutex
	disse  []string
	viu    int
	fim    int
	recusa string
	tela   []bool
}

func (c *centralFalsa) host() Host {
	return Host{
		Say: func(s string) string {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.recusa == "" {
				c.disse = append(c.disse, s)
			}
			return c.recusa
		},
		End:   func() string { c.mu.Lock(); defer c.mu.Unlock(); c.fim++; return "" },
		Seen:  func() { c.mu.Lock(); defer c.mu.Unlock(); c.viu++ },
		Shown: func(on bool) { c.mu.Lock(); defer c.mu.Unlock(); c.tela = append(c.tela, on) },
	}
}

func (c *centralFalsa) conta(f func() bool) func() bool {
	return func() bool { c.mu.Lock(); defer c.mu.Unlock(); return f() }
}

func espera(t *testing.T, oque string, f func() bool) {
	t.Helper()
	for range 200 {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("não aconteceu: " + oque)
}

// foto grava a tela toda, com todos os monitores, em PATCHD_TEST_FOTOS.
func foto(t *testing.T, nome string) {
	t.Helper()
	dir := os.Getenv("PATCHD_TEST_FOTOS")
	if dir == "" {
		return
	}
	metric := func(i uintptr) int { r, _, _ := user32.NewProc("GetSystemMetrics").Call(i); return int(int32(r)) }
	x, y, w, h := metric(76), metric(77), metric(78), metric(79)
	s := newSurface(w, h)
	defer s.free()
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	const srcCopyLayered = 0x00CC0020 | 0x40000000
	if r, _, err := procBitBlt.Call(s.dc, 0, 0, uintptr(w), uintptr(h), dc, uintptr(x), uintptr(y), srcCopyLayered); r == 0 {
		t.Logf("foto %s: %v", nome, err)
		return
	}
	_, _, _ = procGdiFlush.Call()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range s.Pix {
		img.Set(i%w, i/w, color.RGBA{byte(p >> 16), byte(p >> 8), byte(p), 255})
	}
	f, err := os.Create(filepath.Join(dir, nome+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func pausa(t *testing.T) {
	d := 300 * time.Millisecond
	if os.Getenv("PATCHD_TEST_FOTOS") != "" {
		d = time.Second
	}
	time.Sleep(d)
}

// tresTelas reparte a tela em PATCHD_TEST_TELAS monitores, para ver a mesa de quem tem mais de um.
func tresTelas(t *testing.T) {
	n := len(os.Getenv("PATCHD_TEST_TELAS"))
	if n == 0 {
		return
	}
	monitors = func() (l []Monitor) {
		m := readMonitors()[0]
		w := m.Bounds.W() / n
		for i := range n {
			r := Rect{m.Bounds.X0 + i*w, m.Bounds.Y0, m.Bounds.X0 + (i+1)*w, m.Bounds.Y1}
			zoom := map[byte]int{'1': 96, '2': 120, '3': 144}[os.Getenv("PATCHD_TEST_TELAS")[i]]
			k := r
			k.Y1 -= 48 // a barra de tarefas
			l = append(l, Monitor{Handle: uintptr(1000 + i), Bounds: r, Work: k, DPI: zoom})
		}
		return l
	}
	t.Cleanup(func() { monitors = readMonitors })
}

func frente() uintptr { h, _, _ := procGetForegroundWindow.Call(); return h }

// A conversa inteira, com a janela de verdade nesta área de trabalho.
func TestJanelaDeVerdade(t *testing.T) {
	ctx, para := context.WithCancel(t.Context())
	tresTelas(t)
	preferDark = func() bool { return true }
	t.Cleanup(func() { preferDark = darkApps })
	c := &centralFalsa{}
	w, err := Start(ctx, c.host())
	if err != nil {
		t.Skip("sem área de trabalho aqui: ", err)
	}
	t.Cleanup(func() {
		para()
		select {
		case <-w.Done():
		case <-time.After(10 * time.Second):
			t.Error("a janela não acabou com o programa")
		}
	})
	u := theUI
	telas := monitors()
	for _, m := range telas {
		t.Logf("monitor %+v", m)
	}
	if visible(u.main) {
		t.Error("sem conversa, nada aparece")
	}

	agora := time.Now()
	v := View{ID: 7, By: "ana.souza", Brand: "Central de Serviços", Dark: false, Lines: []Line{
		{ID: 1, At: agora, From: IT, Text: "Bom dia! Aqui é a Ana, da TI. Recebi o chamado 1234, da impressora do 2º andar. Posso ajudar por aqui?"}}}
	antes := frente()
	w.Show(v)
	espera(t, "a janela na tela", func() bool { return visible(u.main) })
	espera(t, "avisar que está na tela", c.conta(func() bool { return len(c.tela) == 1 && c.tela[0] }))
	time.Sleep(600 * time.Millisecond)
	foto(t, "1-chegou")
	if frente() == u.main && antes != u.main {
		t.Error("a janela tirou o teclado de quem estava digitando")
	}
	if n := len(u.cards); n != len(telas)-1 {
		t.Errorf("%d cartões para %d monitores", n, len(telas))
	}
	if n := len(u.glow); n != 4*len(telas) {
		t.Errorf("%d faixas de moldura para %d monitores", n, len(telas))
	}
	at := windowRect(u.main)
	if k := u.mon.Work; at.X1 > k.X1 || at.Y1 > k.Y1 || k.X1-at.X1 > u.mon.px(40) || k.Y1-at.Y1 > u.mon.px(40) {
		t.Errorf("fora do canto: %+v em %+v", at, k)
	}

	// A resposta pronta.
	clica := func(id int) { _, _, _ = procPostMessage.Call(u.byID(id), bmClick, 0, 0) }
	clica(idChip)
	espera(t, "a resposta pronta chegar", c.conta(func() bool { return len(c.disse) == 1 && c.disse[0] == quick[0] }))
	espera(t, "o técnico saber que ela percebeu", c.conta(func() bool { return c.viu == 1 }))
	espera(t, "os cartões e a moldura sumirem", func() bool { return len(u.cards) == 0 && len(u.glow) == 0 })
	v.Lines = append(v.Lines, Line{ID: 2, At: agora, From: Me, Text: quick[0]},
		Line{ID: 3, At: agora, From: IT, Text: "A fila está parada com um arquivo grande."},
		Line{ID: 4, At: agora, From: IT, Text: "Você consegue apagar o primeiro documento da lista? Em Configurações › Impressoras, abra a fila, clique com o botão direito nele e escolha Cancelar."})
	w.Show(v)
	espera(t, "as mensagens novas", func() bool { return len(u.view.Lines) == 4 })
	pausa(t)
	if visible(u.byID(idChip)) {
		t.Error("depois da resposta, as prontas saem")
	}
	foto(t, "2-conversando")

	// Escrever: o Enter manda, o Shift+Enter pula linha, e o que não foi volta ao campo.
	digita := func(s string) {
		for _, r := range s {
			_, _, _ = procPostMessage.Call(u.edit, wmChar, uintptr(r), 0)
		}
	}
	digita("Apaguei. Já está imprimindo, obrigada!")
	espera(t, "o texto no campo", func() bool { return strings.HasSuffix(windowText(u.edit), "obrigada!") })
	foto(t, "3-escrevendo")
	c.mu.Lock()
	c.recusa = "Não foi: sem contato com o servidor."
	c.mu.Unlock()
	_, _, _ = procPostMessage.Call(u.edit, wmKeyDown, vkReturn, 0)
	espera(t, "o problema aparecer", func() bool { return u.problem != "" && !u.busy })
	if s := windowText(u.edit); s != "Apaguei. Já está imprimindo, obrigada!" {
		t.Errorf("o texto que não foi se perdeu: %q", s)
	}
	pausa(t)
	foto(t, "4-nao-foi")
	c.mu.Lock()
	c.recusa = ""
	c.mu.Unlock()
	_, _, _ = procPostMessage.Call(u.edit, wmKeyDown, vkReturn, 0)
	espera(t, "a mensagem ir", c.conta(func() bool { return len(c.disse) == 2 && c.disse[1] == "Apaguei. Já está imprimindo, obrigada!" }))
	espera(t, "o campo ficar vazio", func() bool { return windowText(u.edit) == "" && u.problem == "" })

	// O pedido para ver a tela.
	v.Ask = Ask{By: "ana.souza", What: "ver a sua tela"}
	v.Lines = append(v.Lines, Line{ID: 5, At: agora, From: Me, Text: "Apaguei. Já está imprimindo, obrigada!"},
		Line{ID: 6, At: agora, From: Note, Text: "ana.souza pediu para ver a sua tela, sem mexer nela, por até 15 minutos. Motivo: conferir a fila."})
	w.Show(v)
	espera(t, "o aviso de onde responder", func() bool { return !u.view.Ask.None() && len(u.cards) == len(telas)-1 })
	pausa(t)
	foto(t, "5-pedido-da-tela")
	v.Ask = Ask{}

	// Minimizada, vira a bolinha; o técnico chama a atenção, e ela volta em todos os monitores.
	clica(idMin)
	espera(t, "a bolinha", func() bool { return u.dot != nil && !visible(u.main) })
	espera(t, "avisar que não está na tela", c.conta(func() bool { return len(c.tela) > 0 && !c.tela[len(c.tela)-1] }))
	pausa(t)
	foto(t, "6-bolinha")
	_, _, _ = procPostMessage.Call(u.dot.wnd, wmLButtonUp, 0, 0)
	espera(t, "o clique na bolinha", func() bool { return u.dot == nil && visible(u.main) })
	_, _, _ = procPostMessage.Call(u.main, wmSysCommand, 0xF020, 0) // o botão da barra de tarefas
	espera(t, "minimizar pela barra", func() bool { return u.dot != nil && !visible(u.main) })
	v.Nudges = 1
	w.Show(v)
	espera(t, "a janela voltar", func() bool { return visible(u.main) && u.dot == nil && len(u.cards) == len(telas)-1 })
	time.Sleep(600 * time.Millisecond)
	foto(t, "7-chamou-a-atencao")

	// O clique num cartão traz a conversa para aquele monitor.
	if len(u.cards) > 0 {
		alvo := u.cards[0]
		_, _, _ = procPostMessage.Call(alvo.wnd, wmLButtonUp, 0, uintptr(alvo.mon.px(100))<<16|uintptr(alvo.mon.px(100)))
		espera(t, "a conversa mudar de monitor", func() bool {
			r := windowRect(u.main)
			return u.mon.Handle == alvo.mon.Handle && r.X0 >= alvo.mon.Work.X0 && r.X1 <= alvo.mon.Work.X1 && len(u.cards) == 0
		})
		time.Sleep(500 * time.Millisecond)
		foto(t, "8-veio-para-este-monitor")
	}

	// Muitas mensagens: a rolagem fica no fim, e não puxa quem está lendo o que passou.
	for i := range 12 {
		v.Lines = append(v.Lines, Line{ID: int64(10 + i), At: agora, From: From(i % 2), Text: strings.Repeat("Mais uma mensagem para encher a lista. ", 1+i%3)})
	}
	v.Dark = true
	w.Show(v)
	espera(t, "a lista encher", func() bool { return len(u.rows) == 18 && u.scroll == 0 && u.height > u.at.list.H() })
	_, _, _ = procPostMessage.Call(u.list, wmMouseWheel, uintptr(uint32(int32(720))<<16), 0)
	espera(t, "rolar", func() bool { return u.scroll > 0 })
	rolada := u.scroll
	v.Lines = append(v.Lines, Line{ID: 40, At: agora, From: IT, Text: "Tudo certo por aí?"})
	w.Show(v)
	espera(t, "a marca de mensagem nova", func() bool { return u.unread && u.scroll == rolada })
	pausa(t)
	foto(t, "9-lendo-o-que-passou")

	// Encerrar pede um segundo clique.
	clica(idEnd)
	espera(t, "a confirmação", func() bool { return u.confirmEnd })
	foto(t, "10-confirma")
	clica(idEnd)
	espera(t, "encerrar", c.conta(func() bool { return c.fim == 1 }))
	v.Ended = "Você encerrou a conversa."
	w.Show(v)
	espera(t, "o fim", func() bool { return u.view.Ended != "" && !visible(u.byID(idSend)) })
	pausa(t)
	foto(t, "11-encerrada")
	clica(idMin)
	espera(t, "fechar", func() bool { return u.mode == hidden && !visible(u.main) && u.dot == nil })

	// O pedido sem conversa nenhuma: o cartão aparece em todos os monitores, e sai com a resposta.
	w.Show(View{Ask: Ask{By: "bruno.lima", What: "ver a sua tela"}})
	espera(t, "o cartão do pedido em todos os monitores", func() bool { return len(u.cards) == len(telas) && len(u.glow) == 4*len(telas) })
	pausa(t)
	foto(t, "12-pedido-sem-conversa")
	if visible(u.main) {
		t.Error("o pedido não abre a conversa que já acabou")
	}
	w.Show(View{})
	espera(t, "o cartão sair com a resposta", func() bool { return len(u.cards) == 0 && len(u.glow) == 0 })

	// Durante uma apresentação, nada toca nem aparece; depois, a pessoa é chamada.
	w.Show(View{Quiet: true, Ask: Ask{By: "bruno.lima", What: "ver a sua tela"}})
	espera(t, "o pedido chegar", func() bool { return !u.view.Ask.None() })
	if len(u.cards) != 0 {
		t.Error("cartão por cima de uma apresentação")
	}
	w.Show(View{})

	// A próxima conversa abre de novo, sem nada da anterior.
	w.Show(View{ID: 8, By: "bruno.lima", Brand: "Central de Serviços", Lines: []Line{{ID: 50, At: agora, From: IT, Text: "Olá!"}}})
	espera(t, "a conversa seguinte", func() bool { return visible(u.main) && u.view.By == "bruno.lima" && u.att.Cards() })
}

// Nada disto pode deixar recurso do Windows para trás: a Central fica aberta o dia todo. Cada ação é medida em separado, para dizer qual delas deixou.
func TestAJanelaNaoVazaRecursos(t *testing.T) {
	ctx, para := context.WithCancel(t.Context())
	tresTelas(t)
	preferDark = func() bool { return true }
	t.Cleanup(func() { preferDark = darkApps })
	w, err := Start(ctx, (&centralFalsa{}).host())
	if err != nil {
		t.Skip("sem área de trabalho aqui: ", err)
	}
	u := theUI
	conta := func() (n [2]int) { // os de desenho, e as janelas
		time.Sleep(200 * time.Millisecond) // o que a última ação ainda está fazendo
		p, _, _ := kernel32.NewProc("GetCurrentProcess").Call()
		for i := range n {
			r, _, _ := user32.NewProc("GetGuiResources").Call(p, uintptr(i))
			n[i] = int(r) // #nosec G115 -- uma contagem
		}
		return n
	}
	v := View{ID: 1, By: "ana.souza", Lines: []Line{{ID: 1, At: time.Now(), Text: "Oi"}}}
	mostra := func() { w.Show(v); espera(t, "aparecer", func() bool { return visible(u.main) && u.view.ID == v.ID }) }
	mostra()
	if conta() == [2]int{} { // o Wine
		para()
		<-w.Done()
		t.Skip("este Windows não conta os recursos")
	}
	acoes := []struct {
		nome string
		faz  func(i int)
	}{
		{"trocar o tema", func(int) {
			v.Dark = !v.Dark
			mostra()
			espera(t, "o tema", func() bool { return (u.theme == dark) == v.Dark })
		}},
		{"minimizar e voltar", func(int) {
			_, _, _ = procPostMessage.Call(u.byID(idMin), bmClick, 0, 0)
			espera(t, "minimizar", func() bool { return u.dot != nil })
			_, _, _ = procPostMessage.Call(u.dot.wnd, wmLButtonUp, 0, 0)
			espera(t, "voltar", func() bool { return u.dot == nil && visible(u.main) })
		}},
		{"chamar a atenção", func(int) {
			antes := u.glowAt
			v.Nudges++
			mostra()
			espera(t, "a borda acender", func() bool { return u.glowAt.After(antes) && len(u.glow) > 0 })
		}},
		{"o pedido da tela", func(int) {
			v.Ask = Ask{By: "ana.souza", What: "ver a sua tela"}
			mostra()
			espera(t, "o pedido", func() bool { return !u.view.Ask.None() })
			v.Ask = Ask{}
			mostra()
			espera(t, "a resposta", func() bool { return u.view.Ask.None() })
		}},
		{"outra conversa", func(int) {
			v.ID++
			v.Nudges = 0
			mostra()
		}},
	}
	for _, a := range acoes {
		for i := range 3 { // a primeira vez de cada coisa guarda o que vai usar sempre
			a.faz(i)
		}
		antes := conta()
		for i := range 10 {
			a.faz(i)
		}
		depois := conta()
		t.Logf("%s: de %v a %v", a.nome, antes, depois)
		for i, tipo := range []string{"objetos de desenho", "janelas"} {
			if depois[i] > antes[i]+5 {
				t.Errorf("%s: %s foram de %d a %d em 10 vezes", a.nome, tipo, antes[i], depois[i])
			}
		}
	}
	para()
	<-w.Done()
}
