package protocol

import "time"

// "O que mudou neste computador" (docs/meu-computador.md): o que entrou, saiu e foi feito nos últimos dias, para
// quem o usa. O servidor já sabe tudo isto; a Central só mostra.
const (
	SelfServiceChangesPath = "/api/v1/agent/selfservice/changes"
	ChangesDays            = 30
	MaxChanges             = 80
)

// Quem pediu (SelfServiceChange.By). Vazio: não foi pelo patchd (o programa se atualizou sozinho, por exemplo).
const (
	ChangeByIT    = "ti"
	ChangeByYou   = "voce"
	ChangeByOther = "outra" // outra pessoa, pela Central deste computador: o nome não vai
)

// SelfServiceChange é uma mudança.
type SelfServiceChange struct {
	At     time.Time `json:"at"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	By     string    `json:"by,omitempty"`
}

// SelfServiceChanges é a resposta de SelfServiceChangesPath, a mais nova primeiro.
type SelfServiceChanges struct {
	Changes []SelfServiceChange `json:"changes"`
	More    int                 `json:"more,omitempty"` // as que não couberam
	// Since: o servidor só conhece o computador desde então, menos que ChangesDays. Ausente: os dias todos.
	Since *time.Time `json:"since,omitempty"`
}
