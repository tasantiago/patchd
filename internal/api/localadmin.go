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
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A senha do administrador local (docs/admin-local.md): a mesma senha em todos os computadores é o que
// deixa um invasor passar de um para o outro. O servidor sorteia uma para cada um, guarda fechada com a
// chave de guarda (a da senha da BIOS), e só então a manda, fechada para a caixa daquele computador, num
// job assinado. Quem precisa dela a revela com motivo; revelada, ela é trocada.

const (
	// LocalAdminKey: de quantos em quantos dias a senha de cada computador é trocada. "0": só a pedido.
	LocalAdminKey = "PATCHD_ADMIN_LOCAL_DIAS"
	// LocalAdminMacKey: a conta de suporte dos Macs, que não têm uma de fábrica. "": nenhuma.
	LocalAdminMacKey = "PATCHD_ADMIN_LOCAL_MAC"
	// LocalAdminLinuxKey: a dos computadores com Linux: um nome, ou root. "": nenhuma.
	LocalAdminLinuxKey = "PATCHD_ADMIN_LOCAL_LINUX"
)

// supportSystem: um sistema sem administrador de fábrica com senha. Nele, a conta é a de suporte, que a TI escolhe.
type supportSystem struct {
	os, capability, key string
	valid               func(string) bool
	here                string // "neste Mac"
	missing             string // por que não dá para trocar enquanto ninguém a escolheu
}

const (
	noMacSupport   = "escolha antes a conta de suporte dos Macs, em Configuração › Parâmetros › Segurança dos dispositivos"
	noLinuxSupport = "escolha antes a conta de suporte dos computadores com Linux, em Configuração › Parâmetros › Segurança dos dispositivos"
)

var (
	macSupport   = supportSystem{"darwin", protocol.CapabilityLocalAdminMac, LocalAdminMacKey, protocol.ValidMacSupport, "neste Mac", noMacSupport}
	linuxSupport = supportSystem{"linux", protocol.CapabilityLocalAdminLinux, LocalAdminLinuxKey, protocol.ValidLinuxSupport, "neste computador", noLinuxSupport}
	supports     = []supportSystem{macSupport, linuxSupport}
)

// supportOf: o sistema de quem anuncia caps. ok falso: ele tem a conta de fábrica, ou não troca.
func supportOf(caps []string) (s supportSystem, ok bool) {
	i := slices.IndexFunc(supports, func(s supportSystem) bool { return slices.Contains(caps, s.capability) })
	if i < 0 {
		return s, false
	}
	return supports[i], true
}

// supportAccount: a conta de suporte escolhida para o sistema.
func (a *api) supportAccount(s supportSystem) string {
	if a.params == nil {
		return ""
	}
	if v := a.params.Value(s.key); s.valid(v) {
		return v
	}
	return ""
}

const (
	localAdminTTL = 24 * time.Hour
	// localAdminAfterReveal: a senha que alguém viu vale por este tempo.
	localAdminAfterReveal = 8 * time.Hour
	// localAdminAfterScreen: a que alguém viu, ou mandou digitar, na Tela remota; e a vista na página do computador, para quem pede.
	localAdminAfterScreen = 5 * time.Minute
	// localAdminOnLeast: com menos que isto até a troca, não vale a pena ligar a conta.
	localAdminOnLeast = 15 * time.Second
	// localAdminRetry: depois de uma falha, a troca automática espera.
	localAdminRetry = 24 * time.Hour
	localAdminEvery = 10 * time.Minute
	// localAdminRevealedEvery: de quanto em quanto a hora de trocar das reveladas é conferida.
	localAdminRevealedEvery = 15 * time.Second
	localAdminBatch         = 50 // trocas por passada: o parque inteiro não troca na mesma hora
	localAdminSeen          = 24 * time.Hour
	localAdminAuto          = "automático"

	localAdminCannot = "este computador não troca a senha: agente anterior, controlador de domínio, ou o LAPS da Microsoft já cuida dela"
)

func (a *api) localAdminDays() int {
	if a.params == nil {
		return 0
	}
	n, _ := strconv.Atoi(a.params.Value(LocalAdminKey))
	return max(n, 0)
}

// localAdminMac: a conta de suporte dos Macs.
func (a *api) localAdminMac() string { return a.supportAccount(macSupport) }

// localAdminReady: por que o servidor não troca senhas; "" se troca.
func (a *api) localAdminReady() string {
	switch {
	case a.escrow == nil:
		return "o servidor está sem a chave de guarda (PATCHD_BIOS_ESCROW_KEY_FILE)"
	case a.jobKey == nil:
		return "o servidor está sem a chave de jobs"
	}
	return ""
}

// machineBoxKey: a chave pública da caixa do computador, do último estado.
func (a *api) machineBoxKey(ctx context.Context, id string) ([]byte, error) {
	h, found, err := a.store.HostState(ctx, id)
	if err != nil || !found || h.State == nil {
		return nil, err
	}
	pub, err := machinebox.ParsePublic(h.State.BoxKey)
	if err != nil {
		return nil, nil //nolint:nilerr // sem chave, ou ilegível: o agente a manda de novo no próximo contato
	}
	return pub, nil
}

// rotateLocalAdmin sorteia, guarda e só então manda a senha nova. today: a que a conta de suporte de um Mac tem hoje, se alguém a
// digitou. chosen: uma pessoa escolheu este computador; só assim vai junto a senha de hoje que é de todos os Macs. Quem registra um Mac
// que não existe, com o token de um instalador copiado, não pode recebê-la sozinho. refusal: por que nada foi pedido.
func (a *api) rotateLocalAdmin(ctx context.Context, id, by, today string, chosen bool) (jobID int64, refusal string, err error) {
	if why := a.localAdminReady(); why != "" {
		return 0, why, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return 0, "", err
	}
	account, takeOver := "", slices.Contains(caps, protocol.CapabilityMacTakeOver)
	if today != "" && !takeOver {
		return 0, "o agente deste computador ainda não assume uma conta com a senha de hoje: atualize o agente", nil
	}
	if !slices.Contains(caps, protocol.CapabilityLocalAdmin) {
		system, ok := supportOf(caps)
		if !ok {
			return 0, localAdminCannot, nil
		}
		if account = a.supportAccount(system); account == "" {
			return 0, system.missing, nil
		}
	}
	box, err := a.machineBoxKey(ctx, id)
	if err != nil {
		return 0, "", err
	}
	if box == nil {
		return 0, "este computador ainda não informou a chave de cifragem", nil
	}
	if err := a.settleLocalAdmin(ctx, id); err != nil {
		return 0, "", err
	}
	var old []string // o Linux troca sem a de antes: quem manda é o root
	if slices.Contains(caps, protocol.CapabilityLocalAdminMac) {
		if old, err = a.oldLocalAdmin(ctx, id, account, today, takeOver && chosen, box); err != nil {
			return 0, "", err
		}
		if !chosen && len(old) == 0 { // sem ela, a troca falharia naquele Mac
			if wait, err := a.needsToday(ctx, id, account); err != nil || wait {
				return 0, "a conta abre o disco deste Mac: escolha-o em Computadores › Macs, no quadro da conta de suporte", err
			}
		}
	}
	pw := adminpw.Generate()
	escrow, err := adminpw.Seal(a.escrow.pub, id, pw)
	if err != nil {
		return 0, "", err
	}
	// A guarda vem antes: se o servidor parar depois daqui, nenhuma senha se perde.
	guard, ok, err := a.store.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: id, Account: account, Escrow: escrow, EscrowKeyID: a.escrow.id, CreatedAt: a.now(), CreatedBy: by})
	if err != nil {
		return 0, "", err
	}
	if !ok {
		return 0, "já há uma troca em andamento, ou o computador saiu do parque", nil
	}
	fail := func(why string, cause error) (int64, string, error) {
		_, e := a.store.SettleLocalAdmin(context.WithoutCancel(ctx), guard, 0, store.BIOSFailed, why, a.now())
		return 0, "", errors.Join(cause, e)
	}
	sealed, err := machinebox.Seal(box, adminpw.PurposeMachine, []byte(pw))
	if err != nil {
		return fail("a senha não pôde ser fechada para o computador", err)
	}
	raw, err := json.Marshal(jobs.LocalAdminParams{Guard: guard, BoxKey: machinebox.KeyID(box), New: base64.StdEncoding.EncodeToString(sealed), Account: account, Old: old})
	if err != nil {
		return fail("o job não pôde ser montado", err)
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeLocalAdmin, TTL: localAdminTTL, By: by, Params: raw}, a.now())
	if err != nil {
		return fail("o job não foi criado", err)
	}
	if ok, err := a.store.AttachLocalAdminJob(ctx, guard, rec.ID); err != nil || !ok {
		_, _ = a.store.CancelJob(context.WithoutCancel(ctx), rec.ID, by)
		return fail("o job não foi ligado à guarda", err)
	}
	a.dropLocalAdminOn(ctx, id, by)
	return rec.ID, "", nil
}

// turnOnLocalAdmin manda ligar a conta de fábrica do Windows enquanto a senha l, que acabou de ser vista na Tela remota, vale. Quem sabe se
// ela está desligada é o computador; é ele também que a desliga na troca da senha, ou no fim do prazo se o servidor sumir. problem: por
// que o pedido não saiu.
func (a *api) turnOnLocalAdmin(r *http.Request, s panel.Session, l store.LocalAdminPassword, reason string) (problem string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	const failed = "a senha vale, mas o pedido de ligar a conta não saiu: tente exibir de novo"
	fail := func(what string, err error) string {
		a.logger.Error("administrador local: "+what, "machine_id", l.MachineID, "guarda", l.ID, "error", err, "request_id", RequestID(r.Context()))
		return failed
	}
	now := a.now()
	left := localAdminAfterScreen
	if l.RotateAt != nil {
		left = min(left, l.RotateAt.Sub(now))
	}
	if left < localAdminOnLeast { // a troca já vem
		return ""
	}
	if l.OnJobID != 0 {
		j, found, err := a.store.JobForMachine(ctx, l.MachineID, l.OnJobID)
		if err != nil {
			return fail("ler o pedido de ligar a conta", err)
		}
		if found && (!jobs.Final(j.State) || j.State == jobs.StateDone) {
			return "" // já pedido com esta senha
		}
	}
	raw, err := json.Marshal(jobs.LocalAdminOnParams{Guard: l.ID, Seconds: int(left / time.Second)})
	if err != nil {
		return fail("montar o pedido de ligar a conta", err)
	}
	if err := a.store.RecordAudit(ctx, store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: "admin_local.ligar", Target: l.MachineID,
		Detail: fmt.Sprintf("se estiver desligada, por até %d minutos; guarda #%d; motivo: %s", int((left+time.Minute-1)/time.Minute), l.ID, reason), Remote: remoteIP(r), RequestID: RequestID(ctx)}); err != nil {
		return fail("a conta não foi ligada: a auditoria não gravou", err)
	}
	rec, err := jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: l.MachineID, Type: jobs.TypeLocalAdminOn, TTL: jobs.MinTTL, By: s.Username, Params: raw}, now)
	if err != nil {
		return fail("pedir para ligar a conta", err)
	}
	if err := a.store.AttachLocalAdminOn(ctx, l.ID, rec.ID); err != nil {
		_, _ = a.store.CancelJob(context.WithoutCancel(ctx), rec.ID, s.Username)
		return fail("anotar o pedido de ligar a conta", err)
	}
	return ""
}

// dropLocalAdminOn: a senha vai ser trocada; o pedido de ligar a conta que ainda não saiu não serve mais. Se já saiu, o computador o recusa,
// porque é da senha de antes.
func (a *api) dropLocalAdminOn(ctx context.Context, id, by string) {
	list, err := a.store.LocalAdminPasswords(ctx, id)
	for _, l := range list {
		if l.OnJobID == 0 || l.State != store.BIOSActive && l.State != store.BIOSUncertain {
			continue
		}
		j, found, jerr := a.store.JobForMachine(ctx, id, l.OnJobID)
		if jerr == nil && found && j.State == jobs.StatePending {
			_, jerr = a.store.CancelJob(ctx, j.ID, by)
		}
		err = errors.Join(err, jerr)
	}
	if err != nil {
		a.logger.Warn("administrador local: o pedido de ligar a conta não foi cancelado; o computador o recusa", "machine_id", id, "error", err)
	}
}

// needsToday: a conta abre o disco deste Mac, e a senha de hoje está na guarda, à espera de alguém escolher para quais ela vai.
func (a *api) needsToday(ctx context.Context, id, account string) (bool, error) {
	if _, ok, err := a.store.MacSupportPassword(ctx, account); err != nil || !ok {
		return false, err
	}
	h, ok, err := a.store.HostState(ctx, id)
	return ok && h.State != nil && h.State.Mac != nil && slices.Contains(h.State.Mac.Owners, account), err
}

// oldLocalAdmin: as senhas que podem estar valendo na conta de suporte de um Mac, fechadas para ele: a que alguém digitou agora
// (today), as da guarda e, com shared, a que a TI guardou como a de hoje em todos. O macOS só troca a senha
// de uma conta que abre o disco com a de antes.
func (a *api) oldLocalAdmin(ctx context.Context, id, account, today string, shared bool, box []byte) (old []string, err error) {
	list, err := a.store.LocalAdminPasswords(ctx, id)
	if err != nil {
		return nil, err
	}
	plain := []string{today}
	for _, l := range list {
		if l.Account != account || l.State != store.BIOSActive && l.State != store.BIOSUncertain || l.EscrowKeyID != a.escrow.id {
			continue
		}
		pw, err := a.openLocalAdmin(ctx, id, l.Escrow)
		if err != nil {
			a.logger.Error("senha do administrador local: o envelope não abre", "machine_id", id, "guarda", l.ID, "error", err)
			continue
		}
		plain = append(plain, pw)
	}
	if shared {
		common, err := a.macSupportToday(ctx, account)
		if err != nil {
			return nil, err
		}
		plain = append(plain, common)
	}
	for i, pw := range plain {
		if pw == "" || slices.Contains(plain[:i], pw) || len(old) >= jobs.MaxOldPasswords {
			continue
		}
		sealed, err := machinebox.Seal(box, adminpw.PurposeMachine, []byte(pw))
		if err != nil {
			return nil, err
		}
		old = append(old, base64.StdEncoding.EncodeToString(sealed))
	}
	return old, nil
}

func (a *api) openLocalAdmin(ctx context.Context, id string, sealed []byte) (string, error) {
	return openLocalAdmin(ctx, a.store, a.escrow.priv, id, sealed)
}

// openLocalAdmin abre a senha guardada. O envelope diz de que computador é, para ninguém trocar um pelo outro no banco; depois
// de uma mescla (o agente reinstalado vira outro registro), vale também o dos registros incorporados a este.
func openLocalAdmin(ctx context.Context, st Store, escrow []byte, id string, sealed []byte) (string, error) {
	pw, err := adminpw.Open(escrow, id, sealed)
	if !errors.Is(err, adminpw.ErrOtherMachine) {
		return pw, err
	}
	members, merr := st.MachineMergeMembers(ctx, id)
	if merr != nil {
		return "", errors.Join(err, merr)
	}
	for _, m := range members {
		if pw, merr := adminpw.Open(escrow, m.SourceID, sealed); merr == nil {
			return pw, nil
		}
	}
	return "", err
}

// supportKept: o envelope da senha que vale na conta de suporte deste Mac. nil: ela não está na guarda, ou foi fechada para uma
// chave que não é a keyID.
func supportKept(ctx context.Context, st Store, keyID, account, id string) ([]byte, error) {
	list, err := st.LocalAdminPasswords(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		if l.State == store.BIOSActive && l.Account == account && l.EscrowKeyID == keyID {
			return l.Escrow, nil
		}
	}
	return nil, nil
}

// localAdminOutcome: o que o job diz da senha. done falso: ainda não terminou.
func localAdminOutcome(j store.JobRow) (state, result string, done bool) {
	switch {
	case !jobs.Final(j.State):
		return "", "", false
	case j.State == jobs.StateDone:
		return store.BIOSActive, j.Detail, true
	case (j.State == jobs.StateExpired || j.State == jobs.StateCanceled) && j.DeliveredAt != nil:
		return store.BIOSUncertain, "o computador recebeu a senha e não respondeu: pode ser esta, ou a anterior", true
	case j.State == jobs.StateExpired || j.State == jobs.StateCanceled:
		return store.BIOSFailed, "o computador não apareceu no prazo: a senha não mudou", true
	}
	return store.BIOSFailed, j.Detail, true
}

// settleLocalAdmin fecha a troca terminada do computador: quando o resultado chega, ao abrir o quadro e
// antes de outra.
func (a *api) settleLocalAdmin(ctx context.Context, id string) error {
	list, err := a.store.LocalAdminPasswords(ctx, id)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(l store.LocalAdminPassword) bool { return l.State == store.BIOSPending })
	if i < 0 {
		return nil
	}
	l := list[i]
	if l.JobID == 0 {
		if a.now().Sub(l.CreatedAt) < localAdminEvery {
			return nil // outro pedido está no meio
		}
		_, err := a.store.SettleLocalAdmin(ctx, l.ID, 0, store.BIOSFailed, "o servidor parou antes de mandar a senha: ela não mudou", a.now())
		return err
	}
	if _, err := a.store.ExpireJobs(ctx, a.now()); err != nil {
		return err
	}
	j, found, err := a.store.JobForMachine(ctx, id, l.JobID)
	if err != nil {
		return err
	}
	state, result, done := store.BIOSUncertain, "o job sumiu do histórico: pode ser esta, ou a anterior", true
	if found {
		state, result, done = localAdminOutcome(j)
	}
	if !done {
		return nil
	}
	changed, err := a.store.SettleLocalAdmin(ctx, l.ID, l.JobID, state, result, a.now())
	if changed {
		a.logger.Info("senha do administrador local: troca fechada", "machine_id", id, "guarda", l.ID, "job_id", l.JobID, "estado", state)
	}
	return err
}

// localAdminLoop troca as senhas vencidas, e as reveladas na hora marcada.
func (a *api) localAdminLoop(ctx context.Context) {
	due, revealed := time.NewTicker(localAdminEvery), time.NewTicker(localAdminRevealedEvery)
	defer due.Stop()
	defer revealed.Stop()
	for {
		pass := a.localAdminPass
		select {
		case <-ctx.Done():
			return
		case <-due.C:
		case <-revealed.C:
			pass = a.localAdminRevealedPass
		}
		if n, err := pass(ctx); err != nil && ctx.Err() == nil {
			a.logger.Warn("senha do administrador local: a passada falhou; tento de novo na próxima", "error", err, "trocas", n)
		} else if n > 0 {
			a.logger.Info("senha do administrador local: trocas pedidas", "trocas", n)
		}
	}
}

// localAdminRevealedPass troca as reveladas cuja hora chegou. n: as trocas pedidas.
func (a *api) localAdminRevealedPass(ctx context.Context) (n int, err error) {
	if a.localAdminReady() != "" {
		return 0, nil
	}
	now := a.now()
	ids, err := a.store.LocalAdminRevealedDue(ctx, now, now.Add(-localAdminSeen))
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, id := range ids {
		if n >= localAdminBatch || len(errs) > 5 || ctx.Err() != nil {
			break
		}
		kept, err := a.keptLocalAdmin(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
			continue
		}
		if kept.why != "" || kept.waiting || !localAdminRevealedDue(kept.valid, kept.last, now) {
			continue
		}
		_, refusal, err := a.rotateLocalAdmin(ctx, id, localAdminAuto, "", false)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
			continue
		}
		if refusal == "" {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// localAdminRevealedDue: chegou a hora de trocar a revelada. Depois de uma tentativa que falhou, a espera cresce com o atraso: 5
// minutos no começo, um dia no fim.
func localAdminRevealedDue(valid, last store.LocalAdminPassword, now time.Time) bool {
	if valid.RotateAt == nil || now.Before(*valid.RotateAt) {
		return false
	}
	wait := min(max(last.UpdatedAt.Sub(*valid.RotateAt), 5*time.Minute), localAdminRetry)
	return last.ID == valid.ID || now.Sub(last.UpdatedAt) >= wait
}

// keptAdmin: a senha que um computador tem na guarda, na conta de que o patchd cuida hoje.
type keptAdmin struct {
	why         string                   // por que o patchd não cuida da senha dele
	account     string                   // a conta de suporte; "" é a de fábrica do Windows
	waiting     bool                     // há uma troca em andamento
	turnsOn     bool                     // o computador sabe ligar a conta de fábrica durante um atendimento
	valid, last store.LocalAdminPassword // a que vale (ou a não confirmada, se nenhuma vale), e a mais nova. ID 0: nenhuma
}

func (a *api) keptLocalAdmin(ctx context.Context, id string) (k keptAdmin, err error) {
	if k.why = a.localAdminReady(); k.why != "" {
		return k, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return k, err
	}
	if !slices.Contains(caps, protocol.CapabilityLocalAdmin) {
		system, ok := supportOf(caps)
		if !ok {
			k.why = localAdminCannot
			return k, nil
		}
		if k.account = a.supportAccount(system); k.account == "" {
			k.why = system.missing
			return k, nil
		}
	}
	k.turnsOn = slices.Contains(caps, protocol.CapabilityLocalAdmin) && slices.Contains(caps, protocol.CapabilityLocalAdminOn)
	if err := a.settleLocalAdmin(ctx, id); err != nil {
		return k, err
	}
	list, err := a.store.LocalAdminPasswords(ctx, id) // da mais nova para a mais antiga
	if err != nil {
		return k, err
	}
	for i, l := range list {
		if i == 0 {
			k.last = l
		}
		k.waiting = k.waiting || l.State == store.BIOSPending
		if l.Account != k.account {
			continue
		}
		if l.State == store.BIOSActive || l.State == store.BIOSUncertain && k.valid.ID == 0 {
			k.valid = l
		}
	}
	return k, nil
}

// localAdminPass é uma passada. n: as trocas pedidas.
func (a *api) localAdminPass(ctx context.Context) (n int, err error) {
	if a.localAdminReady() != "" {
		return 0, nil
	}
	latest, err := a.store.LocalAdminLatest(ctx)
	if err != nil {
		return 0, err
	}
	days := a.localAdminDays()
	if days == 0 && len(latest) == 0 {
		return 0, nil
	}
	ids, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityLocalAdmin)
	if err != nil {
		return 0, err
	}
	account := map[string]string{} // a conta de suporte de cada computador que não é Windows
	for _, s := range supports {
		name := a.supportAccount(s)
		if name == "" {
			continue
		}
		more, err := a.store.MachinesWithCapability(ctx, s.capability)
		if err != nil {
			return 0, err
		}
		for _, id := range more {
			account[id] = name
		}
		ids = append(ids, more...)
	}
	machines, err := a.store.Machines(ctx)
	if err != nil {
		return 0, err
	}
	now := a.now()
	seen := make(map[string]time.Time, len(machines))
	for _, m := range machines {
		seen[m.ID] = m.LastSeenAt
	}
	active, last := map[string]store.LocalAdminPassword{}, map[string]store.LocalAdminPassword{}
	for _, l := range latest { // em ordem: a última escrita é a mais nova
		if l.State == store.BIOSActive {
			active[l.MachineID] = l
		}
		last[l.MachineID] = l
	}
	var errs []error
	for _, id := range ids {
		if n >= localAdminBatch || ctx.Err() != nil {
			break
		}
		l, any := last[id]
		if any && l.State == store.BIOSPending {
			errs = append(errs, a.settleLocalAdmin(ctx, id))
			continue
		}
		vale := active[id]
		if vale.Account != "" && vale.Account != account[id] { // a TI trocou a conta de suporte: a nova ainda não existe neste computador
			vale = store.LocalAdminPassword{}
		}
		if !localAdminDue(vale, l, days, now) || now.Sub(seen[id]) > localAdminSeen {
			continue
		}
		_, refusal, err := a.rotateLocalAdmin(ctx, id, localAdminAuto, "", false)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", short(id), err))
			if len(errs) > 5 {
				break // o banco está mal: a próxima passada continua
			}
			continue
		}
		if refusal == "" {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// localAdminDue: está na hora de trocar pela idade, ou porque não se sabe qual vale (a revelada é da localAdminRevealedPass). active e last
// vazios: nunca houve.
func localAdminDue(active, last store.LocalAdminPassword, days int, now time.Time) bool {
	if last.ID != 0 && last.ID != active.ID && now.Sub(last.UpdatedAt) < localAdminRetry {
		return false // a última falhou, ou ficou incerta, há pouco
	}
	if last.State == store.BIOSUncertain { // alguém pode ter ficado sem saber qual vale
		return true
	}
	return days > 0 && (active.ID == 0 || now.Sub(active.UpdatedAt) >= time.Duration(days)*24*time.Hour)
}

// --- No painel ---------------------------------------------------------------------------

type localAdminRow struct {
	ID                          int64
	State, Class, When, Reveals string
	Result                      string
	CanReveal                   bool
}

type localAdminView struct {
	ID       string
	Admin    bool
	Can      bool
	Chosen   bool   // a conta é a de suporte que a TI escolheu
	Here     string // "neste Mac"
	TakeOver bool   // ainda sem a senha na guarda, e o agente assume a conta com a de hoje
	Size     int    // o tamanho dela
	Problem  string // por que o servidor não troca
	Account  string // o nome da conta de fábrica, da segurança do computador
	Off      bool
	Rows     []localAdminRow
	Waiting  bool
	Support  supportNote
	Quick    bool // o prazo curto vem escolhido: o Mac não tem a Tela remota
	Days     int
	Error    string
	Min, Max int
}

var localAdminStates = map[string]struct{ label, class string }{
	store.BIOSPending:   {"trocando", "atencao"},
	store.BIOSActive:    {"vale agora", "ok"},
	store.BIOSUncertain: {"não confirmada", "grave"},
	store.BIOSFailed:    {"não foi posta", ""},
	store.BIOSReplaced:  {"anterior", ""},
}

// localAdminView monta o quadro da aba Segurança. waiting: há uma troca recente em andamento.
func (a *api) localAdminView(ctx context.Context, id string, admin bool) (v localAdminView, waiting bool, err error) {
	v = localAdminView{ID: id, Admin: admin, Problem: a.localAdminReady(), Days: a.localAdminDays(), Min: minRevealReason, Max: maxRevealReason}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return v, false, err
	}
	v.Can = slices.Contains(caps, protocol.CapabilityLocalAdmin)
	system, chosen := supportOf(caps)
	if chosen {
		v.Can, v.Chosen, v.Here, v.Account = true, true, system.here, a.supportAccount(system)
		if v.Problem == "" && v.Account == "" {
			v.Problem = system.missing
		}
	}
	if err := a.settleLocalAdmin(ctx, id); err != nil {
		return v, false, err
	}
	list, err := a.store.LocalAdminPasswords(ctx, id)
	if err != nil {
		return v, false, err
	}
	if p, ok, err := a.store.Posture(ctx, id); err != nil {
		return v, false, err
	} else if ok && !v.Chosen {
		for _, m := range p.Data.Admins {
			if m.Builtin && !m.Group {
				v.Account, v.Off = m.Name, m.Disabled
			}
		}
	}
	if v.Account != "" && system.os == "linux" {
		if v.Support, err = a.supportNoteOf(ctx, id, v.Account, caps); err != nil {
			return v, false, err
		}
	}
	v.Size, v.Quick = adminpw.MaxOld, slices.Contains(caps, protocol.CapabilityLocalAdminMac)
	v.TakeOver = slices.Contains(caps, protocol.CapabilityMacTakeOver) && !slices.ContainsFunc(list, func(l store.LocalAdminPassword) bool { return l.State == store.BIOSActive && l.Account == v.Account })
	for _, l := range list {
		if l.State == store.BIOSFailed && len(v.Rows) >= 3 || len(v.Rows) >= 8 {
			continue
		}
		st := localAdminStates[l.State]
		row := localAdminRow{ID: l.ID, State: st.label, Class: st.class, When: a.stamp(l.UpdatedAt), Result: l.Result, Reveals: "nunca revelada"}
		if l.Account != v.Account && l.Account != "" {
			row.State += ", na conta " + l.Account
		}
		if v.Support.Doubt && l.State == store.BIOSActive && l.Account == v.Account {
			row.State, row.Class = "pode não valer", "grave"
		}
		if l.LastRevealedAt != nil {
			row.Reveals = fmt.Sprintf("revelada %d vez(es), a última por %s em %s", l.Reveals, l.LastRevealedBy, a.stamp(*l.LastRevealedAt))
			if l.State == store.BIOSActive && l.RotateAt != nil {
				row.Reveals += "; será trocada a partir de " + a.stamp(*l.RotateAt)
			}
		}
		// A que falhou nunca valeu. A pendente, enquanto o computador não responde, pode já valer.
		row.CanReveal = admin && a.escrow != nil && l.EscrowKeyID == a.escrow.id && l.State != store.BIOSFailed
		if l.State == store.BIOSPending {
			v.Waiting = true
			waiting = a.now().Sub(l.CreatedAt) < diagnosisRefreshFor
		}
		v.Rows = append(v.Rows, row)
	}
	return v, waiting, nil
}

func localAdminBack(id, why string) string {
	q := "?aba=seguranca"
	if why != "" {
		q += "&" + url.Values{"admin-local-erro": {why}}.Encode()
	}
	return machinePath(id) + q + "#admin-local"
}

// localAdminRotateAction: POST /painel/maquinas/{id}/admin-local/trocar.
func (a *api) localAdminRotateAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	today := r.PostFormValue("senha")
	if today != "" && adminpw.CheckOld(today) != nil {
		http.Redirect(w, r, localAdminBack(id, adminpw.ErrOld.Error()), http.StatusSeeOther)
		return
	}
	job, refusal, err := a.rotateLocalAdmin(r.Context(), id, s.Username, today, true)
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.internalError(w, r, "trocar a senha do administrador local", err)
		return
	}
	if refusal == "" {
		detail := fmt.Sprintf("job %d", job)
		if today != "" {
			detail += ", com a senha de hoje digitada"
		}
		a.audit(r, s, "admin_local.trocar", id, detail)
	}
	http.Redirect(w, r, localAdminBack(id, refusal), http.StatusSeeOther)
}

type localAdminRevealView struct {
	pageBase
	MachineID, Name, Account, Password, State string
	Rotate                                    string // quando ela será trocada
	Chosen, Root, Linux                       bool
}

// localAdminRevealAction: POST /painel/maquinas/{id}/admin-local/{guarda}/revelar (motivo). Sem o registro na
// auditoria, a senha não aparece.
func (a *api) localAdminRevealAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	gid, err := strconv.ParseInt(r.PathValue("guarda"), 10, 64)
	if !machineIDPattern.MatchString(id) || err != nil || gid < 1 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	back := func(why string) { http.Redirect(w, r, localAdminBack(id, why), http.StatusSeeOther) }
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	if n := utf8.RuneCountInString(reason); n < minRevealReason || n > maxRevealReason || weakReason(reason, 1) {
		back(fmt.Sprintf("informe o motivo, de %d a %d caracteres (o número do chamado, o que vai fazer)", minRevealReason, maxRevealReason))
		return
	}
	var after time.Duration
	switch r.PostFormValue("prazo") {
	case "5m":
		after = localAdminAfterScreen
	case "8h", "": // a página aberta antes de haver a escolha
		after = localAdminAfterReveal
	default:
		back("escolha quando trocar a senha")
		return
	}
	list, err := a.store.LocalAdminPasswords(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler a guarda do administrador local", err)
		return
	}
	i := slices.IndexFunc(list, func(l store.LocalAdminPassword) bool { return l.ID == gid })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	l := list[i]
	pw, refusal, err := a.revealLocalAdmin(r, s, l, fmt.Sprintf("%s (troca em %s)", reason, spanText(after)), after)
	if err != nil {
		a.internalError(w, r, "revelar a senha do administrador local", err)
		return
	}
	if refusal != "" {
		back(refusal)
		return
	}
	at := a.now().Add(after)
	if l.RotateAt != nil && l.RotateAt.Before(at) { // já tinha sido vista: vale a hora mais cedo
		at = *l.RotateAt
	}
	ctx := r.Context()
	v := localAdminRevealView{pageBase: a.baseFor(r.Context(), s, "Senha do administrador local", "inventario"), MachineID: id, Name: short(id), Password: pw,
		State: localAdminStates[l.State].label, Rotate: a.stamp(at)}
	if inv, ok, err := a.store.LatestInventory(ctx, id); err == nil && ok {
		v.Name, v.Linux = cmp.Or(inv.OS.Hostname, v.Name), inv.OS.Family == "linux"
	}
	v.Account, _ = a.localAdminAccount(ctx, l)
	v.Chosen, v.Root = l.Account != "", l.Account == "root"
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, r, http.StatusOK, "admin-local-revelada", v)
}

// localAdminAccount: o nome da conta da senha guardada. off: ela está desligada no computador, e a senha não entra.
func (a *api) localAdminAccount(ctx context.Context, l store.LocalAdminPassword) (name string, off bool) {
	if l.Account != "" {
		return l.Account, false
	}
	if p, ok, err := a.store.Posture(ctx, l.MachineID); err == nil && ok {
		for _, m := range p.Data.Admins {
			if m.Builtin && !m.Group {
				return m.Name, m.Disabled
			}
		}
	}
	return "Administrador", false
}

// revealLocalAdmin abre a senha guardada para uma pessoa, e marca a troca para daqui a after. A auditoria vem antes: sem o registro de quem
// pediu, a senha não sai daqui. refusal: por que nada foi revelado.
func (a *api) revealLocalAdmin(r *http.Request, s panel.Session, l store.LocalAdminPassword, reason string, after time.Duration) (pw, refusal string, err error) {
	if a.escrow == nil || l.EscrowKeyID != a.escrow.id {
		return "", "esta senha foi guardada com uma chave que o servidor não tem", nil
	}
	if pw, err = a.openLocalAdmin(r.Context(), l.MachineID, l.Escrow); err != nil {
		a.logger.Error("senha do administrador local: o envelope não abre", "machine_id", l.MachineID, "guarda", l.ID, "error", err, "request_id", RequestID(r.Context()))
		return "", "o envelope desta senha não abre: ele foi alterado ou trocado no banco. Nada foi revelado; veja o log do servidor", nil
	}
	now := a.now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: "admin_local.revelar", Target: l.MachineID,
		Detail: fmt.Sprintf("guarda #%d (%s); motivo: %s", l.ID, l.State, reason), Remote: remoteIP(r), RequestID: RequestID(ctx)}); err != nil {
		a.logger.Error("senha do administrador local não revelada: a auditoria não gravou", "machine_id", l.MachineID, "guarda", l.ID, "error", err)
		return "", "a senha não foi revelada porque a auditoria não gravou o pedido; tente de novo", nil
	}
	// A revelação marca a hora de trocar: sem gravá-la, a senha vista valeria para sempre.
	if err := a.store.MarkLocalAdminRevealed(ctx, l.ID, s.Username, now, now.Add(after)); err != nil {
		return "", "", err
	}
	a.logger.Warn("senha do administrador local revelada", "machine_id", l.MachineID, "guarda", l.ID, "username", s.Username, "remote", remoteIP(r), "request_id", RequestID(ctx))
	return pw, "", nil
}

func init() {
	template.Must(pages.New("admin-local").Parse(`{{define "admin-local"}}{{if or .Can .Rows .Error}}<div class="card" id="admin-local"><div class="card-cab"><h2>Senha do administrador local</h2><span class="muted">{{if .Account}}{{.Account}}{{if .Off}} (conta desligada){{end}} · {{end}}{{if .Days}}trocada a cada {{.Days}} dias{{else}}trocada só a pedido{{end}}</span></div>
{{if .Error}}<p class="aviso erro" role="alert">Nada foi feito: {{.Error}}.</p>{{end}}
{{if .Problem}}<p class="muted">Ainda não dá para trocar por aqui: {{.Problem}}.</p>
{{else}}<p class="muted">Uma senha sorteada só para este computador: quem descobrir a de um não entra nos outros. Fica guardada cifrada; depois de revelada, é trocada no prazo que você escolher (em 5 minutos, se foi vista na Tela remota).</p>{{end}}
{{template "conta-de-suporte-mexida" .Support}}
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Situação</th><th>Desde</th><th>Revelada</th><th></th></tr></thead><tbody>{{range .Rows}}<tr><td><span class="nivel-pill {{.Class}}">{{.State}}</span>{{if .Result}}<br><small class="muted">{{.Result}}</small>{{end}}</td><td class="nowrap">{{.When}}</td><td class="col-texto">{{.Reveals}}</td><td>{{if .CanReveal}}<form class="acao" method="post" action="/painel/maquinas/{{$.ID}}/admin-local/{{.ID}}/revelar"><input name="motivo" required minlength="{{$.Min}}" maxlength="{{$.Max}}" placeholder="Motivo (chamado, o que vai fazer)" aria-label="motivo para revelar a senha"><select name="prazo" aria-label="quando trocar a senha"><option value="5m"{{if $.Quick}} selected{{end}}>trocar em 5 minutos</option><option value="8h"{{if not $.Quick}} selected{{end}}>trocar em 8 horas</option></select><button class="sec" type="submit">Revelar</button></form>{{end}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{if or .Support.Watched .Support.History}}<p class="muted">{{if .Support.Watched}}🛡️ O agente confere se alguém mexe nesta conta: a senha, o bloqueio e o sudo.{{end}} {{.Support.History}}</p>{{end}}
{{if and .Admin .Can (not .Problem) (not .Waiting)}}<form class="acao" method="post" action="/painel/maquinas/{{.ID}}/admin-local/trocar">{{if .TakeOver}}<input type="password" name="senha" maxlength="{{.Size}}" autocomplete="off" placeholder="Senha de hoje, se a conta já existe e abre o disco" aria-label="senha de hoje da conta de suporte">{{end}}<button class="{{if .Rows}}sec{{else}}perigo{{end}}" type="submit">{{if .Rows}}Trocar agora{{else if .Chosen}}Cuidar da conta {{.Account}} {{.Here}}{{else}}Trocar a senha deste computador{{end}}</button>{{if .Rows}}{{else if .Chosen}} <span class="muted">Se a conta não existe, é criada como administradora. Se existe, a senha de hoje deixa de valer.</span>{{else}} <span class="muted">A senha de hoje deixa de valer: confira antes se algum serviço ou tarefa a usa.</span>{{end}}</form>{{end}}</div>{{end}}{{end}}`))

	template.Must(pages.New("admin-local-revelada").Parse(`{{template "topo" .}}
<h1>Senha do administrador local</h1>
<div class="card"><dl class="dados"><dt>Computador</dt><dd>{{.Name}}</dd><dt>Conta</dt><dd><code>{{.Account}}</code>{{if not .Chosen}} <span class="muted">(no login, <code>.\</code> antes do nome)</span>{{end}}</dd><dt>Situação</dt><dd>{{.State}}</dd></dl>
<pre class="comando">{{.Password}}</pre>
<p class="muted">Os hífens fazem parte da senha. Não há zero, um, O, I nem L: se parecer um deles, é outra letra.</p>
{{if and .Linux .Chosen}}<p class="muted">Na sessão da pessoa, sem fechar nada dela: no terminal, <code>su - {{.Account}}</code>{{if not .Root}} e depois <code>sudo</code>. Na janela que pede um administrador, escolha esta conta{{end}}.</p>{{end}}
<p>A revelação ficou na auditoria, com o motivo. Esta senha será trocada em <b>{{.Rotate}}</b>; se o computador estiver desligado, quando ele voltar.</p>
<p><a class="btn" href="/painel/maquinas/{{.MachineID}}?aba=seguranca#admin-local">Voltar</a></p></div>
{{template "fim" .}}`))
}
