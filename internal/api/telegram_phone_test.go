package api_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// /pedido: a pessoa, o assunto, o texto e o código; o pedido nasce com quem abriu e no computador certo.
func TestPedidoPeloRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{api.HelpKey: api.HelpNoDiag, api.TelegramSupportKey: "1"}}
	r := novoRobo(t, api.WithSettings(par))
	ehWindows(t, r.st, maqWin)
	_ = r.st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose})
	estado := func(us ...protocol.LoggedUser) {
		t.Helper()
		if err := r.st.SaveHostState(ctx, maqWin, &protocol.MachineState{Users: us}, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	ana := protocol.LoggedUser{Account: contaAna, DisplayName: "Ana <Conceição> Souza", Session: protocol.SessionConsole, Active: true}
	estado(ana)
	if err := r.st.SetTelegramRole(ctx, panel.SourceAD, "thyago", panel.RoleSupport); err != nil {
		t.Fatal(err)
	}
	if s := tgTexto(r.diz(t, "/pedido")); !strings.Contains(s, "/pedido maria conc") {
		t.Errorf("sem nome:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/pedido ninguem assim")); !strings.Contains(s, "Ninguém com “ninguem assim”") {
		t.Errorf("não achou:\n%s", s)
	}
	pessoa := tgBotao(r.diz(t, "/pedido souza conceicao"), "Ana <Conceição> Souza")
	if pessoa == "" {
		t.Fatal("sem a pessoa")
	}
	cs := r.toca(t, pessoa)
	if s := tgTexto(cs); !strings.Contains(s, "Ana <Conceição> Souza") || strings.Contains(s, "Já há o pedido") {
		t.Errorf("o assunto:\n%s", s)
	}
	impressora := tgBotao(cs, "Impressora")
	if s := tgTexto(r.toca(t, impressora)); !strings.Contains(s, "O que está acontecendo") || !strings.Contains(s, "Qual impressora, e onde ela fica?") {
		t.Errorf("o texto:\n%s", s)
	}
	pedidos := func() int {
		l, err := r.st.HelpTickets(ctx, store.HelpFilter{Open: true})
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if s := tgTexto(r.diz(t, "oi")); !strings.Contains(s, "de 5 a 1000") {
		t.Errorf("curto:\n%s", s)
	}
	r.diz(t, "Não sai nada desde cedo.\nImpressora: a do <corredor>")
	if pedidos() != 0 {
		t.Fatal("abriu antes do código")
	}
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Pedido nº 1 aberto, com você.") {
		t.Fatalf("%s", s)
	}
	x, evs, ok, err := r.st.HelpTicket(ctx, 1)
	if err != nil || !ok || x.Account != contaAna || x.MachineID != maqWin || x.Category != "impressora" || x.OpenedBy != "thyago" || x.Assigned != "thyago" ||
		x.State != protocol.HelpAttending || x.Text != "Não sai nada desde cedo.\nImpressora: a do <corredor>" || len(evs) < 2 {
		t.Errorf("%+v %d %v", x, len(evs), err)
	}
	// O segundo pedido da mesma pessoa avisa do primeiro. A pessoa saiu do computador no meio: nada é aberto
	// em nome dela.
	cs = r.toca(t, pessoa)
	if s := tgTexto(cs); !strings.Contains(s, "Já há o pedido nº 1") {
		t.Errorf("o que já existe:\n%s", s)
	}
	r.toca(t, tgBotao(cs, "Senha ou acesso"))
	r.diz(t, "esqueceu a senha")
	estado()
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1))); !strings.Contains(s, "não está mais neste computador") || pedidos() != 1 {
		t.Errorf("%s", s)
	}
	if s := tgTexto(r.toca(t, pessoa)); !strings.Contains(s, "Ninguém conhecido") {
		t.Errorf("sem ninguém:\n%s", s)
	}
	// O leitor não usa o robô.
	_ = r.st.SetTelegramRole(ctx, panel.SourceAD, "thyago", panel.RoleRead)
	if s := tgTexto(r.diz(t, "/pedido souza")); !strings.Contains(s, "não é admin") && !strings.Contains(s, "perfil") {
		t.Errorf("leitura:\n%s", s)
	}
}
