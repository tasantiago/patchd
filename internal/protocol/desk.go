package protocol

import (
	"net/url"
	"strings"
)

// ServiceDesk é o sistema de chamados da instituição (docs/itsm.md): a Central só leva a pessoa até ele,
// com os dados do computador prontos para copiar.
type ServiceDesk struct {
	Name  string     `json:"name"`
	URL   string     `json:"url"`
	Facts []DeskFact `json:"facts,omitempty"`
	// Fill: o mesmo endereço, ainda com DeskSummary onde entra o que a Central conferiu (docs/resolver.md).
	// Quem preenche é a Central: o texto não passa pelo servidor. Vazio: o endereço não pede o resumo, ou o
	// servidor é anterior. URL já vai sem o campo, e é o que a Central anterior abre.
	Fill string `json:"fill,omitempty"`
}

// DeskSummary: o campo do resumo, no endereço do sistema de chamados.
const DeskSummary = "{resumo}"

// maxDeskSummary: o resumo já escrito para o endereço, em bytes. Há servidor que recusa a página inteira
// quando o que vem depois do "?" passa de 2048 (o padrão do IIS).
const maxDeskSummary = 1500

// DeskFill põe o resumo no endereço. O que não couber sai do fim, uma linha de cada vez: o começo é o que
// diz qual é o problema, e o texto inteiro está na tela, para copiar.
func DeskFill(address, summary string) string {
	return strings.ReplaceAll(address, DeskSummary, deskEscape(summary))
}

func deskEscape(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for n := len(lines); n > 0; n-- {
		if s := DeskEscape(strings.TrimSpace(strings.Join(lines[:n], "\n"))); len(s) <= maxDeskSummary {
			return s
		}
	}
	r := []rune(lines[0]) // uma linha só, enorme
	for len(DeskEscape(string(r))) > maxDeskSummary {
		r = r[:len(r)*3/4]
	}
	return DeskEscape(string(r))
}

// DeskEscape escreve um valor para dentro de um endereço, com o espaço como %20 (há formulário que mostra
// o "+").
func DeskEscape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// DeskFact é uma linha dos dados do computador ("Patrimônio", "900001").
type DeskFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}
