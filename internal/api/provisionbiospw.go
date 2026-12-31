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
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A senha da BIOS que o técnico digita (docs/bios-senha.md, seção 15). O computador na bancada está sem senha na BIOS: a ficha sorteia uma fácil de digitar, já
// fechada na guarda, e o técnico a põe na tela da BIOS. Quando o computador volta com senha, ela entra na guarda como a de hoje e é trocada pela definitiva.
//
// A troca é também a prova: se o que está na BIOS é outra coisa, a placa recusa, uma vez só, e a ficha diz isso enquanto há alguém na frente do computador.

// orderBIOSKey prende o envelope à ficha: o computador ainda não tem registro.
func orderBIOSKey(order int64) string { return "ficha:" + strconv.FormatInt(order, 10) }

// orderPassword é o quadro da ficha.
type orderPassword struct {
	Text, Class string
	Button      string // vazio: não há senha a mostrar
	Maybe       bool   // o patchd não sabe se a BIOS está sem senha: só interessa a quem está na frente dela
	BIOS        string // a aba BIOS do computador
	Missing     bool   // o computador voltou, e a BIOS está sem senha
}

// orderBIOSNow: o que o inventário diz da BIOS do computador da ficha, o que voltou ou o de antes. seen falso: não há inventário.
func (a *api) orderBIOSNow(ctx context.Context, o provision.Order) (vendor string, set *bool, seen bool, err error) {
	id := cmp.Or(o.NewMachineID, o.MachineID)
	if id == "" {
		return "", nil, false, nil
	}
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.Hardware == nil {
		return "", nil, false, err
	}
	if fw := inv.Hardware.Firmware; fw != nil {
		vendor, set = fw.Interface, fw.AdminPassword
	}
	if vendor == "" {
		vendor = vendorOf(inv.Hardware.Manufacturer)
	}
	if !slices.Contains(jobs.BIOSVendors, vendor) {
		vendor = ""
	}
	return vendor, set, true, nil
}

// vendorOf: a marca, das que o patchd sabe trocar a senha.
func vendorOf(manufacturer string) string {
	m := strings.ToLower(strings.TrimSpace(manufacturer))
	switch {
	case m == "hp", strings.HasPrefix(m, "hp "), strings.HasPrefix(m, "hewlett"):
		return "hp"
	case strings.HasPrefix(m, "dell"):
		return "dell"
	case strings.HasPrefix(m, "lenovo"):
		return "lenovo"
	}
	return ""
}

// orderPasswordView: nil quando não há o que dizer.
func (a *api) orderPasswordView(ctx context.Context, o provision.Order) (*orderPassword, error) {
	if a.escrow == nil {
		return nil, nil
	}
	b, have, err := a.store.ProvisionBIOS(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	if !have {
		if o.State != provision.Authorized && o.State != provision.Installing && o.State != provision.Installed {
			return nil, nil
		}
		vendor, set, seen, err := a.orderBIOSNow(ctx, o)
		switch {
		case err != nil:
			return nil, err
		case seen && vendor == "", set != nil && *set:
			return nil, nil // máquina virtual, Mac, marca que o patchd não troca; ou já tem senha
		case set != nil:
			v := &orderPassword{Class: "atencao", Button: "Gerar a senha para digitar", Missing: o.NewMachineID != "",
				Text: "A BIOS deste computador está sem senha. Aproveite que alguém está na frente dele: o patchd gera uma fácil de digitar e, depois, a troca sozinho pela definitiva."}
			return v, nil
		}
		return &orderPassword{Maybe: true, Button: "Gerar a senha para digitar",
			Text: "O patchd não sabe se este computador tem senha na BIOS. Se ela abrir sem pedir nenhuma, gere uma fácil de digitar: ele a troca sozinho pela definitiva quando o computador voltar."}, nil
	}
	const again = "Ver a senha de novo"
	v := &orderPassword{Button: again}
	if b.MachineID != "" {
		v.BIOS = machinePath(b.MachineID) + "?aba=bios"
	}
	if b.GuardID == 0 {
		who := "Senha gerada por " + b.CreatedBy + " em " + a.stamp(b.CreatedAt) + ". "
		if b.ClosedAt != nil {
			return &orderPassword{Text: "A senha desta ficha passou para outra, mais nova, do mesmo computador."}, nil
		}
		if o.NewMachineID == "" {
			v.Text = who + "Quando o computador voltar com ela na BIOS, o patchd a troca sozinho pela definitiva."
			return v, nil
		}
		_, set, _, err := a.orderBIOSNow(ctx, o)
		if err != nil {
			return nil, err
		}
		switch {
		case set == nil:
			v.Text = who + "O computador voltou, e ainda não disse se tem senha na BIOS."
		case !*set:
			v.Class, v.Missing, v.Text = "atencao", true, who+"O computador voltou, e a BIOS continua sem senha: ela não foi digitada, ou não foi salva ao sair."
		default:
			list, err := a.store.BIOSPasswords(ctx, o.NewMachineID)
			if err != nil {
				return nil, err
			}
			v.Text = who + "O computador voltou com senha na BIOS. O patchd põe esta na guarda em alguns minutos."
			if slices.ContainsFunc(list, func(g store.BIOSPassword) bool { return biosLive(g.State) }) {
				v.Text = who + "O computador já tinha outra senha na guarda, e é ela que vale para o patchd. Se foi esta que você digitou, avise o administrador."
			}
		}
		return v, nil
	}
	list, err := a.store.BIOSPasswords(ctx, b.MachineID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(g store.BIOSPassword) bool { return g.ID == b.GuardID })
	later := func(state string) bool {
		return slices.ContainsFunc(list, func(g store.BIOSPassword) bool { return g.ID > b.GuardID && g.State == state })
	}
	switch {
	case i < 0 || list[i].State != store.BIOSActive:
		return &orderPassword{Class: "ok", BIOS: v.BIOS, Text: "A senha digitada já foi trocada pela definitiva, que está na guarda. A desta ficha não vale mais."}, nil
	case later(store.BIOSUncertain):
		v.Class, v.Text = "atencao", "A troca pela definitiva ficou sem resposta: pode valer a desta ficha ou a nova. O administrador confere na aba BIOS do computador."
	case later(store.BIOSFailed):
		v.Class, v.Text = "atencao", "A BIOS recusou a troca: a senha que está nela não é a desta ficha. Entre na BIOS com a que foi digitada, ponha a da ficha no lugar, e peça ao administrador que grave de novo na aba BIOS."
	default:
		v.Text = "A senha digitada está na guarda, e a definitiva a substitui em seguida."
	}
	if o.ClosedAt != nil {
		v.Button = "" // entregue: quem precisa dela é o administrador, pela guarda, com motivo
	}
	return v, nil
}

// biosEntry: como chegar ao campo, em cada marca. O nome do menu muda um pouco entre os modelos.
type biosEntry struct{ Vendor, Key, Field, Not string }

var biosEntries = []biosEntry{
	{"hp", "F10", "Security › Create BIOS Administrator Password (nos mais antigos, Setup Password)", "Power-On Password"},
	{"dell", "F2", "Security ou Passwords › Admin Password", "System Password"},
	{"lenovo", "F1 (em alguns, Enter e depois F1)", "Security › Password › Supervisor Password (em alguns, Administrator Password)", "Power-On Password"},
}

func (e biosEntry) Label() string { return vendorLabel(e.Vendor) }

type orderPasswordPage struct {
	pageBase
	Row      provisionRow
	Grouped  string
	Entries  []biosEntry
	From     int64 // a ficha de onde a mesma senha veio
	Returned bool
}

// provisionBIOSPasswordAction: POST /painel/provisionamento/{id}/bios-senha. Gera a senha da ficha, ou mostra a que ela já tem. Quem atende também pode: é ele
// que está na frente do computador, e a senha vale por pouco tempo. Cada vez que ela aparece vai para a trilha, antes.
func (a *api) provisionBIOSPasswordAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode()+"#senha-bios", http.StatusSeeOther)
	}
	if a.escrow == nil {
		refuse("a guarda das senhas da BIOS está desligada neste servidor")
		return
	}
	ctx := r.Context()
	v, err := a.orderPasswordView(ctx, o)
	if err != nil {
		a.internalError(w, r, "ler a senha da ficha", err)
		return
	}
	if v == nil || v.Button == "" {
		refuse("não há senha da BIOS para digitar nesta ficha")
		return
	}
	b, pw, from, created, err := a.orderBIOSPassword(ctx, o, s.Username)
	switch {
	case errors.Is(err, errBIOSEnvelope):
		refuse("a senha desta ficha foi fechada com outra chave de guarda")
		return
	case err != nil:
		a.internalError(w, r, "guardar a senha da ficha", err)
		return
	}
	what := "mostrada de novo"
	if created {
		what = "gerada"
	}
	if from != 0 {
		what += fmt.Sprintf(", a mesma da ficha %d", from)
	}
	now := a.now()
	ev := store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: "bios.senha.ficha", Target: cmp.Or(b.MachineID, o.MachineID, o.Hostname),
		Detail: fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, what), Remote: remoteIP(r), RequestID: RequestID(ctx)}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(actx, ev); err != nil {
		a.logger.Error("senha da ficha não mostrada: a auditoria não gravou", "ficha", o.ID, "error", err, "request_id", ev.RequestID)
		refuse("a auditoria não gravou, e sem ela a senha não aparece")
		return
	}
	if b.GuardID != 0 {
		if err := a.store.MarkBIOSRevealed(actx, b.GuardID, s.Username, now); err != nil {
			a.logger.Error("senha da BIOS: contagem de revelações não gravada", "guarda", b.GuardID, "error", err)
		}
	}
	vendor, _, _, err := a.orderBIOSNow(ctx, o)
	if err != nil {
		a.internalError(w, r, "ler a BIOS", err)
		return
	}
	p := orderPasswordPage{pageBase: a.baseFor(ctx, s, "Senha da BIOS para digitar", "provisionamento"), Row: a.provisionRow(o), Grouped: biospw.Grouped(pw), From: from, Returned: o.NewMachineID != ""}
	for _, e := range biosEntries {
		if vendor == "" || e.Vendor == vendor {
			p.Entries = append(p.Entries, e)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, r, http.StatusOK, "provisionamento-senha-bios", p)
}

// orderBIOSPassword devolve a senha da ficha, e a sorteia se ela não tem. O computador que já passou por outra ficha, cuja senha a guarda ainda não recebeu, fica
// com a mesma: é a que pode estar na BIOS dele. from é essa ficha.
func (a *api) orderBIOSPassword(ctx context.Context, o provision.Order, by string) (b store.ProvisionBIOS, pw string, from int64, created bool, err error) {
	b, have, err := a.store.ProvisionBIOS(ctx, o.ID)
	if err != nil {
		return b, "", 0, false, err
	}
	if !have {
		old, found, err := a.store.ReusableProvisionBIOS(ctx, o.ID)
		if err != nil {
			return b, "", 0, false, err
		}
		if found && old.EscrowKeyID == a.escrow.id {
			if pw, err = biospw.Open(a.escrow.priv, orderBIOSKey(old.OrderID), old.Escrow); err != nil {
				return b, "", 0, false, errBIOSEnvelope
			}
			from = old.OrderID
		} else if pw, err = biospw.GenerateEasy(); err != nil {
			return b, "", 0, false, fmt.Errorf("sortear a senha da ficha: %w", err)
		}
		env, err := biospw.Seal(a.escrow.pub, orderBIOSKey(o.ID), pw)
		if err != nil {
			return b, "", 0, false, fmt.Errorf("fechar a senha da ficha: %w", err)
		}
		if b, created, err = a.store.CreateProvisionBIOS(ctx, store.ProvisionBIOS{OrderID: o.ID, Escrow: env, EscrowKeyID: a.escrow.id, CreatedAt: a.now(), CreatedBy: by}, from); err != nil {
			return b, "", 0, false, err
		}
		if !created {
			from = 0 // dois cliques: vale a do primeiro
		}
	}
	// Sempre a que ficou gravada.
	if b.EscrowKeyID != a.escrow.id {
		return b, "", 0, false, errBIOSEnvelope
	}
	if pw, err = biospw.Open(a.escrow.priv, orderBIOSKey(o.ID), b.Escrow); err != nil {
		return b, "", 0, false, errBIOSEnvelope
	}
	return b, pw, from, created, nil
}

// noteOrderBIOS: o inventário de um computador que voltou diz que a BIOS tem senha. É um extra do inventário: a falha vai para o log, e ele segue.
func (a *api) noteOrderBIOS(ctx context.Context, id string, rep protocol.InventoryReport) {
	if a.escrow == nil || rep.Hardware == nil || rep.Hardware.Firmware == nil || rep.Hardware.Firmware.AdminPassword == nil || !*rep.Hardware.Firmware.AdminPassword {
		return
	}
	if _, err := a.orderBIOSPass(ctx, id); err != nil {
		a.logger.Error("senha da BIOS da ficha: ficou para a próxima passada", "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
}

// orderBIOSPass leva adiante as senhas das fichas, de um computador ou (id vazio) de todos os que já voltaram. n: as trocas pedidas.
func (a *api) orderBIOSPass(ctx context.Context, id string) (n int, err error) {
	if a.escrow == nil {
		return 0, nil
	}
	list, err := a.store.OpenProvisionBIOS(ctx, id)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, b := range list {
		ok, err := a.settleOrderBIOS(ctx, b)
		if err != nil {
			errs = append(errs, fmt.Errorf("ficha %d: %w", b.OrderID, err))
		}
		if ok {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// settleOrderBIOS põe a senha digitada na guarda e pede a troca pela definitiva. true: a troca foi pedida agora.
func (a *api) settleOrderBIOS(ctx context.Context, b store.ProvisionBIOS) (bool, error) {
	id := b.MachineID
	if b.EscrowKeyID != a.escrow.id {
		return false, nil
	}
	if b.GuardID == 0 {
		inv, found, err := a.store.LatestInventory(ctx, id)
		if err != nil {
			return false, err
		}
		if !found || inv.Hardware == nil || inv.Hardware.Firmware == nil || inv.Hardware.Firmware.AdminPassword == nil || !*inv.Hardware.Firmware.AdminPassword {
			return false, nil
		}
		pw, err := biospw.Open(a.escrow.priv, orderBIOSKey(b.OrderID), b.Escrow)
		if err != nil {
			return false, errBIOSEnvelope
		}
		env, err := biospw.Seal(a.escrow.pub, id, pw)
		if err != nil {
			return false, err
		}
		g, ok, err := a.store.AdoptProvisionBIOS(ctx, b.OrderID, store.BIOSPassword{MachineID: id, Escrow: env, EscrowKeyID: a.escrow.id, CreatedAt: a.now(), CreatedBy: b.CreatedBy,
			Result: fmt.Sprintf("digitada na bancada, da ficha de provisionamento %d", b.OrderID)})
		if errors.Is(err, store.ErrNoMachine) {
			return false, nil // aposentado: a senha continua na ficha
		}
		if err != nil || !ok {
			return false, err
		}
		b.GuardID = g.ID
		a.logger.Info("senha da BIOS da ficha posta na guarda", "machine_id", id, "ficha", b.OrderID, "guarda", g.ID)
		a.auditServer(ctx, "bios.senha.adotar", id, fmt.Sprintf("guarda #%d, digitada na bancada; ficha %d", g.ID, b.OrderID))
	}
	p, model, seen, err := a.biosPlanOf(ctx, id)
	if err != nil {
		return false, err
	}
	if !slices.ContainsFunc(p.row.Passwords, func(g store.BIOSPassword) bool { return g.ID == b.GuardID && g.State == store.BIOSActive }) {
		return false, a.store.CloseProvisionBIOS(ctx, b.OrderID, a.now()) // já é outra
	}
	// Recusada, incerta, sem a caixa da máquina: a ficha e a aba BIOS dizem o quê, e uma pessoa resolve. Com a ficha aberta mesmo: há alguém na frente dele.
	if a.jobKey == nil || !p.swappable() || biosAutoHold(p, a.escrow.id, seen, a.now(), false) != "" {
		return false, nil
	}
	// A parada das trocas automáticas, geral ou deste modelo, vale aqui também.
	holds, err := a.store.BIOSHolds(ctx, store.BIOSAutoPassword)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(holds, func(h biosauto.Hold) bool { return h.On() && (h.Scope == biosauto.All || h.Scope == model) }) {
		return false, nil
	}
	// Em nome de quem gerou: um erro de digitação na bancada não é a troca automática falhando, e não a para no parque.
	return a.rotateBIOS(ctx, biosDue{plan: p, Why: fmt.Sprintf("digitada na bancada, ficha %d", b.OrderID), By: b.CreatedBy})
}

// biosPlanOf é a situação de um computador só, com as gravações terminadas já fechadas.
func (a *api) biosPlanOf(ctx context.Context, id string) (p lotePlan, model string, seen time.Time, err error) {
	if err = a.settleBIOS(ctx, id); err != nil {
		return p, "", seen, err
	}
	inv, _, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		return p, "", seen, err
	}
	row := store.BIOSFleetRow{MachineID: id, Hostname: inv.OS.Hostname}
	if x, err := a.openException(ctx, id, store.ExceptionBIOS); err != nil {
		return p, "", seen, err
	} else if x != nil {
		row.Exempt = x.Reason
	}
	if inv.Hardware != nil {
		row.Manufacturer, row.Model = inv.Hardware.Manufacturer, inv.Hardware.Model
		if fw := inv.Hardware.Firmware; fw != nil {
			row.Interface, row.AdminPassword, row.SureAdmin = fw.Interface, fw.AdminPassword, fw.SureAdmin
		}
		_, model, _ = biosver.Model(inv.Hardware.Manufacturer, inv.Hardware.Model)
	}
	h, _, err := a.store.HostState(ctx, id)
	if err != nil {
		return p, "", seen, err
	}
	if h.State != nil {
		row.BoxKey, row.Legacy, row.CopyOK = h.State.BoxKey, h.State.BIOSLegacy, h.State.BIOSCopy
	}
	if row.Passwords, err = a.store.BIOSPasswords(ctx, id); err != nil {
		return p, "", seen, err
	}
	return classifyBIOS(row, a.escrow.id, nil, a.now()), model, h.ReceivedAt, nil
}

func init() {
	template.Must(pages.New("provisionamento-senha-bios").Parse(`{{template "topo" .}}<div class="pv-area pv-senha">
{{template "pv-abas" (abasProvisionamento "inicio")}}
<p><a href="{{.Row.Href}}#senha-bios">← {{.Row.Hostname}}</a></p>
<header class="pv-cab"><div class="maq-id"><h1>Senha da BIOS para digitar</h1><p class="muted">{{.Row.Hostname}}{{with .Row.Tombo}} · tombo {{.}}{{end}}{{with .Row.Serial}} · série {{.}}{{end}}</p></div></header>
<div class="card pv-agora"><p class="pv-digita"><code class="senha-bios">{{.Grouped}}</code></p>
<p>Digite <b>sem os espaços</b>, só com letras minúsculas. Não há a letra O, a letra I, nem os números 0 e 1. Use os números de cima das letras: na BIOS, o teclado numérico pode estar desligado.</p>
{{if .From}}<p class="aviso ok">É a mesma senha da ficha {{.From}} deste computador. Se ele já pede uma senha na BIOS, é esta.</p>{{end}}</div>
<div class="card"><h2>Onde ela vai</h2><ol class="pv-passos">
<li><b>Entre na BIOS.</b> Ligue o computador batendo na tecla da marca:
<dl class="dados">{{range .Entries}}<dt>{{.Label}}</dt><dd><b>{{.Key}}</b><br>{{.Field}}<br><span class="muted">Não é a {{.Not}}: essa pede senha toda vez que ele liga.</span></dd>{{end}}</dl></li>
<li><b>Ponha a senha</b> na de administrador, duas vezes. Os nomes mudam um pouco entre os modelos.</li>
<li><b>Salve ao sair</b> (F10, em quase todos).</li></ol>
<p class="muted">{{if .Returned}}No próximo inventário, o patchd vê a senha e a troca sozinho pela definitiva.{{else}}Pode ser antes ou depois de formatar. Se for antes, o menu de inicialização pode pedir esta mesma senha. Quando o computador voltar, o patchd a troca sozinho pela definitiva.{{end}}</p>
<p class="acoes"><a class="btn pv-principal" href="{{.Row.Href}}#senha-bios">Voltar à ficha</a></p></div>
<p class="muted">Esta consulta ficou na auditoria. Enquanto a senha não for trocada, dá para vê-la de novo na ficha: não precisa anotar.</p>
</div>{{template "fim"}}`))
	template.Must(pages.New("pv-senha").Parse(`{{define "pv-senha"}}{{with .Password}}{{if .Maybe}}<details class="card pv-mais" id="senha-bios"><summary>A BIOS está sem senha?</summary><p>{{.Text}}</p>{{else}}<div class="card" id="senha-bios"><h2>Senha da BIOS</h2>
<p{{if .Class}} class="aviso {{.Class}}"{{end}}>{{.Text}}</p>{{end}}{{if or .Button .BIOS}}<div class="acoes">{{if .Button}}<form method="post" action="{{$.Row.Href}}/bios-senha"><button{{if not .Missing}} class="sec"{{end}} type="submit">{{.Button}}</button></form>{{end}}{{if .BIOS}}<a class="btn" href="{{.BIOS}}">Ver a BIOS deste computador</a>{{end}}</div>{{end}}{{if .Maybe}}</details>{{else}}</div>{{end}}{{end}}{{end}}`))
}
