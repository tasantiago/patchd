package api_test

import (
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Matriz de rotas (Aula 20.1, S4 do bloco de segurança). O teste lê o api.go como código
// (go/parser), acha cada mux.Handle e classifica a rota pela guarda que a envolve. Uma rota
// nova sem guarda conhecida, um POST do painel sem conferência de origem ou um formulário de
// admin sem adminAction quebram o teste antes de chegar ao servidor. Depois, cada rota é
// chamada de verdade: sem sessão, com a credencial de uma máquina, com sessão de leitura e,
// nos formulários, de outra origem. E a matriz em docs/rotas.md é gerada daqui (-update).

var atualizaMatriz = flag.Bool("update", false, "reescreve docs/rotas.md com a matriz de rotas")

// Classes de rota, pela guarda.
const (
	clAppleWebhook = "Apple Business (assinatura HMAC)"
	clPublica      = "pública"
	clForm         = "formulário público"
	clAgente       = "agente"
	clSessao       = "sessão (página)"
	clSessaoAP     = "sessão (API)"
	clAdmin        = "admin (leitura)"
	clAdminAc      = "admin (ação)"
	clAtende       = "atendimento (ação)"
	clAtendeLe     = "atendimento (leitura)"
	clPropria      = "sessão (ação na própria conta)"
	clAppleAc      = "Apple Business (permissão da operação)"
)

// publicas: as únicas rotas sem sessão nem credencial. Uma nova entra aqui de propósito, com o
// motivo, ou o teste quebra.
var publicas = map[string]string{
	"POST /api/v1/enroll":                    "registro da máquina: exige um token de enrollment no corpo",
	"POST /api/v1/provision/stage":           "o pen drive de uma ficha conta em que ponto está: exige o token de registro dela, e a resposta só diz se a formatação está autorizada",
	"POST /api/v1/provision/boot/start":      "o computador ligado na ISO pede um código: ele ainda não tem credencial, não recebe nada além do código, e há limite por endereço",
	"POST /api/v1/provision/boot/next":       "idem: exige a chave que ele recebeu com o código, e o plano só sai depois que alguém com conta escolhe no painel",
	"GET /api/v1/provision/boot/file/{nome}": "idem: os arquivos da ficha dele, com a mesma chave",
	"GET /painel/favicon.svg":                "ícone",
	"GET /painel/estilo.css":                 "folha de estilo do painel (Aula 20.4): a tela de login também usa",
	"GET /painel/escuro.css":                 "modo escuro da folha de estilo: a tela de login também usa",
	"GET /painel/logo":                       "logotipo da tela de login (Aula 19.1)",
	"GET /painel/entrar":                     "tela de login",
	"POST /painel/entrar":                    "login (conferência de origem, limite de tentativas)",
	"POST /painel/entrar/codigo":             "a segunda etapa do login: exige o bilhete cifrado da primeira (5 minutos) e tem limite de tentativas",
	"POST /painel/sair":                      "saída (conferência de origem)",
	"GET /painel/oidc/entrar":                "início do login pelo RHBK (state, nonce e PKCE)",
	"GET /painel/oidc/retorno":               "volta do RHBK (confere state, nonce e o ID token)",
}

// doAtendimento: tudo o que o perfil atendimento muda (docs/perfis.md). Uma rota nova entra aqui de
// propósito: o que é decisão do administrador fica com o adminAction.
var doAtendimento = map[string]string{
	"POST /painel/maquinas/{id}/diagnostico":                "só lê a máquina",
	"POST /painel/maquinas/{id}/formatar":                   "ler tamanhos, quantidades e datas antes de formatar; nenhum arquivo é aberto (beforeformat.go)",
	"POST /painel/maquinas/{id}/corrigir":                   "catálogo fechado; as correções de segurança são só do admin (quickFixAction)",
	"POST /painel/maquinas/{id}/software/instalar":          "só o que está na lista do Linux, que o administrador mantém; outro pacote é só do admin (linuxInstallAction)",
	"POST /painel/maquinas/{id}/recado":                     "um texto na tela, com o nome de quem mandou",
	"POST /painel/maquinas/{id}/conversa":                   "conversar com quem está no computador é atender",
	"POST /painel/conversas/{id}/dizer":                     "idem, e só quem abriu escreve",
	"POST /painel/conversas/{id}/chamar":                    "idem: chama a atenção de quem já está na conversa, com intervalo",
	"POST /painel/conversas/{id}/encerrar":                  "idem; quem abriu pode ter saído",
	"POST /painel/maquinas/{id}/anotacoes":                  "anota e fixa; apagar é só do admin (noteAction)",
	"POST /painel/maquinas/{id}/desaparecido":               "quem recebe a ligação marca; nada muda no computador",
	"POST /painel/desaparecidos/{id}/encerrar":              "quem recebe de volta encerra, dizendo o que aconteceu",
	"POST /painel/provisionamento":                          "prepara a ficha de um computador; nada muda nele, e formatar pede autorização",
	"POST /painel/provisionamento/{id}":                     "idem, enquanto ninguém autorizou",
	"POST /painel/provisionamento/{id}/autorizar":           "autorizar a formatação é do admin; do atendimento, só com o parâmetro ligado (provisionAuthorizeAction)",
	"POST /painel/provisionamento/{id}/bios-senha":          "a senha provisória que o próprio técnico digita na BIOS sem senha; a definitiva é só do admin, e cada consulta fica na auditoria",
	"POST /painel/provisionamento/{id}/pronto":              "diz qual computador do parque é o da ficha; nada muda nele",
	"POST /painel/provisionamento/pendrive":                 "o mesmo, para vários computadores já autorizados, com um token para cada um",
	"POST /painel/provisionamento/{id}/liberar":             "a mesma confirmação de baixar outro pen drive, numa ficha cuja formatação já está autorizada",
	"POST /painel/provisionamento/{id}/pendrive":            "os arquivos do instalador de um computador já autorizado, com um token que só vale para ele",
	"POST /painel/provisionamento/iso":                      "escreve o código que está na tela de um computador ligado na ISO; nada muda nele",
	"POST /painel/provisionamento/iso/pc/{sessao}/ficha":    "abre a ficha desse computador; formatar pede autorização",
	"POST /painel/provisionamento/iso/pc/{sessao}/instalar": "apaga o disco escolhido: só com a ficha autorizada, ou por quem pode autorizar (isoRunAction)",
	"POST /painel/provisionamento/lote":                     "abre as fichas de uma planilha; autorizar a formatação é outro passo",
	"POST /painel/provisionamento/{id}/entregar":            "registra quem recebeu e guarda o relatório; nada muda no computador",
	"POST /painel/provisionamento/{id}/roteiro":             "marca os passos da casa já feitos; nada muda no computador",
	"POST /painel/provisionamento/{id}/desautorizar":        "volta atrás: o computador deixa de poder ser formatado",
	"POST /painel/provisionamento/{id}/cancelar":            "desiste, dizendo por quê; nada muda no computador",
	"POST /painel/maquinas/{id}/buscar":                     "a busca que o agente já faz sozinho",
	"POST /painel/maquinas/{id}/ligar":                      "o pacote que liga a máquina",
	"POST /painel/atendimento/lote":                         "o mesmo que responder, resolver ou anotar em cada pedido",
	"POST /painel/atendimento/novo":                         "abre o pedido de quem ligou, em nome de quem atendeu",
	"POST /painel/atendimento/{id}/passar":                  "entrega o pedido a um colega que atende",
	"POST /painel/atendimento/{id}/retorno":                 "marca quando quem atende volta a falar com a pessoa",
	"POST /painel/atendimento/{id}/acao":                    "o próprio trabalho do atendimento",
	"POST /painel/alertas/antivirus/reconhecer":             "diz que alguém viu; não fecha",
	"POST /painel/alertas/{id}/reconhecer":                  "diz que alguém viu; não fecha",
	"POST /painel/telegram/autenticador/novo":               "o autenticador da própria conta (telegramGate: só com o parâmetro ligado)",
	"POST /painel/telegram/autenticador":                    "idem",
	"POST /painel/telegram/codigo":                          "o código de vínculo da própria conta",
	"POST /painel/telegram/desvincular":                     "só o próprio vínculo; o de outro é do admin",
}

// daPropriaConta: o que qualquer perfil muda, só na própria conta. O nome da conta vem da sessão, nunca
// do formulário.
var daPropriaConta = map[string]bool{
	"POST /painel/autenticador/novo": true, "POST /painel/autenticador/confirmar": true,
	"POST /painel/autenticador/reserva": true, "POST /painel/autenticador/remover": true,
}

type rota struct {
	Metodo, Caminho string
	Guardas         []string
	Classe          string
	Linha           int
}

// constantes do protocolo que aparecem nos caminhos.
var constantes = map[string]string{
	"OfflineCatalogPath":     protocol.OfflineCatalogPath,
	"PackagesPath":           protocol.PackagesPath,
	"BundlesPath":            protocol.BundlesPath,
	"JobResultPath":          protocol.JobResultPath,
	"SelfServiceCatalogPath": protocol.SelfServiceCatalogPath,
	"SelfServiceRequestPath": protocol.SelfServiceRequestPath,
	"SelfServiceSuggestPath": protocol.SelfServiceSuggestPath,
	"SelfServiceHelpPath":    protocol.SelfServiceHelpPath, "SelfServiceHelpClosePath": protocol.SelfServiceHelpClosePath,
	"SelfServiceHelpReplyPath": protocol.SelfServiceHelpReplyPath, "SelfServiceHelpFixPath": protocol.SelfServiceHelpFixPath,
	"SelfServicePrintersPath": protocol.SelfServicePrintersPath,
	"SelfServiceGuidesPath":   protocol.SelfServiceGuidesPath, "SelfServiceGuideVotePath": protocol.SelfServiceGuideVotePath,
	"SelfServiceHelpPhotoPath": protocol.SelfServiceHelpPhotoPath, "SelfServiceChangesPath": protocol.SelfServiceChangesPath,
	"SelfServiceLogoPath":    protocol.SelfServiceLogoPath,
	"SelfServiceNoticesPath": protocol.SelfServiceNoticesPath,
	"ChannelPath":            protocol.ChannelPath,
	"WinCachePath":           protocol.WinCachePath,
	"ShieldPath":             protocol.ShieldPath,
	"ScreenPath":             protocol.ScreenPath,
	"TalkPath":               protocol.TalkPath,
	"DiskKeyPath":            protocol.DiskKeyPath,
	"RecoveryPath":           protocol.RecoveryPath,
}

func avaliaCaminho(t *testing.T, e ast.Expr) string {
	t.Helper()
	switch x := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(x.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	case *ast.BinaryExpr:
		return avaliaCaminho(t, x.X) + avaliaCaminho(t, x.Y)
	case *ast.SelectorExpr:
		if v, ok := constantes[x.Sel.Name]; ok {
			return v
		}
	}
	t.Fatalf("caminho que o teste não sabe ler: %T (acrescente a constante em 'constantes')", e)
	return ""
}

// guardas: a cadeia de envoltórios, de fora para dentro (a.sameOrigin(a.adminAction(h)) →
// sameOrigin, adminAction). staleAfter não é guarda.
func guardas(e ast.Expr) []string {
	var out []string
	for {
		c, ok := e.(*ast.CallExpr)
		if !ok || len(c.Args) != 1 {
			return out
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name != "staleAfter" {
			out = append(out, sel.Sel.Name)
		}
		e = c.Args[0]
	}
}

func classe(g []string) string {
	switch strings.Join(g, ">") {
	case "":
		return clPublica
	case "sameOrigin":
		return clForm
	case "machineAuth", "machineAuthCached", "machineAuthDownload": // a credencial do agente (no canal, guardada por um minuto; nos downloads, a fila dos agentes cobre só a credencial)
		return clAgente
	case "panelPage":
		return clSessao
	case "sessionAuth":
		return clSessaoAP
	case "adminAction":
		return clAdmin
	case "sameOrigin>adminAction":
		return clAdminAc
	case "sameOrigin>supportAction":
		return clAtende
	case "sameOrigin>ownAction":
		return clPropria
	case "supportAction": // só GET: a tela que a pessoa mandou, que a leitura não vê
		return clAtendeLe
	case "appleWebhookAuth":
		return clAppleWebhook
	case "sameOrigin>appleAction":
		return clAppleAc
	}
	return ""
}

func lerRotas(t *testing.T) []rota {
	t.Helper()
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "api.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []rota
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || len(c.Args) != 2 || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "mux" {
			return true
		}
		pat := avaliaCaminho(t, c.Args[0])
		metodo, caminho, ok := strings.Cut(pat, " ")
		if !ok {
			t.Errorf("%s: rota sem método (%q): toda rota declara GET ou POST", fs.Position(c.Pos()), pat)
			return true
		}
		g := guardas(c.Args[1])
		out = append(out, rota{Metodo: metodo, Caminho: caminho, Guardas: g, Classe: classe(g), Linha: fs.Position(c.Pos()).Line})
		return true
	})
	if len(out) < 50 {
		t.Fatalf("só %d rotas lidas: o api.go mudou de forma?", len(out))
	}
	return out
}

// TestMatrizDeRotas: as regras, só olhando o código.
func TestMatrizDeRotas(t *testing.T) {
	rotas := lerRotas(t)
	vistas := map[string]bool{}
	for _, r := range rotas {
		chave := r.Metodo + " " + r.Caminho
		if vistas[chave] {
			t.Errorf("api.go:%d: %s registrada duas vezes", r.Linha, chave)
		}
		vistas[chave] = true
		_, publica := publicas[chave]
		switch {
		case r.Classe == "":
			t.Errorf("api.go:%d: %s com guarda desconhecida %v: use machineAuth, panelPage, sessionAuth, adminAction ou sameOrigin(adminAction)", r.Linha, chave, r.Guardas)
		case (r.Classe == clPublica || r.Classe == clForm) && !publica:
			t.Errorf("api.go:%d: %s ficou sem sessão nem credencial: se é de propósito, ponha em 'publicas' com o motivo", r.Linha, chave)
		case strings.HasPrefix(r.Caminho, "/api/v1/agent/") && r.Classe != clAgente:
			t.Errorf("api.go:%d: %s é da API do agente e não exige a credencial da máquina", r.Linha, chave)
		case r.Metodo == "POST" && strings.HasPrefix(r.Caminho, "/painel/") && !publica && r.Classe != clAdminAc && r.Classe != clAppleAc && r.Classe != clAtende && !daPropriaConta[chave]:
			t.Errorf("api.go:%d: %s muda alguma coisa no painel sem sameOrigin(adminAction(...))", r.Linha, chave)
		case strings.HasPrefix(r.Caminho, "/painel/configuracao") && r.Classe != clAdmin && r.Classe != clAdminAc:
			t.Errorf("api.go:%d: %s é da Configuração e não é só de admin", r.Linha, chave)
		case r.Classe == clAtendeLe && r.Metodo != "GET":
			t.Errorf("api.go:%d: %s muda alguma coisa sem sameOrigin", r.Linha, chave)
		case r.Metodo != "GET" && r.Metodo != "POST":
			t.Errorf("api.go:%d: %s: só GET e POST (o painel não usa outros métodos)", r.Linha, chave)
		}
	}
	for _, r := range rotas {
		chave := r.Metodo + " " + r.Caminho
		if _, ok := doAtendimento[chave]; ok != (r.Classe == clAtende) {
			t.Errorf("api.go:%d: %s (%s): o que o atendimento faz está em 'doAtendimento', com o motivo", r.Linha, chave, r.Classe)
		}
	}
	for k := range doAtendimento {
		if !vistas[k] {
			t.Errorf("'doAtendimento' cita %s, que não existe mais", k)
		}
	}
	for _, r := range rotas {
		if chave := r.Metodo + " " + r.Caminho; daPropriaConta[chave] != (r.Classe == clPropria) {
			t.Errorf("api.go:%d: %s (%s): o que qualquer perfil muda está em 'daPropriaConta'", r.Linha, chave, r.Classe)
		}
	}
	for k := range publicas {
		if !vistas[k] {
			t.Errorf("'publicas' cita %s, que não existe mais", k)
		}
	}
	matriz := matrizMarkdown(rotas)
	const arquivo = "../../docs/rotas.md"
	if *atualizaMatriz {
		if err := os.WriteFile(arquivo, []byte(matriz), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	atual, err := os.ReadFile(arquivo)
	if err != nil || string(atual) != matriz {
		t.Errorf("docs/rotas.md desatualizada: rode go test ./internal/api -run TestMatrizDeRotas -update e faça o commit junto")
	}
}

var quemPode = map[string]string{
	clAppleWebhook: "assinatura HMAC-SHA256 Apple, data recente e deduplicação persistente",
	clPublica:      "qualquer um", clForm: "qualquer um, só da própria origem", clAgente: "máquina registrada (credencial)",
	clSessao: "sessão do painel (leitura ou admin)", clSessaoAP: "sessão do painel (leitura ou admin)",
	clAtendeLe: "sessão de atendimento ou de admin",
	clPropria:  "sessão do painel (qualquer perfil), só na própria conta e só da própria origem",
	clAdmin:    "sessão de admin", clAdminAc: "sessão de admin, só da própria origem",
	clAtende:  "sessão de atendimento ou de admin, só da própria origem",
	clAppleAc: "sessão de admin ou permissão Apple específica da operação, só da própria origem",
}

var semSessao = map[string]string{
	clAppleWebhook: "401",
	clPublica:      "atende", clForm: "atende", clAgente: "401", clSessao: "303 → /painel/entrar", clSessaoAP: "401",
	clAtendeLe: "303 → /painel/entrar", clPropria: "303 → /painel/entrar",
	clAdmin: "303 → /painel/entrar", clAdminAc: "303 → /painel/entrar",
	clAtende:  "303 → /painel/entrar",
	clAppleAc: "303 → /painel/entrar",
}

func matrizMarkdown(rotas []rota) string {
	var b strings.Builder
	b.WriteString("# Matriz de rotas\n\n")
	b.WriteString("Gerada pelo teste `TestMatrizDeRotas` (internal/api/rotas_test.go) a partir do `api.go`: não edite à mão.\n")
	b.WriteString("Para atualizar: `go test ./internal/api -run TestMatrizDeRotas -update`. O teste `TestMatrizDeRotasNaPratica`\n")
	b.WriteString("chama cada rota sem sessão, com a credencial de uma máquina, com sessão de leitura e, nos formulários,\n")
	b.WriteString("de outra origem. As rotas do processo (`/healthz`, `/repo/`, o proxy do apt e a porta de métricas)\n")
	b.WriteString("ficam em cmd/server e estão no modelo de ameaças (docs/seguranca.md).\n\n")
	ordem := []string{clPublica, clForm, clAgente, clSessao, clSessaoAP, clPropria, clAtende, clAtendeLe, clAdmin, clAdminAc, clAppleAc, clAppleWebhook}
	for _, c := range ordem {
		var l []rota
		for _, r := range rotas {
			if r.Classe == c {
				l = append(l, r)
			}
		}
		if len(l) == 0 {
			continue
		}
		slices.SortFunc(l, func(a, b rota) int { return strings.Compare(a.Caminho+a.Metodo, b.Caminho+b.Metodo) })
		fmt.Fprintf(&b, "## %s (%d)\n\nQuem pode: %s. Sem sessão: %s.", strings.ToUpper(c[:1])+c[1:], len(l), quemPode[c], semSessao[c])
		if c == clAdmin || c == clAdminAc || c == clAtende || c == clAtendeLe {
			quem := "leitura"
			if c != clAtende && c != clAtendeLe {
				quem = "leitura ou de atendimento"
			}
			b.WriteString(" Sessão de " + quem + ": 403, com o evento acesso.negado na auditoria.")
		}
		if c == clForm || c == clAdminAc || c == clAppleAc || c == clAtende || c == clPropria {
			b.WriteString(" De outra origem: 403.")
		}
		b.WriteString("\n\n| Método | Caminho |")
		if c == clPublica || c == clForm {
			b.WriteString(" Por que é aberta |")
		}
		b.WriteString("\n|---|---|")
		if c == clPublica || c == clForm {
			b.WriteString("---|")
		}
		b.WriteString("\n")
		for _, r := range l {
			fmt.Fprintf(&b, "| %s | `%s` |", r.Metodo, r.Caminho)
			if c == clPublica || c == clForm {
				fmt.Fprintf(&b, " %s |", publicas[r.Metodo+" "+r.Caminho])
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

var parametro = regexp.MustCompile(`\{[a-z0-9]+\}`)

// caminhoDeTeste troca os parâmetros por valores plausíveis.
func caminhoDeTeste(p string) string {
	p = strings.ReplaceAll(p, "{$}", "")
	return parametro.ReplaceAllStringFunc(p, func(s string) string {
		switch s {
		case "{sha256}":
			return strings.Repeat("ab", 32)
		case "{version}":
			return "v0.0.1"
		case "{ring}":
			return "1"
		case "{op}":
			return "pausar"
		case "{name}":
			return "fulano"
		case "{id}":
			return "60ef97e4-0001"
		}
		return "x"
	})
}

// TestMatrizDeRotasNaPratica: cada rota, chamada de verdade, recusa quem não pode.
func TestMatrizDeRotasNaPratica(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(context.Background(), hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)

	chama := func(r rota, mods ...func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(r.Metodo, "http://patchd.exemplo"+caminhoDeTeste(r.Caminho), strings.NewReader("a=1"))
		req.Host = "patchd.exemplo"
		if r.Metodo == "POST" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for _, m := range mods {
			m(req)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	cookie := func(v string) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: v}) }
	}
	maquina := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+maq.Credential) }
	deFora := func(r *http.Request) {
		r.Header.Set("Origin", "https://atacante.exemplo")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}
	recusa := func(r rota, quem string, w *httptest.ResponseRecorder, codigos ...int) {
		t.Helper()
		if !slices.Contains(codigos, w.Code) {
			t.Errorf("%s %s (%s) %s: %d, esperava %v", r.Metodo, r.Caminho, r.Classe, quem, w.Code, codigos)
		}
		if w.Code == http.StatusSeeOther && w.Header().Get("Location") != "/painel/entrar" {
			t.Errorf("%s %s %s: redirecionou para %q", r.Metodo, r.Caminho, quem, w.Header().Get("Location"))
		}
	}
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	for _, r := range lerRotas(t) {
		switch r.Classe {
		case clAppleWebhook:
			recusa(r, "sem assinatura", chama(r), 401)
			recusa(r, "sessão não substitui assinatura", chama(r, cookie(sessaoAdmin)), 401)
			recusa(r, "agente não substitui assinatura", chama(r, maquina), 401)
		case clAgente:
			recusa(r, "sem credencial", chama(r), 401)
			recusa(r, "com a sessão de admin no lugar da credencial", chama(r, cookie(sessaoAdmin)), 401)
			if w := chama(r, maquina); w.Code == 401 || w.Code == 403 {
				t.Errorf("%s %s: a credencial da máquina foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clSessao:
			recusa(r, "sem sessão", chama(r), 303)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 303)
			if w := chama(r, cookie(sessaoTeste)); w.Code == 303 || w.Code == 401 || w.Code == 403 {
				t.Errorf("%s %s: a sessão de leitura foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clSessaoAP:
			recusa(r, "sem sessão", chama(r), 401)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 401)
			if w := chama(r, cookie(sessaoTeste)); w.Code == 401 || w.Code == 403 {
				t.Errorf("%s %s: a sessão de leitura foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clAtende:
			recusa(r, "sem sessão", chama(r), 303)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 303)
			recusa(r, "com sessão de leitura", chama(r, cookie(sessaoTeste)), 403)
			recusa(r, "de outra origem, com sessão de atendimento", chama(r, cookie(sessaoN1), deFora), 403)
			if w := chama(r, cookie(sessaoN1)); w.Code == 401 || w.Code == 403 || w.Header().Get("Location") == "/painel/entrar" {
				t.Errorf("%s %s: a sessão de atendimento foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clPropria:
			recusa(r, "sem sessão", chama(r), 303)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 303)
			recusa(r, "de outra origem, com sessão de leitura", chama(r, cookie(sessaoTeste), deFora), 403)
			if w := chama(r, cookie(sessaoTeste)); w.Code == 401 || w.Code == 403 || w.Header().Get("Location") == "/painel/entrar" {
				t.Errorf("%s %s: a sessão de leitura foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clAtendeLe:
			recusa(r, "sem sessão", chama(r), 303)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 303)
			recusa(r, "com sessão de leitura", chama(r, cookie(sessaoTeste)), 403)
			if w := chama(r, cookie(sessaoN1)); w.Code == 303 || w.Code == 401 || w.Code == 403 {
				t.Errorf("%s %s: a sessão de atendimento foi recusada: %d", r.Metodo, r.Caminho, w.Code)
			}
		case clAdmin, clAdminAc, clAppleAc:
			recusa(r, "com sessão de atendimento", chama(r, cookie(sessaoN1)), 403)
			recusa(r, "sem sessão", chama(r), 303)
			recusa(r, "com a credencial da máquina", chama(r, maquina), 303)
			recusa(r, "com sessão de leitura", chama(r, cookie(sessaoTeste)), 403)
			if r.Classe == clAdminAc || r.Classe == clAppleAc {
				recusa(r, "de outra origem, com sessão de admin", chama(r, cookie(sessaoAdmin), deFora), 403)
			}
		case clForm:
			recusa(r, "de outra origem", chama(r, deFora), 403)
		}
	}
	// A sessão de admin continua valendo: nenhuma das chamadas acima a derrubou nem mudou nada
	// que a leitura não pudesse mudar.
	if w := chama(rota{Metodo: "GET", Caminho: "/painel/configuracao"}, cookie(sessaoAdmin)); w.Code != 200 {
		t.Errorf("admin depois das tentativas: %d", w.Code)
	}
}

// Toda tela que se abre sem escolher nada antes está na busca do topo, com o perfil da própria rota. A que não pode estar tem o motivo aqui.
func TestTodaTelaEstaNaBusca(t *testing.T) {
	fora := map[string]string{
		"/painel/aneis": "endereço antigo", "/painel/frota": "endereço antigo", "/painel/grupos-implantacao": "endereço antigo", "/painel/buscar": "a própria busca",
		"/painel/atendimento/lote": "vem dos pedidos marcados", "/painel/inventario/programa": "de um programa", "/painel/inventario/duplicado": "de um programa",
		"/painel/patch/item": "de uma atualização", "/painel/patch/programa": "de um programa", "/painel/pessoas/ver": "de uma pessoa",
	}
	perfis := map[string]string{clSessao: "", clAtendeLe: panel.RoleSupport, clAtende: panel.RoleSupport, clAdmin: panel.RoleAdmin, clAdminAc: panel.RoleAdmin}
	telas, achadas := api.ScreenPaths(), map[string]bool{}
	for endereco := range telas {
		caminho, _, _ := strings.Cut(endereco, "?")
		achadas[caminho] = false
	}
	for _, r := range lerRotas(t) {
		perfil, temSessao := perfis[r.Classe]
		caminho := strings.TrimSuffix(r.Caminho, "{$}")
		if r.Metodo != "GET" || !temSessao || !strings.HasPrefix(caminho, "/painel/") || strings.Contains(caminho, "{") || strings.Contains(caminho[strings.LastIndex(caminho, "/"):], ".") || fora[caminho] != "" {
			continue
		}
		if _, ok := achadas[caminho]; !ok {
			t.Errorf("api.go:%d: %s não está na busca do topo: ponha em screens (screens.go), ou em 'fora' com o motivo", r.Linha, caminho)
		}
		achadas[caminho] = true
		for endereco, quer := range telas {
			if c, _, _ := strings.Cut(endereco, "?"); c == caminho && quer != perfil {
				t.Errorf("%s: a busca mostra para o perfil %q, e a rota é de %q (%s)", endereco, quer, perfil, r.Classe)
			}
		}
	}
	for caminho, ok := range achadas {
		if !ok {
			t.Errorf("a busca oferece %s, que não é uma rota do painel", caminho)
		}
	}
}
