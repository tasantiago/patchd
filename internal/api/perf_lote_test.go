package api_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Uma amostra ruim não derruba o lote de desempenho: o relógio que volta (NTP depois de
// hibernar) deixa amostras repetidas e fora de ordem, e uma medida quebrada (NaN) acontece. As
// boas ficam, em ordem e sem repetição; antes, o lote inteiro (até 24 h) era descartado.
func TestLoteDeDesempenhoComAmostraRuim(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 5)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Minute)
	min := func(n int) time.Time { return agora.Add(-time.Duration(n) * time.Minute) }
	lote := []protocol.PerfSample{
		{At: min(6), CPU: 10, Mem: 20},
		{At: min(5), CPU: 11, Mem: 20},
		{At: min(4), CPU: math.NaN(), Mem: 20}, // medida quebrada: sai só ela
		{At: min(3), CPU: 13, Mem: 20},
		{At: min(5), CPU: 99, Mem: 20},                                       // o relógio voltou: repetida (fica a primeira)
		{At: min(2), CPU: 14, Mem: 20, Disks: map[string]float64{"C:": 150}}, // volume inválido: sai só o volume (B9d)
		{At: min(1), CPU: 15, Mem: 20},
		{At: min(8), CPU: 9, Mem: 20}, // fora de ordem: entra no lugar
	}
	b, err := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Perf: lote})
	if err != nil {
		// NaN não vira JSON: o agente nunca manda; o teste confere o servidor direto.
		b, _ = json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Perf: append(lote[:2:2], lote[3:]...)})
	}
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
	got, err := st.PerfSamples(ctx, m.MachineID, agora.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var cpu []float64
	for i, s := range got {
		if i > 0 && !s.At.After(got[i-1].At) {
			t.Fatalf("fora de ordem ou repetida: %+v", got)
		}
		cpu = append(cpu, s.CPU)
	}
	want := []float64{9, 10, 11, 13, 14, 15}
	if len(cpu) != len(want) {
		t.Fatalf("amostras gravadas: %v, queria %v", cpu, want)
	}
	for i := range want {
		if cpu[i] != want[i] {
			t.Fatalf("amostras gravadas: %v, queria %v", cpu, want)
		}
	}
}

// Um lote só acima do limite (todas válidas: um agente antigo, ou um que ficou mais de um dia
// sem falar com o servidor) derrubava o check-in com pânico ao registrar o descarte.
func TestLoteDeDesempenhoAcimaDoLimite(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 5)
	m := registra(t, h, tok)
	agora := time.Now().UTC().Truncate(time.Minute)
	lote := make([]protocol.PerfSample, protocol.MaxPerfSamples+1)
	for i := range lote {
		lote[i] = protocol.PerfSample{At: agora.Add(-time.Duration(len(lote)-i) * time.Minute), CPU: 5, Mem: 5}
	}
	b, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now().UTC(), Perf: lote})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, b); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
	got, _ := st.PerfSamples(ctx, m.MachineID, agora.Add(-48*time.Hour))
	if len(got) != protocol.MaxPerfSamples || !got[0].At.Equal(lote[1].At) {
		t.Fatalf("gravadas %d, a primeira %v (queria %d, a partir de %v)", len(got), got[0].At, protocol.MaxPerfSamples, lote[1].At)
	}
}
