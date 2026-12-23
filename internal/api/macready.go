package api

import (
	"context"
	"html/template"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Cuidar de um Mac de longe, sem o Apple Business (docs/macos.md): de que isso depende, e o que falta em cada Mac para a TI não
// precisar ir até ele. Os fatos vêm do agente e da guarda.

const (
	macNeedAgent   = "agente"
	macNeedAccount = "conta"
	macNeedOwner   = "autoriza"
	macNeedDisk    = "disco"
	macNeedAccess  = "acesso"
	macNeedApple   = "apple"
	macNeedLock    = "ativacao"
	macNeedMDM     = "mdm"
)

// macNeed é uma das coisas de que o cuidado a distância depende. Short: em poucas palavras, na lista; OK e Lack: como aparece feita, e
// como aparece faltando.
type macNeed struct {
	ID, Short, OK, Lack string
	Why                 string // o que acontece sem ela
	How                 string // o que fazer, na página do Mac
	Tab                 string // onde se resolve, na página do Mac
}

var macNeeds = []macNeed{
	{macNeedAgent, "agente atual", "O agente é o atual", "O agente é anterior", "ele não faz tudo o que está aqui", "Ele se atualiza sozinho quando há versão nova publicada.", ""},
	{macNeedAccount, "conta de suporte na guarda", "A senha da conta de suporte está na guarda", "Sem a conta de suporte na guarda", "a TI não entra no Mac, nem liga o FileVault ou atualiza o macOS sem a pessoa",
		"Se a conta já existe, escreva a senha de hoje no quadro dela.", "?aba=seguranca#admin-local"},
	{macNeedOwner, "conta de suporte que abra o disco", "A conta de suporte abre o disco", "A conta de suporte não abre o disco", "o FileVault e, no Apple Silicon, a atualização do macOS dependem da pessoa",
		"Dê a ela o token seguro, no Terminal deste Mac, com uma conta que o tenha. O macOS pede as duas senhas.", ""},
	{macNeedDisk, "FileVault com a chave na guarda", "O FileVault está ligado, com a chave na guarda", "FileVault desligado, ou sem a chave na guarda", "quem levar o Mac lê o disco, ou uma senha esquecida leva os arquivos",
		"Ligue, ou guarde a chave, no quadro do FileVault.", "?aba=seguranca#filevault"},
	{macNeedAccess, "Acesso Total ao Disco", "O agente tem o Acesso Total ao Disco", "O agente está sem o Acesso Total ao Disco", "o macOS pode recusar a troca e a remoção de programas",
		"Só no próprio Mac: Ajustes do Sistema › Privacidade e Segurança › Acesso Total ao Disco, e ligue o patchd-agent. Se ele não está na lista: +, tecle ⇧⌘G e escolha /usr/local/sbin/patchd-agent.", ""},
	{macNeedApple, "proteções automáticas da Apple", "As proteções automáticas da Apple estão ligadas", "Proteções automáticas da Apple desligadas", "as correções rápidas de segurança não entram sozinhas",
		"Há uma correção rápida para isso.", "?aba=diagnostico#correcoes"},
	{macNeedLock, "soltar o Bloqueio de Ativação", "O Mac não está preso a uma Conta Apple", "O Mac está preso à Conta Apple de alguém", "se a pessoa sair ou o Mac for apagado, só a senha da Conta Apple dela o libera",
		"Com a pessoa: Ajustes do Sistema › o nome dela › iCloud › Ver Tudo › Buscar Mac › Desativar. O macOS pede a senha da Conta Apple dela.", ""},
	{macNeedMDM, "sair do outro MDM", "O Mac não está em outro MDM", "O Mac ainda está em outro MDM", "dois cuidam do mesmo Mac, e um troca a chave do FileVault do outro",
		"Tire o registro lá, ou deixe o FileVault com um só.", ""},
}

// macNeedOf: a de um identificador; índice -1: não existe.
func macNeedOf(id string) (macNeed, int) {
	i := slices.IndexFunc(macNeeds, func(n macNeed) bool { return n.ID == id })
	if i < 0 {
		return macNeed{}, -1
	}
	return macNeeds[i], i
}

// macFacts é o que decide.
type macFacts struct {
	State   protocol.MacState
	Current bool   // o agente sabe tudo o que está na lista
	Account string // a conta de suporte escolhida nos parâmetros
	Kept    bool   // a senha dela, neste Mac, está na guarda
	Disk    string // um de macDisks
}

// needs: o que está feito (true) e o que falta (false). Ausente: o agente ainda não disse.
func (f macFacts) needs() map[string]bool {
	n := map[string]bool{macNeedAgent: f.Current, macNeedAccount: f.Kept}
	if f.Account != "" && f.State.Owners != nil {
		n[macNeedOwner] = slices.Contains(f.State.Owners, f.Account)
	}
	if f.Disk != macDiskUnknown {
		n[macNeedDisk] = f.Disk == macDiskKept
	}
	if v := f.State.FullDisk; v != nil {
		n[macNeedAccess] = *v
	}
	if a := f.State.Auto; a != nil {
		off := func(v *bool) bool { return v != nil && !*v } // sem valor gravado, vale o de fábrica: ligado
		n[macNeedApple] = !off(a.Security) && !off(a.Check)
	}
	if v := f.State.ActivationLock; v != nil {
		n[macNeedLock] = !*v
	}
	if v := f.State.MDM; v != nil {
		n[macNeedMDM] = *v == ""
	}
	return n
}

// lacks: os identificadores do que falta, na ordem da lista.
func (f macFacts) lacks() (out []string) {
	done := f.needs()
	for _, n := range macNeeds {
		if ok, known := done[n.ID]; known && !ok {
			out = append(out, n.ID)
		}
	}
	return out
}

// macSupportKept: os Macs em que a senha que vale na conta de suporte está na guarda.
func macSupportKept(latest []store.LocalAdminPassword, account string) map[string]bool {
	out := map[string]bool{}
	for _, l := range latest {
		if account != "" && l.Account == account && l.State == store.BIOSActive {
			out[l.MachineID] = true
		}
	}
	return out
}

// macReadyRow é uma coisa que falta, na página do Mac.
type macReadyRow struct {
	macNeed
	Href, Command string
}

type macReadyView struct {
	Show          bool
	Lacks         []macReadyRow
	Done, Unknown []string
}

// macReadyOf monta o quadro da página de um Mac.
func (a *api) macReadyOf(ctx context.Context, id string) (v macReadyView, err error) {
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return v, err
	}
	d, err := a.macDiskOf(ctx, id)
	if err != nil {
		return v, err
	}
	h, ok, err := a.store.HostState(ctx, id)
	if err != nil || !ok || h.State == nil || h.State.Mac == nil {
		return v, err
	}
	latest, err := a.store.LocalAdminPasswords(ctx, id)
	if err != nil {
		return v, err
	}
	account := a.localAdminMac()
	m := macRow{State: *h.State.Mac}
	f := macFacts{State: m.State, Current: slices.Contains(caps, protocol.CapabilityMacAlone), Account: account, Kept: macSupportKept(latest, account)[id], Disk: m.diskOf(d.On, d.active() != nil)}
	done := f.needs()
	v.Show = true
	for _, n := range macNeeds {
		switch ok, known := done[n.ID]; {
		case !known && n.ID == macNeedOwner && account == "": // o que falta é escolher a conta
		case !known && n.ID == macNeedLock && m.State.MDM != nil: // este agente diz, e este modelo não tem o bloqueio
		case !known:
			v.Unknown = append(v.Unknown, n.OK)
		case ok:
			v.Done = append(v.Done, n.OK)
		default:
			r := macReadyRow{macNeed: n}
			if n.Tab != "" {
				r.Href = machinePath(id) + n.Tab
			}
			switch {
			case n.ID == macNeedMDM:
				r.Lack += ": " + *m.State.MDM
			case n.ID == macNeedOwner:
				r.Command = "sudo sysadminctl -secureTokenOn " + account + " -password - -adminUser OUTRA_CONTA -adminPassword -"
			case n.ID == macNeedAccount && account == "":
				r.How, r.Href = "Escolha antes a conta em Configuração › Parâmetros › Segurança dos dispositivos.", "/painel/configuracao?aba=parametros"
			}
			v.Lacks = append(v.Lacks, r)
		}
	}
	return v, nil
}

// lacksText: o que falta, para a linha do Mac e o CSV.
func lacksText(ids []string) string {
	var out []string
	for _, id := range ids {
		if n, i := macNeedOf(id); i >= 0 {
			out = append(out, n.Short)
		}
	}
	return strings.Join(out, ", ")
}

func init() {
	template.Must(pages.New("cuidar-de-longe").Parse(`{{define "cuidar-de-longe"}}{{if .Show}}<div class="card" id="cuidar-de-longe"><div class="card-cab"><h2>Cuidar deste Mac de longe</h2><span class="muted">sem o Apple Business</span></div>
{{if .Lacks}}<p>Para a TI não precisar ir até ele, falta:</p><ul class="achados">{{range .Lacks}}<li class="atencao"><b>{{.Lack}}</b><br><span class="muted">Sem isso, {{.Why}}.</span><span class="faz">{{.How}}{{if .Href}} <a href="{{.Href}}">Abrir</a>{{end}}</span>{{if .Command}}<pre class="comando">{{.Command}}</pre>{{end}}</li>{{end}}</ul>
{{else}}<p>Nada falta: a TI cuida dele sem ir até lá.</p>{{end}}
{{if .Done}}<p class="muted">Feito: {{range $i, $x := .Done}}{{if $i}}; {{end}}{{$x}}{{end}}.</p>{{end}}{{if .Unknown}}<p class="muted">O agente ainda não disse se: {{range $i, $x := .Unknown}}{{if $i}}; {{end}}{{$x}}{{end}}.</p>{{end}}</div>{{end}}{{end}}`))
}
