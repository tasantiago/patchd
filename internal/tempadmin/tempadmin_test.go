package tempadmin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// grupoFalso é o grupo de administradores, em memória.
type grupoFalso struct {
	membros map[string]bool
	prazo   time.Time
	falha   error
}

func (g *grupoFalso) Person(conta string) (string, string, error) {
	switch {
	case !strings.Contains(conta, `\`), strings.HasSuffix(conta, `\grupo`):
		return "", conta + " não é a conta de uma pessoa", nil
	case strings.HasSuffix(conta, `\ninguem`):
		return "", "", errors.New("conta não encontrada")
	}
	return "S-" + strings.ToLower(conta), "", nil
}
func (g *grupoFalso) Has(id string) (bool, error) { return g.membros[id], nil }
func (g *grupoFalso) Add(id string, ate time.Time) error {
	if g.falha != nil {
		return g.falha
	}
	g.membros[id], g.prazo = true, ate
	return nil
}
func (g *grupoFalso) Remove(id string) error {
	if g.falha != nil {
		return g.falha
	}
	delete(g.membros, id)
	return nil
}

const ana = `EXEMPLO\ana.souza`

func TestAdministradorPorTempoLimitado(t *testing.T) {
	dir, agora, mudou := t.TempDir(), time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), 0
	g := &grupoFalso{membros: map[string]bool{`S-exemplo\chefe`: true}}
	novo := func() *Keeper {
		k := newKeeper(g, dir, func(string, ...any) {})
		k.now, k.Changed = func() time.Time { return agora }, func() { mudou++ }
		return k
	}
	k := novo()
	faz := func(conta string, minutos int) error {
		_, err := k.Do(context.Background(), 7, jobs.TempAdminParams{Account: conta, Minutes: minutos})
		return err
	}
	dentro := func() bool { return g.membros[`S-exemplo\ana.souza`] }
	for nome, conta := range map[string]string{"grupo": `EXEMPLO\grupo`, "já é, sem prazo": `EXEMPLO\chefe`, "sem domínio": "ana"} {
		if err := faz(conta, 30); !errors.Is(err, jobs.ErrRefused) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	if err := faz(`EXEMPLO\ninguem`, 30); err == nil || errors.Is(err, jobs.ErrRefused) {
		t.Errorf("conta que não existe é falha: %v", err)
	}
	if err := faz(ana, 30); err != nil || !dentro() || mudou != 1 {
		t.Fatalf("%v %v %d", err, dentro(), mudou)
	}
	if r := k.Report(); len(r) != 1 || r[0].Account != ana || !r[0].Until.Equal(agora.Add(30*time.Minute)) {
		t.Errorf("%+v", r)
	}
	// O agente reinicia: o prazo continua.
	k = novo()
	agora = agora.Add(29 * time.Minute)
	if k.Tick(); !dentro() {
		t.Error("saiu antes")
	}
	if err := faz(strings.ToUpper(ana), 60); err != nil || len(k.Report()) != 1 { // mais tempo para quem já está
		t.Errorf("esticar: %v %+v", err, k.Report())
	}
	agora = agora.Add(61 * time.Minute)
	g.falha = errors.New("acesso negado")
	k.Tick()
	if r := k.Report(); len(r) != 1 || r[0].Problem != "acesso negado" {
		t.Errorf("a falha aparece e a tentativa continua: %+v", r)
	}
	g.falha = nil
	if k.Tick(); dentro() || len(k.Report()) != 0 || !g.membros[`S-exemplo\chefe`] {
		t.Error("o prazo acabou: só ela sai")
	}
	// Tirar antes; e tirar quem não está não é erro.
	_ = faz(ana, 30)
	if err := faz(ana, 0); err != nil || dentro() {
		t.Errorf("tirar: %v", err)
	}
	if err := faz(ana, 0); err != nil {
		t.Errorf("tirar de novo: %v", err)
	}
	// Voltar o relógio não estica o prazo.
	_ = faz(ana, 480)
	agora = agora.Add(-6 * time.Minute)
	if k.Tick(); dentro() {
		t.Error("o relógio voltou e ela continuou")
	}
	// Se o Windows recusa, nada fica guardado.
	g.falha = errors.New("recusou")
	if faz(ana, 30) == nil || len(k.Report()) != 0 {
		t.Error("guardou quem não entrou")
	}
	if (*Keeper)(nil).Report() != nil {
		t.Error("nil")
	}
}

// Sem conseguir gravar o prazo, ninguém entra: ninguém ficaria de tirar.
func TestSemGravarNaoEntra(t *testing.T) {
	g := &grupoFalso{membros: map[string]bool{}}
	arquivo := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(arquivo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	k := newKeeper(g, arquivo, func(string, ...any) {}) // a "pasta" é um arquivo
	if _, err := k.Do(context.Background(), 1, jobs.TempAdminParams{Account: ana, Minutes: 30}); err == nil || len(g.membros) != 0 {
		t.Errorf("%v %v", err, g.membros)
	}
}
