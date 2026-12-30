package api

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/window"
	"github.com/tasantiago/patchd/internal/wuerr"
)

// Jobs no painel (Aula 8.2): a lista de jobs, os jobs de cada máquina e, para o perfil
// admin, "Buscar atualizações agora" (um job rescan) e cancelar um job ainda pendente.
// Criar exige a chave de jobs no processo do servidor (WithJobKey); sem ela, o painel só
// mostra, e os jobs são criados pela linha de comando.

const (
	panelRescanTTL   = 3 * time.Hour // uma busca pedida agora não faz sentido amanhã
	machineJobsShown = 10
	fleetJobsShown   = 50
	openJobsScan     = 50 // quantos jobs recentes da máquina são olhados atrás de um em aberto
)

// WithJobKey liga a criação de jobs pelo painel, com a chave privada de jobs.
func WithJobKey(key ed25519.PrivateKey) Option {
	return func(a *api) {
		if len(key) == ed25519.PrivateKeySize {
			a.jobKey = key
		}
	}
}

func stateLabel(s string) string {
	switch s {
	case jobs.StateDone:
		return "concluído"
	case jobs.StateRejected:
		return "recusado"
	}
	return s // adiado e dispensado (Aula 14.9) se leem como estão
}

func typeLabel(t string) string {
	switch t {
	case jobs.TypeRescan:
		return "buscar atualizações"
	case jobs.TypeUpdate:
		return "atualizar pacotes"
	case jobs.TypeServerURL:
		return "passar para HTTPS"
	case jobs.TypeReboot:
		return "reiniciar"
	case jobs.TypeThirdParty:
		return "instalar programa de terceiros"
	case jobs.TypeWinUpdate:
		return "instalar atualizações do Windows"
	case jobs.TypeMacUpdate:
		return "atualizar o macOS"
	case jobs.TypeBIOSPassword:
		return "gravar a senha da BIOS"
	case jobs.TypeBIOSSettings:
		return "alterar configurações da BIOS"
	case jobs.TypeBIOSBoot:
		return "mudar a ordem de inicialização"
	case jobs.TypeWakeOnLAN:
		return "ligar outra máquina pela rede"
	case jobs.TypeCommand:
		return "comando do terminal"
	case jobs.TypeShutdown:
		return "desligar (ligada pelo patchd)"
	case jobs.TypeCleanup:
		return "limpar temporários"
	case jobs.TypeUninstall:
		return "remover programa"
	case jobs.TypeInstall:
		return "instalar programa"
	case jobs.TypeDiagnose:
		return "diagnóstico da máquina"
	case jobs.TypeMessage:
		return "recado na tela"
	case jobs.TypeQuickFix:
		return "correção rápida"
	case jobs.TypeLocalAdmin:
		return "trocar a senha do administrador local"
	case jobs.TypeLocalAdminOn:
		return "ligar a conta do administrador local para o atendimento"
	case jobs.TypeFileVault:
		return "FileVault: ligar, ou cuidar da chave"
	case jobs.TypeTempAdmin:
		return "administrador por tempo limitado"
	case jobs.TypeIsolate:
		return "isolar da rede, ou devolver"
	case "acesso_remoto": // o tipo do RustDesk, que saiu do patchd: só os jobs antigos do histórico
		return "acesso remoto sem aprovação (senha temporária do RustDesk, removido)"
	case jobs.TypeScreen:
		return "tela remota (com aceite na máquina)"
	case jobs.TypeNeighbors:
		return "varrer a rede da máquina (vizinhos)"
	case campaign.TypeOSAll: // tipos de campanha, não de job
		return "todas as atualizações do sistema"
	case campaign.TypeThirdPartyAll:
		return "todos os programas de terceiros aprovados"
	}
	return t
}

type jobRowView struct {
	ID                                               int64
	MachineID, Short, Name, Type, State, StateLabel  string
	Window, Created, By, Delivered, Finished, Detail string
	CanCancel                                        bool
}

// jobDetail é o detalhe do job como a pessoa lê: a resposta de uma pergunta vem do agente em JSON, e
// aqui vira "valor · observação" (a lista de achados fica na página da pergunta). As perguntas ao
// parque são só do administrador (valor de registro, contas, arquivos): para os outros perfis, a
// resposta também não sai por aqui.
func jobDetail(typ, detail string, admin bool) string {
	if typ != jobs.TypeQuery {
		return wuerr.Annotate(detail)
	}
	if detail != "" && !admin {
		return "a resposta fica em Perguntas ao parque, só para o administrador"
	}
	ans := jobs.ParseAnswer(detail)
	if ans.Extra == "" {
		return ans.Value
	}
	return ans.Value + " · " + ans.Extra
}

func (a *api) jobRows(list []store.JobRow, names map[string]string, admin bool) []jobRowView {
	now := a.now()
	at := func(t *time.Time) string {
		if t == nil {
			return "—"
		}
		return ago(now.Sub(*t))
	}
	rows := make([]jobRowView, 0, len(list))
	for _, j := range list {
		created := j.CreatedAt
		name := "—"
		if n, ok := names[j.MachineID]; ok {
			name = n
		}
		rows = append(rows, jobRowView{ID: j.ID, MachineID: j.MachineID, Short: short(j.MachineID), Name: name,
			Type: typeLabel(j.Type), State: j.State, StateLabel: stateLabel(j.State), Window: windowStart(j.NotBefore, now),
			Created: at(&created), By: j.CreatedBy,
			Delivered: at(j.DeliveredAt), Finished: at(j.FinishedAt), Detail: dash(jobDetail(j.Type, j.Detail, admin)),
			CanCancel: admin && j.State == jobs.StatePending})
	}
	return rows
}

// untilText escreve quanto falta: "40 min", "2 h 59 min", "3 dias".
func untilText(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d dias", int(d.Hours()/24))
}

// windowStart diz quando a janela do job abre (ou abriu).
func windowStart(t *time.Time, now time.Time) string {
	switch {
	case t == nil:
		return "—"
	case t.After(now):
		return "abre em " + untilText(t.Sub(now))
	}
	return "abriu " + ago(now.Sub(*t))
}

// expireJobs fecha os jobs vencidos antes de listar, como o "job list" da linha de
// comando. Uma falha não impede a lista: ela só mostra o estado anterior.
func (a *api) expireJobs(r *http.Request) {
	if _, err := a.store.ExpireJobs(r.Context(), a.now()); err != nil {
		a.logger.Error("expirar jobs", "error", err, "request_id", RequestID(r.Context()))
	}
}

// machineJobs são os jobs mostrados no detalhe da máquina.
func (a *api) machineJobs(r *http.Request, id string, admin bool) ([]jobRowView, error) {
	a.expireJobs(r)
	list, err := a.store.Jobs(r.Context(), id, machineJobsShown)
	if err != nil {
		return nil, err
	}
	return a.jobRows(list, nil, admin), nil
}

// jobFlash traduz o resultado de uma ação (na URL do redirecionamento) numa mensagem fixa.
func jobFlash(q map[string][]string, b *pageBase, loc *time.Location) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	n, err := strconv.ParseInt(get("job"), 10, 64)
	if err != nil || n <= 0 {
		n = 0
	}
	switch {
	case tpUpdateFlash(get("erro"), n) != "":
		b.Error = tpUpdateFlash(get("erro"), n)
	case get("erro") == "job-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe uma busca pedida e ainda em aberto para esta máquina (job %d). Espere o resultado ou cancele o job.", n)
	case get("erro") == "diagnostico":
		b.Error = "O diagnóstico não foi pedido: veja o motivo abaixo."
	case get("erro") == "correcao":
		b.Error = "A correção não foi pedida: " + get("motivo") + "."
	case get("erro") == "recado":
		b.Error = "O recado não foi mandado: " + get("motivo") + "."
	case get("erro") == "instalar":
		b.Error = "A instalação não foi pedida: " + get("motivo") + "."
	case get("erro") == "remover":
		b.Error = "A remoção não foi pedida: " + get("motivo") + "."
	case get("erro") == "sem-chave":
		b.Error = "O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE); nada foi criado."
	case get("erro") == "update-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe uma atualização pedida e ainda em aberto para esta máquina (job %d). Espere o resultado ou cancele o job.", n)
	case get("erro") == "windows-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe uma instalação de atualizações do Windows pedida e ainda em aberto para esta máquina (job %d). Espere o resultado ou cancele o job.", n)
	case get("erro") == "windows-fonte":
		b.Error = "A última busca desta máquina falhou na fonte da política (WSUS ou Microsoft): o agente falharia na mesma busca. Corrija a fonte e peça uma busca nova; nada foi pedido."
	case get("erro") == "windows-nada":
		b.Error = "Nenhuma atualização do Windows aprovada aparece pendente na busca desta máquina; nada foi pedido."
	case get("erro") == "windows-muitas":
		b.Error = fmt.Sprintf("Atualizações demais para um job (até %d); veja o log do servidor. Nada foi pedido.", jobs.MaxWinUpdates)
	case get("erro") == "macos-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe uma atualização do macOS a caminho deste Mac (job %d). Espere ele aceitar, ou cancele o job.", n)
	case get("erro") == "macos-nada":
		b.Error = "Marque ao menos uma atualização aprovada que a busca deste Mac ainda mostre; nada foi pedido."
	case get("erro") == "macos-agente":
		b.Error = "O agente deste Mac ainda não cuida da atualização do macOS: atualize o agente; nada foi pedido."
	case get("erro") == "macos-prazo":
		b.Error = "Escolha em quantos dias a pessoa decide a hora; nada foi pedido."
	case get("erro") == "https-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe uma troca para HTTPS pedida e ainda em aberto para esta máquina (job %d). Espere o resultado ou cancele o job.", n)
	case get("erro") == "sem-url":
		b.Error = "O servidor está sem a URL pública (PATCHD_PUBLIC_URL); nada foi criado."
	case get("erro") == "nao-aprovado":
		b.Error = "Só item aprovado em Patch pode ser atualizado; nada foi pedido. Aprove o item (ou desmarque-o) e tente de novo."
	case get("erro") == "nada-marcado":
		b.Error = "Marque ao menos uma pendência do Linux que ainda esteja pendente."
	case get("erro") == "quando":
		b.Error = "Escolha quando: agora ou na próxima janela do prédio."
	case get("erro") == "sem-janela":
		b.Error = "Esta máquina não tem prédio identificado no patrimônio, ou o prédio dela não tem janela de manutenção ativa (Automação › Prédios e implantação); escolha \"agora\"."
	case get("erro") == "pacotes":
		b.Error = "Os pacotes das pendências marcadas não formam um pedido válido (veja o log do servidor)."
	case get("erro") == "reinicio-aberto" && n > 0:
		b.Error = fmt.Sprintf("Já existe um reinício pedido e ainda em aberto para esta máquina (job %d).", n)
	case get("erro") == "sem-reinicio":
		b.Error = "A última busca desta máquina não mostra reinício pendente (num Mac: o agente ainda não reinicia; atualize-o); nada foi pedido."
	case get("erro") == "reinicio-usuarios":
		k, _ := strconv.Atoi(get("n"))
		b.Error = fmt.Sprintf("Há %d %s na máquina agora. Para reiniciar mesmo assim, marque \"sei que há gente conectada\"; ou escolha a janela do prédio. Nada foi pedido.",
			max(k, 1), plural(max(k, 1), "sessão ativa", "sessões ativas"))
	case get("erro") == "parar-form":
		b.Error = "Escolha a tela e o aviso (2, 5, 15 ou 30 minutos). Nada foi pedido."
	case get("erro") == "parar-nao-da":
		b.Error = "Esta máquina não sabe fazer isso, ou as entradas da placa mudaram desde que a página abriu. Nada foi pedido."
	case get("erro") == "parar-ciente":
		b.Error = "Marque a confirmação: ele reinicia e pode ficar fora da rede até alguém terminar. Nada foi pedido."
	case get("parar") == "partida" && n > 0:
		b.Flash = fmt.Sprintf("Pedido (job %d): no próximo contato, o computador avisa, reinicia e inicia uma vez por onde você escolheu. Tem 20 minutos para começar.", n)
	case intoScreens[get("parar")] != "" && n > 0:
		b.Flash = fmt.Sprintf("Pedido (job %d): no próximo contato, o computador avisa, reinicia e %s. Tem 20 minutos para começar.", n, intoScreens[get("parar")])
	case get("erro") == "reinicio-form":
		b.Error = "Escolha o aviso (5, 15, 30 ou 60 minutos) e quando."
	case get("erro") == "cancelar" && n > 0:
		b.Error = fmt.Sprintf("O job %d não está mais pendente; nada mudou. Um job entregue não se cancela: o agente pode estar executando.", n)
	case get("reinicio") == "agendado" && n > 0:
		em, _ := strconv.ParseInt(get("em"), 10, 64)
		b.Flash = fmt.Sprintf("Reinício agendado (job %d): o servidor guarda o pedido e entrega no primeiro check-in a partir de %s.",
			n, time.Unix(em, 0).In(loc).Format("02/01 às 15:04"))
		switch w := get("wol"); {
		case w == "ok":
			k, _ := strconv.Atoi(get("wn"))
			b.Flash += fmt.Sprintf(" O pacote para ligar sai 10 minutos antes, por %d %s da mesma sub-rede (que precisam estar ligados nessa hora).",
				max(k, 1), plural(max(k, 1), "repetidor", "repetidores"))
		case w != "":
			b.Error = "O reinício foi agendado, mas o ligar pela rede não: " + wakeProblem(w) + " A máquina precisa estar ligada no horário."
		}
	case get("erro") == "reinicio-horario":
		b.Error = "Horário inválido: escolha um início no futuro (até 14 dias à frente) e por quanto tempo o pedido vale."
	case get("criado") != "" && n > 0:
		b.Flash = fmt.Sprintf("Job %d criado: a máquina recebe no próximo check-in (até %s; reiniciar o agente antecipa).", n, b.CheckinWait)
	case get("cancelado") != "" && n > 0:
		b.Flash = fmt.Sprintf("Job %d cancelado.", n)
	}
}

// jobTable é a tabela de jobs, na lista da frota (sem MachineID: com as colunas da
// máquina) e no detalhe de uma máquina.
type jobTable struct {
	Rows      []jobRowView
	Admin     bool
	MachineID string
}

type jobsView struct {
	pageBase
	Jobs jobTable
	N    int
}

// jobsPage lista os jobs mais recentes da frota.
func (a *api) jobsPage(w http.ResponseWriter, r *http.Request) {
	v := jobsView{pageBase: a.base(r, "Execuções", "jobs"), N: fleetJobsShown}
	jobFlash(r.URL.Query(), &v.pageBase, a.panelLocation())
	a.expireJobs(r)
	list, err := a.store.Jobs(r.Context(), "", fleetJobsShown)
	if err != nil {
		a.internalError(w, r, "listar jobs", err)
		return
	}
	machines, err := a.store.Machines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar máquinas", err)
		return
	}
	names := make(map[string]string, len(machines))
	for _, m := range machines {
		names[m.ID] = dash(m.Hostname)
	}
	v.Jobs = jobTable{Rows: a.jobRows(list, names, v.Admin), Admin: v.Admin}
	a.render(w, r, http.StatusOK, "jobs", v)
}

// openJob procura um job em aberto do tipo na máquina: um segundo clique não cria outro.
func (a *api) openJob(ctx context.Context, machineID, typ string) (int64, error) {
	list, err := a.store.Jobs(ctx, machineID, openJobsScan)
	if err != nil {
		return 0, err
	}
	for _, j := range list {
		if j.Type == typ && !jobs.Final(j.State) && j.NotAfter.After(a.now()) {
			return j.ID, nil
		}
	}
	return 0, nil
}

// rescanAction cria um job rescan para a máquina, com o usuário do painel como autor.
func (a *api) rescanAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	back := machinePath(id)
	if a.jobKey == nil {
		http.Redirect(w, r, back+"?erro=sem-chave", http.StatusSeeOther)
		return
	}
	open, err := a.openJob(r.Context(), id, jobs.TypeRescan)
	if err != nil {
		a.internalError(w, r, "procurar job em aberto", err)
		return
	}
	if open > 0 {
		http.Redirect(w, r, fmt.Sprintf("%s?erro=job-aberto&job=%d", back, open), http.StatusSeeOther)
		return
	}
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey,
		jobs.Request{MachineID: id, Type: jobs.TypeRescan, TTL: panelRescanTTL, By: s.Username}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		// Aposentada (ou inexistente): o detalhe mostra "não encontrada".
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if err != nil {
		a.internalError(w, r, "criar job", err)
		return
	}
	a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "username", s.Username,
		"request_id", RequestID(r.Context()))
	a.audit(r, s, "job.criar", id, fmt.Sprintf("job %d · %s", rec.ID, typeLabel(rec.Type)))
	http.Redirect(w, r, fmt.Sprintf("%s?criado=1&job=%d", back, rec.ID), http.StatusSeeOther)
}

// cancelJobAction cancela um job pendente. O formulário diz para onde voltar (a máquina
// ou a lista de jobs); o valor é conferido como qualquer ID de máquina.
func (a *api) cancelJobAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := "/painel/jobs"
	if m := r.PostFormValue("maquina"); m != "" && machineIDPattern.MatchString(m) {
		back = machinePath(m)
	}
	ok, err := a.store.CancelJob(r.Context(), id, s.Username)
	if err != nil {
		a.internalError(w, r, "cancelar job", err)
		return
	}
	if !ok {
		http.Redirect(w, r, fmt.Sprintf("%s?erro=cancelar&job=%d", back, id), http.StatusSeeOther)
		return
	}
	a.logger.Info("job cancelado pelo painel", "job_id", id, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "job.cancelar", fmt.Sprintf("job %d", id), "")
	http.Redirect(w, r, fmt.Sprintf("%s?cancelado=1&job=%d", back, id), http.StatusSeeOther)
}

// windowView preenche o prédio e a janela de manutenção dele no detalhe da máquina.
func (a *api) windowView(r *http.Request, id string, v *machineView) error {
	building, w, ok, err := a.machineWindow(r.Context(), id)
	if err != nil {
		return err
	}
	v.WindowBuilding = building
	if ok {
		v.Window = w.String()
		s, e := w.Next(a.now(), window.MinDuration)
		loc := w.Location
		if s.After(a.now()) {
			v.NextWindow = "a próxima abre " + s.In(loc).Format("02/01 15:04")
		} else {
			v.NextWindow = "aberta até " + e.In(loc).Format("15:04")
		}
	}
	return nil
}
