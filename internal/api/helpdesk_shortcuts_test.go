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
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O roteiro do assunto e as correções na página do pedido: pedir volta ao pedido e deixa a nota
// para a equipe; o pedido de outra máquina não vale; a página não se recarrega com a caixa de
// texto aberta.
func TestAtalhosDoPedido(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithSettings(parametrosFixos{api.HelpKey: api.HelpOn}))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	pedeAjuda(t, h, cred, contaAna, "impressora", "não imprime")
	const pedido = "/painel/atendimento/1"
	ver := func(sessao, q string) string { return pagina(h, "GET", pedido+q, sessao, nil).Body.String() }
	b := ver(sessaoN1, "")
	if !strings.Contains(b, "Por onde começar") || !strings.Contains(b, "destrave a impressão") || strings.Count(b, `name="correcao"`) != 2 || !strings.Contains(b, `value="`+jobs.QuickFixPrint+`"`) {
		t.Error("o roteiro da impressora, com as duas correções dela")
	}
	if strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, "Atualizar a página") {
		t.Error("com a caixa de texto, esperar o diagnóstico não recarrega a página")
	}
	if b := ver(sessaoTeste, ""); strings.Contains(b, `name="correcao"`) || !strings.Contains(b, "Por onde começar") || !strings.Contains(b, `http-equiv="refresh"`) {
		t.Error("a leitura vê o roteiro, sem os botões")
	}
	corrige := func(maq, fix, pedido string) string {
		loc, _ := url.QueryUnescape(pagina(h, "POST", "/painel/maquinas/"+maq+"/corrigir", sessaoN1, url.Values{"correcao": {fix}, "pedido": {pedido}}).Header().Get("Location"))
		return loc
	}
	if loc := corrige(maqDiag, jobs.QuickFixDNS, "1"); strings.Contains(loc, "/atendimento/") {
		t.Errorf("o pedido é de outra máquina: %s", loc)
	}
	if loc := corrige(maqWin, jobs.QuickFixPrint, "1"); loc != pedido {
		t.Fatalf("volta ao pedido: %s", loc)
	}
	_, evs, _, _ := st.HelpTicket(ctx, 1)
	if e := evs[len(evs)-1]; e.Kind != helpdesk.Note || e.Public || e.By != "ana.souza" || !strings.HasPrefix(e.Text, "Correção rápida: Destravar a impressão (job ") {
		t.Errorf("nota: %+v", e)
	}
	if b := ver(sessaoN1, ""); strings.Contains(b, `name="correcao"`) || !strings.Contains(b, "Esperando a máquina") {
		t.Error("uma correção por vez")
	}
	if loc := corrige(maqWin, jobs.QuickFixPolicy, "1"); !strings.HasPrefix(loc, pedido+"?erro=já há uma correção em andamento") {
		t.Errorf("recusa no pedido: %s", loc)
	}
	if _, evs, _, _ := st.HelpTicket(ctx, 1); len(evs) != 2 {
		t.Errorf("a recusa não vira nota: %+v", evs)
	}
	l, _ := st.Jobs(ctx, maqWin, 1)
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "fila <vazia>", FinishedAt: time.Now()})
	if b := ver(sessaoN1, ""); !strings.Contains(b, "fila &lt;vazia&gt;") || strings.Count(b, `name="correcao"`) != 2 {
		t.Error("o resultado aparece no pedido")
	}
}

// Respostas prontas: as que vêm com o patchd até a equipe gravar as dela; um toque preenche a
// caixa com o nome da pessoa; só o admin edita.
func TestRespostasProntas(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	for _, x := range [][2]string{{"Bruno <Lima>", contaAna}, {"", `EXEMPLO\carla.dias`}} {
		if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Person: x[0], Account: x[1], Category: "outro", Text: "texto", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	ver := func(u, sessao string) string { return pagina(h, "GET", u, sessao, nil).Body.String() }
	if b := ver("/painel/atendimento/1", sessaoN1); !strings.Contains(b, "Tente de novo</a>") || strings.Contains(b, "Por onde começar") {
		t.Error("as sugestões; o assunto outro não tem roteiro")
	}
	if b := ver("/painel/atendimento/1?resposta=-1", sessaoN1); !strings.Contains(b, "Olá, Bruno. Recebemos") {
		t.Error("com o primeiro nome")
	}
	if b := ver("/painel/atendimento/2?resposta=-1", sessaoN1); !strings.Contains(b, "Olá, carla.dias. Recebemos") {
		t.Error("sem o nome, a conta sem o domínio")
	}
	if strings.Contains(ver("/painel/atendimento/1?resposta=-1", sessaoTeste), "Olá, Bruno") {
		t.Error("a leitura não responde")
	}
	const base = "/painel/atendimento/respostas"
	grava := func(sessao, titulo, texto string) (int, string) {
		r := pagina(h, "POST", base+"/incluir", sessao, url.Values{"titulo": {titulo}, "texto": {texto}})
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if c, _ := grava(sessaoN1, "Senha", "Olá, {nome}."); c != http.StatusForbidden {
		t.Errorf("atendimento: %d", c)
	}
	if _, loc := grava(sessaoAdmin, " Senha  vencida ", "Olá, {nome}. <Troque> a senha."); !strings.Contains(loc, "feito=1") {
		t.Fatal(loc)
	}
	for quer, x := range map[string][2]string{"já há uma resposta": {"SENHA VENCIDA", "outro texto"}, "o título": {"x", "outro texto"}, "o texto": {"Outra", "oi"}} {
		if _, loc := grava(sessaoAdmin, x[0], x[1]); !strings.Contains(loc, quer) {
			t.Errorf("%s: %s", quer, loc)
		}
	}
	if b := ver("/painel/atendimento/1?resposta=1", sessaoN1); !strings.Contains(b, "Olá, Bruno. &lt;Troque&gt; a senha.</textarea>") || strings.Contains(b, "Tente de novo</a>") {
		t.Error("agora só as da equipe")
	}
	if b := ver(base, sessaoAdmin); !strings.Contains(b, "/respostas/1/apagar") || strings.Contains(ver(base, sessaoN1), "/apagar") {
		t.Error("apagar é do admin")
	}
	pagina(h, "POST", base+"/1/apagar", sessaoAdmin, url.Values{})
	pagina(h, "POST", base+"/1/apagar", sessaoAdmin, url.Values{})
	if b := ver(base, sessaoAdmin); !strings.Contains(b, "Estas vêm com o patchd") {
		t.Error("sem nenhuma, voltam as sugestões")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "ajuda.resposta_pronta"}); len(ev) != 2 {
		t.Errorf("trilha: %+v", ev)
	}
}

// Algo suspeito: a pessoa recebe o que não fazer na hora, e o pedido passa na frente.
func TestPedidoSuspeitoNaFrente(t *testing.T) {
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))...)
	cred := credencialDe(t, st, maqWin)
	pedeAjuda(t, h, cred, contaAna, "lento", "muito lento")
	if r := pedeAjuda(t, h, cred, contaAna, "suspeito", "cliquei num link estranho"); !strings.Contains(r.Message, "não digite sua senha") {
		t.Errorf("%+v", r)
	}
	b := pagina(h, "GET", "/painel/atendimento", sessaoTeste, nil).Body.String()
	if i, j := strings.Index(b, "cliquei num link"), strings.Index(b, "muito lento"); i < 0 || i > j || !strings.Contains(b, ">suspeito</span>") {
		t.Errorf("na frente: %d %d", i, j)
	}
	if b := pagina(h, "GET", "/painel/atendimento/2", sessaoTeste, nil).Body.String(); !strings.Contains(b, "alerta-golpe") || !strings.Contains(b, "Encaminhe ao N2") {
		t.Error("o roteiro do golpe")
	}
}
