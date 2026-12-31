package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Gravação da senha da BIOS (Aula 21.5; desenho em docs/bios-senha.md). O admin pede a
// gravação de uma senha pendente; o servidor abre a guarda, fecha a senha nova (e a atual,
// quando a troca a exige) para a caixa da máquina e cria o job bios_password, assinado. A
// resposta da máquina decide a guarda: ativa, falhou, incerta, ou de volta a pendente quando
// a BIOS nem foi tocada.

// panelBIOSTTL: o prazo do job. A máquina faz check-in de hora em hora; um dia cobre uma
// máquina desligada à noite.
const panelBIOSTTL = 24 * time.Hour

// Limites da senha atual digitada (a da frota, na primeira troca): o que a BIOS aceita, sem
// controle; o formato dela não é o da guarda.
const maxCurrentPassword = 64

// biosOutcome: o que o job diz sobre a senha. ok = false: o job ainda não terminou.
func biosOutcome(j store.JobRow) (state, result string, ok bool) {
	switch j.State {
	case jobs.StatePending, jobs.StateDelivered:
		return "", "", false
	case jobs.StateDone:
		return store.BIOSActive, j.Detail, true
	case jobs.StateFailed:
		if strings.Contains(j.Detail, jobs.BIOSUncertain) {
			return store.BIOSUncertain, j.Detail, true
		}
		return store.BIOSFailed, j.Detail, true
	case jobs.StateCanceled, jobs.StateExpired:
		if j.DeliveredAt != nil {
			// Entregue e sem resposta: a máquina pode ter gravado antes de cair.
			return store.BIOSUncertain, fmt.Sprintf("job %d %s depois da entrega, sem resposta da máquina", j.ID, j.State), true
		}
	}
	// Recusado, adiado, dispensado, ou expirado sem entrega: a BIOS não foi tocada.
	return store.BIOSPending, fmt.Sprintf("job %d %s: %s", j.ID, j.State, j.Detail), true
}

// settleBIOS fecha as gravações terminadas da máquina. É chamada quando o resultado chega, ao
// abrir o cartão e antes de uma gravação nova: um job expirado também fecha.
func (a *api) settleBIOS(ctx context.Context, machineID string) error {
	list, err := a.store.BIOSPasswords(ctx, machineID)
	if err != nil {
		return err
	}
	expired := false
	for _, b := range list {
		if b.State != store.BIOSPending || b.JobID == 0 {
			continue
		}
		if !expired {
			if _, err := a.store.ExpireJobs(ctx, a.now()); err != nil {
				return err
			}
			expired = true
		}
		j, found, err := a.store.JobForMachine(ctx, machineID, b.JobID)
		if err != nil {
			return err
		}
		state, result, done := store.BIOSPending, fmt.Sprintf("o job %d sumiu (retenção?)", b.JobID), true
		if found {
			state, result, done = biosOutcome(j)
		}
		if !done {
			continue
		}
		changed, err := a.store.SettleBIOSPassword(ctx, b.ID, b.JobID, state, result, a.now())
		if err != nil {
			return err
		}
		if changed {
			level := a.logger.Info
			if state != store.BIOSActive {
				level = a.logger.Warn
			}
			level("senha da BIOS: gravação fechada", "machine_id", machineID, "guarda", b.ID, "job_id", b.JobID, "estado", state)
		}
	}
	return nil
}

// judgeBIOS confere o "ok" do agente pelo inventário de depois: a senha de administrador tem
// de aparecer definida. Sem isso, a gravação é incerta (o agente diz que gravou, o inventário
// não mostra).
func (a *api) judgeBIOS(r *http.Request, job store.JobRow, res protocol.JobResult) (string, string) {
	agent := strings.TrimSpace(res.Detail)
	inv, found, err := a.store.LatestInventory(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler o inventário: " + err.Error()
	}
	if found && inv.Hardware != nil && inv.Hardware.Firmware != nil && inv.Hardware.Firmware.AdminPassword != nil && *inv.Hardware.Firmware.AdminPassword {
		return jobs.StateDone, "o inventário mostra a senha de administrador definida; agente: " + agent
	}
	return jobs.StateFailed, jobs.BIOSUncertain + "o agente informou sucesso, mas o inventário não mostra a senha definida; agente: " + agent
}

// biosFacts: o que a gravação precisa saber da máquina: o firmware (do inventário) e a chave
// da caixa (do estado).
type biosFacts struct {
	Firmware *protocol.Firmware
	BoxKey   []byte
	BoxKeyID string
	CopyOK   bool // o agente guarda a cópia de emergência no Registro
	// Legacy: o Registro da máquina tem o marcador do .bat com a senha em uso, e o agente sabe
	// lê-la na hora do job (docs/bios-senha.md, seção 11).
	Legacy bool
	// Outside: por que ele fica fora do controle da BIOS (docs/excecoes.md); vazio: não fica.
	Outside string
	Virtual bool
}

// biosOutside: a máquina virtual fica fora sozinha; o computador físico, quando um administrador o põe (exempt é o motivo).
func biosOutside(manufacturer, model, exempt string) (why string, virtual bool) {
	switch {
	case virtualMachine(manufacturer, model):
		return "é uma máquina virtual, e a BIOS dela é a do servidor que a hospeda", true
	case exempt != "":
		return "um administrador o pôs fora do controle da BIOS: " + exempt, false
	}
	return "", false
}

// legacyOK: a primeira troca pode usar a senha do marcador do .bat (que só rodou nas HP).
func (f biosFacts) legacyOK() bool {
	return f.Legacy && f.Firmware != nil && f.Firmware.Interface == protocol.FirmwareHP
}

func (a *api) biosFacts(ctx context.Context, id string) (biosFacts, error) {
	var f biosFacts
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		return f, err
	}
	if found && inv.Hardware != nil {
		f.Firmware = inv.Hardware.Firmware
		f.Outside, f.Virtual = biosOutside(inv.Hardware.Manufacturer, inv.Hardware.Model, "")
	}
	if x, err := a.openException(ctx, id, store.ExceptionBIOS); err != nil {
		return f, err
	} else if x != nil && f.Outside == "" {
		f.Outside, _ = biosOutside("", "", x.Reason)
	}
	h, found, err := a.store.HostState(ctx, id)
	if err != nil {
		return f, err
	}
	if found && h.State != nil {
		if pub, err := machinebox.ParsePublic(h.State.BoxKey); err == nil {
			f.BoxKey, f.BoxKeyID = pub, machinebox.KeyID(pub)
		}
		f.CopyOK = h.State.BIOSCopy
		f.Legacy = h.State.BIOSLegacy
	}
	return f, nil
}

// blocker: o motivo que impede gravar nesta máquina ("" = pode).
func (f biosFacts) blocker() string {
	fw := f.Firmware
	switch {
	case f.Outside != "":
		return f.Outside
	case fw == nil || fw.Interface == "":
		return "o inventário não mostra a interface do fabricante na BIOS desta máquina"
	case !slices.Contains(jobs.BIOSVendors, fw.Interface):
		return "o patchd não grava na BIOS de " + firmwareInterfaceLabel[fw.Interface]
	case fw.SureAdmin != nil && *fw.SureAdmin:
		return "HP Sure Admin ligado: esta BIOS só aceita mudanças por pacote assinado"
	case fw.AdminPassword == nil:
		return "o inventário não diz se a BIOS tem senha de administrador"
	case f.BoxKey == nil:
		return "a máquina não informou a chave de cifragem (agente anterior à v0.18.2)"
	}
	return ""
}

// writeBIOSAction cria o job que grava a senha pendente.
func (a *api) writeBIOSAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	gid, err := strconv.ParseInt(r.PathValue("guarda"), 10, 64)
	if !machineIDPattern.MatchString(id) || err != nil || gid < 1 {
		http.NotFound(w, r)
		return
	}
	back := func(q string) { http.Redirect(w, r, biosBack(id, q), http.StatusSeeOther) }
	switch {
	case a.escrow == nil:
		back("bios-erro=sem-chave")
		return
	case a.jobKey == nil:
		back("bios-erro=sem-jobs")
		return
	}
	ctx := r.Context()
	if err := a.settleBIOS(ctx, id); err != nil {
		a.internalError(w, r, "fechar gravações da BIOS", err)
		return
	}
	list, err := a.store.BIOSPasswords(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler a guarda da BIOS", err)
		return
	}
	var target, active *store.BIOSPassword
	for i := range list {
		switch b := &list[i]; {
		case b.State == store.BIOSUncertain:
			back("bios-erro=incerta")
			return
		case b.ID == gid:
			target = b
		case b.State == store.BIOSActive:
			active = b
		}
	}
	if target == nil {
		http.NotFound(w, r)
		return
	}
	if target.State != store.BIOSPending || target.JobID != 0 {
		back("bios-erro=nao-pendente")
		return
	}
	facts, err := a.biosFacts(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler o firmware e a caixa", err)
		return
	}
	if facts.blocker() != "" {
		back("bios-erro=bloqueada")
		return
	}
	// A senha atual: a ativa da guarda; sem ela, com a BIOS já com senha, a que o admin digitou;
	// em branco, a que o .bat deixou no Registro da máquina (o agente a lê lá: o servidor não a
	// conhece) e, sem o marcador, a padrão do fabricante. BIOS sem senha: não há atual.
	var current []byte
	currentFrom := ""
	source := "definição (a BIOS estava sem senha)"
	if *facts.Firmware.AdminPassword {
		switch {
		case active != nil && active.EscrowKeyID == a.escrow.id:
			pw, err := biospw.Open(a.escrow.priv, id, active.Escrow)
			if err != nil {
				back("bios-erro=envelope")
				return
			}
			current, source = []byte(pw), fmt.Sprintf("troca (senha atual: a da guarda #%d)", active.ID)
		default:
			typed := r.PostFormValue("senha_atual")
			if typed == "" && facts.legacyOK() {
				currentFrom, source = jobs.BIOSCurrentMarker, "troca (senha atual: a que o .bat deixou no Registro da máquina, lida pelo agente)"
				break
			}
			if typed == "" {
				// Em branco: a senha padrão do fabricante (docs/bios-senha.md, seção 10).
				fleet, b, err := a.fleetPassword(ctx, facts.Firmware.Interface)
				switch {
				case err != nil:
					a.logger.Error("senha padrão da BIOS", "error", err, "request_id", RequestID(ctx))
					back("bios-erro=envelope")
					return
				case b == nil:
					back("bios-erro=senha-atual")
					return
				}
				current, source = []byte(fleet), fmt.Sprintf("troca (senha atual: a padrão da %s, cadastrada por %s)", vendorLabel(b.Vendor), b.SetBy)
				break
			}
			if len(typed) > maxCurrentPassword || strings.ContainsFunc(typed, func(c rune) bool { return c < 0x20 || c == 0x7f }) ||
				biospw.CheckFleet(facts.Firmware.Interface, typed) != nil {
				back("bios-erro=senha-atual")
				return
			}
			current, source = []byte(typed), "troca (senha atual informada pelo admin)"
		}
	}
	jobID, ok, err := a.issueBIOSWrite(ctx, id, *target, facts, biosCurrent{pw: current, from: currentFrom}, s.Username)
	switch {
	case errors.Is(err, errBIOSEnvelope):
		back("bios-erro=envelope")
		return
	case errors.Is(err, jobs.ErrMachineUnavailable):
		http.NotFound(w, r)
		return
	case err != nil:
		a.internalError(w, r, "criar o job da BIOS", err)
		return
	case !ok:
		back("bios-erro=nao-pendente")
		return
	}
	a.logger.Warn("gravação da senha da BIOS pedida", "machine_id", id, "guarda", gid, "job_id", jobID, "username", s.Username,
		"request_id", RequestID(ctx))
	a.audit(r, s, "bios.senha.gravar", id, fmt.Sprintf("guarda #%d, job %d, %s", gid, jobID, source))
	back(fmt.Sprintf("bios=gravando&job=%d", jobID))
}

// biosCurrent: a senha em uso que vai na gravação. pw nil e from vazio: a BIOS está sem senha
// (é uma definição). from = jobs.BIOSCurrentMarker: o agente a lê no Registro da máquina.
type biosCurrent struct {
	pw   []byte
	from string
}

// errBIOSEnvelope: a senha pendente não abre com a chave de guarda carregada.
var errBIOSEnvelope = errors.New("o envelope da guarda não abre com a chave carregada")

// issueBIOSWrite cria o job que grava a senha pendente target e o liga à guarda. A senha atual
// (cur.pw) é zerada aqui. ok = false: outro pedido chegou antes, e o job criado foi cancelado.
func (a *api) issueBIOSWrite(ctx context.Context, id string, target store.BIOSPassword, facts biosFacts, cur biosCurrent, by string) (jobID int64, ok bool, err error) {
	defer clear(cur.pw)
	newPW, err := biospw.Open(a.escrow.priv, id, target.Escrow)
	if err != nil {
		return 0, false, errBIOSEnvelope
	}
	seal := func(purpose string, pw []byte) (string, error) {
		b, err := machinebox.Seal(facts.BoxKey, purpose, pw)
		return base64.StdEncoding.EncodeToString(b), err
	}
	p := jobs.BIOSPasswordParams{Guard: target.ID, Vendor: facts.Firmware.Interface, BoxKey: facts.BoxKeyID, CurrentFrom: cur.from}
	if p.New, err = seal(machinebox.PurposeBIOS, []byte(newPW)); err == nil && cur.pw != nil {
		p.Current, err = seal(machinebox.PurposeBIOSCurrent, cur.pw)
	}
	if err != nil {
		return 0, false, fmt.Errorf("fechar a senha para a caixa: %w", err)
	}
	// A cópia de emergência que a máquina guarda no Registro (docs/bios-senha.md, seção 9): o
	// mesmo envelope da guarda, que só a chave de guarda abre. Só para o agente que a entende.
	if facts.CopyOK {
		if p.Copy, err = (biospw.Copy{MachineID: id, Guard: target.ID, KeyID: target.EscrowKeyID, Escrow: target.Escrow}).Format(); err != nil {
			return 0, false, fmt.Errorf("montar a cópia de emergência: %w", err)
		}
	}
	raw, err := jobs.BIOSPasswordParamsJSON(p)
	if err != nil {
		return 0, false, fmt.Errorf("montar o job da BIOS: %w", err)
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeBIOSPassword, TTL: panelBIOSTTL,
		By: by, Params: raw}, a.now())
	if err != nil {
		return 0, false, err
	}
	// A página fechada agora não pode deixar o job solto: a BIOS trocaria a senha, e a guarda diria "pendente".
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	attached, err := a.store.AttachBIOSJob(ctx, target.ID, rec.ID, a.now())
	if err != nil || !attached {
		// Dois pedidos ao mesmo tempo: o segundo job não segue.
		_, _ = a.store.CancelJob(ctx, rec.ID, by)
		return 0, false, err
	}
	return rec.ID, true, nil
}

// biosCheckedBy começa o resultado de uma senha incerta que alguém conferiu na frente do computador.
const biosCheckedBy = "conferida na BIOS por "

// resolveBIOSAction decide uma senha incerta, depois que alguém conferiu na BIOS.
func (a *api) resolveBIOSAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	gid, err := strconv.ParseInt(r.PathValue("guarda"), 10, 64)
	if !machineIDPattern.MatchString(id) || err != nil || gid < 1 {
		http.NotFound(w, r)
		return
	}
	b, found, err := a.store.BIOSPasswordByID(r.Context(), gid)
	if err != nil {
		a.internalError(w, r, "ler a guarda da BIOS", err)
		return
	}
	if !found || b.MachineID != id {
		http.NotFound(w, r)
		return
	}
	var valid bool
	switch r.PostFormValue("valor") {
	case "nova":
		valid = true
	case "anterior":
	default:
		http.Redirect(w, r, biosBack(id, "bios-erro=resolver"), http.StatusSeeOther)
		return
	}
	result := biosCheckedBy + s.Username + ": a anterior continua valendo"
	if valid {
		result = biosCheckedBy + s.Username + ": a nova vale"
	}
	changed, err := a.store.ResolveBIOSPassword(r.Context(), gid, valid, result, a.now())
	if err != nil {
		a.internalError(w, r, "resolver a guarda da BIOS", err)
		return
	}
	if !changed {
		http.Redirect(w, r, biosBack(id, "bios-erro=resolver"), http.StatusSeeOther)
		return
	}
	a.audit(r, s, "bios.senha.resolver", id, fmt.Sprintf("guarda #%d: %s", gid, result))
	http.Redirect(w, r, biosBack(id, "bios=resolvida"), http.StatusSeeOther)
}
