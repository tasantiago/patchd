package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

var reHref = regexp.MustCompile(`(?:href|src)="(/painel/[^"#]*)`)

// O que só o administrador pode ver (a saída do terminal, a resposta de uma pergunta ao parque, o
// token de registro) não chega aos outros perfis por nenhum caminho: a página própria é recusada, mas
// o mesmo texto podia sair por outra (Execuções, a linha do tempo, a busca, um CSV). Marca cada
// segredo com um texto único e segue todos os links do painel com cada perfil.
func TestSegredosDoAdminNaoVazamParaOutrosPerfis(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	conf := &complianceFalso{}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithSettings(parametrosFixos{api.TerminalKey: "1"}), api.WithCompliance(conf))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "CANARIO-TOKEN", time.Now().Add(time.Hour), 5)
	m := registra(t, h, tok)
	conf.fleet.Machines = []protocol.ComplianceStatus{{MachineID: m.MachineID, Hostname: "pc-lab", State: "em_dia", Reasons: []string{},
		LastSeenAt: time.Now().UTC(), EvaluatedAt: time.Now().UTC()}}
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	maq := "/painel/maquinas/" + m.MachineID
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v", SentAt: time.Now().UTC(),
		Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityTerminal}})
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, corpo); r.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
	faz := func(caminho string, f url.Values) {
		t.Helper()
		if l := local(pagina(h, "POST", caminho, sessaoAdmin, f)); l == "" || strings.Contains(l, "erro") {
			t.Fatalf("%s: %q", caminho, l)
		}
	}
	faz(maq+"/terminal/abrir", url.Values{"motivo": {"chamado 123, CANARIO-MOTIVO"}})
	faz(maq+"/terminal/comando", url.Values{"shell": {"powershell"}, "comando": {"type CANARIO-COMANDO"}, "tempo": {"60"}})
	faz("/painel/perguntas", url.Values{"sensor": {"registro"}, "arg": {`HKLM\Software\CANARIO-CHAVE`}, "nome": {"valor"}, "alvo": {"todas"}})
	l, _ := st.Jobs(ctx, m.MachineID, 10)
	for _, j := range l {
		res := protocol.JobResult{Status: protocol.JobResultOK, Detail: `{"value":"CANARIO-RESPOSTA","extra":"CANARIO-EXTRA"}`}
		if j.Type == jobs.TypeCommand {
			zero := 0
			res = protocol.JobResult{Status: protocol.JobResultOK, Detail: "código 0", Output: "CANARIO-SAIDA", ExitCode: &zero}
		}
		b, _ := json.Marshal(res)
		_, _, _ = st.JobForMachine(ctx, m.MachineID, j.ID)
		if r := envia(h, "POST", fmt.Sprintf("%s%d/result", protocol.JobResultPath, j.ID), m.Credential, b); r.Code != http.StatusOK {
			t.Fatalf("resultado %s: %d %s", j.Type, r.Code, r.Body)
		}
	}
	if len(l) != 2 {
		t.Fatalf("jobs: %+v", l)
	}

	// percorre abre as rotas de leitura e segue os links; devolve onde cada marca apareceu.
	reCanario := regexp.MustCompile(`CANARIO-[A-Z]+`)
	percorre := func(sessao string) (map[string]string, int) {
		visto, onde := map[string]bool{}, map[string]string{}
		var fila []string
		for _, r := range lerRotas(t) {
			if r.Metodo == "GET" && !strings.HasPrefix(r.Caminho, "/api/v1/agent") {
				fila = append(fila, strings.ReplaceAll(caminhoDeTeste(r.Caminho), "60ef97e4-0001", m.MachineID),
					strings.ReplaceAll(r.Caminho, "{id}", "1"))
			}
		}
		for n := 0; len(fila) > 0 && n < 3000; n++ {
			p := strings.ReplaceAll(fila[0], "&amp;", "&")
			fila = fila[1:]
			if visto[p] || strings.Contains(p, "{") || strings.Contains(p, "/tela/") {
				continue
			}
			visto[p] = true
			r := pagina(h, "GET", p, sessao, nil)
			b := r.Body.String()
			for _, c := range reCanario.FindAllString(b, -1) {
				if onde[c] == "" {
					onde[c] = p
				}
			}
			if r.Code == http.StatusOK {
				for _, x := range reHref.FindAllStringSubmatch(b, -1) {
					fila = append(fila, x[1])
				}
			}
		}
		return onde, len(visto)
	}
	doAdmin, n := percorre(sessaoAdmin)
	t.Logf("admin: %d páginas, %v", n, doAdmin)
	for _, c := range []string{"CANARIO-TOKEN", "CANARIO-MOTIVO", "CANARIO-COMANDO", "CANARIO-CHAVE", "CANARIO-RESPOSTA", "CANARIO-SAIDA"} {
		if doAdmin[c] == "" {
			t.Errorf("a prova está furada: nem o admin vê %s", c)
		}
	}
	for perfil, sessao := range map[string]string{"leitura": sessaoTeste, "atendimento": sessaoN1, "ninguém": ""} {
		onde, n := percorre(sessao)
		t.Logf("%s: %d páginas", perfil, n)
		for c, p := range onde {
			t.Errorf("%s vê %s em %s", perfil, c, p)
		}
	}
}
