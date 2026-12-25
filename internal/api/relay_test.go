package api_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

// docs/rele.md: o check-in guarda por onde a máquina falou (pela porta só de agentes, o relé,
// ou pela de dentro), e o Resumo da máquina mostra.
func TestCheckinPeloRele(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	st.CreateEnrollmentToken(ctx, hash, "t", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	rele := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context()))) })
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC()})
	if v, _ := st.CheckinRelay(ctx, m.MachineID); v != nil {
		t.Fatalf("antes do check-in: %v", *v)
	}
	envia(rele, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	if v, _ := st.CheckinRelay(ctx, m.MachineID); v == nil || !*v {
		t.Errorf("pelo relé: %v", v)
	}
	envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo)
	if v, _ := st.CheckinRelay(ctx, m.MachineID); v == nil || *v {
		t.Errorf("de dentro: %v", v)
	}

	const conhecida = "60ef97e4-0001" // a máquina que o compliance de teste conhece
	if b := pagina(h, "GET", "/painel/maquinas/"+conhecida, sessaoAdmin, nil).Body.String(); strings.Contains(b, "<dt>Rede</dt>") {
		t.Error("sem check-in desde a 0064, sem a linha")
	}
	st.SetCheckinRelay(ctx, conhecida, true)
	if b := pagina(h, "GET", "/painel/maquinas/"+conhecida, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "<dt>Rede</dt><dd>fora da rede (pelo relé na nuvem)</dd>") {
		t.Errorf("máquina fora da rede:\n%s", b)
	}
}

// O relé (Parâmetros › Agentes) vai no check-in; vazio, vai vazio (o agente esquece o que
// tinha); sem o serviço de parâmetros, nem vai (o agente mantém).
func TestReleNoCheckin(t *testing.T) {
	for valor, quer := range map[string]string{"203.0.113.10:8443": "203.0.113.10:8443", "": "", "lixo": ""} {
		h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.RelayKey: valor}))
		tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
		st.CreateEnrollmentToken(context.Background(), hash, "t", time.Now().Add(time.Hour), 1)
		m := registra(t, h, tok)
		corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC()})
		var resp protocol.CheckinResponse
		_ = json.Unmarshal(envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo).Body.Bytes(), &resp)
		if resp.Relay == nil || resp.Relay.Addr != quer {
			t.Errorf("%q: %+v", valor, resp.Relay)
		}
	}
	h, st, _ := ambientePaginas(t)
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	st.CreateEnrollmentToken(context.Background(), hash, "t", time.Now().Add(time.Hour), 1)
	m := registra(t, h, tok)
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC()})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); strings.Contains(r.Body.String(), `"relay"`) {
		t.Error("sem parâmetros, o relé não vai")
	}
}

// Um token só (pedido de 25/12/2026): o mesmo registra pela porta de dentro e pela do relé, com a validade e a quantidade de qualquer um, e o
// endereço do relé vai no comando quando ele existe. Dados fictícios.
func TestTokenUnicoValeDosDoisLados(t *testing.T) {
	const aba = "/painel/configuracao?aba=agente"
	for nome, c := range map[string]struct {
		rele, usos, lista string
	}{
		"com o relé":             {"203.0.113.10:8443", "51", "2 de 51"},
		"com o relé, sem limite": {"203.0.113.10:8443", "0", "2 de ilimitados"},
		"sem o relé":             {"", "2", "2 de 2"},
	} {
		h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.RelayKey: c.rele}))
		b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
		if strings.Contains(b, `name="onde"`) || strings.Contains(b, `name="rele"`) || strings.Contains(b, "quem tiver o instalador registra um computador de qualquer lugar") != (c.rele != "") {
			t.Errorf("%s: o formulário", nome)
		}
		// Os campos de quando havia três tipos, numa página que ficou aberta, não mudam nada.
		r := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"notebooks"}, "validade": {"720"}, "usos": {c.usos}, "onde": {"interna"}, "rele": {"1"}})
		b = r.Body.String()
		if r.Code != http.StatusOK || strings.Contains(b, " -relay "+cmp.Or(c.rele, "-")) != (c.rele != "") || strings.Contains(b, "Vale dentro da rede e fora dela") != (c.rele != "") {
			t.Fatalf("%s: %d\n%s", nome, r.Code, b)
		}
		tok := regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
		if l, _ := st.EnrollmentTokens(context.Background()); len(l) != 1 || strconv.Itoa(l[0].MaxUses) != c.usos || time.Until(l[0].ExpiresAt) < 719*time.Hour {
			t.Fatalf("%s: %+v", nome, l)
		}
		for i, porta := range []http.Handler{h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context()))) })} {
			corpo, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v", Evidence: protocol.IdentityEvidence{InstallID: fmt.Sprintf("guid-%d", i), Hostname: fmt.Sprintf("nb-%d", i), OSFamily: "windows"}})
			if r := envia(porta, "POST", "/api/v1/enroll", tok, corpo); r.Code != http.StatusCreated {
				t.Fatalf("%s, pelo relé %t: %d %s", nome, i == 1, r.Code, r.Body)
			}
		}
		if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<td class="num">`+c.lista) {
			t.Errorf("%s: os usos na lista:\n%s", nome, b)
		}
	}
	// A quantidade e a validade que não existem são recusadas, com o relé ou sem ele.
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.RelayKey: "203.0.113.10:8443"}))
	for _, f := range []url.Values{{"validade": {"24"}, "usos": {"-1"}}, {"validade": {"24"}, "usos": {"abc"}}, {"validade": {"24"}, "usos": {"10001"}}, {"validade": {"5"}, "usos": {"1"}}} {
		if r := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, f); r.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", f, r.Code)
		}
	}
	if l, _ := st.EnrollmentTokens(context.Background()); len(l) != 0 {
		t.Errorf("criou assim mesmo: %+v", l)
	}
}
