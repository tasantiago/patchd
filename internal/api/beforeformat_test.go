package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Pedir, o agente responder, e a folha: por pessoa, com o total, o que está na rede fora da lista, e quem não atende não vê.
func TestAntesDeFormatar(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx, cred := t.Context(), credencialDe(t, st, maqWin)
	pag := "/painel/maquinas/" + maqWin + "/formatar"
	ver := func(sessao string) (int, string) {
		r := pagina(h, "GET", pag, sessao, nil)
		return r.Code, r.Body.String()
	}
	if c, _ := ver(sessaoTeste); c != http.StatusForbidden {
		t.Errorf("o perfil leitura viu: %d", c)
	}
	if c, b := ver(sessaoAdmin); c != http.StatusOK || !strings.Contains(b, "é anterior a esta leitura") || strings.Contains(b, "Ler o computador</button>") {
		t.Errorf("agente antigo: %d", c)
	}
	if r := pagina(h, "POST", pag, sessaoAdmin, nil); r.Code != http.StatusSeeOther {
		t.Errorf("agente antigo, pedindo: %d", r.Code)
	}
	if l, _ := st.Jobs(ctx, maqWin, 10); len(l) != 0 {
		t.Fatalf("pediu a um agente que não sabe: %+v", l)
	}
	if err := st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityOnlyHereQueries, protocol.CapabilityDiagnose}); err != nil {
		t.Fatal(err)
	}
	if _, b := ver(sessaoAdmin); !strings.Contains(b, "ainda não foi lido") || !strings.Contains(b, "Ler o computador</button>") {
		t.Error("sem leitura")
	}
	for range 2 { // o segundo clique não pede de novo
		if r := pagina(h, "POST", pag, sessaoAdmin, nil); r.Code != http.StatusSeeOther || local(r) != pag {
			t.Fatalf("pedir: %d %s", r.Code, local(r))
		}
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	var pergunta int64
	for _, j := range l {
		if j.Type == jobs.TypeQuery {
			pergunta = j.ID
		}
	}
	if len(l) != 2 || pergunta == 0 {
		t.Fatalf("a leitura e o diagnóstico: %+v", l)
	}
	if _, b := ver(sessaoAdmin); !strings.Contains(b, "Lendo o computador") || strings.Contains(b, "</button> <span class=\"muted\">Só tamanhos") {
		t.Error("esperando")
	}
	detalhe, _ := json.Marshal(jobs.QueryAnswer{Value: jobs.HereSome, Extra: "sem permissão para ler a pasta de rui.lima"})
	b, _ := json.Marshal(protocol.JobResult{Status: protocol.JobResultOK, Detail: string(detalhe), FinishedAt: time.Now().UTC(), Items: []protocol.AnswerItem{
		{Key: jobs.HereFolder, Name: "Documentos <b>", User: "ana.souza", Where: `C:\Users\ana.souza\Documentos`, Version: "3221225472", Source: "1200", Note: "o mais novo é de 24/12/2026"},
		{Key: jobs.HereMail, Name: "antigo.pst", User: "ana.souza", Where: `C:\Users\ana.souza\Documentos\antigo.pst`, Version: "1073741824", Source: "1"},
		{Key: jobs.HereCert, Name: "ANA SOUZA", User: `EXEMPLO\ana.souza`, Where: "AC Exemplo", Note: "vale até 01/02/2027"},
		{Key: jobs.HereFolder, Name: "Desktop", User: "bia", Where: `C:\Users\bia\Desktop`, Version: "x", Source: "y"},
		{Key: jobs.HereRoot, Name: `C:\Sistemas`, Where: `C:\Sistemas`, Version: "2048", Source: "1"},
		{Key: jobs.HereRemote, Name: "x", User: "caio"}}})
	if r := envia(h, "POST", "/api/v1/agent/jobs/"+itoa(pergunta)+"/result", cred, b); r.Code/100 != 2 {
		t.Fatalf("resposta: %d %s", r.Code, r.Body)
	}
	_ = st.SaveDiagnosis(ctx, store.MachineDiagnosis{MachineID: maqWin, Data: protocol.Diagnosis{CollectedAt: time.Now().UTC(),
		Shares: []protocol.DiagShare{{Drive: "M:", Path: `\\servidor.exemplo.local\setor`, Person: contaAna}}, Printing: &protocol.DiagPrinting{Printers: []protocol.DiagPrinter{{Name: "Andar 2", Default: true}}}}})
	_, p := ver(sessaoAdmin)
	for _, quer := range []string{`<h2>ana.souza</h2><span class="muted">3,0 GiB</span>`, "Documentos &lt;b&gt;", "1200 arquivos", "Correio guardado no computador: antigo.pst", "Certificado digital: ANA SOUZA", "guarde o arquivo e a senha",
		"<h2>Fora das pastas das pessoas</h2>", `C:\Sistemas`, "e não se perdem: a pasta de caio", "Atenção: sem permissão para ler a pasta de rui.lima.", `<b>M:</b> <code>\\servidor.exemplo.local\setor</code>`, "Impressora Andar 2 <b>(a padrão)</b>", "Ler de novo</button>", "<h2>bia</h2>"} {
		if !strings.Contains(p, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Index(p, "<h2>ana.souza</h2>") > strings.Index(p, "<h2>bia</h2>") {
		t.Error("quem tem mais vem antes")
	}
	// A pergunta, pela lista das perguntas, leva à folha.
	q, _, ok, err := st.LastAnswer(ctx, maqWin, jobs.SensorOnlyHere)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if r := pagina(h, "GET", "/painel/perguntas/"+itoa(q.ID), sessaoAdmin, nil); local(r) != pag {
		t.Errorf("a pergunta: %d %s", r.Code, local(r))
	}
}
