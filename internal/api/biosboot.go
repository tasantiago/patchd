package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

// Por onde o computador inicia (docs/bios-inicializacao.md): a ordem da placa, mudar a ordem, e escolher por onde iniciar só na próxima vez. Vale para
// qualquer fabricante, em UEFI, e não usa a senha da BIOS.

// bootCard é o cartão da aba BIOS.
type bootCard struct {
	Rows                 []bootRow
	Judge, Level         string // o que a ordem quer dizer
	Admin                bool
	Missing              string // por que não dá para mudar ("" = dá)
	Able                 bool   // o agente sabe, e o servidor assina: dá para iniciar só uma vez por outra entrada, mesmo com uma mudança a caminho
	CanDisk              bool   // há algo de fora na frente do disco
	Next                 []bootRow
	HasUSB               bool
	Reverted             string // o pedido foi gravado, e a ordem de agora já é outra
	Delays               []int
	BitLocker            bool
	Active               int
	MinReason, MaxReason int
}

type bootRow struct {
	Pos                  int
	Ref, Name, KindLabel string
	Kind                 string
	Current, Off         bool
}

func bootName(e protocol.BootEntry) string { return cmp.Or(e.Name, "entrada "+e.ID) }

// bootConfig é a ordem que o último inventário trouxe. nil: a máquina não a mostra.
func (a *api) bootConfig(ctx context.Context, id string) (*protocol.BootConfig, error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.Hardware == nil || inv.Hardware.Firmware == nil {
		return nil, err
	}
	return inv.Hardware.Firmware.Boot, nil
}

// bootJudge diz, em uma frase, o que a ordem deixa acontecer.
func bootJudge(c *protocol.BootConfig) (text, level string) {
	ok, known := uefiboot.DiskFirst(c)
	switch {
	case !known:
		return "A placa não mostra um disco entre as entradas", ""
	case ok:
		return "O disco interno vem primeiro", "ok"
	}
	var ahead []string
	for _, e := range c.Entries {
		if e.Kind == protocol.BootDisk && !e.Off {
			break
		}
		if l := uefiboot.KindLabel(e.Kind); uefiboot.External(e.Kind) && !e.Off && !slices.Contains(ahead, l) {
			ahead = append(ahead, l)
		}
	}
	return "Tenta " + joinWords(ahead) + " antes do disco interno", "atencao"
}

// joinWords: "a", "a e b", "a, b e c".
func joinWords(l []string) string {
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " e " + l[len(l)-1]
}

// bootView monta o cartão. nil: nada a mostrar (modo antigo, Mac, ou agente que ainda não lê a ordem).
func (a *api) bootView(ctx context.Context, id string, admin bool) (*bootCard, error) {
	conf, err := a.bootConfig(ctx, id)
	if err != nil || conf == nil {
		return nil, err
	}
	c := &bootCard{Admin: admin, Delays: intoDelays, MinReason: minReasonLength, MaxReason: maxReasonLength}
	c.Judge, c.Level = bootJudge(conf)
	ok, known := uefiboot.DiskFirst(conf)
	c.CanDisk = known && !ok
	for i, e := range conf.Entries {
		r := bootRow{Pos: i + 1, Ref: uefiboot.Ref(e), Name: bootName(e), Kind: e.Kind, KindLabel: uefiboot.KindLabel(e.Kind), Current: e.ID == conf.Current, Off: e.Off}
		c.Rows = append(c.Rows, r)
		if !e.Off && e.Kind != protocol.BootFirmware {
			c.Next = append(c.Next, r)
			c.HasUSB = c.HasUSB || e.Kind == protocol.BootUSB
		}
	}
	// O que a placa já viu de fora primeiro: é o que se procura aqui.
	slices.SortStableFunc(c.Next, func(x, y bootRow) int { return btoi(uefiboot.External(y.Kind)) - btoi(uefiboot.External(x.Kind)) })
	if c.Reverted, err = a.bootReverted(ctx, id, conf); err != nil || !admin {
		return c, err
	}
	if c.Able, c.Missing, err = a.bootBlocker(ctx, id); err != nil {
		return nil, err
	}
	h, found, err := a.store.HostState(ctx, id)
	if err != nil {
		return nil, err
	}
	if found && h.State != nil {
		c.Active = activeSessions(h.State.Users)
	}
	c.BitLocker, err = a.fileVaultOn(ctx, id)
	return c, err
}

// bootBlocker: por que não dá para mudar a inicialização agora.
func (a *api) bootBlocker(ctx context.Context, id string) (able bool, why string, err error) {
	if a.jobKey == nil {
		return false, "o servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE)", nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return false, "", err
	}
	if !slices.Contains(caps, protocol.CapabilityBoot) {
		return false, "o agente desta máquina ainda não sabe fazer isso: atualize-o", nil
	}
	facts, err := a.biosFacts(ctx, id)
	if err != nil {
		return false, "", err
	}
	if facts.Outside != "" {
		return false, facts.Outside, nil
	}
	open, err := a.openJob(ctx, id, jobs.TypeBIOSBoot)
	if err != nil {
		return false, "", err
	}
	if open > 0 {
		return true, fmt.Sprintf("há uma mudança da ordem a caminho (job %d): espere a resposta da máquina", open), nil
	}
	return true, "", nil
}

// bootParams são os parâmetros de um job guardado.
func bootParams(payload string) (jobs.BIOSBootParams, bool) {
	var j jobs.Job
	if json.Unmarshal([]byte(payload), &j) != nil {
		return jobs.BIOSBootParams{}, false
	}
	p, err := jobs.ParseBIOSBootParams(j.Params)
	return p, err == nil
}

// bootReverted: o último pedido foi gravado, mas a ordem de agora não é a dele. O inventário que confere o pedido vai antes do resultado: se hoje é outra,
// alguém a mudou depois, ou a própria placa a reescreveu ao reiniciar.
func (a *api) bootReverted(ctx context.Context, id string, conf *protocol.BootConfig) (string, error) {
	list, err := a.store.Jobs(ctx, id, 100)
	if err != nil {
		return "", err
	}
	for _, j := range list {
		if j.Type != jobs.TypeBIOSBoot {
			continue
		}
		if j.State != jobs.StateDone || j.FinishedAt == nil {
			return "", nil
		}
		full, ok, err := a.store.JobForMachine(ctx, id, j.ID)
		if err != nil || !ok {
			return "", err
		}
		p, ok := bootParams(full.Payload)
		if !ok {
			return "", nil
		}
		want, err := uefiboot.Plan(conf, p.Order, p.First)
		if err != nil || slices.EqualFunc(want, conf.Entries, func(x, y protocol.BootEntry) bool { return x.ID == y.ID }) {
			return "", nil // as entradas já são outras (um pen drive a mais), ou está como foi pedido
		}
		return fmt.Sprintf("O pedido de %s (job %d) foi gravado, mas a ordem de agora é outra. Em alguns modelos a BIOS a reescreve ao iniciar: nesses, mude na tela da BIOS.",
			a.stamp(*j.FinishedAt), j.ID), nil
	}
	return "", nil
}

// bootOrderFrom lê a ordem do formulário: e<i> cita a entrada, p<i> é a posição pedida. Quem mudou de número passa na frente de quem ficou nele: levar a
// terceira para a posição 1 é só escrever 1 nela.
func bootOrderFrom(r *http.Request) ([]string, bool) {
	type item struct {
		ref      string
		pos, was int
	}
	var l []item
	for i := 0; i < protocol.MaxBootEntries; i++ {
		ref := r.PostFormValue("e" + strconv.Itoa(i))
		if ref == "" {
			break
		}
		pos, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("p" + strconv.Itoa(i))))
		if err != nil || pos < 1 || pos > protocol.MaxBootEntries || !uefiboot.ValidRef(ref) {
			return nil, false
		}
		l = append(l, item{ref, pos, i + 1})
	}
	slices.SortStableFunc(l, func(x, y item) int {
		if x.pos != y.pos {
			return x.pos - y.pos
		}
		// No mesmo número: quem subiu até ele fica na frente do dono, e quem desceu até ele fica atrás.
		side := func(i item) int { return cmp.Compare(i.pos, i.was) }
		return side(x) - side(y)
	})
	var out []string
	for _, i := range l {
		out = append(out, i.ref)
	}
	return out, len(out) > 0
}

// bootOrderAction pede a mudança da ordem: "disco" na frente, ou a ordem inteira.
func (a *api) bootOrderAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := func(q string) { http.Redirect(w, r, biosConfigBack(id, q)+"#boot", http.StatusSeeOther) }
	reason := strings.TrimSpace(r.PostFormValue("motivo"))
	if n := utf8.RuneCountInString(reason); n < minReasonLength || n > maxReasonLength {
		back("boot-erro=motivo")
		return
	}
	ctx := r.Context()
	conf, err := a.bootConfig(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler a ordem de inicialização", err)
		return
	}
	_, blocker, err := a.bootBlocker(ctx, id)
	if err != nil {
		a.internalError(w, r, "conferir a inicialização", err)
		return
	}
	if conf == nil || blocker != "" {
		back("boot-erro=bloqueada")
		return
	}
	var p jobs.BIOSBootParams
	if r.PostFormValue("primeiro") == protocol.BootDisk {
		p.First = protocol.BootDisk
	} else if order, ok := bootOrderFrom(r); ok {
		p.Order = order
	} else {
		back("boot-erro=ordem")
		return
	}
	want, err := uefiboot.Plan(conf, p.Order, p.First)
	switch {
	case errors.Is(err, uefiboot.ErrChanged):
		back("boot-erro=mudou")
		return
	case errors.Is(err, uefiboot.ErrStops):
		back("boot-erro=placa")
		return
	case err != nil:
		back("boot-erro=ordem")
		return
	case slices.EqualFunc(want, conf.Entries, func(x, y protocol.BootEntry) bool { return x.ID == y.ID }):
		back("boot-erro=nada")
		return
	}
	rec, err := a.issueBoot(ctx, id, p, s.Username)
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.internalError(w, r, "criar o job da ordem de inicialização", err)
		return
	}
	a.audit(r, s, "bios.boot.job", id, fmt.Sprintf("job %d; motivo: %s; de: %s; para: %s", rec.ID, reason, uefiboot.Names(conf.Entries), uefiboot.Names(want)))
	back(fmt.Sprintf("boot=pedida&job=%d", rec.ID))
}

func (a *api) issueBoot(ctx context.Context, id string, p jobs.BIOSBootParams, by string) (jobs.Record, error) {
	raw, err := jobs.BIOSBootParamsJSON(p)
	if err != nil {
		return jobs.Record{}, err
	}
	return jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeBIOSBoot, TTL: panelBIOSTTL, By: by, Params: raw}, a.now())
}

// bootFlash: os avisos do cartão.
func bootFlash(q map[string][]string, v *machineView) bool {
	if firstOf(q["boot"]) == "pedida" {
		v.Flash = fmt.Sprintf("Mudança da ordem pedida: job %s. A máquina grava no próximo contato (até %s), e vale quando ela reiniciar.", firstOf(q["job"]), v.CheckinWait)
		return true
	}
	msg, ok := map[string]string{
		"motivo":    fmt.Sprintf("Informe o motivo da mudança (de %d a %d caracteres).", minReasonLength, maxReasonLength),
		"bloqueada": "A ordem de inicialização não pode mudar agora nesta máquina: o motivo está no cartão.",
		"mudou":     "As entradas da placa mudaram desde que a página abriu (um pen drive ligado entra na lista): confira e peça de novo.",
		"placa":     "Uma tela da própria placa ficaria antes do disco: o computador pararia nela, em vez de iniciar o sistema. Deixe-a depois do disco.",
		"ordem":     "Dê a cada entrada um número a partir de 1.",
		"nada":      "A ordem já é essa: nada foi pedido.",
	}[firstOf(q["boot-erro"])]
	if ok {
		v.Error = msg
	}
	return ok
}

// bootJudgeJob: o agente leu a placa de volta depois de gravar.
func bootJudgeJob(res protocol.JobResult) (string, string) {
	return jobs.StateDone, res.Detail + "; vale quando o computador reiniciar"
}

const bootCardTmpl = `{{with .Boot}}<section class="card" id="boot"><div class="card-cab"><h2>Por onde este computador inicia</h2><span{{if .Level}} class="nivel-{{.Level}}"{{end}}>{{.Judge}}</span></div>
{{with .Reverted}}<p class="aviso atencao">{{.}}</p>{{end}}
{{$edit := and .Admin (not .Missing) (gt (len .Rows) 1)}}{{if and .Admin .Missing}}<p class="aviso atencao">Não dá para mudar agora: {{.Missing}}.</p>{{end}}
{{if and $edit .CanDisk}}<form class="lote" method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/ordem"><input type="hidden" name="primeiro" value="disco">
<input name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="Motivo (chamado, OS...)" aria-label="motivo de pôr o disco primeiro"> <button type="submit">Pôr o disco interno primeiro</button></form>{{end}}
{{if $edit}}<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/ordem">{{end}}<div class="tabela"><table><thead><tr><th>Ordem</th><th>Entrada</th><th>O que é</th></tr></thead>
<tbody>{{range $i, $e := .Rows}}<tr><td>{{if $edit}}<input type="hidden" name="e{{$i}}" value="{{.Ref}}"><input class="pos" type="number" name="p{{$i}}" min="1" max="64" required value="{{.Pos}}" aria-label="posição de {{.Name}}">{{else}}{{.Pos}}{{end}}</td>
<td><b>{{.Name}}</b>{{if .Current}}<br><small class="muted">iniciou por aqui da última vez</small>{{end}}{{if .Off}}<br><small class="muted">desligada na placa: ela pula</small>{{end}}</td><td>{{.KindLabel}}</td></tr>{{end}}</tbody></table></div>
{{if $edit}}<div class="lote"><input name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="Motivo (chamado, OS...)" aria-label="motivo da mudança da ordem"> <button class="sec" type="submit">Mudar a ordem</button>
<span class="muted">Para levar uma entrada ao topo, escreva 1 nela. Vale quando o computador reiniciar. Nada é criado nem apagado{{if .BitLocker}}; o BitLocker fica suspenso até esse reinício{{end}}.</span></div></form>{{end}}
{{if and .Admin .Able .Next}}<h3 id="boot-uma-vez">Só na próxima vez</h3>
<p class="muted">Sem apertar F12 e sem mexer na ordem: ele reinicia, inicia uma vez por onde você escolher, e depois volta ao normal.{{if not .HasUSB}} <b>O pen drive não está na lista?</b> A placa só o vê ao iniciar: deixe-o ligado, reinicie uma vez e volte aqui.{{end}}</p>
<form method="post" action="/painel/maquinas/{{$.D.MachineID}}/bios/parar">
{{if .BitLocker}}<p class="aviso atencao">O disco está protegido pelo BitLocker. Se ele não achar o que iniciar por ali e voltar ao Windows, pode pedir a chave de recuperação: tenha-a à mão.</p>{{end}}
<div class="lote"><label>Iniciar por <select name="tela">{{range .Next}}<option value="partida:{{.Ref}}">{{.Name}} ({{.KindLabel}})</option>{{end}}</select></label>
<label>Aviso <select name="aviso">{{range .Delays}}<option value="{{.}}">{{.}} min</option>{{end}}</select></label>
<label><input type="checkbox" name="ciente" value="1" required> sei que ele reinicia{{if .Active}}, e quem está usando sabe{{end}}</label>
<button class="sec" type="submit">Reiniciar por aqui</button></div></form>{{end}}</section>{{end}}`
