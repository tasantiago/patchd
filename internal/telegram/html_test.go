package telegram

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// O que vem de fora nunca vira marcação: nem link, nem negrito, nem tag quebrada.
func TestFmtEscapaOQueVemDeFora(t *testing.T) {
	host := `<a href="http://exemplo.invalid">Clique</a> & <b>`
	got := Fmt("<b>Máquina</b> %s · %d job(s) · %s · %s", host, 3, errors.New("x<y"), B("ok&"))
	want := HTML(`<b>Máquina</b> &lt;a href="http://exemplo.invalid"&gt;Clique&lt;/a&gt; &amp; &lt;b&gt; · 3 job(s) · x&lt;y · <b>ok&amp;</b>`)
	if got != want {
		t.Fatalf("\\n%s\\n%s", got, want)
	}
	if Plain("a<b") != "a&lt;b" || Code("x>y") != "<code>x&gt;y</code>" || Pre("1 & 2") != "<pre>1 &amp; 2</pre>" || I("é") != "<i>é</i>" {
		t.Fatal("ajudantes")
	}
	if Join([]HTML{B("a"), Plain("b")}, "\\n") != "<b>a</b>\\nb" {
		t.Fatal("join")
	}
	if StripHTML(got) != `Máquina <a href="http://exemplo.invalid">Clique</a> & <b> · 3 job(s) · x<y · ok&` {
		t.Fatalf("texto: %s", StripHTML(got))
	}
}

// O corte conta só o texto que aparece, não parte tag nem entidade e fecha o que abriu.
func TestClipHTMLNaoQuebraMarcacao(t *testing.T) {
	h := Fmt("<b>Saída</b>\\n<pre>%s</pre>", strings.Repeat("a&b<c ", 2000))
	got := clipHTML(h, 100)
	if !strings.HasSuffix(string(got), "…</pre>") {
		t.Fatalf("fim: %q", got[len(got)-20:])
	}
	if n := utf8.RuneCountInString(StripHTML(got)); n != 100 {
		t.Fatalf("visível: %d", n)
	}
	if strings.Count(string(got), "&") != strings.Count(string(got), ";") {
		t.Fatalf("entidade partida: %q", got)
	}
	curto := B("curto")
	if clipHTML(curto, 100) != curto {
		t.Fatal("cortou o que cabia")
	}
}
