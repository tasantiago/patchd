package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// O patchd ao lado do sistema de chamados da instituição (docs/itsm.md). Quem já tem um não ganha uma
// segunda fila: com os pedidos do patchd desligados, eles somem também para a TI; a Central só leva a
// pessoa ao sistema de vocês; e quem atende copia o resumo do computador para colar no chamado.

const (
	ITSMNameKey = "PATCHD_ITSM_NOME"
	ITSMURLKey  = "PATCHD_ITSM_URL"

	// SupportPhoneKey: o telefone ou ramal do atendimento, para quando o jeito é ligar.
	SupportPhoneKey = "PATCHD_SUPORTE_TELEFONE"

	MaxITSMName     = 40
	maxITSMURL      = 500
	MaxSupportPhone = 80
)

// itsmFields: o que o endereço pode levar, para o formulário do chamado já abrir preenchido. O resumo é a
// Central que põe: o que ela conferiu no computador não passa pelo servidor.
var itsmFields = []string{"{computador}", "{patrimonio}", "{usuario}", protocol.DeskSummary}

// ParseITSMURL confere o endereço. Os campos só valem depois do nome do servidor.
func ParseITSMURL(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if len(v) > maxITSMURL {
		return "", fmt.Errorf("use até %d caracteres", maxITSMURL)
	}
	plain := v
	for _, f := range itsmFields {
		plain = strings.ReplaceAll(plain, f, "x")
	}
	u, err := url.Parse(plain)
	switch {
	case err != nil, u.Scheme != "https" && u.Scheme != "http", u.Host == "", u.Opaque != "":
		return "", errors.New("use o endereço inteiro, como https://chamados.exemplo.local/novo")
	case u.User != nil:
		return "", errors.New("o endereço não pode levar usuário nem senha")
	case strings.ContainsAny(plain, "{}\"'<>\\ ") || strings.ContainsFunc(plain, func(r rune) bool { return r < ' ' }):
		return "", errors.New("os campos aceitos são {computador}, {patrimonio}, {usuario} e {resumo}")
	}
	if rest, ok := strings.CutPrefix(v, u.Scheme+"://"); !ok || strings.Contains(strings.SplitN(rest, "/", 2)[0], "{") {
		return "", errors.New("os campos só valem depois do nome do servidor")
	}
	return v, nil
}

// itsmFill preenche os campos do computador e da pessoa. O do resumo fica: quem tem o texto o põe
// (protocol.DeskFill).
func itsmFill(v, computer, tombo, user string) string {
	return strings.NewReplacer("{computador}", protocol.DeskEscape(computer), "{patrimonio}", protocol.DeskEscape(tombo), "{usuario}", protocol.DeskEscape(user)).Replace(v)
}

// ParseSupportPhone confere o telefone do atendimento: uma linha curta, com o horário se quiserem.
func ParseSupportPhone(v string) (string, error) {
	v = strings.Join(strings.Fields(v), " ")
	return v, protocol.CheckSuggestionText(v, 0, MaxSupportPhone, false)
}

func (a *api) supportPhone() string {
	if a.params == nil {
		return ""
	}
	v, err := ParseSupportPhone(a.params.Value(SupportPhoneKey))
	if err != nil {
		return ""
	}
	return v
}

// itsm: o nome e o endereço (com os campos). ok falso: não configurado.
func (a *api) itsm() (name, address string, ok bool) {
	if a.params == nil {
		return "", "", false
	}
	address, err := ParseITSMURL(a.params.Value(ITSMURLKey))
	if err != nil || address == "" {
		return "", "", false
	}
	return cmp.Or(strings.TrimSpace(a.params.Value(ITSMNameKey)), "sistema de chamados"), address, true
}

// serviceDesk: o que a Central mostra. nil: não configurado, ou os pedidos do patchd estão ligados.
func (a *api) serviceDesk(ctx context.Context, id, account string) (*protocol.ServiceDesk, error) {
	name, address, ok := a.itsm()
	if !ok || a.helpOn() {
		return nil, nil
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return nil, err
	}
	e := where[id]
	_, user, found := strings.Cut(account, `\`)
	if !found {
		user = account
	}
	d := &protocol.ServiceDesk{Name: name, URL: itsmFill(address, e.Name, e.Asset.Tombo, user)}
	if strings.Contains(d.URL, protocol.DeskSummary) {
		d.Fill, d.URL = d.URL, protocol.DeskFill(d.URL, "")
	}
	add := func(l, v string) {
		if v != "" {
			d.Facts = append(d.Facts, protocol.DeskFact{Label: l, Value: v})
		}
	}
	add("Computador", e.Name)
	add("Patrimônio", e.Asset.Tombo)
	add("Local", e.localText())
	add("IP", e.IP)
	add("Sistema", e.OS)
	return d, nil
}

// noTickets responde a quem abre uma página dos pedidos do patchd com eles desligados.
func (a *api) noTickets(w http.ResponseWriter, r *http.Request) bool {
	if a.helpOn() {
		return false
	}
	http.Redirect(w, r, "/painel/atendimento", http.StatusSeeOther)
	return true
}

// tgNoTickets: o mesmo, no robô.
func (a *api) tgNoTickets(ctx context.Context, c *telegram.Client, chat int64) bool {
	if a.helpOn() {
		return false
	}
	h := telegram.HTML("Os pedidos de ajuda do patchd estão desligados neste servidor.")
	if name, address, ok := a.itsm(); ok {
		h += "\nOs chamados ficam no " + telegram.Link(protocol.DeskFill(itsmFill(address, "", "", ""), ""), name) + "."
	}
	a.tgSend(ctx, c, chat, h+"\n"+tgHint("Em /maquina, o Resumo para o chamado traz os dados do computador prontos para colar."), nil)
	return true
}

// tgTicketCommands: os comandos do robô que só fazem sentido com os pedidos ligados.
var tgTicketCommands = []string{"atendimentos", "meus", "pedido"}

func (a *api) tgHelpText(h telegram.HTML) telegram.HTML {
	if a.helpOn() {
		return h
	}
	var out []string
	for _, l := range strings.Split(string(h), "\n") {
		if l == "<b>Atendimento</b>" || slices.ContainsFunc(tgTicketCommands, func(c string) bool { return strings.HasPrefix(l, "/"+c+" ") }) {
			continue
		}
		out = append(out, l)
	}
	return telegram.HTML(strings.ReplaceAll(strings.Join(out, "\n"), "\n\n\n", "\n\n")) // #nosec G203 -- só tira linhas de um texto fixo
}

func (a *api) tgMenu() []telegram.Command {
	if a.helpOn() {
		return tgCommands
	}
	return slices.DeleteFunc(slices.Clone(tgCommands), func(c telegram.Command) bool { return slices.Contains(tgTicketCommands, c.Command) })
}

// --- O resumo para colar no chamado ---------------------------------------------------------

const (
	summaryDiagAge = 7 * 24 * time.Hour // diagnóstico mais velho que isto não explica o problema de hoje
	maxSummaryDiag = 6
)

// ticketSummary: o computador em texto puro, com o que quem recebe o chamado perguntaria. account: o chamado é
// desta pessoa, e a conta de outra que use o mesmo computador não entra nele; vazio: de todas.
func (a *api) ticketSummary(ctx context.Context, id, account string) (text string, diag bool, err error) {
	where, err := a.equipByID(ctx)
	if err != nil {
		return "", false, err
	}
	e, known := where[id]
	if !known {
		return "", false, nil
	}
	now := a.now()
	var b strings.Builder
	line := func(l, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", l, v)
		}
	}
	line("Computador", cmp.Or(e.Name, short(id)))
	line("Patrimônio", e.Asset.Tombo)
	probe := helpdesk.Ticket{MachineID: id, CreatedAt: now.UTC()} // o mesmo olhar do pedido de ajuda, sem pedido
	for _, f := range a.helpFacts(ctx, probe, e, true) {
		if f.Label != "A pessoa já tentou" && f.Value != complianceWord("desconhecida") {
			line(f.Label, f.Value)
		}
	}
	line("Número de série", e.Serial)
	if down, err := a.systemsDown(ctx); err != nil { // o resumo do computador vale sem isto
		a.logger.Warn("resumo para o chamado: não deu para ler os sistemas", "error", err)
		line("Sistemas fora do ar agora", "não deu para conferir")
	} else if len(down) > 0 {
		line("Sistemas fora do ar agora", systemNames(down))
	}
	list, err := a.store.Diagnostics(ctx, id)
	if err != nil {
		return "", false, err
	}
	if len(list) > 0 && now.Sub(list[0].ReceivedAt) < summaryDiagAge {
		c, err := a.diagnosisContext(ctx, id)
		if err != nil {
			return "", false, err
		}
		data := list[0].Data
		if account != "" {
			data = onlyPerson(data, account)
		}
		diag, c.Now = true, data.CollectedAt
		all := diagnose.Judge(data, c)
		sum, _ := diagnose.Summary(all)
		fmt.Fprintf(&b, "\nDiagnóstico de %s: %s\n", a.stamp(list[0].ReceivedAt), sum)
		n := 0
		for _, f := range all {
			if n < maxSummaryDiag && (f.Level == diagnose.LevelError || f.Level == diagnose.LevelWarn) {
				fmt.Fprintf(&b, "- %s\n", strings.Join(strings.Fields(f.Title), " "))
				n++
			}
		}
	}
	before, err := a.changedBefore(ctx, probe)
	if err != nil {
		return "", false, err
	}
	for i, r := range before {
		if i == 0 {
			b.WriteString("\nMudou nos últimos 3 dias:\n")
		}
		fmt.Fprintf(&b, "- %s: %s\n", r.When, texto.Clip(strings.Join(strings.Fields(strings.TrimSuffix(r.Title+": "+r.Text, ": ")), " "), 200))
	}
	fmt.Fprintf(&b, "\nDo patchd, em %s\n", a.stamp(now))
	return b.String(), diag, nil
}

type summaryView struct {
	pageBase
	ID, Text, ITSM, URL string
	Diag                bool
}

// summaryPage: GET /painel/maquinas/{id}/resumo.
func (a *api) summaryPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	ctx, id := r.Context(), r.PathValue("id")
	text, diag, err := a.ticketSummary(ctx, id, "")
	if err != nil {
		a.internalError(w, r, "montar o resumo do computador", err)
		return
	}
	if text == "" {
		http.NotFound(w, r)
		return
	}
	v := summaryView{pageBase: a.baseFor(ctx, s, "Resumo para o chamado", "inventario"), ID: id, Text: text, Diag: diag}
	if name, address, ok := a.itsm(); ok {
		if where, err := a.equipByID(ctx); err == nil {
			e, user := where[id], ""
			if len(e.Users) == 1 { // com mais de uma pessoa, não se adivinha de quem é o chamado
				user = e.Users[0].Account[strings.LastIndex(e.Users[0].Account, `\`)+1:]
			}
			v.ITSM, v.URL = name, protocol.DeskFill(itsmFill(address, e.Name, e.Asset.Tombo, user), text)
		}
	}
	a.render(w, r, http.StatusOK, "resumo-chamado", v)
}

// tgTicketText: o botão "Resumo para o chamado" do /maquina. Num toque, o Telegram copia o bloco.
const tgTicketText = "resumo-chamado"

func (a *api) tgSummaryText(ctx context.Context, c *telegram.Client, chat int64, id string) {
	text, _, err := a.ticketSummary(ctx, id, "")
	switch {
	case err != nil:
		a.logger.Error("Telegram: montar o resumo do computador", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar o resumo agora; tente de novo em instantes."), nil)
	case text == "":
		a.tgSend(ctx, c, chat, "A máquina não está mais no inventário.", nil)
	default:
		a.tgSend(ctx, c, chat, "📋 <b>Toque no texto para copiar</b>\n<pre>"+telegram.Plain(telegram.ClipTo(text, 3500))+"</pre>", nil)
	}
}

func init() {
	template.Must(pages.New("resumo-chamado").Parse(`{{template "topo" .}}
<h1>Resumo para o chamado</h1>
<p class="muted">Um clique no texto seleciona tudo; Ctrl+C copia (⌘C no Mac). Cole no chamado.</p>
<div class="card"><pre class="comando copiar">{{.Text}}</pre>
<p class="acoes">{{if .URL}}<a class="btn" href="{{.URL}}" target="_blank" rel="noopener noreferrer">Abrir o {{.ITSM}}</a> {{end}}<a class="btn sec" href="/painel/maquinas/{{.ID}}?aba=diagnostico">{{if .Diag}}Ver o diagnóstico{{else}}Fazer o diagnóstico antes{{end}}</a> <a class="btn sec" href="/painel/maquinas/{{.ID}}">Voltar ao computador</a></p></div>
{{template "fim" .}}`))
}
