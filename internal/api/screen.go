package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tela"
)

// A Tela remota do patchd (docs/tela-remota.md): o admin vê (e, no modo controlar, comanda) a
// tela de um computador com Windows ou Linux, sempre com o aceite de quem está nele. Sem JavaScript: o vídeo
// é um MJPEG dentro de um <input type="image">; o clique na imagem chega como formulário com
// as coordenadas, e a resposta 204 deixa o navegador onde está.

// ScreenKey: o interruptor da Tela remota (Configuração › Parâmetros). Vem desligado.
const ScreenKey = "PATCHD_TELA"

const (
	minScreenReason = 10
	maxScreenReason = 200
	// screenAgentHold: quanto o envio sem quadro do agente espera por um clique.
	screenAgentHold = time.Second
	// screenRecheck: de quanto em quanto o vídeo confere se a sessão do painel ainda vale.
	screenRecheck = 30 * time.Second
	// screenRefresh: a página se recarrega enquanto espera a máquina (segundos).
	screenRefresh = 2
	// screenPerHour: os pedidos de Tela remota por admin numa hora. Cada pedido põe uma
	// pergunta na tela de alguém: sem limite, uma sessão roubada (ou um engano) encheria a tela
	// das pessoas de perguntas.
	screenPerHour = 10
)

var screenSessionPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (a *api) screenOn() bool {
	return a.screen != nil && a.params != nil && a.params.Value(ScreenKey) == "1"
}

// screenKeyLabels: os botões de tecla, na ordem da tela.
var screenKeyLabels = []struct{ Value, Label string }{
	{"enter", "Enter"}, {"tab", "Tab"}, {"esc", "Esc"}, {"backspace", "⌫ Apagar"}, {"delete", "Delete"},
	{"up", "↑"}, {"down", "↓"}, {"left", "←"}, {"right", "→"}, {"home", "Home"}, {"end", "End"},
	{"pageup", "PgUp"}, {"pagedown", "PgDn"}, {"win", "⊞ Win"}, {"f5", "F5"},
	{"ctrl+a", "Ctrl+A"}, {"ctrl+c", "Ctrl+C"}, {"ctrl+v", "Ctrl+V"}, {"ctrl+x", "Ctrl+X"}, {"ctrl+z", "Ctrl+Z"},
	{"alt+tab", "Alt+Tab"}, {"alt+f4", "Alt+F4"}, {"win+d", "Win+D"}, {"win+r", "Win+R"}, {"win+e", "Win+E"},
	{"ctrl+shift+esc", "Gerenciador de Tarefas"},
}

// linuxScreenKeys: as mesmas teclas, com os nomes e os atalhos das áreas de trabalho do Linux.
var linuxScreenKeys = func() (out []struct{ Value, Label string }) {
	only := map[string]string{"win": "Super", "win+d": "Super+D", "win+r": "", "win+e": "", "ctrl+shift+esc": ""}
	for _, k := range screenKeyLabels {
		if l, ok := only[k.Value]; ok {
			if k.Label = l; l == "" {
				continue
			}
		}
		out = append(out, k)
	}
	return append(out, struct{ Value, Label string }{"alt+f2", "Executar (Alt+F2)"}, struct{ Value, Label string }{"ctrl+alt+t", "Terminal"})
}()

// screenCard: o cartão da Tela remota na página da máquina (nil: não aparece).
type screenCard struct {
	MachineID string
	Why       string      // por que não dá para abrir ("" = dá)
	Piece     *linuxPiece // o programa que falta, no Linux
	Own       string      // a sessão aberta deste admin nesta máquina (o identificador)
	Other     string      // a sessão aberta é de outro admin (o nome)
	Error     string
	Durations []int
	Widths    []int
	MinR      int
	MaxR      int
	Talk      int64 // a conversa em que o cartão está; 0: a página do computador
	// A exceção das TVs e dos painéis (docs/excecoes.md).
	Exception *exceptionRow
	Unasked   bool   // o próximo pedido vai sem a pergunta, se a conta na tela for a mesma
	Note      string // o que impede a exceção de valer agora
	Form      exceptionForm
	Flash     string
}

// screenException preenche o que há de exceção neste computador.
func (a *api) screenException(ctx context.Context, v *screenCard, caps []string) error {
	h, _, err := a.store.HostState(ctx, v.MachineID)
	if err != nil {
		return err
	}
	v.Form = newExceptionForm(store.ExceptionScreen, v.MachineID)
	v.Form.Account = screenAccount(h.State)
	x, err := a.openException(ctx, v.MachineID, store.ExceptionScreen)
	if err != nil || x == nil {
		return err
	}
	row := a.exceptionRow(*x, "")
	v.Exception, v.Unasked = &row, row.Live && slices.Contains(caps, protocol.CapabilityScreenNoAsk)
	switch {
	case !row.Live:
		v.Note = "O prazo acabou, e a pergunta voltou. Autorize de novo se o computador continua igual."
	case !v.Unasked:
		v.Note = "O agente deste computador ainda não sabe abrir sem perguntar. Ele se atualiza sozinho; até lá, a pergunta aparece."
	case v.Form.Account != "" && !strings.EqualFold(v.Form.Account, x.Account):
		v.Note = "No último contato, quem estava na tela era " + v.Form.Account + ". Enquanto for assim, o computador pergunta."
	}
	return nil
}

// screenView monta o cartão: só para admin, com a Tela remota ligada e computador com Windows ou Linux.
func (a *api) screenView(r *http.Request, id, osName string, admin bool) (*screenCard, error) {
	linux := linuxOSName(osName)
	if !admin || !a.screenOn() || !linux && !strings.HasPrefix(osName, "Windows") {
		return nil, nil
	}
	s, _ := SessionFrom(r.Context())
	v := &screenCard{MachineID: id, Durations: jobs.ScreenDurations, Widths: jobs.ScreenWidths, MinR: minScreenReason, MaxR: maxScreenReason,
		Error: screenProblem(r.URL.Query().Get("tela-erro"))}
	if text, bad := exceptionFlash(r.URL.Query()); bad {
		v.Error = text
	} else {
		v.Flash = text
	}
	if info, ok := a.screen.ForMachine(id); ok {
		if info.Admin == s.Username {
			v.Own = info.ID
		} else {
			v.Other = info.Admin
		}
		return v, nil
	}
	caps, err := a.store.MachineCapabilities(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if err := a.screenException(r.Context(), v, caps); err != nil {
		return nil, err
	}
	switch {
	case a.jobKey == nil:
		v.Why = "o servidor está sem a chave de jobs"
	case linux:
		h, _, err := a.store.HostState(r.Context(), id)
		if err != nil {
			return nil, err
		}
		s := &protocol.LinuxState{}
		if h.State != nil && h.State.Linux != nil {
			s = h.State.Linux
		}
		v.Why, v.Piece, err = a.linuxScreenProblem(r.Context(), id, caps, s)
		return v, err
	case !slices.Contains(caps, protocol.CapabilityScreen):
		v.Why = "o agente desta máquina ainda não tem a Tela remota (atualize o agente; o instalado com -no-tela recusa)"
	}
	return v, nil
}

// linuxScreenProblem: por que não dá para ver a tela deste Linux agora; vazio se dá, ou se não se sabe.
func (a *api) linuxScreenProblem(ctx context.Context, id string, caps []string, s *protocol.LinuxState) (why string, piece *linuxPiece, err error) {
	switch able := slices.Contains(caps, protocol.CapabilityScreen); {
	case !able && !slices.Contains(caps, protocol.CapabilityLinuxInstall):
		return "o agente deste computador é anterior à Tela remota no Linux (ele se atualiza sozinho quando há versão nova publicada)", nil, nil
	case !able && s.CanTell == nil:
		return "este computador não tem área de trabalho", nil, nil
	case !able && !*s.CanTell:
		piece, err = a.linuxLack(ctx, id, caps, protocol.CapabilityScreen)
	case !able:
		return "o agente deste computador foi instalado com -no-tela, que a desliga", nil, nil
	case s.ScreenBlock == protocol.ScreenBlockReader:
		piece, err = a.linuxPiece(ctx, id, linuxReader)
	case s.ScreenBlock == protocol.ScreenBlockWayland:
		why = "a sessão de agora usa o Wayland, em que nenhum programa vê a tela dos outros, e só o GNOME a oferece. A pessoa sai da conta e, na tela de entrada, escolhe a opção com Xorg ou X11"
	}
	return why, piece, err
}

// screenProblem: a mensagem de um código de erro da URL (lista fixa).
func screenProblem(code string) string {
	switch code {
	case "":
		return ""
	case "desligada":
		return "A Tela remota está desligada (Configuração › Parâmetros)."
	case "motivo":
		return fmt.Sprintf("Informe o motivo, de %d a %d caracteres.", minScreenReason, maxScreenReason)
	case "motivo-fraco":
		return weakReasonText
	case "opcoes":
		return "Modo, duração ou largura fora das opções."
	case "agente":
		return "O agente desta máquina ainda não tem a Tela remota."
	case "sem-chave":
		return "O servidor está sem a chave de jobs: a Tela remota não abre."
	case "ocupada":
		return "A máquina já tem uma sessão da Tela remota aberta."
	case "limite":
		return fmt.Sprintf("Você já tem %d sessões da Tela remota abertas; encerre uma antes.", tela.PerAdmin)
	case "auditoria":
		return "A auditoria não gravou: a sessão não foi aberta."
	case "por-hora":
		return fmt.Sprintf("Você já fez %d pedidos da Tela remota na última hora (cada um põe uma pergunta na tela de alguém). Espere um pouco.", screenPerHour)
	case "indisponivel":
		return "A máquina não está disponível para pedidos (aposentada ou sem jobs)."
	}
	return "Não foi possível abrir a Tela remota."
}

func screenBack(id, code string) string {
	return machinePath(id) + "?" + url.Values{"tela-erro": {code}}.Encode() + "#tela-remota"
}

// screenOpenAction: POST /painel/maquinas/{id}/tela. Audita, abre a sessão e manda o job.
func (a *api) screenOpenAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	// Pedida na conversa (docs/conversa.md): a resposta volta para ela, e o motivo aparece nela antes da pergunta na tela.
	back := func(code string) string { return screenBack(id, code) }
	talk, asked, err := a.screenTalk(r, s, id)
	if err != nil {
		a.internalError(w, r, "ler a conversa", err)
		return
	}
	if asked {
		back = func(code string) string {
			return fmt.Sprintf("/painel/conversas/%d?", talk.ID) + url.Values{"tela-erro": {code}}.Encode() + "#tela-remota"
		}
	}
	if !a.screenOn() {
		http.Redirect(w, r, back("desligada"), http.StatusSeeOther)
		return
	}
	if _, ok, err := a.store.HostState(r.Context(), id); err != nil {
		a.internalError(w, r, "ler a máquina", err)
		return
	} else if !ok {
		http.NotFound(w, r)
		return
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	mode := r.PostFormValue("modo")
	minutes, _ := strconv.Atoi(r.PostFormValue("minutos"))
	width, err := strconv.Atoi(r.PostFormValue("largura"))
	switch {
	case utf8.RuneCountInString(reason) < minScreenReason || utf8.RuneCountInString(reason) > maxScreenReason || strings.ContainsFunc(reason, unicode.IsControl):
		http.Redirect(w, r, back("motivo"), http.StatusSeeOther)
		return
	case weakReason(reason, 2):
		http.Redirect(w, r, back("motivo-fraco"), http.StatusSeeOther)
		return
	case (mode != jobs.ScreenView && mode != jobs.ScreenControl) || !slices.Contains(jobs.ScreenDurations, minutes) || err != nil || !slices.Contains(jobs.ScreenWidths, width):
		http.Redirect(w, r, back("opcoes"), http.StatusSeeOther)
		return
	case a.jobKey == nil:
		http.Redirect(w, r, back("sem-chave"), http.StatusSeeOther)
		return
	}
	caps, err := a.store.MachineCapabilities(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as capacidades da máquina", err)
		return
	}
	if !slices.Contains(caps, protocol.CapabilityScreen) {
		http.Redirect(w, r, back("agente"), http.StatusSeeOther)
		return
	}
	recent, err := a.store.AuditEvents(r.Context(), store.AuditFilter{Username: s.Username, Actions: []string{"tela.abrir", "tela.abrir_sem_pergunta"},
		Since: a.now().Add(-time.Hour), Limit: screenPerHour})
	if err != nil {
		a.internalError(w, r, "conferir o limite da tela remota", err)
		return
	}
	if len(recent) >= screenPerHour {
		a.logger.Warn("tela remota: limite por hora atingido", "username", s.Username, "machine_id", id)
		http.Redirect(w, r, back("por-hora"), http.StatusSeeOther)
		return
	}
	modeLabel := "só ver"
	if mode == jobs.ScreenControl {
		modeLabel = "ver e controlar"
	}
	now := a.now()
	// A TV ou o painel, com a exceção de um administrador: o computador não pergunta, se a conta na tela for a autorizada. Quem decide é o agente, na hora.
	x, err := a.openException(r.Context(), id, store.ExceptionScreen)
	if err != nil {
		a.internalError(w, r, "ler a exceção da tela remota", err)
		return
	}
	action, how, noAsk, exception := "tela.abrir", "", "", int64(0)
	if x != nil && x.Live(now) && slices.Contains(caps, protocol.CapabilityScreenNoAsk) {
		action, noAsk, exception = "tela.abrir_sem_pergunta", x.Account, x.ID
		how = fmt.Sprintf("sem perguntar, pela exceção %d (dada por %s; só com %s na tela); ", x.ID, x.By, x.Account)
	}
	// A auditoria primeiro: sem ela gravada, a sessão não abre.
	ev := store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: action, Target: id,
		Detail: fmt.Sprintf("%s, %d min; %smotivo: %s", modeLabel, minutes, how, reason), Remote: remoteIP(r), RequestID: RequestID(r.Context())}
	actx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(actx, ev); err != nil {
		a.logger.Error("tela remota: sessão não aberta, a auditoria não gravou", "machine_id", id, "error", err, "request_id", ev.RequestID)
		http.Redirect(w, r, back("auditoria"), http.StatusSeeOther)
		return
	}
	info, err := a.screen.Create(tela.Request{MachineID: id, Admin: s.Username, Reason: reason, Source: s.Source, Remote: ev.Remote,
		Control: mode == jobs.ScreenControl, Duration: time.Duration(minutes) * time.Minute, Width: width, Talk: talk.ID, Exception: exception})
	switch {
	case errors.Is(err, tela.ErrMachineBusy):
		http.Redirect(w, r, back("ocupada"), http.StatusSeeOther)
		return
	case errors.Is(err, tela.ErrAdminLimit):
		http.Redirect(w, r, back("limite"), http.StatusSeeOther)
		return
	case err != nil:
		a.internalError(w, r, "abrir a sessão da tela", err)
		return
	}
	raw, err := json.Marshal(jobs.ScreenParams{Session: info.ID, Mode: mode, Until: info.Until.UTC().Truncate(time.Second), By: s.Username,
		Reason: reason, Width: width, NoAsk: noAsk})
	if err != nil {
		_ = a.screen.End(info.ID, "", "servidor", "o pedido não foi montado")
		a.internalError(w, r, "montar o pedido da tela", err)
		return
	}
	if asked && noAsk == "" { // antes do job: a pessoa lê o motivo quando a pergunta chega
		what := "ver a sua tela, sem mexer nela"
		if mode == jobs.ScreenControl {
			what = "ver a sua tela e usar o seu mouse e o seu teclado"
		}
		a.noteTalk(r.Context(), talk.ID, fmt.Sprintf("%s pediu para %s, por até %d minutos. Motivo: %s. O computador vai perguntar, e você decide.", s.Username, what, minutes, strings.TrimRight(reason, ".")))
	}
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeScreen, TTL: jobs.ScreenTTL,
		By: s.Username, Params: raw}, now)
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		_ = a.screen.End(info.ID, "", "servidor", "a máquina não está disponível para pedidos")
		http.Redirect(w, r, back("indisponivel"), http.StatusSeeOther)
		return
	case err != nil:
		_ = a.screen.End(info.ID, "", "servidor", "o pedido não foi criado")
		a.internalError(w, r, "criar o pedido da tela", err)
		return
	}
	a.screen.SetJob(info.ID, rec.ID)
	a.logger.Warn("tela remota: sessão aberta", "machine_id", id, "username", s.Username, "modo", mode, "minutos", minutes, "job", rec.ID,
		"request_id", ev.RequestID)
	http.Redirect(w, r, "/painel/tela/"+info.ID, http.StatusSeeOther)
}

// screenEnded vai para a auditoria quando a sessão termina (por qualquer motivo).
func (a *api) screenEnded(i tela.Info) {
	dur := "não chegou a abrir"
	if !i.Started.IsZero() {
		dur = i.Ended.Sub(i.Started).Round(time.Second).String()
	}
	asked := ""
	switch {
	case i.Unasked != "":
		asked = "; abriu sem perguntar, com " + i.Unasked + " na tela (exceção " + strconv.FormatInt(i.Exception, 10) + ")"
	case i.Exception > 0 && !i.Started.IsZero():
		asked = "; a conta na tela não era a da exceção, e a pessoa aceitou"
	}
	ev := store.AuditEvent{At: a.now(), Username: i.Admin, Source: i.Source, Action: "tela.encerrar", Target: i.MachineID,
		Detail: fmt.Sprintf("%s (%s): %s; duração %s; %d clique(s), %d tecla(s), %d caractere(s) digitado(s), %d rolagem(ns); job %d%s",
			screenStateLabel(i.State), screenEndedBy(i.EndedBy), i.Detail, dur, i.Clicks, i.Keys, i.Chars, i.Scrolls, i.JobID, asked),
		Remote: i.Remote}
	ctx, cancel := context.WithTimeout(context.Background(), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, ev); err != nil {
		a.logger.Error("tela remota: fim não auditado", "machine_id", i.MachineID, "error", err)
	}
	if i.Unasked != "" {
		if err := a.store.UseException(ctx, i.Exception, i.Admin, i.Started); err != nil {
			a.logger.Error("tela remota: uso da exceção não contado", "machine_id", i.MachineID, "error", err)
		}
	}
	if i.Talk > 0 {
		a.screenTalkEnded(ctx, i)
	}
	a.logger.Warn("tela remota: sessão encerrada", "machine_id", i.MachineID, "username", i.Admin, "estado", i.State, "por", i.EndedBy)
}

func screenStateLabel(s string) string {
	switch s {
	case tela.StateWaiting:
		return "esperando a máquina"
	case tela.StateActive:
		return "ativa"
	case tela.StateRefused:
		return "recusada"
	case tela.StateError:
		return "não abriu"
	}
	return "encerrada"
}

func screenEndedBy(by string) string {
	switch by {
	case "admin":
		return "pelo admin"
	case "supervisor":
		return "por outro admin, na supervisão"
	case "pessoa":
		return "por quem está na máquina"
	case "prazo":
		return "fim do prazo"
	case "agente":
		return "a máquina parou de responder"
	case "visualizador":
		return "ninguém olhando"
	case "maquina":
		return "pela máquina"
	case "servidor":
		return "pelo servidor"
	}
	return by
}

// screenPageView: a página da sessão.
type screenPageView struct {
	pageBase
	ID, MachineID, Name    string
	Info                   tela.Info
	StateLabel, EndedBy    string
	Waiting, Active, Ended bool
	Until, Started         string
	Keys                   []struct{ Value, Label string }
	Vault                  bool // o servidor guarda senhas de administrador local
}

// screenSession lê a sessão do caminho, só para quem a abriu.
func (a *api) screenSession(w http.ResponseWriter, r *http.Request, s panel.Session) (tela.Info, bool) {
	id := r.PathValue("sessao")
	if a.screen == nil || !screenSessionPattern.MatchString(id) {
		http.NotFound(w, r)
		return tela.Info{}, false
	}
	info, ok := a.screen.Get(id)
	if !ok || info.Admin != s.Username {
		http.NotFound(w, r)
		return tela.Info{}, false
	}
	return info, true
}

// screenPage: GET /painel/tela/{sessao}.
func (a *api) screenPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	a.screen.Touch(info.ID, s.Username)
	name := info.MachineID
	if names, err := a.machineNames(r.Context()); err == nil && names[info.MachineID] != "" {
		name = names[info.MachineID]
	}
	v := screenPageView{pageBase: a.baseFor(r.Context(), s, "Tela remota · "+name, "inventario"), ID: info.ID, MachineID: info.MachineID,
		Name: name, Info: info, StateLabel: screenStateLabel(info.State), EndedBy: screenEndedBy(info.EndedBy),
		Waiting: info.State == tela.StateWaiting, Active: info.State == tela.StateActive, Ended: !info.Open(),
		Until: a.stamp(info.Until), Keys: screenKeyLabels}
	if inv, ok, err := a.store.LatestInventory(r.Context(), info.MachineID); err == nil && ok && inv.OS.Family == "linux" {
		v.Keys = linuxScreenKeys
	}
	if !info.Started.IsZero() {
		v.Started = a.stamp(info.Started)
	}
	v.Vault = a.localAdminReady() == ""
	if v.Waiting {
		v.Refresh = screenRefresh
	}
	a.renderFraming(w, r, "tela", v)
}

// screenVideo: GET /painel/tela/{sessao}/video. MJPEG: um quadro a cada mudança, até a sessão
// acabar, o navegador fechar ou a sessão do painel deixar de valer.
func (a *api) screenVideo(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	// A fronteira, aleatória por conexão: nenhum JPEG a contém por acaso.
	boundary, err := tela.NewID()
	if err != nil {
		a.internalError(w, r, "tela remota", err)
		return
	}
	boundary = "quadro" + boundary
	h := w.Header()
	h.Set("Content-Type", "multipart/x-mixed-replace; boundary="+boundary)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // um proxy na frente não segura os quadros
	rc := http.NewResponseController(w)
	w.WriteHeader(http.StatusOK)
	// O cabeçalho de cada parte sai adiantado, logo depois do quadro anterior, e a parte
	// termina na fronteira seguinte (sem Content-Length): o navegador só mostra um quadro
	// quando a parte seguinte começa, e com a tela parada a próxima demoraria. Conferido no
	// Chromium (scripts/e2e/tela-navegador.js).
	next := "--" + boundary + "\r\nContent-Type: image/jpeg\r\n\r\n"
	if _, err := io.WriteString(w, next); err != nil {
		return
	}
	_ = rc.Flush()
	var seq uint64
	var last []byte
	checked := time.Now()
	view, stop := context.WithCancel(r.Context())
	defer stop()
	if a.bg != nil {
		defer context.AfterFunc(a.bg, stop)()
	}
	for {
		_ = rc.SetWriteDeadline(time.Now().Add(time.Minute))
		ctx, cancel := context.WithTimeout(view, 25*time.Second)
		frame, q, open, err := a.screen.Frame(ctx, info.ID, s.Username, seq)
		cancel()
		switch {
		case view.Err() != nil || errors.Is(err, tela.ErrNotFound):
			return
		case frame != nil && q > seq:
			if _, err := w.Write(frame); err != nil {
				return
			}
			if _, err := io.WriteString(w, "\r\n"+next); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
			seq, last = q, frame
		}
		if !open && err == nil {
			// O fim, sem JavaScript: o último quadro, escurecido, e a parte fechada. Quem olha
			// vê que acabou; o Atualizar mostra como.
			if dark := darkFrame(last); dark != nil {
				_, _ = w.Write(dark)
				_, _ = io.WriteString(w, "\r\n--"+boundary+"--\r\n")
				_ = rc.Flush()
			}
			return
		}
		if time.Since(checked) > screenRecheck {
			checked = time.Now()
			cur, _, ok, err := a.currentSession(r)
			if err != nil || !ok || cur.Username != s.Username || cur.Role != panel.RoleAdmin {
				return
			}
		}
	}
}

// darkFrame: o quadro escurecido (o fim da sessão). nil: sem quadro, ou ilegível.
func darkFrame(frame []byte) []byte {
	if frame == nil {
		return nil
	}
	img, err := jpeg.Decode(bytes.NewReader(frame))
	if err != nil {
		return nil
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			// Um terço da luz, puxado para o cinza: a tela "apagada".
			gray := (r + g + bl) / 3
			o := out.PixOffset(x-b.Min.X, y-b.Min.Y)
			out.Pix[o] = uint8(((r+gray)/2>>8)/3 + 20)    // #nosec G115 -- (até 65535>>8)/3+20 cabe num byte
			out.Pix[o+1] = uint8(((g+gray)/2>>8)/3 + 20)  // #nosec G115 -- idem
			out.Pix[o+2] = uint8(((bl+gray)/2>>8)/3 + 28) // #nosec G115 -- idem
			out.Pix[o+3] = 255
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 50}); err != nil {
		return nil
	}
	return buf.Bytes()
}

// screenInputDone responde a um clique, tecla, texto ou rolagem: 204 (o navegador fica na
// página); a sessão que acabou leva de volta à página, que mostra como terminou.
func (a *api) screenInputDone(w http.ResponseWriter, r *http.Request, info tela.Info, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, tela.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, tela.ErrNotActive), errors.Is(err, tela.ErrViewOnly):
		http.Redirect(w, r, "/painel/tela/"+info.ID, http.StatusSeeOther)
	case errors.Is(err, tela.ErrQueueFull), errors.Is(err, tela.ErrNoFrame):
		// A máquina está atrasada: o clique se perde, a página fica.
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "entrada recusada: "+err.Error(), http.StatusBadRequest)
	}
}

// screenClickAction: POST /painel/tela/{sessao}/clique (t.x, t.y: o clique na imagem).
func (a *api) screenClickAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	x, ex := strconv.Atoi(r.PostFormValue("t.x"))
	y, ey := strconv.Atoi(r.PostFormValue("t.y"))
	if ex != nil || ey != nil {
		http.Error(w, "clique sem coordenadas", http.StatusBadRequest)
		return
	}
	button := r.PostFormValue("botao")
	if button == "" {
		button = protocol.ScreenLeft
	}
	a.screenInputDone(w, r, info, a.screen.Click(info.ID, s.Username, x, y, button))
}

// screenKeyAction: POST /painel/tela/{sessao}/tecla.
func (a *api) screenKeyAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	a.screenInputDone(w, r, info, a.screen.Key(info.ID, s.Username, r.PostFormValue("tecla")))
}

// screenTextAction: POST /painel/tela/{sessao}/texto. O texto não vai para log nem auditoria.
func (a *api) screenTextAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	text := r.PostFormValue("texto")
	if text == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a.screenInputDone(w, r, info, a.screen.Text(info.ID, s.Username, text))
}

// screenScrollAction: POST /painel/tela/{sessao}/rolar.
func (a *api) screenScrollAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	d, err := strconv.Atoi(r.PostFormValue("rolar"))
	if err != nil {
		http.Error(w, "rolagem inválida", http.StatusBadRequest)
		return
	}
	a.screenInputDone(w, r, info, a.screen.Scroll(info.ID, s.Username, d))
}

// screenRow: uma sessão aberta, na supervisão (Inventário › Acesso remoto).
type screenRow struct {
	ID, MachineID, Name, Admin, Mode, State, Since, Until, Reason string
}

// screenRows: as sessões abertas agora, para a supervisão.
func (a *api) screenRows(r *http.Request) []screenRow {
	if a.screen == nil {
		return nil
	}
	open := a.screen.Open()
	if len(open) == 0 {
		return nil
	}
	names, _ := a.machineNames(r.Context())
	rows := make([]screenRow, 0, len(open))
	for _, i := range open {
		row := screenRow{ID: i.ID, MachineID: i.MachineID, Name: i.MachineID, Admin: i.Admin, Mode: "só ver", State: screenStateLabel(i.State),
			Since: a.stamp(i.Created), Until: a.stamp(i.Until), Reason: i.Reason}
		if names[i.MachineID] != "" {
			row.Name = names[i.MachineID]
		}
		if i.Control {
			row.Mode = "ver e controlar"
		}
		rows = append(rows, row)
	}
	return rows
}

// screenSuperviseEndAction: POST /painel/inventario/acesso-remoto/tela/{sessao}/encerrar.
// Qualquer admin encerra a sessão de outro (supervisão); fica na auditoria.
func (a *api) screenSuperviseEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("sessao")
	back := "/painel/inventario/acesso-remoto#tela-sessoes"
	if a.screen == nil || !screenSessionPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	info, ok := a.screen.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if info.Open() {
		if err := a.screen.End(id, "", "supervisor", "encerrada por "+s.Username+" (supervisão)"); err == nil {
			a.audit(r, s, "tela.supervisao_encerrar", info.MachineID, "sessão de "+info.Admin+" encerrada na supervisão; motivo dela: "+info.Reason)
		}
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// screenEndAction: POST /painel/tela/{sessao}/encerrar.
func (a *api) screenEndAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	info, ok := a.screenSession(w, r, s)
	if !ok {
		return
	}
	_ = a.screen.End(info.ID, s.Username, "admin", "encerrada por "+s.Username)
	http.Redirect(w, r, "/painel/tela/"+info.ID, http.StatusSeeOther)
}

// screenAgent: POST /api/v1/agent/tela/{sessao}. O agente manda o estado e, se houver, o
// quadro (JPEG); recebe as entradas e o fim.
func (a *api) screenAgent(w http.ResponseWriter, r *http.Request, machineID string) {
	id := r.PathValue("sessao")
	if a.screen == nil || !screenSessionPattern.MatchString(id) {
		writeJSON(w, http.StatusNotFound, protocol.ScreenReply{End: true, Reason: "sessão desconhecida"})
		return
	}
	state := r.Header.Get(protocol.ScreenHeaderState)
	switch state {
	case protocol.ScreenStateActive, protocol.ScreenStateRefused, protocol.ScreenStateEnded, protocol.ScreenStateError:
	default:
		http.Error(w, "estado da tela inválido", http.StatusBadRequest)
		return
	}
	up := tela.Update{State: state, Detail: screenDetail(r.Header.Get(protocol.ScreenHeaderDetail))}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxScreenFrame))
	if err != nil {
		http.Error(w, "quadro grande demais", http.StatusRequestEntityTooLarge)
		return
	}
	if len(body) > 0 {
		sw, sh, ok1 := protocol.ParseScreenSize(r.Header.Get(protocol.ScreenHeaderSize))
		fw, fh, ok2 := protocol.ParseScreenSize(r.Header.Get(protocol.ScreenHeaderFrame))
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
		if !ok1 || !ok2 || err != nil || cfg.Width != fw || cfg.Height != fh || fw*fh > protocol.MaxScreenPixels || state != protocol.ScreenStateActive {
			a.logger.Warn("tela remota: quadro recusado", "machine_id", machineID, "error", err)
			http.Error(w, "quadro inválido (JPEG com o tamanho informado)", http.StatusBadRequest)
			return
		}
		up.Frame, up.FrameW, up.FrameH, up.ScreenW, up.ScreenH = body, fw, fh, sw, sh
	}
	reply, err := a.screen.Agent(r.Context(), id, machineID, up, screenAgentHold)
	if errors.Is(err, tela.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, protocol.ScreenReply{End: true, Reason: "sessão desconhecida"})
		return
	}
	if err != nil {
		a.internalError(w, r, "tela remota", err)
		return
	}
	writeJSON(w, http.StatusOK, reply)
}

// screenDetail: o detalhe do agente, curto e sem controle.
func screenDetail(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > 300 {
		s = string(r[:299]) + "…"
	}
	return strings.TrimSpace(s)
}

var _ = template.Must(pages.New("tela-remota").Parse(`{{with .}}<div class="card" id="tela-remota"><div class="card-cab"><h2>Tela remota</h2><span class="muted">do patchd, sem instalar nada · {{if .Unasked}}sem perguntar, por exceção{{else}}com o aceite de quem está na máquina{{end}}</span></div>
{{with .Flash}}<p class="aviso ok" role="status">{{.}}</p>{{end}}{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}
{{if .Own}}<p class="aviso ok" role="status">Você tem uma sessão aberta nesta máquina. <a class="btn primario" href="/painel/tela/{{.Own}}">Ir para a sessão</a></p>
{{else if .Other}}<p class="muted">Em uso agora por {{.Other}}: uma sessão por máquina. <a href="/painel/inventario/acesso-remoto#tela-sessoes">Supervisão</a></p>
{{else if .Piece}}{{template "peca-linux" .Piece}}
{{else if .Why}}<p class="muted">Indisponível: {{.Why}}.</p>
{{else}}<details><summary>Ver a tela desta máquina</summary>
<form class="formulario" method="post" action="/painel/maquinas/{{.MachineID}}/tela">{{if .Talk}}<input type="hidden" name="conversa" value="{{.Talk}}">{{end}}
<div class="campo"><label for="tl-motivo">Motivo</label><input id="tl-motivo" name="motivo" required minlength="{{.MinR}}" maxlength="{{.MaxR}}" placeholder="ex.: chamado 1234, erro ao abrir o sistema"></div>
<div class="campo"><label for="tl-modo">Modo</label><select id="tl-modo" name="modo"><option value="ver" selected>Só ver</option><option value="controlar">Ver e controlar (cliques e teclas)</option></select></div>
<div class="campo"><label for="tl-min">Vale por</label><select id="tl-min" name="minutos">{{range .Durations}}<option value="{{.}}"{{if eq . 30}} selected{{end}}>{{.}} minutos</option>{{end}}</select></div>
<div class="campo"><label for="tl-larg">Largura da imagem</label><select id="tl-larg" name="largura">{{range .Widths}}<option value="{{.}}"{{if eq . 1280}} selected{{end}}>{{if eq . 0}}a da tela (até 1920){{else}}{{.}} pixels{{end}}</option>{{end}}</select></div>
<div class="acoes">{{if .Unasked}}<button type="submit">Abrir a tela sem perguntar</button> <span class="muted">Abre direto enquanto <code>{{.Exception.Account}}</code> estiver na tela; com outra conta, pergunta. O seu nome aparece no aviso no alto dela. Fica na auditoria.</span>{{else}}<button type="submit">Pedir para ver a tela</button> <span class="muted">Quem está na máquina recebe a pergunta, com o seu nome e o motivo, e decide. Sem ninguém logado, não abre. Fica na auditoria.</span>{{end}}</div></form></details>{{end}}
{{if not .Talk}}{{with .Exception}}<div id="tela-excecao"><p><b>Sem perguntar</b> {{if .Left}}<span class="nivel-pill {{.Class}}">{{.Left}}</span>{{end}}</p>{{with $.Note}}<p class="aviso atencao">{{.}}</p>{{end}}
<dl class="dados"><dt>Conta</dt><dd><code>{{.Account}}</code></dd><dt>Motivo</dt><dd>{{.Reason}}</dd><dt>Autorizou</dt><dd>{{.By}}, {{.At}}</dd><dt>Vale até</dt><dd>{{.Until}}</dd><dt>Usos</dt><dd>{{.Uses}}{{if .Used}} (o último em {{.Used}}){{end}}</dd></dl>{{template "excecao-daqui" .}}</div>{{end}}
{{if .Form.MachineID}}<details><summary>{{if .Exception}}Renovar a exceção{{else}}É uma TV ou um painel, sem teclado para aceitar?{{end}}</summary>
{{if .Form.Account}}<p class="muted">Autoriza a tela a abrir sem a pergunta, só enquanto <code>{{.Form.Account}}</code>, a conta que está nela agora, continuar lá.</p>
<form class="formulario" method="post" action="/painel/excecoes">{{template "excecao-campos" .Form}}<div class="acoes"><button type="submit">{{if .Exception}}Renovar{{else}}Autorizar sem perguntar{{end}}</button> <span class="muted">Só administradores. Fica na trilha, e os outros são avisados.</span></div></form>
{{else}}<p class="muted">Ninguém está na tela dele agora, e a exceção vale só para a conta do login automático. Ligue-o e espere ela entrar.</p>{{end}}</details>{{end}}{{end}}
</div>{{end}}`))

var _ = template.Must(pages.New("tela").Parse(`{{template "topo" .}}
<p><a href="/painel/maquinas/{{.MachineID}}">← {{.Name}}</a></p>
<div class="tela-cab"><h1>Tela remota</h1><span class="tela-estado {{.Info.State}}">{{.StateLabel}}</span></div>
<p class="muted">Motivo: {{.Info.Reason}} · {{if .Info.Control}}ver e controlar{{else}}só ver{{end}} · até {{.Until}}{{if .Started}} · {{if .Info.Unasked}}abriu sem perguntar às{{else}}aceita às{{end}} {{.Started}}{{end}}{{if .Info.Talk}} · <a href="/painel/conversas/{{.Info.Talk}}" target="_blank" rel="noopener">abrir a conversa em outra aba</a>{{end}}</p>
{{if .Waiting}}<p class="aviso" role="status">{{if .Info.Exception}}Esperando a máquina pegar o pedido. Ela abre sem perguntar se a conta na tela for a autorizada; com outra, pergunta.{{else}}Esperando a máquina pegar o pedido e quem está nela aceitar (a pergunta fica 1 minuto na tela).{{end}} Esta página se atualiza sozinha.</p>
<form class="acao" method="post" action="/painel/tela/{{.ID}}/encerrar"><button type="submit">Cancelar o pedido</button></form>{{end}}
{{if .Ended}}<p class="aviso {{if eq .Info.State "encerrada"}}ok{{else}}atencao{{end}}" role="status">{{.StateLabel}} ({{.EndedBy}}): {{.Info.Detail}}.</p>
<p class="muted">{{.Info.Clicks}} clique(s), {{.Info.Keys}} tecla(s), {{.Info.Chars}} caractere(s) digitado(s). Ficou na auditoria (sem o texto digitado).</p>
<p><a class="btn" href="/painel/maquinas/{{.MachineID}}#tela-remota">Voltar à máquina</a></p>{{end}}
{{if .Active}}<div class="tela-barra"><form method="post" action="/painel/tela/{{.ID}}/encerrar"><button class="perigo" type="submit">Encerrar</button></form><a class="btn" href="/painel/tela/{{.ID}}">Atualizar</a><span class="muted">A imagem muda sozinha; se parar, Atualizar mostra se a sessão acabou.</span></div>
{{if .Vault}}<iframe class="tela-senha" src="/painel/tela/{{.ID}}/senha" title="Senha do administrador deste computador"></iframe>{{end}}
{{if .Info.Control}}<form method="post" action="/painel/tela/{{.ID}}/clique">
<fieldset class="tela-botoes"><legend>O clique na imagem é</legend><label class="opcao"><input type="radio" name="botao" value="esquerdo" checked> esquerdo</label><label class="opcao"><input type="radio" name="botao" value="duplo"> duplo</label><label class="opcao"><input type="radio" name="botao" value="direito"> direito</label></fieldset>
<div class="tela-caixa"><input class="tela-img" type="image" name="t" src="/painel/tela/{{.ID}}/video" alt="a tela da máquina: clique para clicar nela"></div></form>
<form class="tela-teclas" method="post" action="/painel/tela/{{.ID}}/tecla">{{range .Keys}}<button type="submit" name="tecla" value="{{.Value}}">{{.Label}}</button>{{end}}</form>
<form class="tela-teclas" method="post" action="/painel/tela/{{.ID}}/rolar"><button type="submit" name="rolar" value="3">Rolar ▲</button><button type="submit" name="rolar" value="-3">Rolar ▼</button></form>
<form class="tela-texto" method="post" action="/painel/tela/{{.ID}}/texto"><label for="tl-texto">Digitar</label><input id="tl-texto" name="texto" maxlength="500" autocomplete="off" placeholder="o texto vai para onde estiver o cursor na máquina"><button type="submit">Enviar texto</button></form>
<p class="muted">O texto digitado não fica na auditoria (pode ser uma senha); só a quantidade de caracteres.</p>
{{else}}<div class="tela-caixa"><img class="tela-img" src="/painel/tela/{{.ID}}/video" alt="a tela da máquina"></div>{{end}}{{end}}
{{template "fim"}}`))

// screenCSS: a página da sessão. A imagem fica no tamanho natural (o clique chega em pixels
// dela); a caixa rola quando a tela é maior que a janela.
const screenCSS = `
.tela-cab{display:flex;align-items:center;gap:1rem;flex-wrap:wrap}.tela-cab h1{margin:0}
.tela-estado{border-radius:6px;padding:.2rem .55rem;font-size:.8rem;font-weight:600;background:#edf1f7;color:#57677e}.tela-estado.ativa{background:#eaf6f0;color:#22754e}.tela-estado.recusada,.tela-estado.erro{background:#fff0f1;color:#ae283d}
.tela-barra{display:flex;align-items:center;gap:.8rem;flex-wrap:wrap;margin:.8rem 0}.tela-barra form{margin:0}
.tela-botoes{border:0;padding:0;margin:.4rem 0;display:flex;gap:1rem;align-items:center;flex-wrap:wrap}.tela-botoes legend{float:left;margin-right:.6rem;font-size:.85rem;color:var(--muted)}
.tela-caixa{overflow:auto;max-height:80vh;border:1px solid var(--borda);border-radius:var(--raio);background:#1b2230}
div.tela-caixa img.tela-img,div.tela-caixa input.tela-img{display:block;max-width:none;width:auto;height:auto;padding:0;border:0;border-radius:0;margin:0;cursor:crosshair}
.tela-teclas{display:flex;flex-wrap:wrap;gap:.35rem;margin:.6rem 0}.tela-teclas button{padding:.3rem .6rem;font-size:.8rem}
.tela-texto{display:flex;gap:.5rem;align-items:center;flex-wrap:wrap;margin:.6rem 0}.tela-texto input{flex:1 1 20rem}
`
