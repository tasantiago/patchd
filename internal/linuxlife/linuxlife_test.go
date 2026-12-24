package linuxlife

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAteQuandoADistribuicaoRecebeCorrecoes(t *testing.T) {
	hoje := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	com := func(end, ext string, pro bool) *protocol.LinuxState {
		return &protocol.LinuxState{SupportEnd: end, ExtendedEnd: ext, Pro: &pro}
	}
	for _, c := range []struct {
		nome, versao string
		s            *protocol.LinuxState
		kind         Kind
		texto        string
	}{
		{"Ubuntu", "24.04", nil, Current, "recebe correções até 31/05/2029"},
		{"Ubuntu", "24.04.3", nil, Current, "recebe correções até 31/05/2029"},
		{"Ubuntu", "22.04", nil, Ending, "para de receber correções em 159 dias (01/06/2027)"},
		{"Ubuntu", "20.04", nil, Ended, "não recebe correções desde 29/05/2025; o Ubuntu Pro as estende até 23/04/2030"},
		{"Ubuntu", "20.04", com("", "", false), Ended, "não recebe correções desde 29/05/2025; o Ubuntu Pro as estende até 23/04/2030"},
		{"Ubuntu", "20.04", com("", "", true), Extended, "recebe as correções do Ubuntu Pro até 23/04/2030"},
		{"Ubuntu", "16.04", com("", "", true), Ended, "não recebe correções desde 23/04/2026"},
		{"Ubuntu", "16.04", nil, Ended, "não recebe correções desde 30/04/2021"}, // o estendido também acabou
		{"Ubuntu", "25.10", nil, Ended, "não recebe correções desde 09/07/2026"},
		{"Ubuntu", "28.04", com("2033-05-31", "2038-04-20", false), Current, "recebe correções até 31/05/2033"}, // a tabela não conhece: vale o sistema
		{"Ubuntu", "28.04", nil, Unknown, "a distribuição não diz até quando"},
		{"Debian GNU/Linux", "12", nil, Extended, "recebe as correções do LTS do Debian até 30/06/2028"},
		{"Debian GNU/Linux", "13", nil, Current, "recebe correções até 30/06/2030"},
		{"Debian GNU/Linux", "11", nil, Ended, "não recebe correções desde 31/08/2026"},
		{"Linux Mint", "22.1", nil, Current, "recebe correções até 30/04/2029"},
		{"Linux Mint", "21.3", nil, Ending, "para de receber correções em 127 dias (30/04/2027)"},
		{"Rocky Linux", "9.4", com("2032-05-31", "", false), Current, "recebe correções até 31/05/2032"},
		{"CentOS Linux", "7", nil, Ended, "não recebe correções desde 30/06/2024"},
		{"CentOS Stream", "9", nil, Ending, "para de receber correções em 158 dias (31/05/2027)"},
		{"Fedora Linux", "43", nil, Ended, "não recebe correções desde 02/12/2026"},
		{"openSUSE Leap", "15.6", nil, Ended, "não recebe correções desde 30/04/2026"},
		{"openSUSE Tumbleweed", "20261222", nil, Rolling, "atualização contínua"},
		{"Arch Linux", "", nil, Rolling, "atualização contínua"},
		{"Distribuição Nova", "1", nil, Unknown, "a distribuição não diz até quando"},
		{"Distribuição Nova", "1", com("2026-12-24", "", false), Ending, "para de receber correções hoje"},
		{"Distribuição Nova", "1", com("2026-12-25", "", false), Ending, "para de receber correções amanhã"},
		{"Distribuição Nova", "1", com("2026-12-23", "", false), Ended, "não recebe correções desde 23/12/2026"},
		{"Distribuição Nova", "1", com("ontem", "", false), Unknown, "a distribuição não diz até quando"},
	} {
		st := Of(c.nome, c.versao, c.s, hoje)
		if st.Kind != c.kind || !strings.HasPrefix(st.Text, c.texto) || st.Bad() != (c.kind == Ended || c.kind == Ending) {
			t.Errorf("%s %s: %d %q; quero %d %q", c.nome, c.versao, st.Kind, st.Text, c.kind, c.texto)
		}
	}
}

func TestVersaoDeQueSeFala(t *testing.T) {
	for quer, v := range map[string][2]string{"Rocky Linux 9": {"Rocky Linux", "9.4"}, "Ubuntu 24.04": {"Ubuntu", "24.04"}, "Linux Mint 22": {"Linux Mint", "22.1"}, "Debian GNU/Linux 12": {"Debian GNU/Linux", "12"},
		"Fedora Linux 46": {"Fedora Linux", "46"}, "Rocky Linux 11": {"Rocky Linux", "11.0"}, "Ubuntu 28.04": {"Ubuntu", "28.04"}, "openSUSE Leap 15.6": {"openSUSE Leap", "15.6"}, "openSUSE Leap 17.0": {"openSUSE Leap", "17.0"},
		"openSUSE Tumbleweed": {"openSUSE Tumbleweed", "20261222"}, "Outra 1.2.3": {"Outra", "1.2.3"}, "Arch Linux": {"Arch Linux", ""}} {
		if got := Release(v[0], v[1]); got != quer {
			t.Errorf("%v: %q, quero %q", v, got, quer)
		}
	}
}

// As datas da tabela se leem, e o prazo estendido vem depois do comum.
func TestTabelaDasDistribuicoes(t *testing.T) {
	for _, d := range distros {
		if d.name != strings.ToLower(d.name) || d.rolling != (len(d.versions) == 0) {
			t.Errorf("%+v", d)
		}
		for _, l := range d.versions {
			end, ext := day(l.end), day(l.extended)
			if end.IsZero() || l.extended != "" && !ext.After(end) || (l.extended != "") && d.extended == "" {
				t.Errorf("%s %s: %+v", d.name, l.version, l)
			}
		}
	}
}
