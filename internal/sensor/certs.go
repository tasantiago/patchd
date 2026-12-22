package sensor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/certs"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// certSoon: com quanto tempo de antecedência o certificado entra em "vencendo". Mais que no
// diagnóstico: aqui é para a TI se programar.
const certSoon = 60 * 24 * time.Hour

// certs: os certificados digitais, do computador e de quem está com a sessão aberta, com o que vence
// marcado (jobs.SensorCerts). O já renovado e os que o Windows cria sozinho ficam de fora.
func (s Sensors) certs(ctx context.Context, filter string, now time.Time) jobs.QueryAnswer {
	if s.Certs == nil {
		return jobs.QueryAnswer{Value: NotApplicable}
	}
	list, err := s.Certs(ctx, now)
	extra := ""
	if err != nil {
		if len(list) == 0 {
			return jobs.QueryAnswer{Value: "erro ao listar", Extra: err.Error()}
		}
		extra = "; não deu para ler tudo: " + err.Error()
	}
	needle := strings.ToLower(filter)
	var items []protocol.AnswerItem
	expired, soon := 0, 0
	for _, c := range certs.Current(list) {
		if needle != "" && !strings.Contains(strings.ToLower(c.Name+"\n"+c.Issuer), needle) {
			continue
		}
		it := protocol.AnswerItem{Key: strings.ToLower(c.Name), Name: c.Name, Version: c.Until.Format("02/01/2006"), User: c.Person, Source: "outro emissor", Where: c.Issuer, Note: "válido"}
		switch {
		case c.ICP:
			it.Source = "ICP-Brasil"
		case c.Person == "":
			it.Source = "do computador"
		}
		switch left := c.Until.Sub(now); {
		case left <= 0:
			expired++
			it.Note = "vencido"
		case left <= certSoon:
			soon++
			it.Note = fmt.Sprintf("vence em %d dia(s)", int(left/(24*time.Hour)))
		}
		items = append(items, it)
	}
	out := jobs.QueryAnswer{Items: items, Value: jobs.CertsFine, Extra: fmt.Sprintf("%d certificado(s), %d vencido(s), %d vencendo em 60 dias", len(items), expired, soon) + extra}
	switch {
	case expired > 0:
		out.Value = jobs.CertsExpired
	case soon > 0:
		out.Value = jobs.CertsSoon
	case len(items) == 0 && needle != "":
		out.Value = "não encontrado"
	case len(items) == 0:
		out.Value = jobs.CertsNone
	}
	return out
}
