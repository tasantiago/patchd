package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// abas lê um .xlsx: o nome de cada aba e o XML dela.
func abas(t *testing.T, b []byte) (nomes string, folhas []string) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		c, _ := io.ReadAll(r)
		if f.Name == "xl/workbook.xml" {
			nomes = string(c)
		} else if strings.HasPrefix(f.Name, "xl/worksheets/") {
			folhas = append(folhas, string(c))
		}
	}
	return nomes, folhas
}

// Os números da página são os do Telegram, e cada arquivo tem uma linha para cada um que o número conta.
func TestResumoEPlanilhas(t *testing.T) {
	src := &complianceFalso{fleet: protocol.ComplianceFleet{Counts: map[string]int{"em_dia": 1, "faltando": 1, "sem_dado_recente": 2, "reboot_pendente": 0, "desconhecido": 0}, Machines: []protocol.ComplianceStatus{
		{MachineID: "60ef97e4-0001", Hostname: "PC-FALA", State: "faltando", Pending: 3, PendingUnit: "CVEs", Exploited: 1, Reasons: []string{"3 correções", "1 explorada"}},
		{MachineID: "7aa604f7-0002", Hostname: "PC-PAROU", State: "sem_dado_recente"}, {MachineID: "7aa604f7-0003", Hostname: "PC-EM-CASA", State: "sem_dado_recente"},
		{MachineID: "7aa604f7-0004", Hostname: "PC-QUIETO", State: "em_dia"}}}}
	nosDoisBancos(t, func(t *testing.T, h http.Handler, st bancoDoParque) {
		ctx, agora := context.Background(), time.Now().UTC()
		for _, estado := range []string{jobs.StateFailed, jobs.StateRejected, jobs.StateDone} {
			id, err := st.NextJobID(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.CreateJob(ctx, store.NewJob{ID: id, MachineID: "60ef97e4-0001", Type: jobs.TypeReboot, CreatedBy: "ana", NotAfter: agora.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if ok, err := st.FinishJob(ctx, id, estado, "=cmd|' /C calc'!A0", agora); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		robo, tela, err := api.FleetCounts(ctx, st, api.WithCompliance(src))
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(robo, tela) {
			t.Errorf("os números diferem:\nTelegram %v\npágina   %v", robo, tela)
		}
		for k, n := range map[string]int{"todos": 4, "com-contato": 1, "com-pendencias": 1, "sem-dados-recentes": 2, "sem-contato": 2, "sem-contato-rede": 1, "sem-contato-trend": 1, "registro-recusado": 1, "tarefas-com-falha": 2} {
			if tela[k] != n {
				t.Errorf("%s: %d, e não %d", k, tela[k], n)
			}
		}
		if tela["sem-agente"] == 0 {
			t.Error("faltou quem está sem o agente")
		}

		admin := pagina(h, "GET", "/painel/resumo", sessaoAdmin, nil).Body.String()
		if f := faltando(admin, "Resumo e planilhas</h1>", `href="#resumo-alertas"`, `id="resumo-contato"`, `href="/painel/patch?aba=fontes"`, `href="/painel/resumo/tudo/xlsx"`, `href="/painel/resumo/sem-contato/xlsx"`, `href="/painel/resumo/sem-contato-rede/csv"`, "Visto na rede", "Com registro recusado", "nada a baixar"); len(f) > 0 {
			t.Errorf("faltou %q", f)
		}
		if b := pagina(h, "GET", "/painel/resumo", sessaoTeste, nil).Body.String(); strings.Contains(b, "registro recusado") || !strings.Contains(b, "Agente sem contato") {
			t.Error("quem só consulta vê o resumo, sem os registros recusados")
		}
		for path, quer := range map[string]int{"tudo/csv": 404, "nada/csv": 404, "sem-contato/pdf": 404, "registro-recusado/csv": 404, "sem-contato/xlsx": 200} {
			if c := pagina(h, "GET", "/painel/resumo/"+path, sessaoTeste, nil).Code; c != quer {
				t.Errorf("%s: %d", path, c)
			}
		}
		if r := pagina(h, "GET", "/painel/resumo/sem-contato/csv", "", nil); r.Code == http.StatusOK {
			t.Error("sem entrar, baixou")
		}

		for chave, n := range tela {
			r := pagina(h, "GET", "/painel/resumo/"+chave+"/csv", sessaoAdmin, nil)
			if linhas := strings.Count(r.Body.String(), "\r\n") - 1; r.Code != http.StatusOK || linhas != n {
				t.Errorf("%s: %d, %d linhas, e não %d\n%s", chave, r.Code, linhas, n, r.Body)
			}
			x := pagina(h, "GET", "/painel/resumo/"+chave+"/xlsx", sessaoAdmin, nil)
			if _, f := abas(t, x.Body.Bytes()); len(f) != 1 || strings.Count(f[0], "<row ") != n+1 {
				t.Errorf("%s em Excel: %d abas", chave, len(f))
			}
		}
		c := pagina(h, "GET", "/painel/resumo/sem-contato/csv", sessaoAdmin, nil).Body.String()
		if f := faltando(c, "Computador;Tipo;Indício;Visto depois em;Quem viu;O que conferir;Sistema;", "PC-PAROU", "Visto na rede", "PC-EM-CASA", "Só na Trend", "Dias sem contato"); len(f) > 0 {
			t.Errorf("faltou %q em %s", f, c)
		}
		if c := pagina(h, "GET", "/painel/resumo/sem-contato-rede/csv", sessaoAdmin, nil).Body.String(); !strings.Contains(c, "PC-PAROU") || strings.Contains(c, "PC-EM-CASA") {
			t.Error(c)
		}
		if c := pagina(h, "GET", "/painel/resumo/tarefas-com-falha/csv", sessaoAdmin, nil).Body.String(); !strings.Contains(c, ";'=cmd|") && !strings.Contains(c, `"'=cmd|`) {
			t.Errorf("a fórmula tem que sair como texto: %s", c)
		}
		r := pagina(h, "GET", "/painel/resumo/tudo/xlsx", sessaoAdmin, nil)
		nomes, folhas := abas(t, r.Body.Bytes())
		if f := faltando(nomes, `name="Resumo"`, `name="Agente sem contato"`, `name="Tarefas com falha em 24 h"`, `name="Com registro recusado"`); len(f) > 0 || strings.Contains(nomes, `name="Visto na rede"`) || len(folhas) < 8 {
			t.Errorf("faltou %q em %s", f, nomes)
		}
		if ct, cd := r.Header().Get("Content-Type"), r.Header().Get("Content-Disposition"); !strings.HasSuffix(ct, "spreadsheetml.sheet") || !strings.Contains(cd, `filename="patchd-tudo-`) || !strings.HasSuffix(cd, `.xlsx"`) {
			t.Error(ct, cd)
		}
		ev, err := st.AuditEvents(ctx, store.AuditFilter{Action: "exportar.xlsx"})
		if err != nil || !slices.ContainsFunc(ev, func(e store.AuditEvent) bool {
			return e.Username == "thyago" && e.Target == "/painel/resumo/tudo/xlsx" && strings.Contains(e.Detail, "linha(s)")
		}) {
			t.Errorf("a trilha: %+v %v", ev, err)
		}
	}, api.WithCompliance(src))
}

// Sem a situação das atualizações, o resto sai; o arquivo com tudo não, porque passaria por completo.
func TestResumoSemAtualizacoes(t *testing.T) {
	h, _, _ := ambientePaginas(t, api.WithCompliance(&complianceFalso{err: io.ErrUnexpectedEOF}))
	b := pagina(h, "GET", "/painel/resumo", sessaoAdmin, nil).Body.String()
	if f := faltando(b, "Não deu para ler agora: a situação das atualizações", "Computadores com o agente"); len(f) > 0 || strings.Contains(b, "/tudo/xlsx") {
		t.Errorf("faltou %q", f)
	}
	for path, quer := range map[string]int{"tudo/xlsx": 500, "numeros/csv": 500, "todos/csv": 200} {
		if c := pagina(h, "GET", "/painel/resumo/"+path, sessaoAdmin, nil).Code; c != quer {
			t.Errorf("%s: %d", path, c)
		}
	}
}
