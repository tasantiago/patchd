package api

import (
	"math"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestGaugeGeometria(t *testing.T) {
	x, y := gaugePoint(0)
	if math.Abs(x-(gaugeCX-gaugeR)) > 1e-9 || math.Abs(y-gaugeCY) > 1e-9 {
		t.Errorf("0: %v %v", x, y)
	}
	x, y = gaugePoint(0.5)
	if math.Abs(x-gaugeCX) > 1e-9 || math.Abs(y-(gaugeCY-gaugeR)) > 1e-9 {
		t.Errorf("meio: %v %v", x, y)
	}
	x, y = gaugePoint(1)
	if math.Abs(x-(gaugeCX+gaugeR)) > 1e-9 || math.Abs(y-gaugeCY) > 1e-6 {
		t.Errorf("1: %v %v", x, y)
	}
	// O arco do valor nunca usa o "arco grande" (passaria por baixo do centro).
	for _, f := range []float64{0.01, 0.5, 0.99, 1} {
		if a := gaugeArc(f); !strings.Contains(a, " 0 0 1 ") {
			t.Errorf("arco %v: %s", f, a)
		}
	}
	// Tudo dentro do viewBox.
	for f := 0.0; f <= 1; f += 0.05 {
		x, y := gaugePoint(f)
		if x < 0 || x > gaugeW || y < 0 || y > gaugeH {
			t.Errorf("%v fora do desenho: %v %v", f, x, y)
		}
	}
}

func TestGaugeFaixasELimites(t *testing.T) {
	maior := gaugeBands{Ok: 90, Warn: 70, HigherBetter: true}
	menor := gaugeBands{Ok: 70, Warn: 90}
	for _, c := range []struct {
		v     float64
		b     gaugeBands
		class string
	}{{95, maior, "g-ok"}, {90, maior, "g-ok"}, {80, maior, "g-atencao"}, {10, maior, "g-critico"},
		{50, menor, "g-ok"}, {70, menor, "g-ok"}, {85, menor, "g-atencao"}, {99, menor, "g-critico"}} {
		if g := newGauge("x", c.v, true, "v", "", c.b); g.Class != c.class {
			t.Errorf("%v: %s, queria %s", c.v, g.Class, c.class)
		}
	}
	// Fora de 0 a 100: no limite, sem desenhar fora do arco.
	if g := newGauge("x", 250, true, "250%", "", menor); g.NeedleX != gaugeNum(gaugeCX+gaugeR) || g.Class != "g-critico" {
		t.Errorf("acima de 100: %+v", g)
	}
	if g := newGauge("x", -5, true, "0%", "", maior); g.Arc != "" || g.NeedleX != gaugeNum(gaugeCX-gaugeR) {
		t.Errorf("negativo: %+v", g)
	}
	// Sem dado: vazio, e o leitor de tela diz que não há dado (não "0").
	for _, g := range []gauge{newGauge("Conformidade", math.NaN(), true, "x", "", maior), newGauge("Conformidade", 50, false, "x", "", maior)} {
		if g.Value != "—" || g.Class != "g-vazio" || g.Arc != "" || g.NeedleX != "" || !strings.Contains(g.Aria, "sem dado") {
			t.Errorf("sem dado: %+v", g)
		}
	}
	if g := newGauge("Online agora", 42, true, "42%", "84 de 200", maior); g.Aria != "Online agora: 42% (84 de 200)" {
		t.Errorf("aria: %q", g.Aria)
	}
}

// O template desenha o mostrador sem estilo inline (a CSP recusa) e com o texto acessível.
func TestGaugeTemplate(t *testing.T) {
	var b strings.Builder
	g := newGauge("Online agora", 42, true, "42%", "84 de 200", gaugeBands{Ok: 90, Warn: 70, HigherBetter: true})
	g.Href = "/painel/equipamentos"
	if err := pages.ExecuteTemplate(&b, "gauge", g); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, quer := range []string{`class="gauge g-critico"`, `role="img" aria-label="Online agora: 42% (84 de 200)"`, `class="g-arco" d="M12 62 A48 48 0 0 1`,
		`>42%</text>`, `<figcaption><strong>Online agora</strong>`, `href="/painel/equipamentos"`} {
		if !strings.Contains(out, quer) {
			t.Errorf("sem %q:\n%s", quer, out)
		}
	}
	if strings.Contains(out, "style=") {
		t.Errorf("estilo inline: %s", out)
	}
}

// D12: as faixas dos mostradores da máquina seguem os limites dos alertas; o disco é o volume
// com menos livre (empate: o primeiro pelo nome); sem volume, o mostrador fica vazio.
func TestMostradoresDoAgoraDaMaquina(t *testing.T) {
	p := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 5}
	g := perfNowGauges(protocol.PerfSample{CPU: 80, Mem: 91, Disks: map[string]float64{"B:": 15, "A:": 15, "C:": 50}}, p)
	if len(g) != 3 || g[0].Class != "g-atencao" || g[1].Class != "g-critico" {
		t.Fatalf("faixas: %+v", g)
	}
	if g[2].Value != "85%" || g[2].Class != "g-atencao" || !strings.HasPrefix(g[2].Sub, "A: ocupado") {
		t.Errorf("disco: %+v", g[2])
	}
	if g := perfNowGauges(protocol.PerfSample{CPU: 10, Mem: 10, Disks: map[string]float64{"C:": 5}}, p); g[0].Class != "g-ok" || g[2].Class != "g-critico" {
		t.Errorf("CPU baixa e disco crítico: %+v", g)
	}
	if g := perfNowGauges(protocol.PerfSample{CPU: 10, Mem: 10}, p); g[2].Class != "g-vazio" {
		t.Errorf("sem volume: %+v", g[2])
	}
}
