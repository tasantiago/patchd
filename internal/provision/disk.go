package provision

import (
	"fmt"
	"strings"
)

// Disk é um disco: o que o parque conhecia no computador, ou o que o pen drive encontrou nele.
type Disk struct {
	ID    string `json:"id,omitempty"`     // o que o fabricante gravou (wwid ou série). Vazio: ele não diz
	Model string `json:"modelo,omitempty"` // no Linux e no Mac, o agente não informa
	Bytes uint64 `json:"bytes,omitempty"`  // do que o parque conhecia, é o do maior volume: o disco tem ao menos isso
	Empty bool   `json:"vazio,omitempty"`  // sem nada gravado no começo
}

// key distingue um disco de outro. Sem identificador, vale o modelo com o tamanho.
func (d Disk) key() string {
	if d.ID != "" {
		return d.ID
	}
	return fmt.Sprintf("%s|%d", modelKey(d.Model), d.Bytes)
}

func (d Disk) String() string {
	var l []string
	if d.Model != "" {
		l = append(l, d.Model)
	}
	if d.Bytes > 0 {
		l = append(l, fmt.Sprintf("%d GB", d.Bytes/1e9))
	}
	if d.ID != "" {
		l = append(l, "identificador "+d.ID)
	}
	if d.Empty {
		l = append(l, "vazio")
	}
	return strings.Join(l, ", ")
}

// modelKey: só letras e números, sem o barramento que o Windows põe na frente.
func modelKey(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, strings.ToUpper(s))
	return strings.TrimPrefix(strings.TrimPrefix(s, "NVME"), "ATA")
}

// SameModel: cada sistema corta o nome num lugar (o Linux, em 16 letras no SATA). Nome curto demais não prova que é outro.
func SameModel(a, b string) bool {
	a, b = modelKey(a), modelKey(b)
	if len(a) > len(b) {
		a, b = b, a
	}
	return len(a) < 4 || strings.Contains(b, a)
}

// Expected: o disco pode ser um dos que o parque conhecia no computador. Sem conhecer nenhum, ou com o disco vazio, não há o que estranhar.
func Expected(d Disk, known []Disk) bool {
	if d.Empty || d == (Disk{}) || len(known) == 0 {
		return true
	}
	for _, k := range known {
		if SameModel(d.Model, k.Model) && (d.Bytes == 0 || d.Bytes >= k.Bytes) {
			return true
		}
	}
	return false
}
