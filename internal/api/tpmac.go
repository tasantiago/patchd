package api

import (
	"cmp"
	"context"
	"html/template"

	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Programas de terceiros nos Macs, pelo Installomator (docs/operacao.md): a aprovação pelo painel. Não há instalador guardado, porque
// cada Mac baixa do fabricante: o que se aprova é a versão de referência, a partir da qual o Mac conta como em dia.

// macRules: os programas que os Macs instalam pelo Installomator, por identificador.
func (a *api) macRules() map[string]thirdparty.App {
	out := map[string]thirdparty.App{}
	if a.tpManifest == nil {
		return out
	}
	for _, r := range a.tpManifest.For("macos") {
		if r.Install != nil && r.Install.Installomator != "" {
			out[r.ID] = r
		}
	}
	return out
}

// macRefs: a versão de referência de cada um. Sem ela, ou se ela não se compara, o programa fica de fora.
func (a *api) macRefs(ctx context.Context) (map[string]string, error) {
	rules, out := a.macRules(), map[string]string{}
	if len(rules) == 0 {
		return out, nil
	}
	refs, err := a.store.ThirdPartyVersions(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if _, ok := rules[r.App]; ok && r.OS == "macos" && tpVersionReadable(r.Version) {
			out[r.App] = r.Version
		}
	}
	return out, nil
}

// tpMacCard é o quadro "Nos Macs", na página do programa.
type tpMacCard struct {
	Label                     string // o rótulo do Installomator
	Reference                 string // a versão do fabricante; "" enquanto o catálogo não a trouxe
	Approved, By, At, Note    string // a aprovada mais nova
	CanApprove, CanRevoke, Up bool   // Up: a aprovada já é a de referência
	Windows                   bool   // o programa também tem regra no Windows
	Problem                   string // por que o servidor não entrega o Installomator
}

func (a *api) tpMacCardOf(ctx context.Context, app string, admin bool) (*tpMacCard, error) {
	rule, ok := a.macRules()[app]
	if !ok {
		return nil, nil
	}
	refs, err := a.macRefs(ctx)
	if err != nil {
		return nil, err
	}
	approvals, err := a.store.ThirdPartyApprovals(ctx)
	if err != nil {
		return nil, err
	}
	c := &tpMacCard{Label: rule.Install.Installomator, Reference: refs[app], Windows: a.installRule(app) != nil}
	for _, ap := range approvals {
		if ap.AppID == app && (c.Approved == "" || compareTPVersion(ap.Version, c.Approved) > 0) {
			c.Approved, c.By, c.At, c.Note = ap.Version, ap.ApprovedBy, a.stamp(ap.ApprovedAt), ap.Note
		}
	}
	c.Up = c.Approved != "" && (c.Reference == "" || !newerTPVersion(c.Reference, c.Approved))
	c.CanApprove, c.CanRevoke = admin && c.Reference != "" && !c.Up, admin && c.Approved != "" && !c.Windows
	_, c.Problem = a.macScript()
	c.Problem = cmp.Or(c.Problem, map[bool]string{true: "o catálogo ainda não trouxe a versão do fabricante"}[c.Reference == ""])
	return c, nil
}

func init() {
	template.Must(pages.New("programa-nos-macs").Parse(`{{define "programa-nos-macs"}}{{with .Mac}}<div class="card" id="macs"><div class="card-cab"><h2>Nos Macs</h2><span class="muted">pelo Installomator, rótulo <code>{{.Label}}</code></span></div>
<p class="muted">Cada Mac baixa a versão mais nova do próprio fabricante, e o Installomator confere a assinatura dele. Aqui se aprova a partir de que versão o Mac conta como em dia: os que têm uma menor recebem a atualização.</p>
{{with .Problem}}<p class="aviso atencao">Os Macs ainda não atualizam este programa: {{.}}.</p>{{end}}
<dl class="dados"><dt>Versão do fabricante</dt><dd>{{if .Reference}}<code>{{.Reference}}</code>{{else}}—{{end}}</dd>
<dt>Aprovada</dt><dd>{{if .Approved}}<code>{{.Approved}}</code> <span class="muted">{{.By}} · {{.At}}</span>{{with .Note}}<div class="muted nota">{{.}}</div>{{end}}{{if .CanRevoke}}<form class="inline" method="post" action="/painel/patch/terceiros/revogar"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Approved}}"><button class="perigo" type="submit">Revogar</button></form>{{end}}{{else}}nenhuma{{end}}</dd></dl>
{{if .CanApprove}}<form class="acao" method="post" action="/painel/patch/terceiros/aprovar"><input type="hidden" name="app" value="{{$.P.AppID}}"><input type="hidden" name="version" value="{{.Reference}}"><input name="nota" maxlength="{{$.MaxNote}}" placeholder="Observação (opcional), ex.: testado num Mac" aria-label="observação da aprovação para os Macs"><button type="submit">Aprovar a {{.Reference}}</button></form>{{if .Windows}}<p class="muted">A aprovação é do programa e da versão: vale também para o instalador do Windows desta versão, quando ele for guardado.</p>{{end}}{{end}}</div>{{end}}{{end}}`))
}
