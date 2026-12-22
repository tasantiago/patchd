package protocol

import "strings"

// MaxHelpAsk: o tamanho de uma resposta curta às perguntas do assunto.
const MaxHelpAsk = 120

// HelpAsk é uma pergunta que quem atende faria na primeira resposta. Short é como a resposta aparece no
// pedido ("Impressora: a do corredor").
type HelpAsk struct{ Ask, Short string }

// helpAsks: poucas perguntas por assunto, todas opcionais, com as palavras de quem não é da TI. A
// resposta vai no texto do pedido: o servidor e os agentes de outra versão não precisam saber delas.
var helpAsks = map[string][]HelpAsk{
	"internet":    {{"Nenhum site abre, ou só alguns? Quais?", "Sites"}, {"Os colegas ao lado também estão sem?", "Colegas ao lado"}, {"É cabo ou Wi-Fi?", "Ligação"}},
	"impressora":  {{"Qual impressora, e onde ela fica?", "Impressora"}, {"Outra pessoa consegue imprimir nela?", "Outra pessoa imprime"}},
	"lento":       {{"Desde quando?", "Desde"}, {"Em tudo, ou só em algum programa? Qual?", "Onde"}},
	"programa":    {{"Qual programa?", "Programa"}, {"Que mensagem aparece na tela?", "Mensagem"}, {"Já funcionou neste computador? Até quando?", "Já funcionou"}},
	"acesso":      {{"Acesso a qual sistema, pasta ou site?", "Acesso a"}, {"Que mensagem aparece na tela?", "Mensagem"}},
	"suspeito":    {{"Por onde chegou: e-mail, mensagem, ligação, site?", "Chegou por"}, {"Você clicou, abriu algum arquivo ou digitou a senha?", "O que fez"}},
	"equipamento": {{"Qual equipamento?", "Equipamento"}, {"Ele liga, ou acende alguma luz?", "Liga"}},
}

// HelpAsks: as perguntas do assunto; vazio se não há.
func HelpAsks(category string) []HelpAsk { return helpAsks[category] }

// WithHelpAnswers junta as respostas ao texto, uma por linha, na ordem das perguntas. Sem resposta, a
// pergunta não aparece.
func WithHelpAnswers(category, text string, answers []string) string {
	for i, q := range helpAsks[category] {
		if i >= len(answers) {
			break
		}
		if v := strings.Join(strings.Fields(answers[i]), " "); v != "" {
			text += "\n" + q.Short + ": " + v
		}
	}
	return text
}

// HelpAskCategories: os assuntos que têm perguntas, na ordem da tela.
func HelpAskCategories() (ids []string) {
	for _, c := range HelpCategories {
		if len(helpAsks[c.ID]) > 0 {
			ids = append(ids, c.ID)
		}
	}
	return ids
}
