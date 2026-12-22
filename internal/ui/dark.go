package ui

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// O modo escuro (docs/interface-painel.md) sai do próprio CSS claro, e não de uma segunda folha
// escrita à mão: Dark lê as regras, refaz as que têm cor e devolve só elas. O fundo claro vira escuro, o
// texto escuro vira claro, e o que já era escuro ou colorido (o menu, os botões, os gráficos) fica. Uma
// tela nova já nasce com as duas aparências.

type cssRole int

const (
	roleText cssRole = iota
	roleBack
	roleLine
	roleShadow
)

// Dark devolve as regras do modo escuro do css, para uma folha com media="(prefers-color-scheme: dark)".
func Dark(css string) string {
	css = cssComment.ReplaceAllString(css, "")
	g := darkGen{root: map[string]string{}, use: map[string]cssRole{}}
	g.scan(css)
	return ":root{color-scheme:dark}textarea{background:#14181d}\n" + g.block(css)
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssVar     = regexp.MustCompile(`var\((--[\w-]+)(?:,([^()]*))?\)`)
	cssColor   = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\([^()]*\)|\b(?:white|black)\b`)
)

type darkGen struct {
	root map[string]string  // as variáveis do :root, o último valor
	use  map[string]cssRole // as definidas fora dele: para que servem
}

type cssDecl struct{ prop, value string }

// rules percorre os blocos do CSS: f recebe o seletor (ou o @) e o conteúdo.
func rules(css string, f func(head, body string)) {
	for {
		i := strings.IndexByte(css, '{')
		if i < 0 {
			return
		}
		depth, j := 1, i+1
		for ; j < len(css) && depth > 0; j++ {
			switch css[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth > 0 {
			return
		}
		f(strings.TrimSpace(css[:i]), css[i+1:j-1])
		css = css[j:]
	}
}

// decls separa as declarações, sem cortar dentro de parênteses ou de aspas.
func decls(body string) (out []cssDecl) {
	depth, quote, from := 0, byte(0), 0
	add := func(s string) {
		if p, v, ok := strings.Cut(s, ":"); ok {
			out = append(out, cssDecl{strings.ToLower(strings.TrimSpace(p)), strings.TrimSpace(v)})
		}
	}
	for i := range len(body) {
		switch c := body[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ';' && depth == 0:
			add(body[from:i])
			from = i + 1
		}
	}
	add(body[from:])
	return out
}

func isRoot(sel string) bool { return sel == ":root" }

func skipAt(head string) bool {
	return strings.HasPrefix(head, "@") && !strings.HasPrefix(head, "@media") && !strings.HasPrefix(head, "@supports") ||
		strings.Contains(head, "forced-colors") || strings.Contains(head, "print")
}

func (g *darkGen) scan(css string) {
	rules(css, func(head, body string) {
		if strings.HasPrefix(head, "@") {
			if !skipAt(head) {
				g.scan(body)
			}
			return
		}
		for _, d := range decls(body) {
			if strings.HasPrefix(d.prop, "--") {
				if isRoot(head) {
					g.root[d.prop] = d.value
				}
				continue
			}
			role, ok := roleOf(d.prop)
			for _, m := range cssVar.FindAllStringSubmatch(d.value, -1) {
				if old, seen := g.use[m[1]]; ok && (!seen || old != roleBack) {
					g.use[m[1]] = role
				}
			}
		}
	})
}

// roleOf: as propriedades que levam cor. As irmãs sem cor (border-width, background-size) vão junto:
// uma regra "border" refeita apagaria a largura que outra regra tinha mudado.
func roleOf(prop string) (cssRole, bool) {
	switch {
	case prop == "border-radius" || prop == "border-collapse" || prop == "border-spacing" || strings.HasSuffix(prop, "-radius"):
		return 0, false
	case prop == "color" || prop == "fill" || prop == "stroke" || prop == "caret-color" || prop == "text-decoration-color":
		return roleText, true
	case strings.HasPrefix(prop, "background"):
		return roleBack, true
	case strings.HasPrefix(prop, "border") || strings.HasPrefix(prop, "outline") || prop == "column-rule":
		return roleLine, true
	case prop == "box-shadow":
		return roleShadow, true
	}
	return 0, false
}

func (g *darkGen) resolve(v string) string {
	for range 5 { // uma variável pode citar outra
		n := cssVar.ReplaceAllStringFunc(v, func(s string) string {
			m := cssVar.FindStringSubmatch(s)
			if r, ok := g.root[m[1]]; ok {
				return r
			}
			return s
		})
		if n == v {
			break
		}
		v = n
	}
	return v
}

func (g *darkGen) block(css string) string {
	var b strings.Builder
	rules(css, func(head, body string) {
		if strings.HasPrefix(head, "@") {
			if skipAt(head) {
				return
			}
			if in := g.block(body); in != "" {
				b.WriteString(head + "{" + in + "}")
			}
			return
		}
		if isRoot(head) {
			return
		}
		list := decls(body)
		// O fundo que não muda (um botão, uma faixa colorida) guarda o texto dele.
		keep := false
		for _, d := range list {
			if role, ok := roleOf(d.prop); ok && role == roleBack {
				v := g.resolve(d.value)
				keep = cssColor.MatchString(v) && recolor(v, roleBack) == v
			}
		}
		var out []string
		for _, d := range list {
			role, ok := roleOf(d.prop)
			if strings.HasPrefix(d.prop, "--") {
				role, ok = g.use[d.prop], true
			}
			if !ok {
				continue
			}
			v := g.resolve(d.value)
			if !keep || role != roleText {
				if (d.prop == "fill" || d.prop == "stroke") && role == roleText {
					v = recolorPaint(v)
				} else {
					v = recolor(v, role)
				}
			}
			out = append(out, d.prop+":"+v)
		}
		if len(out) > 0 {
			b.WriteString(head + "{" + strings.Join(out, ";") + "}")
		}
	})
	return b.String()
}

// recolorPaint: o traço e o preenchimento de um desenho: escuro vira claro, como o texto; o cinza
// claro é o trilho de um gráfico, e escurece como uma linha. O colorido fica.
func recolorPaint(v string) string {
	return cssColor.ReplaceAllStringFunc(v, func(s string) string {
		c, ok := parseColor(s)
		if l, ch, _ := c.oklch(); ok && l > 0.8 && l < 0.985 && ch < 0.04 {
			return recolor(s, roleLine)
		}
		return recolor(s, roleText)
	})
}

func recolor(v string, role cssRole) string {
	return cssColor.ReplaceAllStringFunc(v, func(s string) string {
		c, ok := parseColor(s)
		if !ok {
			return s
		}
		l, ch, h := c.oklch()
		nl, nc := l, ch
		switch {
		case c.a < 1: // véu: o escuro sobre claro vira claro sobre escuro; o branco e o colorido ficam
			if role == roleShadow || l > 0.45 || ch > 0.06 {
				return s
			}
			nl, nc = 0.95, 0
		case role == roleShadow:
			if l < 0.8 {
				return s
			}
			nl = 0.36
		case role == roleText:
			if l > 0.8 {
				return s
			}
			nl = max(0.97-0.47*l, 0.74)
			if nc = min(ch, 0.12); l < 0.4 { // o texto corrido: quase sem cor
				nc = min(ch, 0.018)
			}
		case role == roleBack && (l < 0.8 || ch > 0.115 && l < 0.93): // a cor viva é um sinal (a bolinha verde), não um fundo
			return s
		case role == roleBack && ch >= 0.02: // uma etiqueta colorida
			nl, nc = 0.27+(1-l)*0.35, min(ch*1.4, 0.075)
		case role == roleBack && l >= 0.96: // a página fica mais escura que o cartão
			nl = 0.245 - (1-l)*1.5
			nc = max(ch, 0.012)
			if ch == 0 {
				h = 4.45 // o azul-acinzentado do resto
			}
		case role == roleBack:
			nl = 0.27 + (0.96-l)*0.8
		case role == roleLine && l > 0.75:
			nl, nc = 0.37+(0.92-l)*0.3, min(ch, 0.08)
		case role == roleLine && l < 0.4:
			nl = 0.6
		default:
			return s
		}
		return fromOKLCH(nl, nc, h, c.a).String()
	})
}

type rgba struct{ r, g, b, a float64 } // 0 a 1

func parseColor(s string) (c rgba, ok bool) {
	s = strings.ToLower(s)
	switch s {
	case "white":
		return rgba{1, 1, 1, 1}, true
	case "black":
		return rgba{0, 0, 0, 1}, true
	}
	if h, isHex := strings.CutPrefix(s, "#"); isHex {
		if len(h) == 3 || len(h) == 4 {
			long := ""
			for _, d := range h {
				long += string(d) + string(d)
			}
			h = long
		}
		if len(h) == 6 {
			h += "ff"
		}
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil || len(h) != 8 {
			return c, false
		}
		f := func(shift uint) float64 { return float64(n>>shift&255) / 255 }
		return rgba{f(24), f(16), f(8), f(0)}, true
	}
	_, in, _ := strings.Cut(strings.TrimSuffix(s, ")"), "(")
	p := strings.FieldsFunc(in, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	if len(p) < 3 || len(p) > 4 {
		return c, false
	}
	v := [4]float64{0, 0, 0, 1}
	for i, x := range p {
		n, err := strconv.ParseFloat(strings.TrimSuffix(x, "%"), 64)
		if err != nil {
			return c, false
		}
		if strings.HasSuffix(x, "%") {
			n /= 100
		} else if i < 3 {
			n /= 255
		}
		v[i] = n
	}
	return rgba{v[0], v[1], v[2], v[3]}, true
}

func (c rgba) String() string {
	b := func(x float64) int { return int(math.Round(min(max(x, 0), 1) * 255)) }
	if c.a < 1 {
		return fmt.Sprintf("rgba(%d,%d,%d,%s)", b(c.r), b(c.g), b(c.b), strconv.FormatFloat(math.Round(c.a*1000)/1000, 'f', -1, 64))
	}
	return fmt.Sprintf("#%02x%02x%02x", b(c.r), b(c.g), b(c.b))
}

func toLinear(x float64) float64 {
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func toGamma(x float64) float64 {
	if x <= 0.0031308 {
		return 12.92 * x
	}
	return 1.055*math.Pow(x, 1/2.4) - 0.055
}

// oklch: a claridade percebida, a intensidade da cor e o matiz (OKLab, Björn Ottosson).
func (c rgba) oklch() (l, ch, h float64) {
	r, g, b := toLinear(c.r), toLinear(c.g), toLinear(c.b)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	aa := 1.9779984951*x - 2.4285922050*y + 0.4505937099*z
	bb := 0.0259040371*x + 0.7827717662*y - 0.8086757660*z
	if ch = math.Hypot(aa, bb); ch < 0.0005 {
		ch = 0
	}
	return 0.2104542553*x + 0.7936177850*y - 0.0040720468*z, ch, math.Atan2(bb, aa)
}

func fromOKLCH(l, ch, h, alpha float64) rgba {
	aa, bb := ch*math.Cos(h), ch*math.Sin(h)
	x := math.Pow(l+0.3963377774*aa+0.2158037573*bb, 3)
	y := math.Pow(l-0.1055613458*aa-0.0638541728*bb, 3)
	z := math.Pow(l-0.0894841775*aa-1.2914855480*bb, 3)
	return rgba{toGamma(max(4.0767416621*x-3.3077115913*y+0.2309699292*z, 0)), toGamma(max(-1.2684380046*x+2.6097574011*y-0.3413193965*z, 0)),
		toGamma(max(-0.0041960863*x-0.7034186147*y+1.7076147010*z, 0)), alpha}
}

// contrast é a razão de contraste da WCAG entre duas cores opacas.
func contrast(a, b rgba) float64 {
	lum := func(c rgba) float64 { return 0.2126*toLinear(c.r) + 0.7152*toLinear(c.g) + 0.0722*toLinear(c.b) }
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// LowContrast lista as regras do css em que o texto e o fundo, ditos juntos, têm menos contraste que
// want. É dos testes: uma cor nova que ficaria ilegível no escuro não passa.
func LowContrast(css string, want float64) (out []string) {
	css = cssComment.ReplaceAllString(css, "")
	g := darkGen{root: map[string]string{}, use: map[string]cssRole{}}
	g.scan(css)
	var walk func(string)
	walk = func(css string) {
		rules(css, func(head, body string) {
			if strings.HasPrefix(head, "@") {
				if !skipAt(head) {
					walk(body)
				}
				return
			}
			var text, back rgba
			hasText, hasBack := false, false
			for _, d := range decls(body) {
				c, ok := parseColor(g.resolve(d.value))
				if ok = ok && c.a == 1; d.prop == "color" {
					text, hasText = c, ok
				} else if d.prop == "background" || d.prop == "background-color" {
					back, hasBack = c, ok
				}
			}
			if hasText && hasBack {
				if k := contrast(text, back); k < want {
					out = append(out, fmt.Sprintf("%s: %.2f", head, k))
				}
			}
		})
	}
	walk(css)
	return out
}
