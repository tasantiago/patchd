package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// TestLimitePorMaquinaNaAPI (Aula 20.5): o 11º inventário seguido da mesma máquina leva 429
// com Retry-After; a outra máquina e o check-in seguem.
func TestLimitePorMaquinaNaAPI(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(context.Background(), hash, "teste", time.Now().Add(time.Hour), 2)
	m1 := registra(t, h, tok)
	m2 := registra(t, h, tok) // mesma evidência: outra máquina (o clone vira alerta)
	for i := range 10 {
		if r := envia(h, "POST", "/api/v1/agent/inventory", m1.Credential, inventario(t, "26.0"+string(rune('0'+i)))); r.Code == http.StatusTooManyRequests {
			t.Fatalf("inventário %d recusado dentro da rajada", i+1)
		}
	}
	r := envia(h, "POST", "/api/v1/agent/inventory", m1.Credential, inventario(t, "26.99"))
	if r.Code != http.StatusTooManyRequests || r.Header().Get("Retry-After") != "180" {
		t.Fatalf("11º inventário: %d Retry-After=%q %s", r.Code, r.Header().Get("Retry-After"), r.Body)
	}
	if r := envia(h, "POST", "/api/v1/agent/inventory", m2.Credential, inventario(t, "26.01")); r.Code == http.StatusTooManyRequests {
		t.Error("a outra máquina pagou pela primeira")
	}
	if r := envia(h, "POST", "/api/v1/agent/checkin", m1.Credential, []byte(`{"inventory_hash":""}`)); r.Code == http.StatusTooManyRequests {
		t.Error("o check-in pagou pelos inventários")
	}
}

// Um atendimento: oito pedidos seguidos no mesmo computador, e cada um muda o inventário. Todos os relatórios passam, e o resultado não fica preso
// atrás deles.
func TestPedidosSeguidosNaAPI(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	_, priv, _ := jobs.GenerateKey()
	n := 0
	relatorio := func() int {
		n++
		return envia(h, "POST", "/api/v1/agent/inventory", m.Credential, inventario(t, "26."+strconv.Itoa(100+n))).Code
	}
	for i := range 8 {
		id, _ := st.NextJobID(ctx)
		agora := time.Now().UTC()
		env, err := jobs.Sign(priv, jobs.Job{ID: id, MachineID: m.MachineID, Type: jobs.TypeRescan, IssuedAt: agora, NotAfter: agora.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: m.MachineID, Type: jobs.TypeRescan, Signed: env, CreatedBy: "teste", NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: agora, Capabilities: []string{protocol.CapabilityJobs}})
		var resp protocol.CheckinResponse
		if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); json.Unmarshal(r.Body.Bytes(), &resp) != nil || len(resp.Jobs) != 1 {
			t.Fatalf("pedido %d não foi entregue: %d %s", i+1, r.Code, r.Body)
		}
		for range 3 {
			if code := relatorio(); code == http.StatusTooManyRequests {
				t.Fatalf("pedido %d: o relatório %d foi recusado", i+1, n)
			}
		}
	}
	for range 10 { // o de sempre continua valendo depois
		_ = relatorio()
	}
	if code := relatorio(); code != http.StatusTooManyRequests {
		t.Errorf("sem pedido novo, o limite não voltou: %d", code)
	}
}

// Com a sessão aberta, os quadros não gastam o limite geral do computador, nem param quando ele acaba; sem sessão, a rota da tela é como as
// outras.
func TestATelaRemotaTemOLimiteDela(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.ScreenKey: "1"}), api.WithJobKey(priv))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(t.Context(), hash, "teste", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v-teste", SentAt: time.Now(), Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityScreen}})
	contata := func() int { return envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo).Code }
	if c := contata(); c != http.StatusOK {
		t.Fatal(c)
	}
	r := pagina(h, "POST", "/painel/maquinas/"+m.MachineID+"/tela", sessaoAdmin, url.Values{"motivo": {"conferir a mensagem de erro"}, "modo": {"ver"}, "minutos": {"15"}, "largura": {"0"}})
	s, ok := strings.CutPrefix(local(r), "/painel/tela/")
	if !ok {
		t.Fatal(local(r))
	}
	quadro := func() int {
		c, _ := enviaTela(t, h, m.Credential, s, protocol.ScreenStateActive, quadroJPEG(t, 64, 36), protocol.ScreenHeaderSize, "1920x1080", protocol.ScreenHeaderFrame, "64x36")
		return c
	}
	for i := range 50 {
		if c := quadro(); c != http.StatusOK {
			t.Fatalf("quadro %d: %d", i, c)
		}
	}
	n := 0
	for contata() == http.StatusOK {
		if n++; n > 200 {
			t.Fatal("o limite geral não chega")
		}
	}
	if n < 50 {
		t.Errorf("os quadros gastaram o limite geral: só %d contatos", n)
	}
	if c := quadro(); c != http.StatusOK {
		t.Errorf("sem ficha no geral, a tela parou: %d", c)
	}
	pagina(h, "POST", "/painel/tela/"+s+"/encerrar", sessaoAdmin, nil)
	if c := quadro(); c != http.StatusTooManyRequests {
		t.Errorf("sem sessão aberta, a rota da tela foge do limite: %d", c)
	}
}
