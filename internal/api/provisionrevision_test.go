package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// O que vai no pen drive é o que foi autorizado: a imagem que muda depois só vale para as próximas fichas.
func TestPenDriveSaiDaRevisaoAutorizada(t *testing.T) {
	agora := time.Now().UTC()
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }), api.WithPublicURL("https://patchd.exemplo:8443"),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("conta", "suporte")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	pronta := func(tombo, serie string) string {
		p := n.fichaPronta(url.Values{"tombo": {tombo}, "serie": {serie}, "nome": {"PC-0" + tombo}})
		if c, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {tombo}, "prazo": {"3"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
			t.Fatalf("autorizar: %d %s", c, loc)
		}
		return p
	}
	resposta := func(p string) string {
		t.Helper()
		r := comArquivos(t, h, sessaoN1, p+"/pendrive", url.Values{"disco": {"escolher"}}, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("pen drive: %d %s", r.Code, r.Header().Get("Location"))
		}
		return dentroDoZip(t, r.Body.Bytes())["autounattend.xml"]
	}
	antiga := pronta("41200", "ABC1200")
	if x := resposta(antiga); !strings.Contains(x, "<Name>suporte</Name>") {
		t.Fatal("a conta de antes")
	}
	img.Set("id", "1")
	img.Set("conta", "outraconta")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("mudar: %d %s", c, b)
	}
	if x := resposta(antiga); !strings.Contains(x, "<Name>suporte</Name>") || strings.Contains(x, "outraconta") {
		t.Error("o pen drive da ficha autorizada mudou com a imagem")
	}
	n.tem("a ficha avisa", n.ver(sessaoN1, antiga), "A imagem mudou depois da autorização", "1, a que foi autorizada")
	nova := pronta("41201", "ABC1201")
	if x := resposta(nova); !strings.Contains(x, "<Name>outraconta</Name>") {
		t.Error("a ficha nova não usa a imagem nova")
	}
	if strings.Contains(n.ver(sessaoN1, nova), "imagem-mudou") {
		t.Error("a ficha nova diz que a imagem mudou")
	}
	// Num pen drive para vários, as duas revisões não se misturam.
	const pack = "/painel/provisionamento/pendrive"
	n.tem("vários", n.ver(sessaoN1, pack), "revisão 1 · 1 computador", "revisão 2 · 1 computador")
	n.tem("a segunda", n.ver(sessaoN1, pack+"?imagem=1&versao=2"), "PC-041201", `name="versao" value="2"`)
	if r := comArquivos(t, h, sessaoN1, pack, url.Values{"imagem": {"1"}, "versao": {"1"}, "ficha": {"1", "2"}}, nil); r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), "na mesma revisão") {
		t.Errorf("revisões misturadas: %d", r.Code)
	}
	// Voltar à primeira cria a terceira, e não mexe nas autorizadas.
	n.tem("as revisões", n.ver(sessaoAdmin, "/painel/imagens/1"), "Revisão 2", "conta de administrador: suporte → outraconta", "Usar esta de novo")
	if c, _, _ := n.manda(sessaoN1, "/painel/imagens/1/voltar", url.Values{"versao": {"1"}}); c != http.StatusForbidden {
		t.Errorf("voltar por quem não é administrador: %d", c)
	}
	for _, v := range []string{"0", "9", "x"} {
		if c, _, _ := n.manda(sessaoAdmin, "/painel/imagens/1/voltar", url.Values{"versao": {v}}); c != http.StatusNotFound {
			t.Errorf("voltar à %s: %d", v, c)
		}
	}
	if c, loc, _ := n.manda(sessaoAdmin, "/painel/imagens/1/voltar", url.Values{"versao": {"1"}}); c != http.StatusSeeOther || !strings.Contains(loc, "voltou") {
		t.Errorf("voltar: %d %s", c, loc)
	}
	if c, loc, _ := n.manda(sessaoAdmin, "/painel/imagens/1/voltar", url.Values{"versao": {"1"}}); c != http.StatusSeeOther || !strings.Contains(loc, "igual") {
		t.Errorf("voltar ao que já é: %d %s", c, loc)
	}
	l, err := st.ProvisionRevisions(context.Background(), 1)
	if err != nil || len(l) != 3 || l[0].Content != l[2].Content {
		t.Fatalf("depois de voltar: %+v %v", l, err)
	}
	if x := resposta(nova); !strings.Contains(x, "<Name>outraconta</Name>") {
		t.Error("voltar mudou a ficha autorizada")
	}
	// Desfazer a autorização solta a ficha.
	if c, _, b := n.manda(sessaoAdmin, nova+"/desautorizar", url.Values{"nota": {"usar a imagem de agora"}}); c != http.StatusSeeOther {
		t.Fatalf("desautorizar: %d %s", c, b)
	}
	n.autoriza(sessaoAdmin, nova, url.Values{"confirma": {"41201"}, "prazo": {"3"}, "ciente": {"sim"}})
	if x := resposta(nova); !strings.Contains(x, "<Name>suporte</Name>") {
		t.Error("autorizada de novo, não pegou a imagem de agora")
	}
	if a, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "provisionamento.autorizar"}); len(a) != 3 || !strings.Contains(a[0].Detail, "revisão 3 da imagem") {
		t.Errorf("auditoria da autorização: %+v", a)
	}
}
