package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O FileVault dos Macs (docs/filevault.md), sem MDM: a TI pede, o agente liga e faz a chave de recuperação, e ela chega aqui já
// fechada para a chave de guarda (a da senha da BIOS). Quem precisa dela a revela com motivo; revelada, ela é trocada.

// FileVaultKey: o que o patchd faz sozinho nos Macs com o disco sem cifra.
const FileVaultKey = "PATCHD_FILEVAULT"

// Os valores de FileVaultKey. O vazio e o desconhecido são "pedido".
const (
	FileVaultByHand  = "pedido"  // só quando alguém pede no painel
	FileVaultAsk     = "sozinho" // pede a cada Mac; a pessoa pode deixar para depois
	FileVaultRequire = "exigir"  // idem, e o macOS exige depois de algumas recusas
)

const (
	fileVaultTTL   = 72 * time.Hour
	fileVaultEvery = 10 * time.Minute
	// fileVaultCheckEvery: de quanto em quanto tempo o Mac confirma que a chave guardada ainda abre o disco.
	fileVaultCheckEvery = 30 * 24 * time.Hour
	// fileVaultRetry: depois de um pedido automático, o próximo ao mesmo Mac espera.
	fileVaultRetry = 24 * time.Hour
	fileVaultBatch = 50
	// fileVaultForce: as recusas do modo exigir.
	fileVaultForce = 3
	// maxDiskKeysDay: chaves de um Mac por dia. Cada uma vem de um pedido; mais do que isto é defeito.
	maxDiskKeysDay = 20
	fileVaultAuto  = "automático"
)

func (a *api) fileVaultMode() string {
	if a.params != nil {
		if v := a.params.Value(FileVaultKey); v == FileVaultAsk || v == FileVaultRequire {
			return v
		}
	}
	return FileVaultByHand
}

// macDisk é o que se sabe do disco de um Mac.
type macDisk struct {
	Can     bool  // o agente cuida do FileVault
	On      *bool // nil: o agente ainda não disse
	State   protocol.MacState
	Box     []byte // a chave pública da caixa deste Mac
	Keys    []store.DiskKey
	Open    bool   // há um pedido a caminho
	Support string // a conta de suporte de que o patchd tem a senha, se ela abre o disco; "": não há
	escrow  []byte // o envelope da senha dela
}

func (a *api) macDiskOf(ctx context.Context, id string) (d macDisk, err error) {
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return d, err
	}
	d.Can = slices.Contains(caps, protocol.CapabilityFileVault)
	if d.Keys, err = a.store.DiskKeys(ctx, id); err != nil || !d.Can {
		return d, err
	}
	if p, ok, err := a.store.Posture(ctx, id); err != nil {
		return d, err
	} else if ok {
		for _, v := range p.Data.Volumes {
			if v.System {
				d.On = v.Encrypted
			}
		}
	}
	if h, ok, err := a.store.HostState(ctx, id); err != nil {
		return d, err
	} else if ok && h.State != nil {
		if h.State.Mac != nil {
			d.State = *h.State.Mac
		}
		d.Box, _ = machinebox.ParsePublic(h.State.BoxKey) // nil: o agente a manda de novo no próximo contato
	}
	open, err := a.store.OpenJobPayloads(ctx, jobs.TypeFileVault)
	if err != nil {
		return d, err
	}
	d.Open = len(open[id]) > 0
	account := a.localAdminMac()
	if account == "" || a.escrow == nil || !slices.Contains(d.State.Owners, account) {
		return d, nil
	}
	list, err := a.store.LocalAdminPasswords(ctx, id)
	if err != nil {
		return d, err
	}
	for _, l := range list {
		if l.State == store.BIOSActive && l.Account == account && l.EscrowKeyID == a.escrow.id {
			d.Support, d.escrow = account, l.Escrow
		}
	}
	return d, nil
}

// active: a chave que vale. nil: nenhuma.
func (d macDisk) active() *store.DiskKey {
	if i := slices.IndexFunc(d.Keys, func(k store.DiskKey) bool { return k.State == store.DiskKeyActive }); i >= 0 {
		return &d.Keys[i]
	}
	return nil
}

// waiting: o pedido que o Mac guarda, e que ainda vale.
func (d macDisk) waiting() bool { return d.State.FileVault != nil && d.State.FileVault.Problem == "" }

type fileVaultWant struct {
	Action  string
	Force   int
	Support bool // com a conta de suporte, já
}

// requestFileVault manda o pedido ao Mac. refusal: por que nada foi pedido.
func (a *api) requestFileVault(ctx context.Context, id string, want fileVaultWant, by string) (job int64, refusal string, err error) {
	if why := a.localAdminReady(); why != "" {
		return 0, why, nil
	}
	d, err := a.macDiskOf(ctx, id)
	if err != nil {
		return 0, "", err
	}
	off, on, k := d.On != nil && !*d.On, d.On != nil && *d.On, d.active()
	p := jobs.FileVaultParams{Action: want.Action, Force: want.Force}
	switch {
	case !d.Can:
		return 0, "o agente deste computador não cuida do FileVault: é outro sistema, ou o agente é anterior", nil
	case d.Open:
		return 0, "já há um pedido do FileVault a caminho deste Mac", nil
	case d.Box == nil:
		return 0, "este Mac ainda não informou a chave de cifragem", nil
	case want.Action == jobs.FileVaultOn && on:
		return 0, "o FileVault já está ligado neste Mac", nil
	case want.Action == jobs.FileVaultOn && d.State.Owners != nil && len(d.State.Owners) == 0:
		return 0, "nenhuma conta deste Mac tem o token seguro, e sem ele não dá para ligar o FileVault: veja docs/filevault.md", nil
	case want.Action == jobs.FileVaultCancel && d.State.FileVault == nil:
		return 0, "não há pedido do FileVault a desfazer neste Mac", nil
	case want.Action == jobs.FileVaultKeep && off:
		return 0, "o FileVault está desligado neste Mac: não há chave a guardar", nil
	case want.Support && d.Support == "":
		return 0, "a conta de suporte não abre o disco deste Mac, ou a senha dela não está na guarda", nil
	case (want.Action == jobs.FileVaultRotate || want.Action == jobs.FileVaultCheck) && k == nil:
		return 0, "não há chave deste Mac na guarda", nil
	}
	if want.Action == jobs.FileVaultOn || want.Action == jobs.FileVaultKeep || want.Action == jobs.FileVaultRotate {
		p.Escrow = base64.StdEncoding.EncodeToString(a.escrow.pub)
	}
	seal := func(purpose, secret string) (string, error) {
		b, err := machinebox.Seal(d.Box, purpose, []byte(secret))
		p.BoxKey = machinebox.KeyID(d.Box)
		return base64.StdEncoding.EncodeToString(b), err
	}
	switch {
	case want.Support:
		pw, err := a.openLocalAdmin(ctx, id, d.escrow)
		if err != nil {
			a.logger.Error("FileVault: a senha da conta de suporte não abre", "machine_id", id, "error", err)
			return 0, "o envelope da senha da conta de suporte não abre", nil
		}
		p.Account = d.Support
		if p.Password, err = seal(adminpw.PurposeMachine, pw); err != nil {
			return 0, "", err
		}
	case want.Action == jobs.FileVaultRotate || want.Action == jobs.FileVaultCheck:
		key, why := a.openDiskKey(ctx, id, *k)
		if why != "" {
			return 0, why, nil
		}
		p.Guard = k.ID
		if p.Key, err = seal(diskkey.PurposeMachine, key); err != nil {
			return 0, "", err
		}
	}
	raw, err := json.Marshal(p) // #nosec G117 -- a senha vai fechada para a caixa daquele Mac
	if err != nil {
		return 0, "", err
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeFileVault, TTL: fileVaultTTL, By: by, Params: raw}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return 0, "este Mac foi aposentado ou não existe mais", nil
	}
	return rec.ID, "", err
}

// openDiskKey abre uma chave guardada. O envelope diz de que computador é; depois de uma mescla, vale também o dos registros
// incorporados a este. why: por que não abriu, para a tela; o motivo inteiro vai para o log.
func (a *api) openDiskKey(ctx context.Context, id string, k store.DiskKey) (key, why string) {
	if a.escrow == nil || k.EscrowKeyID != a.escrow.id {
		return "", "esta chave foi guardada com uma chave de guarda que o servidor não tem"
	}
	key, err := a.unsealDiskKey(ctx, id, k.Escrow)
	if err != nil {
		a.logger.Error("FileVault: o envelope da chave não abre", "machine_id", id, "chave", k.ID, "error", err, "request_id", RequestID(ctx))
		return "", "o envelope desta chave não abre: ele foi alterado ou trocado no banco; veja o log do servidor"
	}
	return key, ""
}

func (a *api) unsealDiskKey(ctx context.Context, id string, sealed []byte) (string, error) {
	key, err := diskkey.Open(a.escrow.priv, id, sealed)
	if !errors.Is(err, diskkey.ErrOtherMachine) {
		return key, err
	}
	members, merr := a.store.MachineMergeMembers(ctx, id)
	if merr != nil {
		return "", errors.Join(err, merr)
	}
	for _, m := range members {
		if key, merr := diskkey.Open(a.escrow.priv, m.SourceID, sealed); merr == nil {
			return key, nil
		}
	}
	return "", err
}

// submitDiskKey: POST /api/v1/agent/disk-key. O Mac só apaga a cópia dele depois do 200: na dúvida, o servidor guarda.
func (a *api) submitDiskKey(w http.ResponseWriter, r *http.Request, id string) {
	var k protocol.DiskKey
	if !decodeJSON(w, r, &k) {
		return
	}
	sealed, err := base64.StdEncoding.DecodeString(k.Sealed)
	if cerr := jobs.CheckDiskKey(k); cerr != nil || err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_disk_key", "chave do FileVault inválida: "+errors.Join(cerr, err).Error())
		return
	}
	// A fechada para a chave de guarda de agora é aberta para conferir: guardar o que não abre seria perder a chave sem saber. A
	// de uma chave de guarda anterior fica como veio: a tela diz.
	if a.escrow != nil && k.KeyID == a.escrow.id {
		if _, err := a.unsealDiskKey(r.Context(), id, sealed); err != nil {
			a.logger.Error("FileVault: chave recusada", "machine_id", id, "job_id", k.JobID, "error", err, "request_id", RequestID(r.Context()))
			writeError(w, http.StatusUnprocessableEntity, "invalid_disk_key", "o envelope não abre com a chave de guarda, ou é de outro computador")
			return
		}
	}
	now := a.now()
	list, err := a.store.DiskKeys(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as chaves do FileVault", err)
		return
	}
	if n := len(list); n >= maxDiskKeysDay && now.Sub(list[maxDiskKeysDay-1].CreatedAt) < 24*time.Hour && !slices.ContainsFunc(list, func(x store.DiskKey) bool { return string(x.Escrow) == string(sealed) }) {
		writeError(w, http.StatusTooManyRequests, "too_many", "chaves demais num dia para o mesmo computador")
		return
	}
	made := k.MadeAt
	if made.After(now) { // relógio adiantado no Mac
		made = now
	}
	added, err := a.store.AddDiskKey(r.Context(), store.DiskKey{MachineID: id, Escrow: sealed, EscrowKeyID: k.KeyID, JobID: k.JobID, MadeAt: made, CreatedAt: now})
	if err != nil {
		a.internalError(w, r, "guardar a chave do FileVault", err)
		return
	}
	status := "unchanged"
	if added {
		status = "stored"
		a.logger.Info("FileVault: chave guardada", "machine_id", id, "job_id", k.JobID, "request_id", RequestID(r.Context()))
	}
	writeJSON(w, http.StatusOK, protocol.SubmitResponse{Status: status, ServerTime: now})
}

// fileVaultParamsOf: o que o job pede, do que foi assinado.
func fileVaultParamsOf(payload string) (p jobs.FileVaultParams, ok bool) {
	var j jobs.Job
	if json.Unmarshal([]byte(payload), &j) != nil {
		return p, false
	}
	p, err := jobs.ParseFileVaultParams(j.Params)
	return p, err == nil
}

// fileVaultJobFinished: o Mac conferiu a chave guardada, ou disse que ela não abre mais.
func (a *api) fileVaultJobFinished(ctx context.Context, job store.JobRow, state, detail string) {
	p, ok := fileVaultParamsOf(job.Payload)
	if !ok || p.Guard == 0 {
		return
	}
	stale := strings.Contains(detail, jobs.ErrStaleDiskKey.Error())
	if !stale && (state != jobs.StateDone || p.Action != jobs.FileVaultCheck) {
		return
	}
	if err := a.store.MarkDiskKeyChecked(ctx, job.MachineID, p.Guard, !stale, a.now()); err != nil {
		a.logger.Error("FileVault: guardar a conferência da chave", "machine_id", job.MachineID, "job_id", job.ID, "error", err)
	}
	if stale {
		a.logger.Warn("FileVault: a chave guardada não abre mais o disco", "machine_id", job.MachineID, "chave", p.Guard)
	}
}

// fileVaultLoop troca as chaves reveladas, confere as outras e, se a TI quis, pede o FileVault aos Macs sem cifra.
func (a *api) fileVaultLoop(ctx context.Context) {
	t := time.NewTicker(fileVaultEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n, err := a.fileVaultPass(ctx); err != nil && ctx.Err() == nil {
			a.logger.Warn("FileVault: a passada falhou; tento de novo na próxima", "error", err, "pedidos", n)
		} else if n > 0 {
			a.logger.Info("FileVault: pedidos aos Macs", "pedidos", n)
		}
	}
}

// fileVaultPass é uma passada. n: os pedidos feitos.
func (a *api) fileVaultPass(ctx context.Context) (n int, err error) {
	if a.localAdminReady() != "" {
		return 0, nil
	}
	ids, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityFileVault)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	keys, err := a.store.ActiveDiskKeys(ctx)
	if err != nil {
		return 0, err
	}
	active := make(map[string]store.DiskKey, len(keys))
	for _, k := range keys {
		active[k.MachineID] = k
	}
	machines, err := a.store.Machines(ctx)
	if err != nil {
		return 0, err
	}
	now, mode := a.now(), a.fileVaultMode()
	seen := make(map[string]time.Time, len(machines))
	for _, m := range machines {
		seen[m.ID] = m.LastSeenAt
	}
	var errs []error
	for _, id := range ids {
		if n >= fileVaultBatch || ctx.Err() != nil || len(errs) > 5 { // com o banco mal, a próxima passada continua
			break
		}
		k, has := active[id]
		if now.Sub(seen[id]) > localAdminSeen || has && fileVaultDue(k, now) == "" || !has && mode == FileVaultByHand {
			continue
		}
		made, err := a.fileVaultTurn(ctx, id, k, mode)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
		}
		if made {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// fileVaultDue: o que está na hora de fazer com a chave que vale. "": nada.
func fileVaultDue(k store.DiskKey, now time.Time) string {
	switch {
	case k.LastRevealedAt != nil && now.Sub(*k.LastRevealedAt) >= localAdminAfterReveal:
		return jobs.FileVaultRotate
	case k.CheckedAt != nil && now.Sub(*k.CheckedAt) < fileVaultCheckEvery, now.Sub(k.CreatedAt) < fileVaultCheckEvery:
		return ""
	}
	return jobs.FileVaultCheck
}

// fileVaultTurn cuida de um Mac na passada. k vazia: não há chave que valha.
func (a *api) fileVaultTurn(ctx context.Context, id string, k store.DiskKey, mode string) (made bool, err error) {
	want := fileVaultWant{Action: fileVaultDue(k, a.now())}
	if k.ID == 0 {
		d, err := a.macDiskOf(ctx, id)
		if err != nil || d.On == nil {
			return false, err
		}
		switch want.Support = d.Support != ""; {
		case !*d.On && !d.waiting() && len(d.State.Owners) > 0:
			if want.Action = jobs.FileVaultOn; mode == FileVaultRequire && !want.Support {
				want.Force = fileVaultForce
			}
		// Ligado por outro caminho, e sem nunca ter tido chave na guarda. A que deixou de valer não: alguém a trocou, e
		// trocar de volta sozinho seria uma disputa.
		case *d.On && want.Support && len(d.Keys) == 0:
			want.Action = jobs.FileVaultKeep
		default:
			return false, nil
		}
	}
	js, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(js, func(j store.JobRow) bool {
		return j.Type == jobs.TypeFileVault && (!jobs.Final(j.State) || j.CreatedBy == fileVaultAuto && a.now().Sub(j.CreatedAt) < fileVaultRetry)
	}) {
		return false, nil
	}
	_, refusal, err := a.requestFileVault(ctx, id, want, fileVaultAuto)
	return refusal == "" && err == nil, err
}

// --- No painel ---------------------------------------------------------------------------

type diskKeyRow struct {
	ID                          int64
	State, Class, When, Checked string
	Reveals                     string
	CanReveal                   bool
}

type fileVaultView struct {
	ID              string
	Show            bool // é um Mac, e o agente cuida ou há chave guardada
	Admin           bool
	Problem         string // por que o servidor não pede
	Label, Class    string
	Text            []string
	Command         string // o que uma pessoa roda no Terminal daquele Mac
	Support         string
	Now, Ask        bool // ligar com a conta de suporte; pedir à pessoa
	Cancel          bool
	Keep            bool
	Check, Rotate   bool
	Force           []int
	Rows            []diskKeyRow
	Error           string
	Min, Max, Hours int
}

var diskKeyStates = map[string]struct{ label, class string }{
	store.DiskKeyActive:   {"vale agora", "ok"},
	store.DiskKeyReplaced: {"anterior", ""},
	store.DiskKeyStale:    {"não abre mais", "grave"},
}

// fileVaultView monta o quadro da aba Segurança. waiting: há um pedido recente a caminho.
func (a *api) fileVaultView(ctx context.Context, id string, admin bool) (v fileVaultView, waiting bool, err error) {
	d, err := a.macDiskOf(ctx, id)
	if err != nil {
		return v, false, err
	}
	v = fileVaultView{ID: id, Show: d.Can || len(d.Keys) > 0, Admin: admin, Support: d.Support, Force: []int{1, 3, jobs.MaxFileVaultForce},
		Min: minRevealReason, Max: maxRevealReason, Hours: int(localAdminAfterReveal / time.Hour)}
	if !v.Show {
		return v, false, nil
	}
	v.Problem = a.localAdminReady()
	a.fileVaultSituation(&v, d)
	if v.Problem == "" && d.Can && d.Open {
		v.Text, waiting = append(v.Text, "Pedido feito: o Mac o recebe no próximo contato."), true
		v.Now, v.Ask, v.Cancel, v.Keep, v.Check, v.Rotate = false, false, false, false, false, false
	}
	for i, k := range d.Keys {
		if i >= 8 {
			break
		}
		st := diskKeyStates[k.State]
		row := diskKeyRow{ID: k.ID, State: st.label, Class: st.class, When: a.stamp(k.CreatedAt), Checked: "ainda não", Reveals: "nunca revelada",
			CanReveal: admin && a.escrow != nil && k.EscrowKeyID == a.escrow.id}
		if k.CheckedAt != nil {
			row.Checked = a.stamp(*k.CheckedAt)
		}
		if k.LastRevealedAt != nil {
			row.Reveals = fmt.Sprintf("revelada %d vez(es), a última por %s em %s", k.Reveals, k.LastRevealedBy, a.stamp(*k.LastRevealedAt))
			if k.State == store.DiskKeyActive {
				row.Reveals += "; será trocada a partir de " + a.stamp(k.LastRevealedAt.Add(localAdminAfterReveal))
			}
		}
		v.Rows = append(v.Rows, row)
	}
	return v, waiting, nil
}

// fileVaultSituation: a situação em palavras, e o que dá para fazer.
func (a *api) fileVaultSituation(v *fileVaultView, d macDisk) {
	set := func(label, class string, text ...string) {
		v.Label, v.Class, v.Text = label, class, append(v.Text, text...)
	}
	fv, k := d.State.FileVault, d.active()
	if fv != nil && fv.Problem != "" {
		v.Text = append(v.Text, "O agente diz: "+strings.TrimSuffix(fv.Problem, ".")+".")
	}
	if fv != nil && fv.Unsent {
		v.Text = append(v.Text, "Este Mac tem uma chave que ainda não chegou à guarda; o agente insiste.")
	}
	switch {
	case !d.Can:
		set("sem o agente", "sem_dado", "O agente deste computador não cuida mais do FileVault. As chaves guardadas continuam aqui.")
	case d.On == nil:
		set("sem informação", "sem_dado", "O agente ainda não disse se o disco está cifrado.")
	case !*d.On && d.waiting():
		set("esperando a pessoa", "atencao", "O macOS vai perguntar à pessoa quando ela sair da conta e entrar de novo. Pedido em "+a.stamp(fv.Since)+".")
		v.Cancel = true
	case !*d.On && d.State.Owners != nil && len(d.State.Owners) == 0:
		set("sem cifra", "grave", "Quem levar este Mac lê tudo o que está nele. E nenhuma conta dele tem o token seguro, que o macOS exige para ligar: dê o token a uma, como em docs/filevault.md.")
	case !*d.On:
		set("sem cifra", "grave", "Quem levar este Mac lê tudo o que está nele.")
		v.Now, v.Ask = d.Support != "", true
	case k != nil:
		set("cifrado, chave guardada", "ok", "Se ninguém souber a senha, a chave guardada abre o disco.")
		v.Check, v.Rotate = true, true
	default:
		text := "O disco está cifrado, e a guarda não tem a chave: se a pessoa esquecer a senha, os arquivos se perdem."
		if slices.ContainsFunc(d.Keys, func(k store.DiskKey) bool { return k.State == store.DiskKeyStale }) {
			text = "O disco está cifrado, e a chave que estava na guarda não o abre mais: alguém a trocou neste Mac."
		}
		set("cifrado, sem a chave", "atencao", text)
		if fv != nil && fv.Waiting == protocol.FileVaultTerminal {
			v.Text = append(v.Text, "Falta uma pessoa neste Mac, no Terminal, com a senha de uma conta que abre o disco:")
			v.Command, v.Cancel = "sudo patchd-agent filevault", true
			return
		}
		v.Keep = true
	}
}

func fileVaultBack(id, why string) string {
	q := "?aba=seguranca"
	if why != "" {
		q += "&" + url.Values{"filevault-erro": {why}}.Encode()
	}
	return machinePath(id) + q + "#filevault"
}

// fileVaultActions: o pedido de cada botão, e o nome dele na auditoria.
var fileVaultActions = map[string]struct {
	want  fileVaultWant
	audit string
}{
	"ligar":    {fileVaultWant{Action: jobs.FileVaultOn, Support: true}, "filevault.ligar"},
	"pedir":    {fileVaultWant{Action: jobs.FileVaultOn}, "filevault.pedir"},
	"cancelar": {fileVaultWant{Action: jobs.FileVaultCancel}, "filevault.cancelar"},
	"guardar":  {fileVaultWant{Action: jobs.FileVaultKeep}, "filevault.guardar"},
	"conferir": {fileVaultWant{Action: jobs.FileVaultCheck}, "filevault.conferir"},
	"trocar":   {fileVaultWant{Action: jobs.FileVaultRotate}, "filevault.trocar"},
}

// fileVaultAction: POST /painel/maquinas/{id}/filevault/{acao}.
func (a *api) fileVaultAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	act, ok := fileVaultActions[r.PathValue("acao")]
	if !machineIDPattern.MatchString(id) || !ok {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	want, detail := act.want, ""
	switch r.PathValue("acao") {
	case "pedir":
		n, err := strconv.Atoi(cmp.Or(r.PostFormValue("exigir"), "0"))
		if err != nil || n < 0 || n > jobs.MaxFileVaultForce {
			http.Redirect(w, r, fileVaultBack(id, "escolha se o macOS exige"), http.StatusSeeOther)
			return
		}
		if want.Force = n; n > 0 {
			detail = fmt.Sprintf(", o macOS exige depois de %d recusa(s)", n)
		}
	case "guardar": // a distância, se a conta de suporte abre o disco; senão, por alguém no Terminal daquele Mac
		d, err := a.macDiskOf(r.Context(), id)
		if err != nil {
			a.internalError(w, r, "ler o FileVault", err)
			return
		}
		want.Support = d.Support != ""
	}
	job, refusal, err := a.requestFileVault(r.Context(), id, want, s.Username)
	if err != nil {
		a.internalError(w, r, "pedir o FileVault", err)
		return
	}
	if refusal == "" {
		a.audit(r, s, act.audit, id, fmt.Sprintf("job %d%s", job, detail))
	}
	http.Redirect(w, r, fileVaultBack(id, refusal), http.StatusSeeOther)
}

type diskKeyRevealView struct {
	pageBase
	MachineID, Name, Key, State string
	Active                      bool
	Hours                       int
}

// diskKeyRevealAction: POST /painel/maquinas/{id}/filevault/{chave}/revelar (motivo). Sem o registro na auditoria, a chave não
// aparece.
func (a *api) diskKeyRevealAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	n, err := strconv.ParseInt(r.PathValue("chave"), 10, 64)
	if !machineIDPattern.MatchString(id) || err != nil || n < 1 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	back := func(why string) { http.Redirect(w, r, fileVaultBack(id, why), http.StatusSeeOther) }
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := utf8.RuneCountInString(reason); n < minRevealReason || n > maxRevealReason {
		back(fmt.Sprintf("informe o motivo, de %d a %d caracteres (o número do chamado, o que vai fazer)", minRevealReason, maxRevealReason))
		return
	}
	list, err := a.store.DiskKeys(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as chaves do FileVault", err)
		return
	}
	i := slices.IndexFunc(list, func(k store.DiskKey) bool { return k.ID == n })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	k := list[i]
	key, why := a.openDiskKey(r.Context(), id, k)
	if why != "" {
		back(why)
		return
	}
	now := a.now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: "filevault.revelar", Target: id,
		Detail: fmt.Sprintf("chave #%d (%s); motivo: %s", n, k.State, reason), Remote: remoteIP(r), RequestID: RequestID(ctx)}); err != nil {
		a.logger.Error("FileVault: chave não revelada: a auditoria não gravou", "machine_id", id, "chave", n, "error", err)
		back("a chave não foi revelada porque a auditoria não gravou o pedido; tente de novo")
		return
	}
	// A revelação marca a hora de trocar: sem gravá-la, a chave vista valeria para sempre.
	if err := a.store.MarkDiskKeyRevealed(ctx, n, s.Username, now); err != nil {
		a.internalError(w, r, "marcar a revelação", err)
		return
	}
	a.logger.Warn("FileVault: chave revelada", "machine_id", id, "chave", n, "username", s.Username, "remote", remoteIP(r), "request_id", RequestID(ctx))
	v := diskKeyRevealView{pageBase: a.baseFor(r.Context(), s, "Chave do FileVault", "inventario"), MachineID: id, Name: short(id), Key: key,
		State: diskKeyStates[k.State].label, Active: k.State == store.DiskKeyActive, Hours: int(localAdminAfterReveal / time.Hour)}
	if inv, ok, err := a.store.LatestInventory(ctx, id); err == nil && ok && inv.OS.Hostname != "" {
		v.Name = inv.OS.Hostname
	}
	a.render(w, r, http.StatusOK, "filevault-revelada", v)
}

func init() {
	template.Must(pages.New("filevault").Parse(`{{define "filevault"}}{{if or .Show .Error}}<div class="card" id="filevault"><div class="card-cab"><h2>FileVault</h2>{{if .Label}}<span class="nivel-pill {{.Class}}">{{.Label}}</span>{{end}}</div>
{{if .Error}}<p class="aviso erro" role="alert">Nada foi feito: {{.Error}}.</p>{{end}}
{{range .Text}}<p class="muted">{{.}}</p>{{end}}{{if .Command}}<pre class="comando">{{.Command}}</pre>{{end}}
{{if .Problem}}<p class="muted">Ainda não dá para pedir por aqui: {{.Problem}}.</p>{{end}}
{{if and .Admin (not .Problem)}}{{if .Now}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/filevault/ligar"><button class="perigo" type="submit">Ligar agora</button> <span class="muted">Com a conta {{.Support}}. Quem usa o Mac continua entrando com a senha de sempre.</span></form>{{end}}
{{if .Ask}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/filevault/pedir"><button class="{{if .Now}}sec{{else}}perigo{{end}}" type="submit">Pedir à pessoa</button> <label>Se ela recusar <select name="exigir"><option value="0">o macOS pergunta de novo</option>{{range .Force}}<option value="{{.}}">o macOS exige depois de {{.}} {{if eq . 1}}recusa{{else}}recusas{{end}}</option>{{end}}</select></label></form>{{end}}
{{if .Cancel}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/filevault/cancelar"><button class="sec" type="submit">Desfazer o pedido</button></form>{{end}}
{{if .Keep}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/filevault/guardar"><button class="perigo" type="submit">Guardar a chave</button> <span class="muted">Faz uma chave nova; a que alguém tenha anotado deixa de valer. {{if .Support}}A conta {{.Support}} autoriza, a distância.{{else}}Precisa de uma pessoa no Terminal deste Mac.{{end}}</span></form>{{end}}
{{if .Check}}<div class="fv-botoes"><form method="post" action="/painel/maquinas/{{.ID}}/filevault/conferir"><button class="sec" type="submit">Conferir a chave</button></form><form method="post" action="/painel/maquinas/{{.ID}}/filevault/trocar"><button class="sec" type="submit">Trocar a chave</button></form></div>{{end}}{{end}}
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Chave</th><th>Guardada em</th><th>Conferida</th><th>Revelada</th><th></th></tr></thead><tbody>{{range .Rows}}<tr><td><span class="nivel-pill {{.Class}}">{{.State}}</span></td><td class="nowrap">{{.When}}</td><td class="nowrap">{{.Checked}}</td><td class="col-texto">{{.Reveals}}</td><td>{{if .CanReveal}}<form class="acao" method="post" action="/painel/maquinas/{{$.ID}}/filevault/{{.ID}}/revelar"><input name="motivo" required minlength="{{$.Min}}" maxlength="{{$.Max}}" placeholder="Motivo (chamado, o que vai fazer)" aria-label="motivo para revelar a chave"><button class="sec" type="submit">Revelar</button></form>{{end}}</td></tr>{{end}}</tbody></table></div>
<p class="muted">Cifradas: só o servidor abre. Depois de revelada, a chave é trocada em {{.Hours}} horas; e o Mac confirma todo mês que ela ainda abre o disco.</p>{{end}}</div>{{end}}{{end}}`))

	template.Must(pages.New("filevault-revelada").Parse(`{{template "topo" .}}
<h1>Chave do FileVault</h1>
<div class="card"><dl class="dados"><dt>Mac</dt><dd>{{.Name}}</dd><dt>Situação</dt><dd>{{.State}}</dd></dl>
<pre class="comando">{{.Key}}</pre>
<p>Na tela de entrada do Mac, erre a senha algumas vezes, até ele oferecer a chave de recuperação. Digite-a com os hífens; em seguida, o macOS pede uma senha nova para a conta. Se ele não oferecer, veja o outro caminho em <code>docs/filevault.md</code>.</p>
<p class="muted">Quem tem esta chave lê tudo o que está no disco. A revelação ficou na auditoria, com o motivo.{{if .Active}} Ela será trocada daqui a {{.Hours}} horas, no primeiro contato do Mac.{{else}} Esta não é a que vale agora.{{end}}</p>
<p><a class="btn" href="/painel/maquinas/{{.MachineID}}?aba=seguranca#filevault">Voltar</a></p></div>
{{template "fim" .}}`))
}
