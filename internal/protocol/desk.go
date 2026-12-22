package protocol

// ServiceDesk é o sistema de chamados da instituição (docs/itsm.md): a Central só leva a pessoa até ele,
// com os dados do computador prontos para copiar.
type ServiceDesk struct {
	Name  string     `json:"name"`
	URL   string     `json:"url"`
	Facts []DeskFact `json:"facts,omitempty"`
}

// DeskFact é uma linha dos dados do computador ("Patrimônio", "900001").
type DeskFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}
