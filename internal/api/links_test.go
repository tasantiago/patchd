package api_test

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"

	xhtml "golang.org/x/net/html"
)

var (
	hrefDaPagina = regexp.MustCompile(`href="(/painel[^"#]*)`)
	formDaPagina = regexp.MustCompile(`<form[^>]*method="post"[^>]*action="([^"]+)"`)
	numeroNoLink = regexp.MustCompile(`\d+`)
	marcaDeRota  = regexp.MustCompile(`\\\{[^}]*\\\}`)
)

// O formaction de um botão herda o método do formulário. Um GET, como o CSV
// da cobertura, deve ser visitado com a sessão do perfil, não procurado entre os POSTs.
func destinosDosBotoes(t *testing.T, page string) (get, post []string) {
	t.Helper()
	if !strings.Contains(page, "formaction=") {
		return nil, nil
	}
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	attr := func(n *xhtml.Node, key string) string {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
		return ""
	}
	for n := range doc.Descendants() {
		if n.Type != xhtml.ElementNode || (n.Data != "button" && n.Data != "input") {
			continue
		}
		action := attr(n, "formaction")
		if action == "" {
			continue
		}
		method := attr(n, "formmethod")
		if method == "" {
			for parent := range n.Ancestors() {
				if parent.Type == xhtml.ElementNode && parent.Data == "form" {
					method = attr(parent, "method")
					break
				}
			}
		}
		if strings.EqualFold(method, "get") {
			get = append(get, action)
		} else {
			post = append(post, action)
		}
	}
	return get, post
}

// TestLinksEBotoesDoPerfil percorre o painel seguindo os links, com cada perfil: nenhum leva a uma
// página recusada, que não existe ou que falhou, e nenhum formulário mostrado é de uma rota que o
// perfil não alcança (o botão que só responde "sem permissão").
func TestLinksEBotoesDoPerfil(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithJobKey(priv), api.WithSettings(parametrosFixos{api.HelpKey: api.HelpOn}))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	checkinCom(t, h, cred, posturaWin(func(p *protocol.Posture) { p.Firewall.Enabled = bp(false) }))
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix, protocol.CapabilityMessage})
	pedeAjuda(t, h, cred, contaAna, "impressora", "não imprime")

	type destino struct {
		re     *regexp.Regexp
		classe string
	}
	var posts []destino
	for _, r := range lerRotas(t) {
		if r.Metodo == "POST" {
			posts = append(posts, destino{regexp.MustCompile("^" + marcaDeRota.ReplaceAllString(regexp.QuoteMeta(r.Caminho), "[^/]+") + "$"), r.Classe})
		}
	}
	classeDe := func(caminho string) string {
		achou := ""
		for _, d := range posts {
			if d.re.MatchString(caminho) && (achou == "" || !strings.Contains(d.re.String(), "[^/]+")) {
				achou = d.classe
			}
		}
		return achou
	}
	for perfil, c := range map[string]struct {
		sessao string
		posts  []string
	}{
		"leitura":     {sessaoTeste, []string{clSessao, clForm}},
		"atendimento": {sessaoN1, []string{clSessao, clForm, clAtende}},
		"admin":       {sessaoAdmin, []string{clSessao, clForm, clAtende, clAdmin, clAdminAc, clAppleAc}},
	} {
		t.Run(perfil, func(t *testing.T) {
			fila, veio, forma, forms := []string{"/painel/"}, map[string]string{"/painel/": ""}, map[string]int{}, map[string]bool{}
			// O inventário Windows repete as combinações de ordenação, filtros,
			// etiquetas e CSV. Verifique a convergência de cada visão separadamente.
			visitadas := map[string]int{}
			for len(fila) > 0 {
				x := fila[0]
				fila = fila[1:]
				visao := "geral"
				if u, err := url.Parse(x); err == nil {
					switch u.Path {
					case "/painel/inventario", "/painel/inventario.csv", "/painel/etiquetas":
						visao = "inventário"
						if u.Query().Get("so") == "windows" {
							visao = "windows"
						}
					}
				}
				visitadas[visao]++
				if visitadas[visao] > 1500 {
					t.Fatalf("páginas demais: os links da visão %s não convergem", visao)
				}
				r := pagina(h, "GET", x, c.sessao, nil)
				if r.Code == http.StatusNotFound && strings.Contains(x, "-000") {
					continue // as máquinas de mentira de ambientePaginas, que só existem na avaliação
				}
				if r.Code >= 400 {
					t.Errorf("%s (em %s): %d", x, veio[x], r.Code)
					continue
				}
				if r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Type"), "text/html") {
					continue
				}
				b := r.Body.String()
				links, actions := destinosDosBotoes(t, b)
				for _, m := range formDaPagina.FindAllStringSubmatch(b, -1) {
					actions = append(actions, html.UnescapeString(m[1]))
				}
				for _, action := range actions {
					u, err := url.Parse(action)
					if err != nil || forms[u.Path] {
						continue
					}
					forms[u.Path] = true
					if k := classeDe(u.Path); k == "" {
						t.Errorf("formulário para uma rota que não existe: %s (em %s)", action, x)
					} else if !slices.Contains(c.posts, k) {
						t.Errorf("formulário que o perfil não pode usar: %s, %s (em %s)", action, k, x)
					}
				}
				for _, m := range hrefDaPagina.FindAllStringSubmatch(b, -1) {
					links = append(links, html.UnescapeString(m[1]))
				}
				for _, l := range links {
					k := numeroNoLink.ReplaceAllString(l, "N")
					if _, ok := veio[l]; ok || forma[k] >= 2 {
						continue
					}
					veio[l], forma[k] = x, forma[k]+1
					fila = append(fila, l)
				}
			}
			if len(veio) < 60 || perfil == "admin" && len(forms) < 30 {
				t.Errorf("o percurso ficou curto: %d páginas, %d formulários", len(veio), len(forms))
			}
			t.Logf("%d links, %d formulários", len(veio), len(forms))
		})
	}
}
