package telegram

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"
)

// A formatação das mensagens: o parse_mode HTML do Telegram (negrito, itálico, código,
// bloco de código, citação). Todo texto que vem de fora (nome de máquina, de programa, de
// usuário, a saída de um comando) passa por Esc: um nome com "<a href=...>" vira texto, não
// um link. O tipo HTML marca o texto já pronto; SendMessage e EditMessageText só aceitam ele.

// HTML: texto no formato do Telegram, com o que veio de fora já escapado.
type HTML string

// Esc escapa o texto para o HTML do Telegram (só &, < e > são especiais nele).
func Esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// Plain: o texto sem formatação nenhuma.
func Plain(s string) HTML { return HTML(Esc(s)) }

// Fmt monta a mensagem pelo modelo (o HTML fixo do código) com os argumentos escapados: os
// textos (string, error, fmt.Stringer) passam por Esc; os HTML entram como estão; números e
// o resto ficam como o fmt os mostra.
func Fmt(format HTML, args ...any) HTML {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case HTML:
			out[i] = string(v)
		case string:
			out[i] = Esc(v)
		case error:
			out[i] = Esc(v.Error())
		case fmt.Stringer:
			out[i] = Esc(v.String())
		default:
			out[i] = a
		}
	}
	return HTML(fmt.Sprintf(string(format), out...))
}

// B, I, Code, Pre: o texto de fora, escapado, em negrito, itálico, código e bloco de código.
func B(s string) HTML    { return HTML("<b>" + Esc(s) + "</b>") }
func I(s string) HTML    { return HTML("<i>" + Esc(s) + "</i>") }
func Code(s string) HTML { return HTML("<code>" + Esc(s) + "</code>") }
func Pre(s string) HTML  { return HTML("<pre>" + Esc(s) + "</pre>") }

// Join junta os pedaços com o separador.
func Join(parts []HTML, sep HTML) HTML {
	s := make([]string, len(parts))
	for i, p := range parts {
		s[i] = string(p)
	}
	return HTML(strings.Join(s, string(sep)))
}

// ClipHTML corta a mensagem no limite do Telegram (contado no texto que aparece, sem as tags)
// sem partir uma tag nem uma entidade, e fecha as tags que ficaram abertas.
func ClipHTML(h HTML) HTML { return clipHTML(h, MaxText) }

func clipHTML(h HTML, max int) HTML {
	s := string(h)
	if utf8.RuneCountInString(StripHTML(h)) <= max {
		return h
	}
	var b strings.Builder
	var open []string
	visible := 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '<':
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				i = len(s)
				continue
			}
			tag := s[i : i+end+1]
			name := strings.ToLower(strings.TrimLeft(strings.Fields(strings.Trim(tag, "<>/"))[0], "/"))
			if strings.HasPrefix(tag, "</") {
				if n := len(open); n > 0 && open[n-1] == name {
					open = open[:n-1]
				}
			} else {
				open = append(open, name)
			}
			b.WriteString(tag)
			i += end + 1
		case '&':
			end := strings.IndexByte(s[i:], ';')
			if end < 0 || end > 10 {
				end = 0
			}
			if visible >= max-1 {
				i = len(s)
				continue
			}
			b.WriteString(s[i : i+end+1])
			visible++
			i += end + 1
		default:
			if visible >= max-1 {
				i = len(s)
				continue
			}
			_, size := utf8.DecodeRuneInString(s[i:])
			b.WriteString(s[i : i+size])
			visible++
			i += size
		}
	}
	b.WriteString("…")
	for j := len(open) - 1; j >= 0; j-- {
		b.WriteString("</" + open[j] + ">")
	}
	return HTML(b.String())
}

// StripHTML: o texto que aparece (sem as tags, com as entidades desfeitas). É o que vai se o
// Telegram recusar a marcação.
func StripHTML(h HTML) string {
	s := string(h)
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		end := strings.IndexByte(s[i:], '>')
		if end < 0 {
			break
		}
		s = s[i+end+1:]
	}
	return html.UnescapeString(b.String())
}

// Link: o texto (escapado) com o endereço (escapado também nas aspas, que fecham o atributo).
// Só para endereços do próprio patchd (o painel).
func Link(href, text string) HTML {
	return HTML(`<a href="` + html.EscapeString(href) + `">` + Esc(text) + `</a>`)
}
