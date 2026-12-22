package helpdesk

import (
	"cmp"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
)

// Playbook é o roteiro de um assunto: por onde começar e as correções rápidas que costumam
// resolver. Curto de propósito: é para quem está com a pessoa no telefone.
type Playbook struct {
	Steps []string
	Fixes []string // jobs.QuickFix*, na ordem de tentar
}

// Suspicious é o assunto do possível golpe ou vírus: passa na frente dos outros.
const Suspicious = "suspeito"

var playbooks = map[string]Playbook{
	"internet": {[]string{
		"Veja se é só com ela: outros pedidos do mesmo prédio, ou um colega ao lado.",
		"Só um site não abre? Quase sempre é o site, ou o relógio errado.",
		"Nada abre: peça para conferir o cabo ou o Wi-Fi e olhe a rede e o DNS no diagnóstico.",
	}, []string{jobs.QuickFixDNS, jobs.QuickFixServices, jobs.QuickFixClock}},
	"impressora": {[]string{
		"Pergunte qual impressora e se outra pessoa imprime nela: se não, o problema é a impressora ou o papel.",
		"Só ela não imprime: destrave a impressão e peça para mandar de novo.",
		"A impressora sumiu da lista: reaplique as políticas e peça para sair e entrar na conta.",
	}, []string{jobs.QuickFixPrint, jobs.QuickFixPolicy}},
	"lento": {[]string{
		"No diagnóstico, veja o que mais usa processador e memória agora, e o espaço em disco.",
		"Há quantos dias está ligado? Muitos: combine um reinício.",
		"Disco com erro no diagnóstico: encaminhe ao N2 antes que pare de vez.",
		"Começou de repente: veja na linha do tempo o que entrou ou mudou no computador.",
	}, nil},
	"programa": {[]string{
		"Peça o nome do programa e o texto da mensagem de erro.",
		"Na linha do tempo, veja se ele ou o Windows foi atualizado há pouco.",
		"Confira em Programas a versão instalada; se há uma nova aprovada, a pessoa atualiza pela Central.",
	}, []string{jobs.QuickFixPolicy}},
	"acesso": {[]string{
		"Confirme quem é a pessoa antes de mexer em senha: ligue para o ramal que está no cadastro, não para o que ela informou.",
		"Senha certa e recusada no domínio: relógio errado é causa comum.",
		"Conta bloqueada ou senha vencida se resolve no diretório, não no computador. O diagnóstico diz a situação da conta de quem está conectado.",
		"O sistema pede certificado digital, ou a pessoa não consegue assinar: o diagnóstico diz se o dela venceu. O token tem de estar ligado.",
	}, []string{jobs.QuickFixClock, jobs.QuickFixPolicy}},
	Suspicious: {[]string{
		"Peça para não clicar em mais nada, não digitar senha e não desligar o computador.",
		"Pergunte o que ela viu e se chegou a clicar, abrir um anexo ou digitar a senha. Se digitou: troque a senha já, por outro computador.",
		"Em Segurança, veja se o antivírus e o firewall estão ligados; na linha do tempo, se entrou programa ou administrador novo.",
		"Alguém está mexendo no computador agora, ou pediu acesso remoto por telefone? Bloqueie a tela e veja se há programa de acesso remoto em Programas.",
		"Arquivos mudando de nome, ou certeza de invasão: o administrador isola o computador da rede agora, em Segurança › Isolar da rede. Não espere o fim da conversa.",
		"Encaminhe ao N2 com o que ela contou, mesmo que pareça nada: em Segurança › Investigar, ele vê o que inicia sozinho no computador.",
	}, []string{jobs.QuickFixLock}},
	"equipamento": {[]string{
		"Peça para desligar e ligar o equipamento e trocar a porta ou o cabo.",
		"Funciona em outro computador? Se não, é troca.",
		"Peça o número do patrimônio da peça antes de ir.",
	}, nil},
}

// PlaybookFor: o roteiro do assunto; ok falso: não há (o assunto "outro").
func PlaybookFor(category string) (Playbook, bool) {
	p, ok := playbooks[category]
	return p, ok
}

// Canned é uma resposta pronta. {nome} vira o primeiro nome de quem pediu.
type Canned struct {
	ID          int64
	Title, Text string
}

// DefaultCanned: as que aparecem enquanto a instituição não cadastra as dela.
var DefaultCanned = []Canned{
	{-1, "Já estamos vendo", "Olá, {nome}. Recebemos o seu pedido e já estamos olhando. Aviso aqui assim que tiver novidade."},
	{-2, "Tente de novo", "Olá, {nome}. Fizemos um ajuste no seu computador. Pode tentar de novo e me dizer aqui se deu certo?"},
	{-3, "Precisa reiniciar", "Olá, {nome}. Para concluir, o computador precisa reiniciar. Salve o que estiver aberto e reinicie quando puder."},
	{-4, "Preciso de mais detalhes", "Olá, {nome}. Para ajudar, preciso saber: desde quando acontece, e qual é o texto da mensagem que aparece?"},
	{-6, "Mande a tela", "Olá, {nome}. Pode me mostrar a mensagem? Aqui na Central, no seu pedido, abra “Mostrar a tela à TI”. Você confere a foto antes de mandar."},
	{-5, "Vamos até aí", "Olá, {nome}. Este caso precisa de alguém no local. Vamos até a sua mesa; qual é o melhor horário?"},
}

// Fill põe o nome na resposta pronta.
func (c Canned) Fill(person string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(person), " ")
	if _, user, ok := strings.Cut(first, `\`); ok { // só a conta: DOMINIO\usuario
		first = user
	}
	return strings.ReplaceAll(c.Text, "{nome}", cmp.Or(first, "tudo bem"))
}
