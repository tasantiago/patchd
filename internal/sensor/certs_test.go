package sensor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A resposta da máquina é a do pior certificado; o renovado e o de rotina não entram; o filtro é por
// nome ou emissor.
func TestPerguntaCertificados(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	dia := 24 * time.Hour
	var lista []protocol.DiagCert
	var falha error
	s := Sensors{Certs: func(context.Context, time.Time) ([]protocol.DiagCert, error) { return lista, falha }}
	pergunta := func(filtro string) jobs.QueryAnswer { return s.certs(t.Context(), filtro, agora) }
	if a := pergunta(""); a.Value != jobs.CertsNone || len(a.Items) != 0 {
		t.Errorf("%+v", a)
	}
	ana := protocol.DiagCert{Person: `EXEMPLO\ana.souza`, Name: "ANA DE SOUZA", Issuer: "AC Exemplo", ICP: true, Until: agora.Add(45*dia + time.Hour)}
	velho := ana
	velho.Until = agora.Add(-9 * dia)
	pc := protocol.DiagCert{Name: "pc-900001.exemplo.local", Issuer: "AC Interna", Until: agora.Add(200 * dia)}
	lista = []protocol.DiagCert{pc}
	if a := pergunta(""); a.Value != jobs.CertsFine || a.Items[0].Source != "do computador" || a.Items[0].Note != "válido" || a.Items[0].User != "" {
		t.Errorf("%+v", a)
	}
	lista = []protocol.DiagCert{ana, pc, velho, {Name: "id", Issuer: "MS-Organization-Access", Until: agora.Add(-dia)}}
	a := pergunta("")
	if a.Value != jobs.CertsSoon || len(a.Items) != 2 || a.Items[0].Note != "vence em 45 dia(s)" || a.Items[0].Source != "ICP-Brasil" || a.Items[0].Version != "05/02/2027" {
		t.Errorf("%+v", a)
	}
	lista = append(lista, protocol.DiagCert{Person: `EXEMPLO\bia`, Name: "BIA", Issuer: "AC Interna", Until: agora.Add(-dia)})
	if a := pergunta(""); a.Value != jobs.CertsExpired || !strings.Contains(a.Extra, "3 certificado(s), 1 vencido(s), 1 vencendo") {
		t.Errorf("%+v", a)
	}
	if a := pergunta("interna"); a.Value != jobs.CertsExpired || len(a.Items) != 2 || a.Items[1].Source != "outro emissor" {
		t.Errorf("%+v", a)
	}
	if a := pergunta("xyz"); a.Value != "não encontrado" {
		t.Errorf("%+v", a)
	}
	falha = errors.New("de EXEMPLO\\caio: negado")
	if a := pergunta(""); a.Value != jobs.CertsExpired || !strings.Contains(a.Extra, "não deu para ler tudo") {
		t.Errorf("em parte: %+v", a)
	}
	lista = nil
	if a := pergunta(""); a.Value != "erro ao listar" {
		t.Errorf("%+v", a)
	}
	if a := (Sensors{}).Answer(t.Context(), jobs.QueryParams{Sensor: jobs.SensorCerts}); a.Value != NotApplicable {
		t.Errorf("fora do Windows: %+v", a)
	}
	if err := (jobs.QueryParams{Sensor: jobs.SensorCerts, Arg: strings.Repeat("x", 101)}).Validate(); err == nil {
		t.Error("filtro longo demais")
	}
}
