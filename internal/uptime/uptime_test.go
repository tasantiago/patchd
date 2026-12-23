package uptime

import (
	"strings"
	"testing"
	"time"
)

func TestEndereco(t *testing.T) {
	for v, quer := range map[string]string{
		" https://processo.exemplo.local/login#topo ": "https://processo.exemplo.local/login",
		"http://10.1.2.3:8080":                        "http://10.1.2.3:8080",
		"arquivos.exemplo.local:445":                  "arquivos.exemplo.local:445",
		"tcp://banco_01.exemplo.local:1433/":          "banco_01.exemplo.local:1433",
		"[2001:db8::5]:25":                            "[2001:db8::5]:25",
		"https://[2001:db8::5]/":                      "https://[2001:db8::5]/",
	} {
		a, err := Parse(v)
		if err != nil || a.String() != quer {
			t.Errorf("%q: %q %v", v, a.String(), err)
		}
		if b, err := Parse(a.String()); err != nil || b.String() != quer {
			t.Errorf("%q relido: %q %v", quer, b.String(), err)
		}
	}
	for v, quer := range map[string]string{
		"": "diga o endereço", "processo.exemplo.local": "https://processo.exemplo.local (a página) ou processo.exemplo.local:443",
		"ftp://x.exemplo.local": "use https://", "https://ana:segredo@x.exemplo.local": "usuário nem senha", "https://": "não parece válido",
		"x.exemplo.local:0": "1 a 65535", "https://x.exemplo.local:99999/": "1 a 65535", "https://loc alhost/": "caractere", "javascript:alert(1)": "1 a 65535",
		"http://localhost:8080": "do próprio servidor", "127.0.0.1:5432": "do próprio servidor", "http://169.254.169.254/latest": "do próprio servidor", "[::ffff:127.0.0.1]:80": "do próprio servidor",
		"https://a..b/": "não parece válido", "https://x.exemplo.local/" + strings.Repeat("a", 300): "passa de 300",
	} {
		if a, err := Parse(v); err == nil || !strings.Contains(err.Error(), quer) {
			t.Errorf("%q: %q %v", v, a.String(), err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, v := range []string{"https://processo.exemplo.local/", "a:1", "tcp://a:1", "[::1]:2", "http://a@b"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		a, err := Parse(v)
		if err != nil {
			return
		}
		if (a.URL == nil) == (a.Host == "") {
			t.Fatalf("%q: nem página nem porta, ou os dois: %+v", v, a)
		}
		if b, err := Parse(a.String()); err != nil || b.String() != a.String() {
			t.Fatalf("%q → %q não volta igual: %q %v", v, a.String(), b.String(), err)
		}
	})
}

// roda aplica uma sequência de conferências ('.' respondeu, 'x' falhou, 'L' respondeu devagar), uma por
// minuto, e devolve o que cada uma mudou.
func roda(s State, seq string, at time.Time) (State, string) {
	var out strings.Builder
	for _, c := range seq {
		r := Result{Up: c != 'x', Took: time.Millisecond}
		switch c {
		case 'x':
			r.Reason = "recusou a conexão"
		case 'L':
			r.Took = SlowTime
		}
		var m Change
		s, m = s.Next(r, at)
		out.WriteByte("-CV"[m])
		at = at.Add(time.Minute)
	}
	return s, out.String()
}

func TestCaiEVolta(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	min := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	for _, c := range []struct {
		seq, mudou, situacao string
		desde                time.Time
	}{
		{".", "-", Up, t0},
		{".x.xx.", "------", Up, t0},             // falha isolada, ou duas, não é queda
		{".xxx", "---C", Down, min(1)},           // conta desde a primeira falha
		{".xxxx.x.", "---C----", Down, min(1)},   // uma resposta no meio não é a volta
		{".xxx..", "---C-V", Up, min(4)},         // voltou desde a primeira resposta
		{".xxx..xxx", "---C-V--C", Down, min(6)}, // e pode cair de novo
		{"xxxxxx", "------", "", time.Time{}},    // nunca respondeu: é o endereço, e não uma queda
		{"xxxxx.", "------", Up, min(5)},         // e quando responde não "volta"
	} {
		s, mudou := roda(State{}, c.seq, t0)
		if mudou != c.mudou || s.Status != c.situacao || !s.Since.Equal(c.desde) {
			t.Errorf("%s: %s %q desde %v", c.seq, mudou, s.Status, s.Since)
		}
	}
	s, _ := roda(State{}, ".x", t0)
	if !s.Pending() || s.Reason == "" {
		t.Error("uma falha pede confirmação logo, e quem atende já vê por quê")
	}
	if s, _ = roda(s, "xx", min(2)); s.Pending() {
		t.Error("confirmada a queda, volta ao ritmo normal")
	}
	if s, _ = roda(s, ".", min(4)); !s.Pending() {
		t.Error("a primeira resposta também pede confirmação")
	}
	// Lento é a terceira seguida, e uma rápida desfaz.
	if s, _ = roda(State{}, ".LL", t0); s.Slow {
		t.Error("duas demoradas ainda não")
	}
	if s, _ = roda(s, "L", min(3)); !s.Slow {
		t.Error("três, sim")
	}
	if s, _ = roda(s, ".", min(4)); s.Slow || !s.Fresh(min(8)) || s.Fresh(min(9)) {
		t.Error("rápida de novo; e a conferência vale por 5 minutos")
	}
	// Relido do banco (sem a contagem), quem estava fora continua fora, desde a mesma hora.
	s, mudou := roda(State{Status: Down, Since: t0}, "xxx", min(9))
	if mudou != "---" || s.Status != Down || !s.Since.Equal(t0) {
		t.Errorf("depois de reiniciar: %s %+v", mudou, s)
	}
}

func TestQuemPerdeuARedeFoiEsteServidor(t *testing.T) {
	up, novo, fora := State{Status: Up}, State{}, State{Status: Down}
	ok, ruim, erro := Result{Up: true}, Result{}, Result{Answered: true, Code: 503}
	agora := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	venceu := func(ha time.Duration) Result {
		return Result{Answered: true, CertBad: CertExpired, CertUntil: agora.Add(-ha)}
	}
	futuro, outroNome := Result{Answered: true, CertBad: CertFuture, CertUntil: agora.Add(time.Hour)}, Result{Answered: true, CertBad: CertName}
	for _, c := range []struct {
		s    []State
		r    []Result
		quer bool
	}{
		{[]State{up, up, up}, []Result{ruim, ruim, ruim}, true},
		{[]State{up, up, up, novo}, []Result{ruim, ruim, ruim, ruim}, true},
		{[]State{up, up, up}, []Result{ruim, ok, ruim}, false},
		{[]State{up, up}, []Result{ruim, ruim}, false}, // com dois, não dá para saber
		{[]State{up, up, novo}, []Result{ruim, ruim, ruim}, false},
		{nil, nil, false},
		// O banco caiu, e tudo responde 503: a rede daqui funciona, e todos caíram mesmo. Um só já prova.
		{[]State{up, up, up}, []Result{erro, erro, erro}, false},
		{[]State{up, up, up}, []Result{ruim, ruim, erro}, false},
		{[]State{up, up, up}, []Result{outroNome, outroNome, outroNome}, false},
		// O certificado que serve a todos venceu hoje: é queda. Com o relógio daqui anos à frente (ou atrás), não.
		{[]State{up, up, up}, []Result{venceu(time.Minute), venceu(time.Minute), venceu(time.Minute)}, false},
		{[]State{up, up, up}, []Result{venceu(400 * 24 * time.Hour), venceu(90 * 24 * time.Hour), ruim}, true},
		{[]State{up, up, up}, []Result{futuro, futuro, futuro}, true},
		// Todos já fora: nada a proteger, e a conferência segue contando.
		{[]State{fora, fora, fora}, []Result{ruim, ruim, ruim}, false},
		{[]State{fora, fora, up}, []Result{ruim, ruim, ruim}, true},
	} {
		if got := Blind(c.s, c.r, agora); got != c.quer {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// O endereço como uma pessoa o escreve: o que vem depois do "?" não entra, e o http só como segunda tentativa.
func TestEnderecoDigitado(t *testing.T) {
	for v, quer := range map[string]string{
		"intranet":                           "https://intranet/ http://intranet/",
		" www.exemplo.org/a%20b/ ":           "https://www.exemplo.org/a%20b/ http://www.exemplo.org/a%20b/",
		"https://x.exemplo.org/p?t=1#topo":   "https://x.exemplo.org/p",
		"HTTP://X.exemplo.org":               "http://x.exemplo.org/",
		"https://ana:segredo@x.exemplo.org/": "https://x.exemplo.org/",
		"x.exemplo.org:8443":                 "https://x.exemplo.org:8443/ http://x.exemplo.org:8443/",
		"ação.exemplo.org":                   "https://xn--ao-siap.exemplo.org/ http://xn--ao-siap.exemplo.org/",
		"192.0.2.7/painel":                   "https://192.0.2.7/painel http://192.0.2.7/painel",
		"https://[2001:db8::1]:8443/":        "https://[2001:db8::1]:8443/",
	} {
		l, err := Typed(v)
		var g []string
		for _, a := range l {
			g = append(g, a.String())
		}
		if s := strings.Join(g, " "); err != nil || !strings.EqualFold(s, quer) {
			t.Errorf("%q: %q %v, quero %q", v, s, err, quer)
		}
	}
	for v, quer := range map[string]string{"": "escreva", "o sistema": "não parece", "ana@exemplo.org": "e-mail", `\\arq\x`: "pasta", `C:\x`: "pasta", "ftp://x": "não parece", "javascript:alert(1)": "", "https://": "não parece",
		"a..b": "letra por letra", "x.exemplo.org:99999": "porta", "https://x_y!.org": "letra por letra", strings.Repeat("a", 2000): "não parece", "-": "letra por letra"} {
		if l, err := Typed(v); err == nil || !strings.Contains(err.Error(), quer) {
			t.Errorf("%q: %v %v", v, l, err)
		}
	}
}

func FuzzTyped(f *testing.F) {
	for _, v := range []string{"intranet", "https://x/y?z", "a@b", `\\a\b`, "[::1]", "ção.org", "x:1/%zz"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		l, err := Typed(v)
		if err != nil {
			return
		}
		for _, a := range l {
			u := a.URL
			if u == nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") {
				t.Errorf("%q: %+v", v, a)
			}
		}
	})
}
