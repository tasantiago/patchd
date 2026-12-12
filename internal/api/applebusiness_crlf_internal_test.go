package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// O navegador conta cada quebra de linha de um <textarea> como um caractere no maxlength, mas
// manda CRLF (dois). O motivo da exceção (400) e as descrições (4000) chegam com LF: o texto que
// coube no formulário cabe no limite do servidor.
func TestQuebrasDoTextareaDoAppleComoNoFormulario(t *testing.T) {
	linha := strings.Repeat("é", 39)
	motivo := strings.Repeat(linha+"\r\n", 9) + linha + "x" // 400 caracteres no formulário (9 quebras de 1)
	form := url.Values{"description": {motivo}, "metadata": {"a\r\nb"}}
	r := httptest.NewRequest(http.MethodPost, "/painel/apple/acoes/exception", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	in, err := (&api{}).appleReadInput(httptest.NewRecorder(), r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(in.Description, "\r") || utf8.RuneCountInString(in.Description) != 400 || in.Metadata != "a\nb" {
		t.Errorf("descrição %d caracteres, CR: %v; metadata %q", utf8.RuneCountInString(in.Description), strings.Contains(in.Description, "\r"), in.Metadata)
	}
}
