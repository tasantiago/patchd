package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/winmedia"
)

type esquema struct {
	Ref        string             `json:"$ref"`
	Type       string             `json:"type"`
	Format     string             `json:"format"`
	Enum       []string           `json:"enum"`
	Required   []string           `json:"required"`
	Properties map[string]esquema `json:"properties"`
	Items      *esquema           `json:"items"`
}

type openAPI struct {
	Paths map[string]map[string]struct {
		Security  []map[string][]string
		Responses map[string]struct {
			Content map[string]struct{ Schema esquema }
		}
	}
	Components struct {
		Schemas         map[string]esquema
		SecuritySchemes map[string]struct{ Name string }
	}
}

// confere diz o que, na resposta, não é o que o documento descreve: campo a mais, a menos ou de outro tipo.
func (o openAPI) confere(onde string, s esquema, v any) (erros []string) {
	if s.Ref != "" {
		nome := strings.TrimPrefix(s.Ref, "#/components/schemas/")
		r, ok := o.Components.Schemas[nome]
		if !ok {
			return []string{onde + ": não há o esquema " + nome}
		}
		return o.confere(onde, r, v)
	}
	ruim := func() []string { return []string{fmt.Sprintf("%s: %T não é %s", onde, v, s.Type)} }
	switch s.Type {
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return ruim()
		}
		for _, k := range s.Required {
			if _, ok := m[k]; !ok {
				erros = append(erros, onde+": falta "+k)
			}
		}
		for k, x := range m {
			p, ok := s.Properties[k]
			if !ok {
				erros = append(erros, onde+": o documento não conhece "+k)
				continue
			}
			erros = append(erros, o.confere(onde+"."+k, p, x)...)
		}
	case "array":
		l, ok := v.([]any)
		if !ok {
			return ruim()
		}
		for n, x := range l {
			erros = append(erros, o.confere(fmt.Sprintf("%s[%d]", onde, n), *s.Items, x)...)
		}
	case "string":
		x, ok := v.(string)
		if !ok {
			return ruim()
		}
		if _, err := time.Parse(time.RFC3339, x); s.Format == "date-time" && err != nil || len(s.Enum) > 0 && !slices.Contains(s.Enum, x) {
			return []string{onde + ": valor fora do documento: " + x}
		}
	case "integer":
		if x, ok := v.(float64); !ok || x != float64(int64(x)) {
			return ruim()
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return ruim()
		}
	default:
		return []string{onde + ": tipo desconhecido " + s.Type}
	}
	return erros
}

// O documento e a API dizem a mesma coisa: as mesmas rotas, e cada resposta com os campos descritos. Nenhuma rota autoriza apagar.
func TestAPIDoProvisionamento(t *testing.T) {
	bruto, err := os.ReadFile("../../docs/openapi-provisionamento.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc openAPI
	if err := json.Unmarshal(bruto, &doc); err != nil {
		t.Fatal(err)
	}
	// A conversa do computador ligado na ISO não é para outros programas: exige a chave que ele recebe com o código, e nenhuma destas autoriza nada (TestISONaHora).
	daISO := []string{"POST " + winmedia.BootStartPath, "POST " + winmedia.BootNextPath, "GET " + winmedia.BootFilePath + "{nome}"}
	var noCodigo, noDoc []string
	for _, r := range lerRotas(t) {
		if slices.Contains(daISO, r.Metodo+" "+r.Caminho) {
			continue
		}
		if strings.HasPrefix(r.Caminho, "/api/v1/provision/") {
			noCodigo = append(noCodigo, strings.ToLower(r.Metodo)+" "+r.Caminho)
			if r.Metodo != "GET" && r.Caminho != provision.StagePath {
				t.Errorf("%s %s: a API do provisionamento é só de consulta", r.Metodo, r.Caminho)
			}
		}
	}
	for p, ms := range doc.Paths {
		for m := range ms {
			if p != "/readyz" { // é do processo (cmd/server/ready_test.go)
				noDoc = append(noDoc, m+" "+p)
			}
		}
	}
	slices.Sort(noCodigo)
	slices.Sort(noDoc)
	if !slices.Equal(noCodigo, noDoc) {
		t.Errorf("as rotas: no código %q; no documento %q", noCodigo, noDoc)
	}
	etapas := doc.Components.Schemas["Ficha"].Properties["etapa"].Enum
	for _, e := range append(slices.Clone(provision.Stages), provision.StageAgain, provision.StageDisk, provision.StageDenied) {
		if !slices.Contains(etapas, e) {
			t.Errorf("o documento não conhece a etapa %q", e)
		}
	}

	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	pede := func(sessao, modelo, caminho string, status int) any {
		t.Helper()
		r := pagina(h, "GET", caminho, sessao, nil)
		if r.Code != status {
			t.Fatalf("%s: %d em vez de %d: %s", caminho, r.Code, status, r.Body)
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s: %s", caminho, ct)
		}
		var v any
		if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		resp, ok := doc.Paths[modelo]["get"].Responses[fmt.Sprint(status)]
		if !ok {
			t.Fatalf("%s: o documento não fala da resposta %d", modelo, status)
		}
		for _, e := range doc.confere(caminho, resp.Content["application/json"].Schema, v) {
			t.Error(e)
		}
		return v
	}
	const fichas, uma, previa, plataformas = "/api/v1/provision/orders", "/api/v1/provision/orders/{id}", "/api/v1/provision/orders/{id}/preview", "/api/v1/provision/platforms"
	if v := pede(sessaoTeste, fichas, fichas, 200); len(v.([]any)) != 0 {
		t.Errorf("sem ficha: %v", v)
	}
	n.manda(sessaoAdmin, "/painel/imagens", imagemWindows())
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	id := strings.TrimPrefix(p, "/painel/provisionamento/")

	s := pede(sessaoN1, previa, fichas+"/"+id+"/preview?disco=apagar", 200).(map[string]any)
	if s["comecaria_agora"] != false || s["apaga_sem_perguntar"] != true || len(s["passos"].([]any)) < 5 || len(s["arquivos"].([]any)) < 3 {
		t.Errorf("a simulação: %v", s)
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	f := pede(sessaoTeste, uma, fichas+"/"+id, 200).(map[string]any)
	if f["estado"] != provision.Authorized || f["serie"] != "ABC1200" || f["imagem_revisao"] != 1.0 || len(f["historia"].([]any)) < 2 {
		t.Errorf("a ficha: %v", f)
	}
	for _, l := range pede(sessaoTeste, plataformas, plataformas, 200).([]any) {
		if x := l.(map[string]any); x["produto"] == "windows-11" && x["imagens"].([]any)[0].(map[string]any)["estado"] != "experimental" {
			t.Errorf("sem nenhum computador entregue, a imagem não está provada: %v", x)
		}
	}
	n.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"engano na ficha"}})
	if a, b := len(pede(sessaoTeste, fichas, fichas, 200).([]any)), len(pede(sessaoTeste, fichas, fichas+"?todas=sim&limite=5", 200).([]any)); a != 0 || b != 1 {
		t.Errorf("abertas %d, todas %d", a, b)
	}
	if v := pede(sessaoTeste, fichas, fichas+"?todas=sim&desde=2099-01-01T00:00:00Z", 200); len(v.([]any)) != 0 {
		t.Errorf("desde o futuro: %v", v)
	}
	for _, c := range []struct {
		sessao, modelo, caminho string
		status                  int
	}{
		{"", fichas, fichas, 401}, {"", uma, fichas + "/" + id, 401}, {"", plataformas, plataformas, 401}, {"", previa, fichas + "/" + id + "/preview", 401},
		{sessaoTeste, uma, fichas + "/99", 404}, {sessaoTeste, uma, fichas + "/x", 404}, {sessaoN1, previa, fichas + "/99/preview", 404},
		{sessaoTeste, fichas, fichas + "?desde=ontem", 400}, {sessaoTeste, fichas, fichas + "?limite=5000", 400}, {sessaoTeste, fichas, fichas + "?limite=-1", 400},
	} {
		pede(c.sessao, c.modelo, c.caminho, c.status)
	}
	if r := pagina(h, http.MethodPost, fichas+"/"+id, sessaoAdmin, nil); r.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST na ficha: %d", r.Code)
	}
}
