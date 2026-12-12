package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// O relatório do Autoatendimento lê os 500 pedidos mais recentes do período. Com mais (90
// dias num parque grande), os cartões (atendidos, concluídos, falhas) contavam só esses 500 e
// a página parecia o período inteiro. Agora ela avisa que a conta é sobre os mais recentes.
func TestRelatorioDoAutoatendimentoAvisaDoTeto(t *testing.T) {
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithThirdPartyManifest(thirdparty.NewLive(m)))
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	raw, _ := json.Marshal(jobs.ThirdPartyParams{App: "7zip", Version: "26.04", SHA256: strings.Repeat("a", 64), Size: 1, Installer: "exe", Args: []string{"/S"}})
	pede := func(n int) {
		for i := 0; i < n; i++ {
			if _, err := jobs.Issue(ctx, st, priv, jobs.Request{MachineID: maq.MachineID, Type: jobs.TypeThirdParty, TTL: time.Hour,
				By: `autoatendimento: EXEMPLO\ana`, Params: raw}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	pede(500)
	if b := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String(); strings.Contains(b, "mais recentes do período") {
		t.Error("com 500, avisou do teto")
	}
	pede(1)
	if b := pagina(h, "GET", "/painel/autoatendimento", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "500 pedidos mais recentes do período") {
		t.Error("com 501, a página não avisa que contou só os 500 mais recentes")
	}
}
