// Package ease diz o que um atalho apertado sem querer mudou no teclado, no mouse e na aparência da tela: as teclas de
// filtragem, o teclado em inglês, a Lupa, tudo em preto e branco. Serve a "O teclado ou o mouse está estranho" e "A tela
// ficou estranha" da Central (docs/resolver.md). São recursos de quem precisa deles: aqui só se diz que estão ligados, e
// quem escolhe é a pessoa.
package ease

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/texto"
)

// O que pode estar ligado.
const (
	SlowKeys  = "filtragem" // o teclado ignora o toque rápido
	Sticky    = "aderencia" // Shift, Ctrl e Alt ficam presos depois de soltos
	MouseKeys = "numerico"  // o teclado numérico move o ponteiro
	Swapped   = "botoes"    // os botões do mouse trocados
	Magnifier = "lupa"
	Reader    = "leitor" // o computador lê a tela em voz alta
	Contrast  = "contraste"
	Gray      = "cinza" // tudo em preto e branco
	Colors    = "cores" // outro filtro, ou as cores invertidas
	NoIcons   = "icones"
	BarHides  = "barra-some"
	BarMoved  = "barra-mudou"
)

// Features: todos, para quem precisa da lista fechada.
var Features = []string{SlowKeys, Sticky, MouseKeys, Swapped, Magnifier, Reader, Contrast, Gray, Colors, NoIcons, BarHides, BarMoved}

// As telas do sistema que cuidam disto.
const (
	PageKeyboard = "teclado"
	PageMouse    = "mouse"
	PageLanguage = "idioma"
	PageDisplay  = "tela"
	PageBar      = "barra"
	// OnScreen não é uma configuração: é o teclado virtual, para escrever com o mouse.
	OnScreen = "teclado-virtual"
)

// Layout é um arranjo de teclas.
type Layout struct {
	ID   string // como o sistema o chama
	Name string // "Português (Brasil ABNT2)"
	Ours bool   // é o do Brasil: o que tem o Ç
}

// State é o que o sistema diz.
type State struct {
	Read       bool // deu para ler
	Remote     bool // a sessão é de longe: o teclado e a tela são os do outro computador
	On         []string
	Layout     *Layout  // o de agora; nil: não se sabe
	Others     []Layout // os outros que esta conta já tem
	Caps       bool
	NumOff     bool     // o Num Lock está desligado
	NoKeyboard bool     // o computador não vê nenhum teclado
	CanOff     []string // o que Off sabe desligar
	CanUse     bool     // dá para trocar o arranjo por aqui
	Pages      []string // o que Open sabe abrir
}

// Has diz se o recurso está ligado.
func (s State) Has(what string) bool { return slices.Contains(s.On, what) }

// Best é o arranjo a oferecer no lugar do de agora: o do Brasil; se já é ele, o outro.
func (s State) Best() (Layout, bool) {
	if s.Layout == nil || !s.CanUse {
		return Layout{}, false
	}
	i := slices.IndexFunc(s.Others, func(l Layout) bool { return l.Ours != s.Layout.Ours })
	if i < 0 {
		return Layout{}, false
	}
	return s.Others[i], true
}

var (
	// ErrUnsupported: este sistema não deixa fazer isto por aqui.
	ErrUnsupported = errors.New("este computador não deixa mudar isto por aqui")
	// ErrUnknown: não está na lista.
	ErrUnknown = errors.New("opção desconhecida")
)

const maxLayouts = 8

// Read lê o que dá, sem mudar nada.
func Read(ctx context.Context) State { return neat(read(ctx)) }

// neat tira o que não está na lista, o arranjo repetido e o que não cabe num nome.
func neat(s State) State {
	s.On = slices.DeleteFunc(slices.Clone(s.On), func(x string) bool { return !slices.Contains(Features, x) })
	if s.Layout != nil {
		s.Layout.Name = tidy(s.Layout.Name)
	}
	seen := map[string]bool{}
	s.Others = slices.DeleteFunc(slices.Clone(s.Others), func(l Layout) bool {
		gone := l.Name == "" || seen[l.ID] || s.Layout != nil && l.ID == s.Layout.ID
		seen[l.ID] = true
		return gone
	})
	for i := range s.Others {
		s.Others[i].Name = tidy(s.Others[i].Name)
	}
	s.Others = s.Others[:min(len(s.Others), maxLayouts)]
	s.Pages = slices.Sorted(maps.Keys(pages()))
	return s
}

func tidy(name string) string {
	return texto.Clip(strings.Join(strings.Fields(texto.Clean(name)), " "), 60)
}

// Off desliga um recurso da lista.
func Off(ctx context.Context, what string) error {
	if !slices.Contains(Features, what) {
		return ErrUnknown
	}
	return off(ctx, what)
}

// Use troca o arranjo do teclado por um dos que a conta já tem.
func Use(ctx context.Context, id string) error {
	i := slices.IndexFunc(Read(ctx).Others, func(l Layout) bool { return l.ID == id })
	if i < 0 {
		return ErrUnknown
	}
	return use(ctx, id)
}

// Open abre a tela do sistema que cuida disto, ou o teclado virtual.
func Open(ctx context.Context, page string) error {
	at := pages()[page]
	if at == "" {
		return ErrUnsupported
	}
	return open(ctx, at)
}

// layoutNames: os arranjos comuns por aqui, pelo número do Windows. Os outros ficam com o nome que o sistema dá.
var layoutNames = map[string]string{
	"00000416": "Português (Brasil ABNT)",
	"00010416": "Português (Brasil ABNT2)",
	"00000816": "Português (Portugal)",
	"00000409": "Inglês (Estados Unidos)",
	"00020409": "Inglês (Estados Unidos, internacional)",
	"00010409": "Inglês (Dvorak)",
	"00000809": "Inglês (Reino Unido)",
	"0000040a": "Espanhol",
	"0000080a": "Espanhol (América Latina)",
	"0000040c": "Francês",
	"00000407": "Alemão",
	"00000410": "Italiano",
}

// layoutNumber: o número do arranjo (00010416), a partir do que o Windows usa nas janelas: em cima, o arranjo; embaixo, o
// idioma. Os variantes trazem um número curto, que short traduz.
func layoutNumber(h uint32, short map[uint32]string) string {
	switch high := h >> 16; high >> 12 {
	case 0xf:
		return short[high&0xfff]
	case 0xe: // escrita oriental: o número é o inteiro
		return fmt.Sprintf("%08x", h)
	default:
		return fmt.Sprintf("%08x", high)
	}
}

// parseFlags lê "defaults read" do macOS: "    slowKey = 1;". names: a chave de lá e o recurso daqui.
func parseFlags(out string, names map[string]string) (on []string) {
	for l := range strings.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimSuffix(strings.TrimSpace(l), ";"), " = ")
		if what := names[k]; what != "" && v == "1" && !slices.Contains(on, what) {
			on = append(on, what)
		}
	}
	slices.Sort(on)
	return on
}

// parseMacLayouts lê as listas de teclados do macOS: "KeyboardLayout Name" = "Brazilian - ABNT2".
func parseMacLayouts(out string) (l []Layout) {
	for line := range strings.Lines(out) {
		_, v, ok := strings.Cut(strings.TrimSuffix(strings.TrimSpace(line), ";"), `"KeyboardLayout Name" = `)
		if name := strings.Trim(v, `"`); ok && name != "" {
			l = append(l, Layout{ID: name, Name: name, Ours: strings.HasPrefix(name, "Brazilian")})
		}
	}
	return l
}
