package posture

import (
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestNomesDosAdministradores(t *testing.T) {
	type A = protocol.PostureAdmin
	nomes := func(l []A) (out []string) {
		for _, a := range l {
			out = append(out, a.Name)
		}
		slices.Sort(out)
		return out
	}
	local := A{Name: `NB-01\Administrador`, Local: true, Builtin: true}
	semNome := A{Name: `EXEMPLO\`}
	casos := map[string]struct {
		antes, agora []A
		quer, novos  []string
	}{
		"sem falar com o domínio, ficam os de antes": {
			[]A{local, {Name: `EXEMPLO\ana.souza`}, {Name: `EXEMPLO\Suporte`, Group: true}}, []A{local, semNome, semNome},
			[]string{`EXEMPLO\Suporte`, `EXEMPLO\ana.souza`, `NB-01\Administrador`}, nil},
		"a primeira leitura já sem nomes":        {nil, []A{local, semNome, semNome}, []string{`EXEMPLO\` + noName, `NB-01\Administrador`}, []string{`EXEMPLO\` + noName, `NB-01\Administrador`}},
		"os nomes voltam depois do alerta falso": {[]A{local, semNome, semNome}, []A{local, {Name: `EXEMPLO\ana.souza`}}, []string{`EXEMPLO\ana.souza`, `NB-01\Administrador`}, nil},
		"os nomes voltam com um a mais":          {[]A{{Name: `EXEMPLO\ana.souza`, Stale: true}}, []A{{Name: `EXEMPLO\ana.souza`}, {Name: `EXEMPLO\bia`}}, []string{`EXEMPLO\ana.souza`, `EXEMPLO\bia`}, []string{`EXEMPLO\bia`}},
		"pelo SID, cada um com o seu": {
			[]A{{Name: `EXEMPLO\ana.souza`, SID: "S-1-5-21-1-2-3-1001"}, {Name: `EXEMPLO\saiu`, SID: "S-1-5-21-1-2-3-1002"}}, []A{{Name: `EXEMPLO\`, SID: "S-1-5-21-1-2-3-1001"}},
			[]string{`EXEMPLO\ana.souza`}, nil},
		"pelo SID, quem entrou é novo mesmo sem nome": {
			[]A{{Name: `EXEMPLO\ana.souza`, SID: "S-1-5-21-1-2-3-1001"}}, []A{{Name: `EXEMPLO\`, SID: "S-1-5-21-1-2-3-1001"}, {Name: `EXEMPLO\`, SID: "S-1-5-21-1-2-3-1009"}},
			[]string{`EXEMPLO\S-1-5-21-1-2-3-1009`, `EXEMPLO\ana.souza`}, []string{`EXEMPLO\S-1-5-21-1-2-3-1009`}},
		"e o nome dele, quando chega, não é outro novo": {
			[]A{{Name: `EXEMPLO\S-1-5-21-1-2-3-1009`, SID: "S-1-5-21-1-2-3-1009"}}, []A{{Name: `EXEMPLO\bia`, SID: "S-1-5-21-1-2-3-1009"}}, []string{`EXEMPLO\bia`}, nil},
		"o primeiro SID, de um agente recém-atualizado": {[]A{{Name: `EXEMPLO\ana.souza`}}, []A{{Name: `EXEMPLO\`, SID: "S-1-5-21-1-2-3-1001"}}, []string{`EXEMPLO\ana.souza`}, nil},
		"o de outro domínio não entra na conta":         {[]A{{Name: `OUTRO\ze`}}, []A{semNome}, []string{`EXEMPLO\` + noName}, []string{`EXEMPLO\` + noName}},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			got := Recall(c.antes, c.agora)
			if n := nomes(got); !slices.Equal(n, c.quer) {
				t.Errorf("ficou %q; quer %q", n, c.quer)
			}
			var novos []string
			for _, n := range nomes(got) {
				if !WasAdmin(c.antes, got, n) {
					novos = append(novos, n)
				}
			}
			if !slices.Equal(novos, c.novos) {
				t.Errorf("novos %q; quer %q", novos, c.novos)
			}
		})
	}
	// O que só se sabe que existe não é julgado: a conferência fica com o último resultado.
	p := protocol.Posture{OS: "windows", AdminsKnown: true, Admins: Recall(nil, []A{semNome, semNome})}
	if l, d := judgeAdmins(p, Policy{}); l != Unknown {
		t.Errorf("sem nome nenhum: %v %q", l, d)
	}
	p.Admins = append(p.Admins, A{Name: `NB-01\ze`, Local: true})
	if l, d := judgeAdmins(p, Policy{}); l != Warn || d != `NB-01\ze` {
		t.Errorf("com um conhecido fora do esperado: %v %q", l, d)
	}
}
