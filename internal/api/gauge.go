package api

import (
	"math"
	"strconv"
)

// Gauge (mostrador de meia-volta) dos dashboards ao vivo (Fase 8 do PLANO). SVG montado no
// servidor: o painel não roda JavaScript nem carrega biblioteca de fora. O arco cinza é a
// escala inteira; o colorido vai até o valor, na cor da faixa (classe CSS, sem estilo inline,
// que a CSP recusa). O número e o rótulo também vão em texto, para quem não vê o desenho.

// Geometria (unidades do viewBox; o SVG escala com o cartão).
const (
	gaugeW, gaugeH = 120, 70
	gaugeCX        = 60.0
	gaugeCY        = 62.0
	gaugeR         = 48.0
)

// gauge é um mostrador pronto para o template "gauge".
type gauge struct {
	Label, Value, Sub, Href string
	Track, Arc              string // os caminhos do arco inteiro e do arco do valor ("" sem valor)
	NeedleX, NeedleY        string // a ponta do arco do valor (o marcador)
	Class                   string // g-ok, g-atencao, g-critico ou g-vazio
	Aria                    string // o que o leitor de tela lê
}

// gaugeBands: as faixas. HigherBetter: maior é melhor (conformidade, online), e Ok e Warn são
// os mínimos de cada faixa; senão, menor é melhor (CPU em uso), e são os máximos.
type gaugeBands struct {
	Ok, Warn     float64
	HigherBetter bool
}

// class: a faixa do valor (de 0 a 100).
func (b gaugeBands) class(v float64) string {
	if b.HigherBetter {
		switch {
		case v >= b.Ok:
			return "g-ok"
		case v >= b.Warn:
			return "g-atencao"
		}
		return "g-critico"
	}
	switch {
	case v <= b.Ok:
		return "g-ok"
	case v <= b.Warn:
		return "g-atencao"
	}
	return "g-critico"
}

// gaugePoint: o ponto do arco na fração f (0 é a ponta esquerda, 1 a direita).
func gaugePoint(f float64) (float64, float64) {
	a := math.Pi * (1 - f)
	return gaugeCX + gaugeR*math.Cos(a), gaugeCY - gaugeR*math.Sin(a)
}

func gaugeNum(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

// gaugeArc: o caminho do arco de 0 até f. Meia-volta no máximo: o arco nunca é o "grande".
func gaugeArc(f float64) string {
	x0, y0 := gaugePoint(0)
	x, y := gaugePoint(f)
	r := gaugeNum(gaugeR)
	return "M" + gaugeNum(x0) + " " + gaugeNum(y0) + " A" + r + " " + r + " 0 0 1 " + gaugeNum(x) + " " + gaugeNum(y)
}

// newGauge monta o mostrador de um valor de 0 a 100 (fora disso, fica no limite; NaN ou sem
// dado, mostrador vazio com "—"). value: o texto do número (o chamador escolhe a unidade).
func newGauge(label string, v float64, known bool, value, sub string, b gaugeBands) gauge {
	g := gauge{Label: label, Sub: sub, Track: gaugeArc(1)}
	if !known || math.IsNaN(v) {
		g.Value, g.Class = "—", "g-vazio"
		g.Aria = label + ": sem dado"
		return g
	}
	v = math.Max(0, math.Min(100, v))
	g.Value, g.Class = value, b.class(v)
	if v > 0 {
		g.Arc = gaugeArc(v / 100)
	}
	x, y := gaugePoint(v / 100)
	g.NeedleX, g.NeedleY = gaugeNum(x), gaugeNum(y)
	g.Aria = label + ": " + value
	if sub != "" {
		g.Aria += " (" + sub + ")"
	}
	return g
}

const gaugeTemplates = `
{{define "gauge"}}<figure class="gauge {{.Class}}">{{if .Href}}<a href="{{.Href}}">{{end}}<svg viewBox="0 0 120 70" role="img" aria-label="{{.Aria}}"><path class="g-trilho" d="{{.Track}}"/>{{if .Arc}}<path class="g-arco" d="{{.Arc}}"/>{{end}}{{if .NeedleX}}<circle class="g-ponta" cx="{{.NeedleX}}" cy="{{.NeedleY}}" r="4"/>{{end}}<text class="g-valor" x="60" y="58" text-anchor="middle">{{.Value}}</text></svg>{{if .Href}}</a>{{end}}<figcaption><strong>{{.Label}}</strong>{{if .Sub}}<span class="muted">{{.Sub}}</span>{{end}}</figcaption></figure>{{end}}
`

// gaugeCSS: o mostrador (o arco na cor da faixa; o trilho cinza).
const gaugeCSS = `
.gauge{margin:0;text-align:center;min-width:0}.gauge a{text-decoration:none;color:inherit;display:block}
.gauge svg{width:100%;max-width:220px;height:auto;display:block;margin:0 auto}
.gauge .g-trilho{fill:none;stroke:#e6e9ee;stroke-width:10;stroke-linecap:round}
.gauge .g-arco{fill:none;stroke-width:10;stroke-linecap:round}
.gauge .g-ponta{stroke:#fff;stroke-width:2}
.gauge .g-valor{font-size:17px;font-weight:700;fill:var(--texto)}
.gauge.g-ok .g-arco{stroke:var(--verde-ok)}.gauge.g-ok .g-ponta{fill:var(--verde-ok)}
.gauge.g-atencao .g-arco{stroke:var(--laranja)}.gauge.g-atencao .g-ponta{fill:var(--laranja)}
.gauge.g-critico .g-arco{stroke:var(--vermelho)}.gauge.g-critico .g-ponta{fill:var(--vermelho)}
.gauge.g-vazio .g-valor{fill:var(--muted)}
.gauge figcaption{display:flex;flex-direction:column;gap:.15rem;font-size:.85rem;margin-top:.2rem}.gauge figcaption .muted{font-size:.75rem}
`
