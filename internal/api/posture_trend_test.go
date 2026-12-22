package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/store"
)

// A evolução na página: refeita do histórico, com a diferença de cada conferência; sem mudança nenhuma,
// não aparece.
func TestEvolucaoDaSeguranca(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	checkinCom(t, h, cred, posturaWin(nil))
	ver := func() string {
		t.Helper()
		r := pagina(h, "GET", "/painel/seguranca", sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatal(r.Code)
		}
		return r.Body.String()
	}
	if b := ver(); strings.Contains(b, `id="evolucao"`) || strings.Contains(b, "<th>Desde") {
		t.Error("sem mudanças, sem evolução")
	}
	p, _, _ := st.Posture(ctx, maqWin)
	ha10 := agora.AddDate(0, 0, -10)
	if err := st.SavePosture(ctx, store.MachinePosture{MachineID: maqWin, Data: p.Data, Known: p.Known, ChangedAt: agora, SeenAt: agora}, []store.PostureEvent{
		{At: ha10, Check: posture.Firewall, From: posture.OK, To: posture.Bad, Worse: true},
		{At: agora.AddDate(0, 0, -2), Check: posture.Firewall, From: posture.Bad, To: posture.OK},
		{At: agora.AddDate(0, 0, -1), Check: posture.UAC, From: posture.Warn, To: posture.OK}}); err != nil {
		t.Fatal(err)
	}
	b := ver()
	desde := ha10.In(time.Local).Format("02/01")
	for _, quer := range []string{`id="evolucao"`, "Desde " + desde, "0 com problema grave, o mesmo que em " + desde, `<span class="v-verde" title="com problema, grave ou de atenção">−1</span>`, `class="lc-linha sg"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if n := strings.Count(b, ">igual</span></td>"); n < 3 {
		t.Errorf("as outras conferências iguais: %d", n)
	}
}
