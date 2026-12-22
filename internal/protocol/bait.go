package protocol

import (
	"strings"
	"time"
)

// CapabilityBait (docs/isca.md): o agente põe as iscas contra sequestro de arquivos, se o servidor
// mandar, e avisa quando alguma muda.
const CapabilityBait = "isca-v1"

// BaitPolicy vai na resposta do check-in a quem anuncia CapabilityBait. Ausente: desligado.
type BaitPolicy struct {
	On bool `json:"on"`
	// Isolate: o agente isola o computador da rede na hora, sem esperar ninguém.
	Isolate bool `json:"isolate,omitempty"`
}

// BaitHit: as iscas de uma pasta foram mexidas como faz um programa que sequestra arquivos. Vai no
// estado do check-in até 24 horas depois; o servidor reconhece o que já guardou pela hora.
type BaitHit struct {
	At      time.Time    `json:"at"`
	Folder  string       `json:"folder"`            // a pasta das iscas
	What    []string     `json:"what"`              // o que mudou: "contas-2026.xlsx: conteúdo trocado"
	Writers []BaitWriter `json:"writers,omitempty"` // quem mais gravava no disco naquela hora
	// Isolated: o agente isolou o computador. Error: por que não, se era para isolar.
	Isolated bool   `json:"isolated,omitempty"`
	Error    string `json:"error,omitempty"`
}

// BaitWriter: um processo que gravava muito naquela hora. É uma pista, não uma prova.
type BaitWriter struct {
	Name  string `json:"name"`
	PID   uint32 `json:"pid"`
	Bytes uint64 `json:"bytes"` // no último minuto, ou menos
}

// Limites das iscas: o agente e o servidor cortam (Clip).
const (
	MaxBaitHits    = 5
	MaxBaitWhat    = 10
	MaxBaitWriters = 5
	maxBaitText    = 260
)

// ClipBaitHits corta as listas e os textos nos limites, e tira o que não tem hora.
func ClipBaitHits(l []BaitHit) []BaitHit {
	var out []BaitHit
	line := func(s string) string { return diagLine(s, maxBaitText) }
	for _, h := range l {
		if h.At.IsZero() || len(out) == MaxBaitHits {
			continue
		}
		c := BaitHit{At: h.At.UTC().Truncate(time.Second), Folder: line(h.Folder), Isolated: h.Isolated, Error: line(h.Error)}
		for _, w := range clipList(h.What, MaxBaitWhat) {
			if w = line(w); strings.TrimSpace(w) != "" {
				c.What = append(c.What, w)
			}
		}
		for _, w := range clipList(h.Writers, MaxBaitWriters) {
			c.Writers = append(c.Writers, BaitWriter{Name: line(w.Name), PID: w.PID, Bytes: w.Bytes})
		}
		out = append(out, c)
	}
	return out
}
