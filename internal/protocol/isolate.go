package protocol

import "time"

// CapabilityIsolate (docs/isolar.md): o agente entende o job isolar e informa o isolamento no
// estado do check-in. Os anteriores recusam o job.
const CapabilityIsolate = "isolar-v1"

// Isolation: este computador está isolado da rede. Vai no estado de cada check-in enquanto dura.
type Isolation struct {
	JobID int64     `json:"job_id"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Proven: uma conexão de teste para fora foi recusada pela própria máquina.
	Proven bool `json:"proven,omitempty"`
	// Bait: ninguém pediu; o agente isolou porque uma isca foi mexida (docs/isca.md).
	Bait bool `json:"bait,omitempty"`
}
