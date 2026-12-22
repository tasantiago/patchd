package ui

import (
	"math"
	"strings"
	"testing"
)

func TestModoEscuro(t *testing.T) {
	d := Dark(`:root{--fundo:#f3f6fa;--texto:#172b43;--azul:#245ab4}/* { nota } */
body{background:var(--fundo);color:var(--texto);margin:0}
.cartao{background:#fff;border:1px solid #dce4ed;border-radius:4px}
.btn{background:var(--azul);color:#fff}.menu{background:#10233b;color:#c5d3e5}
.chip{background:#dff5e1;color:#157347}.sem{border:0;background:none}.bolinha{background:#6ee7a0}
.so-largura{width:10%;border-radius:2px}
.desenho{fill:#eef0f4;stroke:#a7f3d0}
@media (max-width:600px){.cartao{background:#f7f8fb;padding:0}.x{padding:1px}}
@keyframes g{to{background:#fff}}
@media (forced-colors:active){.btn{background:#fff}}
.fonte{background:url("data:image/svg+xml;x,y") #fff;color:rgba(17,24,39,.5)}
.dono{--cor:#fff}.usa{background:var(--cor)}`)
	regra := func(sel string) string {
		t.Helper()
		_, r, ok := strings.Cut(d, sel+"{")
		if !ok {
			t.Fatalf("sem %s em %s", sel, d)
		}
		r, _, _ = strings.Cut(r, "}")
		return r
	}
	claridade := func(r, prop string) float64 {
		t.Helper()
		for _, x := range decls(r) {
			if x.prop == prop {
				c, ok := parseColor(cssColor.FindString(x.value))
				if !ok {
					t.Fatalf("%s: %q", prop, x.value)
				}
				l, _, _ := c.oklch()
				return l
			}
		}
		t.Fatalf("sem %s em %q", prop, r)
		return 0
	}
	corpo, cartao := regra("body"), regra(".cartao")
	if claridade(corpo, "background") > 0.25 || claridade(corpo, "color") < 0.8 || strings.Contains(corpo, "margin") || strings.Contains(corpo, "var(") {
		t.Errorf("página: %s", corpo)
	}
	if claridade(cartao, "background") <= claridade(corpo, "background") || !strings.Contains(cartao, "border:1px solid #") || strings.Contains(cartao, "radius") {
		t.Errorf("o cartão é mais claro que a página, e só as cores vão: %s", cartao)
	}
	if regra(".btn") != "background:#245ab4;color:#fff" || regra(".menu") != "background:#10233b;color:#c5d3e5" {
		t.Errorf("o botão e o menu ficam: %s %s", regra(".btn"), regra(".menu"))
	}
	if r := regra(".chip"); claridade(r, "background") > 0.4 || claridade(r, "color") < 0.7 {
		t.Errorf("etiqueta: %s", r)
	}
	if regra(".bolinha") != "background:#6ee7a0" {
		t.Errorf("a cor viva é um sinal: %s", regra(".bolinha"))
	}
	if regra(".sem") != "border:0;background:none" {
		t.Errorf("quem tira a cor vai junto: %s", regra(".sem"))
	}
	if r := regra(".desenho"); claridade(r, "fill") > 0.5 || !strings.Contains(r, "stroke:#a7f3d0") {
		t.Errorf("o trilho escurece, o colorido claro fica: %s", r)
	}
	if !strings.Contains(d, "@media (max-width:600px){.cartao{background:#") || strings.Contains(d, ".x{") {
		t.Errorf("dentro do @media: %s", d)
	}
	for _, nao := range []string{"@keyframes", "forced-colors", ".so-largura", "nota"} {
		if strings.Contains(d, nao) {
			t.Errorf("sobrou %q", nao)
		}
	}
	if r := regra(".fonte"); !strings.Contains(r, `url("data:image/svg+xml;x,y")`) || !strings.Contains(r, ",0.5)") || strings.Contains(r, "rgba(17") {
		t.Errorf("url e véu: %s", r)
	}
	if claridade(regra(".dono"), "--cor") > 0.4 || !strings.Contains(regra(".usa"), "var(--cor)") {
		t.Errorf("variável de um bloco: %s %s", regra(".dono"), regra(".usa"))
	}
}

func TestCorVaiEVolta(t *testing.T) {
	for s, quer := range map[string]string{"#fff": "#ffffff", "#172b43": "#172b43", "black": "#000000", "rgb(255, 0, 128)": "#ff0080", "rgba(6,111,209,.16)": "rgba(6,111,209,0.16)", "#ff000080": "rgba(255,0,0,0.502)"} {
		c, ok := parseColor(s)
		l, ch, h := c.oklch()
		v := fromOKLCH(l, ch, h, c.a)
		if !ok || c.String() != quer || math.Abs(v.r-c.r)+math.Abs(v.g-c.g)+math.Abs(v.b-c.b) > 0.01 {
			t.Errorf("%s: %s %s %v", s, c, v, ok)
		}
	}
	for _, s := range []string{"#12345", "#xyz", "rgb(1,2)", "rgb(a,b,c)", "vermelho"} {
		if _, ok := parseColor(s); ok {
			t.Errorf("%q não é cor", s)
		}
	}
	for _, css := range []string{"", "a{", "a{color", "}{", "a{color:#fff;background:url(}", "@media x{a{b:c}"} {
		_ = Dark(css) // não trava nem quebra
	}
}

func TestLowContrast(t *testing.T) {
	if l := LowContrast(`:root{--a:#777}.ruim{color:var(--a);background:#888}.bom{color:#000;background:#fff}@media (x){.y{color:#eee;background:#fff}}`, 4.5); len(l) != 2 {
		t.Errorf("%q", l)
	}
}
