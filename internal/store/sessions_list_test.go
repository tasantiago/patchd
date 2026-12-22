package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoSessoesEContagem interface {
	contratoJobs
	CreatePanelSession(ctx context.Context, tokenHash []byte, s panel.Session) error
	PanelSessions(ctx context.Context) ([]PanelSessionRow, error)
	DeleteUserSessions(ctx context.Context, username string) (int64, error)
	PanelSession(ctx context.Context, tokenHash []byte) (panel.Session, bool, error)
	DeletePanelSession(ctx context.Context, tokenHash []byte) error
	EndOtherSessions(ctx context.Context, source, username string, keep []byte) (int64, error)
	JobCounts(ctx context.Context, since time.Time) ([]JobCount, error)
	JobsFinishedSince(ctx context.Context, states []string, since time.Time) (int, error)
}

// Aula 15.4: as sessões abertas (listar e encerrar as de um usuário) e a contagem dos jobs
// no banco.
func testarSessoesEContagem(t *testing.T, st contratoSessoesEContagem) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for i, s := range []panel.Session{
		{Username: "ana", Role: panel.RoleAdmin, Source: panel.SourceAD},
		{Username: "ana", Role: panel.RoleAdmin, Source: panel.SourceLocal},
		{Username: "bia", DisplayName: "Bia Lima", Role: panel.RoleRead, Source: panel.SourceOIDC},
	} {
		s.CreatedAt, s.ExpiresAt, s.LastSeenAt = agora, agora.Add(time.Hour), agora.Add(time.Duration(i)*time.Minute)
		if err := st.CreatePanelSession(ctx, []byte{byte(i), 1, 2}, s); err != nil {
			t.Fatal(err)
		}
	}
	l, err := st.PanelSessions(ctx)
	if err != nil || len(l) != 3 || l[0].Username != "bia" || l[0].DisplayName != "Bia Lima" || l[0].Source != panel.SourceOIDC || len(l[0].Hash) != 3 || !l[2].LastSeenAt.Equal(agora) {
		t.Fatalf("sessões: %+v %v", l, err)
	}
	// O nome de exibição também volta na sessão do cookie (Aula 15.5).
	if p, ok := st.(interface {
		PanelSession(ctx context.Context, tokenHash []byte) (panel.Session, bool, error)
	}); ok {
		if s, found, err := p.PanelSession(ctx, []byte{2, 1, 2}); !found || err != nil || s.DisplayName != "Bia Lima" {
			t.Errorf("sessão da bia: %+v %v %v", s, found, err)
		}
	} else {
		t.Error("o armazenamento não tem PanelSession")
	}
	// As outras da mesma conta: a de quem pediu fica, e a de mesmo nome de outra origem também.
	todas, _ := st.PanelSessions(ctx)
	for _, x := range todas {
		if x.Username == "ana" {
			outra := x.Session
			outra.Source = "oidc"
			for h, s := range map[string]panel.Session{"mesma": x.Session, "outra-origem": outra} {
				if err := st.CreatePanelSession(ctx, []byte(h), s); err != nil {
					t.Fatal(err)
				}
			}
			break
		}
	}
	mesma, _, _ := st.PanelSession(ctx, []byte("mesma"))
	antes := 0
	for _, x := range todas {
		if x.Username == "ana" && x.Source == mesma.Source {
			antes++
		}
	}
	if n, err := st.EndOtherSessions(ctx, mesma.Source, "ana", []byte("mesma")); int(n) != antes || antes == 0 || err != nil {
		t.Errorf("outras da ana: %d %v, quero %d", n, err, antes)
	}
	for _, h := range []string{"mesma", "outra-origem"} {
		if _, ok, _ := st.PanelSession(ctx, []byte(h)); !ok {
			t.Errorf("encerrou a sessão %s", h)
		}
	}
	if n, err := st.EndOtherSessions(ctx, mesma.Source, "ana", nil); n != 1 || err != nil {
		t.Errorf("todas da conta: %d %v", n, err)
	}
	for _, x := range todas { // de volta, para o encerramento por nome
		if x.Username == "ana" {
			_ = st.CreatePanelSession(ctx, x.Hash, x.Session)
		}
	}
	_ = st.DeletePanelSession(ctx, []byte("outra-origem"))
	if n, err := st.DeleteUserSessions(ctx, "ana"); n != 2 || err != nil {
		t.Errorf("encerrar as da ana: %d %v", n, err)
	}
	if l, _ := st.PanelSessions(ctx); len(l) != 1 || l[0].Username != "bia" {
		t.Errorf("sobrou: %+v", l)
	}

	// Contagem.
	if _, err := st.SaveInventory(ctx, "cont-a", protocol.InventoryReport{SchemaVersion: 1, Hash: "cont-a"}); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"rescan", "rescan", "update"} {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "cont-a", Type: typ, Signed: protocol.SignedJob{Payload: "{}", Signature: "s"},
			CreatedBy: "t", NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if typ == "update" {
			st.FinishJob(ctx, id, "falhou", "x", agora)
		}
	}
	c, err := st.JobCounts(ctx, agora.Add(-time.Hour))
	if err != nil || len(c) != 2 || c[0] != (JobCount{"rescan", "pendente", 2}) || c[1] != (JobCount{"update", "falhou", 1}) {
		t.Errorf("contagem: %+v %v", c, err)
	}
	if c, _ := st.JobCounts(ctx, agora.Add(time.Hour)); len(c) != 0 {
		t.Errorf("depois: %+v", c)
	}
	if n, err := st.JobsFinishedSince(ctx, []string{"falhou", "rejeitado"}, agora.Add(-time.Minute)); n != 1 || err != nil {
		t.Errorf("sem sucesso: %d %v", n, err)
	}
	if n, _ := st.JobsFinishedSince(ctx, []string{"falhou"}, agora.Add(time.Minute)); n != 0 {
		t.Errorf("fora da janela: %d", n)
	}
}

func TestSessoesEContagemMemoria(t *testing.T) { testarSessoesEContagem(t, NewMemory()) }

func TestSessoesEContagemPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarSessoesEContagem(t, NewPostgres(pool))
}
