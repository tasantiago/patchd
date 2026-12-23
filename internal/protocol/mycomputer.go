package protocol

import "time"

// "Meu computador" (docs/meu-computador.md): o que quem usa a máquina precisa saber dela, em palavras
// de quem não é da TI. O agente lê e responde pelo canal local: nada disto vai ao servidor.

// Como o servidor libera a aba (SelfServiceCatalog.MyComputer). Vazio: desligada, ou servidor anterior.
const (
	MyComputerOn      = "ligado"
	MyComputerBalloon = "avisos" // e o ícone avisa do que precisa de ação
)

// Níveis de um item.
const (
	MyAct  = "agir"    // já atrapalha, ou vai atrapalhar em dias
	MyWarn = "atencao" // convém ver
	MyFine = "ok"
)

// MyComputer é o retrato para a própria pessoa.
type MyComputer struct {
	At    time.Time `json:"at"`
	Items []MyItem  `json:"items"`
}

// MyNetwork é a rede vista pelo agente, lida na hora para "Resolver um problema" (docs/resolver.md): se há
// caminho para fora, e se o servidor da TI responde. Nada disto vai ao servidor.
type MyNetwork struct {
	Network *DiagNetwork `json:"network,omitempty"`
	Server  *DiagServer  `json:"server,omitempty"`
}

// MyItem é uma coisa conferida. Tab: a aba da Central que ajuda a resolver ("ajuda", "reinicio").
type MyItem struct {
	ID    string `json:"id"`
	Level string `json:"level"`
	Title string `json:"title"`
	Do    string `json:"do,omitempty"`
	Tab   string `json:"tab,omitempty"`
	// Notify: hoje é dia de o ícone avisar disto (com MyComputerBalloon). Quem decide é a data, não o que
	// já foi dito: o ícone reinicia a cada login, e avisar todo dia por um mês ensina a ignorar.
	Notify bool `json:"notify,omitempty"`
}
