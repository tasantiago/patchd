package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O perfil atendimento (docs/perfis.md). O que ele pode e não pode, rota a rota, está em
// TestMatrizDeRotasNaPratica; aqui, o que muda dentro de uma mesma rota e o que a tela mostra.

const sessaoN1 = panel.SessionPrefix + "sessao-n1"

func abreSessaoDe(t *testing.T, st *store.Memory, token, user, role string) {
	t.Helper()
	now := time.Now().UTC()
	if err := st.CreatePanelSession(context.Background(), identity.Hash(token), panel.Session{Username: user, Role: role, Source: panel.SourceLocal,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
}

func TestPerfilAtendimento(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) { p.Firewall.Enabled = bp(false) }))
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix, protocol.CapabilityMessage})
	base := "/painel/maquinas/" + maqWin
	ver := func(aba, sessao string) string { return pagina(h, "GET", base+"?aba="+aba, sessao, nil).Body.String() }
	faz := func(caminho string, par ...string) int {
		v := url.Values{}
		for i := 0; i < len(par); i += 2 {
			v.Set(par[i], par[i+1])
		}
		return pagina(h, "POST", caminho, sessaoN1, v).Code
	}

	// Na aba Diagnóstico ele tem o que precisa; a leitura não.
	for _, form := range []string{base + "/diagnostico", base + "/corrigir", base + "/recado"} {
		if !strings.Contains(ver("diagnostico", sessaoN1), `action="`+form+`"`) {
			t.Errorf("o atendimento vê %s", form)
		}
		if strings.Contains(ver("diagnostico", sessaoTeste), `action="`+form+`"`) {
			t.Errorf("a leitura não vê %s", form)
		}
	}
	if !strings.Contains(ver("tarefas", sessaoN1), `action="`+base+`/buscar"`) || !strings.Contains(ver("tempo", sessaoN1), `value="anotar"`) {
		t.Error("buscar atualizações e anotar")
	}
	// As ações do administrador não aparecem em aba nenhuma.
	for _, aba := range []string{"resumo", "hardware", "software", "pendencias", "tarefas", "seguranca", "bios", "tempo", "desempenho", "terminal"} {
		b := ver(aba, sessaoN1)
		for _, form := range []string{"aposentar", "reiniciar", "atualizar", "terminal/abrir", "tela", "desinstalar", "programa", "bios"} {
			if strings.Contains(b, `action="`+base+"/"+form) {
				t.Errorf("aba %s: o atendimento vê %s", aba, form)
			}
		}
	}

	// As correções do atendimento, sim; as de segurança, não (e a tentativa fica na trilha).
	if strings.Contains(ver("seguranca", sessaoN1), "/corrigir") || !strings.Contains(ver("seguranca", sessaoAdmin), "/corrigir") {
		t.Error("os botões da aba Segurança são do administrador")
	}
	if c := faz(base+"/corrigir", "correcao", jobs.SecurityFixFirewall); c != http.StatusForbidden {
		t.Errorf("ligar o firewall: %d", c)
	}
	if l, _ := st.Jobs(ctx, maqWin, 5); len(l) != 0 {
		t.Fatalf("a recusa não cria job: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "acesso.negado"}); len(ev) != 1 || ev[0].Username != "ana.souza" ||
		!strings.Contains(ev[0].Detail, "perfil atendimento · correção de segurança: "+jobs.SecurityFixFirewall) {
		t.Errorf("trilha da recusa: %+v", ev)
	}
	if c := faz(base+"/corrigir", "correcao", jobs.QuickFixDNS); c != http.StatusSeeOther {
		t.Errorf("limpar o DNS: %d", c)
	}
	if l, _ := st.Jobs(ctx, maqWin, 5); len(l) != 1 || l[0].CreatedBy != "ana.souza" {
		t.Fatalf("o job leva quem pediu: %+v", l)
	}

	// Anota e fixa; não apaga.
	faz(base+"/anotacoes", "op", "anotar", "texto", "troquei o cabo")
	faz(base+"/anotacoes", "op", "fixar", "nota", "1")
	if c := faz(base+"/anotacoes", "op", "apagar", "nota", "1"); c != http.StatusForbidden {
		t.Errorf("apagar: %d", c)
	}
	if l, _ := st.MachineNotes(ctx, maqWin); len(l) != 1 || !l[0].Pinned || l[0].By != "ana.souza" {
		t.Errorf("anotação: %+v", l)
	}
	if strings.Contains(ver("tempo", sessaoN1), `value="apagar"`) || !strings.Contains(ver("tempo", sessaoAdmin), `value="apagar"`) {
		t.Error("o botão Apagar é do administrador")
	}

	// A fila de pedidos de ajuda.
	_, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Account: "beltrano", Category: "lento", Text: "lento demais", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", "/painel/atendimento/1", sessaoN1, nil).Body.String(); !strings.Contains(b, `value="assumir"`) {
		t.Error("o atendimento assume")
	}
	if c := faz("/painel/atendimento/1/acao", "acao", "assumir"); c != http.StatusSeeOther {
		t.Errorf("assumir: %d", c)
	}

	// A tela diz o perfil e, na recusa, o que fica com o administrador.
	b := pagina(h, "GET", "/painel/configuracao", sessaoN1, nil)
	if b.Code != http.StatusForbidden || !strings.Contains(b.Body.String(), "O seu perfil (Atendimento)") || !strings.Contains(b.Body.String(), "ficam com o administrador") {
		t.Errorf("recusa: %d", b.Code)
	}
	if b := pagina(h, "GET", "/painel/configuracao", sessaoTeste, nil).Body.String(); !strings.Contains(b, "O seu perfil (Leitura)") || strings.Contains(b, "O atendimento diagnostica") {
		t.Error("a recusa da leitura")
	}
}

// O perfil criado na tela de usuários locais.
func TestUsuarioLocalDoAtendimento(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	r := pagina(h, "POST", "/painel/configuracao/acesso/usuarios", sessaoAdmin, url.Values{"nome": {"n1.teste"}, "perfil": {"atendimento"}})
	if r.Code != http.StatusOK && r.Code != http.StatusSeeOther {
		t.Fatalf("%d", r.Code)
	}
	l, _ := st.PanelUsers(context.Background())
	for _, u := range l {
		if u.Name == "n1.teste" && u.Role == panel.RoleSupport {
			return
		}
	}
	t.Errorf("%+v", l)
}
