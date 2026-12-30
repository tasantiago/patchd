package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/window"
)

// Criar campanha pelo robô (docs/telegram.md): uma mensagem só, que muda a cada toque. O rascunho é o
// formulário do painel (os mesmos campos), e quem confere é a planCampaign. Nada sai sem a conferência
// na tela e o código do autenticador.

const (
	tgCampStart  = "campanha-nova"  // começa o rascunho
	tgCampCreate = "campanha-criar" // cria a que foi conferida (Form); com código

	tgDraftTTL  = 30 * time.Minute
	tgDraftPage = 8
)

// tgDraft: a campanha que a pessoa está montando. Uma por Telegram, na memória do servidor.
type tgDraft struct {
	ID       string
	F        url.Values // os campos do formulário do painel
	Step     string
	Page     int
	Q        string   // a busca de prédio
	Building int64    // o prédio com os andares abertos
	Ask      string   // o texto esperado: nome, itens, busca, hora
	Note     string   // o recado da próxima tela
	Ready    bool     // já chegou à conferência: cada mudança volta a ela
	Named    bool     // o nome é da pessoa, e não a sugestão
	Gone     []string // da campanha de origem: os prédios e andares que não existem mais
	Seen     string   // a impressão dos equipamentos que a conferência mostrou
	Chat     int64
	Msg      int64
	Expires  time.Time
}

func (d tgDraft) clone() tgDraft {
	f := url.Values{}
	for k, v := range d.F {
		f[k] = slices.Clone(v)
	}
	d.F, d.Gone = f, slices.Clone(d.Gone)
	return d
}

func (s *tgState) draft(who int64, now time.Time) (tgDraft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[who]
	if !ok || now.After(d.Expires) {
		delete(s.drafts, who)
		return tgDraft{}, false
	}
	return d.clone(), true
}

func (s *tgState) saveDraft(who int64, d tgDraft, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Expires = now.Add(tgDraftTTL)
	s.drafts[who] = d.clone()
}

// dropDraft tira o rascunho id (vazio: o que houver) e a criação que esperava o código dele.
func (s *tgState) dropDraft(who int64, id string) (tgDraft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[who]
	if !ok || (id != "" && d.ID != id) {
		return tgDraft{}, false
	}
	delete(s.drafts, who)
	return d, true
}

// dropCreate: a pessoa voltou a mexer no rascunho: a criação que esperava o código não vale mais.
func (s *tgState) dropCreate(who int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waits[who].Action.Kind == tgCampCreate {
		delete(s.waits, who)
	}
}

// tgPick: uma opção de uma lista longa (andar, programa, KB), pelo resumo dela: o dado do botão tem 64 bytes.
func tgPick(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:6])
}

// tgCampBack: de onde se volta em cada tela, antes da conferência.
var tgCampBack = map[string]string{"itens": "tipo", "programa": "tipo", "aviso": "tipo", "onde": "tipo", "andares": "onde",
	"piloto": "onde", "piloto-predio": "piloto", "piloto-andares": "piloto", "piloto-andar": "piloto-andares", "observacao": "piloto",
	"quando": "piloto", "prazo": "quando", "hora": "quando", "duracao": "hora",
	"reenvios": "opcoes", "fechar": "opcoes", "repetir-dias": "repetir", "repetir-mes": "repetir", "repetir-patch": "repetir", "repetir-hora": "repetir", "repetir-mais": "repetir-hora"}

// tgCampMain: as telas que a conferência abre, e que voltam para ela.
var tgCampMain = []string{"tipo", "onde", "piloto", "quando", "opcoes", "repetir"}

var tgCampHours = []string{"00:00", "02:00", "04:00", "06:00", "08:00", "12:00", "18:00", "22:00"}

var tgSixDigits = regexp.MustCompile(`^[0-9]{6}$`)

// tgDraftStart começa um rascunho com os valores com que o formulário do painel abre.
func (a *api) tgDraftStart(ctx context.Context, c *telegram.Client, who int64, f url.Values, gone []string) {
	if a.jobKey == nil {
		a.tgSend(ctx, c, who, tgWarn("O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): não cria campanhas."), nil)
		return
	}
	st, now := a.tgStateNow(), a.now()
	d := tgDraft{ID: rand.Text()[:8], F: url.Values{}, Step: "tipo", Chat: who, Gone: gone}
	for k, v := range map[string]string{"observacao": "24", "quando": "prazo", "prazo": "24", "aviso": "15", "hora": "02:00", "duracao": "180", "reenvios": "0"} {
		d.F.Set(k, v)
	}
	if f != nil {
		d.F, d.Ready, d.Named, d.Step = f, true, f.Get("nome") != "", "resumo"
	}
	st.dropCreate(who)
	h, kb, err := a.tgDraftScreen(ctx, &d)
	if err != nil {
		a.tgCampFail(ctx, c, who, err)
		return
	}
	m, err := c.SendMessage(ctx, fmt.Sprint(who), h, kb)
	if err != nil {
		if ctx.Err() == nil {
			a.logger.Warn("Telegram: mensagem não mandada", "error", err)
		}
		return
	}
	d.Msg = m.MessageID
	st.saveDraft(who, d, now)
}

// tgDraftTap: um toque no rascunho. rest: "ID:comando:argumento".
func (a *api) tgDraftTap(ctx context.Context, c *telegram.Client, l store.TelegramLink, who int64, rest string, answer func(string)) {
	parts := strings.SplitN(rest, ":", 3)
	st, now := a.tgStateNow(), a.now()
	d, ok := st.draft(who, now)
	if len(parts) != 3 || !ok || d.ID != parts[0] {
		answer("Este rascunho venceu. Comece outro em /campanhas.")
		return
	}
	cmd, arg := parts[1], parts[2]
	st.dropCreate(who)
	d.Ask, d.Note = "", ""
	if cmd == "sair" {
		answer("Descartada.")
		st.dropDraft(who, d.ID)
		a.tgEdit(ctx, c, d.Chat, d.Msg, "🚫 Campanha descartada: nada foi criado.", nil)
		return
	}
	answer("")
	if cmd == "criar" {
		a.tgDraftCreate(ctx, c, l, who, d)
		return
	}
	if err := a.tgDraftApply(ctx, &d, cmd, arg); err != nil {
		a.tgCampFail(ctx, c, who, err)
		return
	}
	a.tgDraftShow(ctx, c, who, d)
}

// tgDraftShow guarda o rascunho e mostra a tela dele, na mesma mensagem.
func (a *api) tgDraftShow(ctx context.Context, c *telegram.Client, who int64, d tgDraft) {
	h, kb, err := a.tgDraftScreen(ctx, &d)
	if err != nil {
		a.tgCampFail(ctx, c, who, err)
		return
	}
	a.tgStateNow().saveDraft(who, d, a.now())
	a.tgEdit(ctx, c, d.Chat, d.Msg, h, kb)
}

// tgDraftText: o texto que o rascunho espera. false: não espera nenhum, ou há um código por mandar.
func (a *api) tgDraftText(ctx context.Context, c *telegram.Client, m telegram.Message, text string) bool {
	st, now, who := a.tgStateNow(), a.now(), m.From.ID
	st.mu.Lock()
	w, waiting := st.waits[who]
	st.mu.Unlock()
	d, ok := st.draft(who, now)
	if !ok || d.Ask == "" || (waiting && !now.After(w.Expires)) {
		return false
	}
	if _, refusal, err := a.tgAdminAccount(ctx, who); err != nil || refusal != "" { // o perfil mudou no meio
		st.dropDraft(who, d.ID)
		a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
		return true
	}
	// A conversa fica numa mensagem só: o texto entra nela, e sai do chat.
	if err := c.DeleteMessage(ctx, m.Chat.ID, m.MessageID); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: a mensagem não foi apagada", "error", err)
	}
	if tgSixDigits.MatchString(text) {
		d.Note = "Isso parece o código do autenticador (a mensagem foi apagada). Ele só é pedido no fim, depois da conferência."
		a.tgDraftShow(ctx, c, who, d)
		return true
	}
	text = strings.Join(strings.Fields(text), " ")
	ask := d.Ask
	d.Ask, d.Note = "", ""
	switch ask {
	case "nome":
		if n := len([]rune(text)); n == 0 || n > 100 {
			d.Ask, d.Note = ask, "O nome tem de 1 a 100 caracteres; escreva de novo."
			break
		}
		d.F.Set("nome", text)
		d.Named = true
	case "busca":
		d.Q, d.Page = texto.Clip(text, 60), 0
	case "hora", "hora-repetir":
		start, err := window.ParseStart(text)
		if err != nil {
			d.Ask, d.Note = ask, "A hora vai como 02:00; escreva de novo."
			break
		}
		h := fmt.Sprintf("%02d:%02d", int(start/time.Hour), int(start%time.Hour/time.Minute))
		if ask == "hora-repetir" {
			d.F.Set("repetir_hora", h)
			d.Step = "repetir-mais"
			break
		}
		d.F.Set("hora", h)
		d.Step = "duracao"
	case "itens":
		have := tgCampItems(d.F)
		for _, s := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
			item, good := s, sourcePattern.MatchString(s)
			if d.F.Get("tipo") == jobs.TypeWinUpdate {
				item, good = jobs.NormalizeKB(s)
			}
			if !good {
				d.Ask, d.Note = ask, "Não entendi “"+telegram.ClipTo(s, 40)+"”. "+tgCampItemHint(d.F.Get("tipo"))
				break
			}
			if !slices.Contains(have, item) {
				have = append(have, item)
			}
		}
		if d.Ask == "" {
			d.F.Set("fontes", strings.Join(have, ", "))
		}
	}
	a.tgDraftShow(ctx, c, who, d)
	return true
}

// tgCampItemHint: como escrever os KBs ou os pacotes.
func tgCampItemHint(typ string) string {
	if typ == jobs.TypeWinUpdate {
		return "Escreva os KBs como KB5127648, separados por vírgula."
	}
	return "Escreva os pacotes como aparecem em Patch (curl, bluez), separados por vírgula."
}

// tgCampItems: os KBs ou os pacotes já escolhidos.
func tgCampItems(f url.Values) []string {
	return strings.FieldsFunc(f.Get("fontes"), func(r rune) bool { return r == ',' || r == ' ' })
}

func toggle(list []string, v string) []string {
	if i := slices.Index(list, v); i >= 0 {
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	return append(slices.Clone(list), v)
}

// next vai à próxima pergunta, ou de volta à conferência.
func (d *tgDraft) next(step string) {
	d.Step, d.Page, d.Q = step, 0, ""
	if d.Ready {
		d.Step = "resumo"
	}
}

// open mostra uma tela, do começo.
func (d *tgDraft) open(step string) { d.Step, d.Page, d.Q = step, 0, "" }

// tgDraftApply aplica um toque. O que não existe (mais) é ignorado: a tela volta com o que há.
func (a *api) tgDraftApply(ctx context.Context, d *tgDraft, cmd, arg string) error {
	n, _ := strconv.Atoi(arg)
	switch cmd {
	case "ir":
		if _, ok := tgCampBack[arg]; ok || slices.Contains(tgCampMain, arg) || (arg == "resumo" && d.Ready) {
			d.open(arg)
		}
	case "pag":
		d.Page = max(0, n)
	case "limpar":
		d.Q, d.Page = "", 0
	case "texto":
		if slices.Contains([]string{"nome", "busca", "hora", "itens", "hora-repetir"}, arg) {
			d.Ask = arg
		}
	case "tipo":
		return a.tgDraftType(ctx, d, arg)
	case "item":
		list, err := a.tgCampItemChoices(ctx, d.F.Get("tipo"), tgCampItems(d.F))
		if err != nil {
			return err
		}
		for _, x := range list {
			if tgPick(x.Value) == arg {
				d.F.Set("fontes", strings.Join(toggle(tgCampItems(d.F), x.Value), ", "))
			}
		}
	case "itens-ok":
		if len(tgCampItems(d.F)) == 0 {
			d.Note = "Escolha ao menos um."
			return nil
		}
		d.next("onde")
	case "prog":
		key, list, err := a.tgCampPrograms(ctx, d.F.Get("tipo"))
		if err != nil {
			return err
		}
		for _, x := range list {
			if tgPick(x.Value) == arg {
				d.F.Set(key, x.Value)
				d.next("onde")
			}
		}
	case "aviso":
		if containsInt(rebootDelays, n) {
			d.F.Set("aviso", arg)
			d.next("onde")
		}
	case "obs":
		if containsInt(observeHours, n) {
			d.F.Set("observacao", arg)
			d.next("quando")
		}
	case "quando":
		switch arg {
		case "prazo":
			d.F.Set("quando", arg)
			d.F.Del("fechar") // só com hora marcada: com prazo, seria em pleno expediente
			d.F.Del("ligar")
			d.open("prazo")
		case "janela":
			d.F.Set("quando", arg)
			d.Ready = true
			d.next("resumo")
		case "horario":
			d.F.Set("quando", arg)
			d.open("hora")
		}
	case "prazo":
		if containsInt(ttlHours, n) {
			d.F.Set("prazo", arg)
			d.Ready = true
			d.next("resumo")
		}
	case "hora":
		if h := tgHourArg(arg); h != "" {
			d.F.Set("hora", h)
			d.open("duracao")
		}
	case "dur":
		if validDuration(n) {
			d.F.Set("duracao", arg)
			d.Ready = true
			d.next("resumo")
		}
	case "reenvios":
		if containsInt(resendChoices, n) && arg == strconv.Itoa(n) {
			d.F.Set("reenvios", arg)
			d.open("opcoes")
		}
	case "fechar":
		if n == 0 {
			d.F.Del("fechar")
			d.open("opcoes")
		} else if containsInt(rebootDelays, n) {
			d.F.Set("fechar", arg)
			d.open("opcoes")
		}
	case "liga":
		if slices.Contains([]string{"ligar", "microsoft", "parar", "repetir_todos", "repetir_depois"}, arg) {
			if d.F.Get(arg) == "1" {
				d.F.Del(arg)
			} else {
				d.F.Set(arg, "1")
			}
		}
	case "repetir":
		switch arg {
		case "":
			for _, k := range []string{"repetir", "repetir_dia", "repetir_mes", "repetir_patch", "repetir_hora", "repetir_todos", "repetir_depois"} {
				d.F.Del(k)
			}
			d.open("resumo")
		case campaign.RepeatWeekly:
			d.F.Set("repetir", arg)
			d.open("repetir-dias")
		case campaign.RepeatMonthly:
			d.F.Set("repetir", arg)
			d.open("repetir-mes")
		case campaign.RepeatPatch:
			d.F.Set("repetir", arg)
			d.open("repetir-patch")
		}
		if d.F.Get("repetir") != "" && d.F.Get("repetir_hora") == "" {
			d.F.Set("repetir_hora", repeatHour)
		}
	case "rdia":
		if validDay(arg) {
			d.F["repetir_dia"] = toggle(d.F["repetir_dia"], arg)
		}
	case "rdia-ok":
		if len(d.F["repetir_dia"]) == 0 {
			d.Note = "Escolha ao menos um dia."
			return nil
		}
		d.open("repetir-hora")
	case "rmes":
		if n >= 1 && n <= campaign.MaxRepeatDay {
			d.F.Set("repetir_mes", strconv.Itoa(n))
			d.open("repetir-hora")
		}
	case "rpatch":
		if n >= 0 && n <= campaign.MaxPatchDays && arg != "" {
			d.F.Set("repetir_patch", strconv.Itoa(n))
			d.open("repetir-hora")
		}
	case "rhora":
		if h := tgHourArg(arg); h != "" {
			d.F.Set("repetir_hora", h)
			d.open("repetir-mais")
		}
	default:
		return a.tgDraftPlace(ctx, d, cmd, arg)
	}
	return nil
}

// tgHourArg: a hora do botão ("0200"), se está na lista.
func tgHourArg(arg string) string {
	i := slices.IndexFunc(tgCampHours, func(h string) bool { return strings.ReplaceAll(h, ":", "") == arg })
	if i < 0 {
		return ""
	}
	return tgCampHours[i]
}

func (a *api) tgDraftType(ctx context.Context, d *tgDraft, typ string) error {
	if !slices.ContainsFunc(a.tgCampTypes(), func(x programOption) bool { return x.Value == typ }) {
		return nil
	}
	if d.F.Get("tipo") != typ {
		d.F.Del("fontes")
		d.F.Del("programa")
		d.F.Del("programa_linux")
		d.F.Set("tipo", typ)
	}
	switch typ {
	case jobs.TypeUpdate, jobs.TypeWinUpdate:
		d.open("itens")
	case jobs.TypeThirdParty, jobs.TypeInstall:
		d.open("programa")
	case jobs.TypeReboot:
		d.open("aviso")
	default:
		d.next("onde")
	}
	return nil
}

// tgCampTypes: o que a campanha pode levar neste servidor. Remover programa nasce na página do programa.
func (a *api) tgCampTypes() []programOption {
	out := []programOption{{Value: campaign.TypeOSAll, Label: "🩹 Todas as atualizações do sistema"}}
	if a.tpManifest != nil {
		out = append(out, programOption{Value: campaign.TypeThirdPartyAll, Label: "📦 Todos os programas aprovados"},
			programOption{Value: jobs.TypeThirdParty, Label: "📦 Um programa aprovado"})
	}
	out = append(out, programOption{Value: jobs.TypeWinUpdate, Label: "🪟 KBs do Windows"}, programOption{Value: jobs.TypeUpdate, Label: "🐧 Pacotes do Linux"})
	if len(a.linuxApps()) > 0 {
		out = append(out, programOption{Value: jobs.TypeInstall, Label: "🐧 Instalar programa no Linux"})
	}
	return append(out, programOption{Value: jobs.TypeReboot, Label: "🔄 Reiniciar quem precisa"}, programOption{Value: jobs.TypeRescan, Label: "🔍 Buscar atualizações"})
}

// tgCampPrograms: os programas da lista, e o campo do formulário em que entram.
func (a *api) tgCampPrograms(ctx context.Context, typ string) (key string, list []programOption, err error) {
	var f campaignForm
	if err := a.programChoices(ctx, &f); err != nil {
		return "", nil, err
	}
	if typ == jobs.TypeInstall {
		return "programa_linux", f.LinuxApps, nil
	}
	return "programa", f.Programs, nil
}

var tgKB = regexp.MustCompile(`KB[0-9]{4,8}`)

// tgCampItemChoices: os KBs ou os pacotes aprovados em Patch, os mais recentes na frente; e os escolhidos que não estão entre eles.
func (a *api) tgCampItemChoices(ctx context.Context, typ string, chosen []string) (out []programOption, err error) {
	approvals, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	n := map[string]int{}
	add := func(v string) {
		if n[v]++; n[v] == 1 {
			out = append(out, programOption{Value: v})
		}
	}
	for _, v := range chosen {
		add(v)
	}
	for _, v := range chosen {
		n[v] = 0
	}
	listed := len(out)
	for _, ap := range approvals {
		if delivery.TypeOf(ap.Item, ap.FixedIn) != typ {
			continue
		}
		items := []string{ap.Item}
		if typ == jobs.TypeWinUpdate {
			items = tgKB.FindAllString(ap.FixedIn, -1)
		}
		for _, v := range items {
			if slices.Contains(chosen, v) {
				n[v]++
				continue
			}
			add(v)
		}
	}
	for i := range out {
		v := out[i].Value
		out[i].Selected = i < listed
		switch {
		case n[v] == 0:
			out[i].Label = v + " · sem aprovação"
		case typ == jobs.TypeWinUpdate:
			out[i].Label = v + " · " + counted(n[v], "CVE", "CVEs")
		default:
			out[i].Label = v
		}
	}
	return out, nil
}

// --- Onde e piloto --------------------------------------------------------------------------

// tgScreenRead: as telas da escolha usam a cópia do parque, como as páginas; a conferência e a criação leem o banco.
func tgScreenRead(ctx context.Context) context.Context {
	return context.WithValue(ctx, screenRead{}, true)
}

// tgPlace: um prédio do escopo, inteiro ou só os andares escolhidos.
type tgPlace struct {
	b        *deployBuilding
	floors   []deployFloor // os que podem ser o piloto
	machines int
}

// tgDraftPlaces: os prédios escolhidos, os de mais equipamentos na frente.
func tgDraftPlaces(o *deployOverview, f url.Values) (out []tgPlace) {
	for i := range o.Buildings {
		b := &o.Buildings[i]
		if b.Machines == 0 {
			continue
		}
		p, whole := tgPlace{b: b}, f.Get("todos") == "1" || slices.Contains(f["predio"], strconv.FormatInt(b.ID, 10))
		for _, fl := range b.Floors {
			if fl.Machines > 0 && (whole || slices.Contains(f["andar"], fl.Value)) {
				p.floors = append(p.floors, fl)
				p.machines += fl.Machines
			}
		}
		if whole {
			p.machines = b.Machines
		}
		if whole || len(p.floors) > 0 {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y tgPlace) int { return cmp.Compare(y.machines, x.machines) })
	return out
}

func tgPlaceText(list []tgPlace, unlocated int) string {
	names, n := make([]string, len(list)), unlocated
	for i, p := range list {
		names[i] = texto.PlaceName(p.b.Name)
		n += p.machines
	}
	if unlocated > 0 {
		names = append(names, "os sem localização")
	}
	if len(names) == 0 {
		return "nada ainda"
	}
	return joinMore(names, 5) + " · " + counted(n, "equipamento", "equipamentos")
}

func tgUnlocated(o *deployOverview, f url.Values) int {
	if f.Get("sem_local") != "1" {
		return 0
	}
	return o.Unlocated
}

// tgDraftPlace: os toques de onde e do piloto.
func (a *api) tgDraftPlace(ctx context.Context, d *tgDraft, cmd, arg string) error {
	o, err := a.deployOverview(tgScreenRead(ctx))
	if err != nil {
		return err
	}
	// O que sumiu do parque desde a escolha sai do rascunho.
	id, _ := strconv.ParseInt(arg, 10, 64)
	d.F["predio"] = slices.DeleteFunc(d.F["predio"], func(v string) bool {
		n, _ := strconv.ParseInt(v, 10, 64)
		_, ok := o.building(n)
		return !ok
	})
	d.F["andar"] = slices.DeleteFunc(d.F["andar"], func(v string) bool {
		n, key, ok := parseFloorValue(v)
		b, found := o.building(n)
		if ok && found {
			_, ok = b.floor(key)
		}
		return !ok || !found
	})
	b, known := o.building(id)
	places := tgDraftPlaces(o, d.F)
	switch cmd {
	case "todos":
		on := d.F.Get("todos") != "1"
		d.F.Del("todos")
		d.F.Del("predio")
		d.F.Del("andar")
		if on {
			d.F.Set("todos", "1")
		}
	case "predio":
		if known {
			d.F.Del("todos")
			d.F["predio"] = toggle(d.F["predio"], arg)
			d.F["andar"] = slices.DeleteFunc(d.F["andar"], func(v string) bool { return strings.HasPrefix(v, arg+"|") })
		}
	case "andares":
		if known {
			d.open("andares")
			d.Building = id
		}
	case "andar":
		if b, ok := o.building(d.Building); ok {
			for _, fl := range b.Floors {
				if fl.Machines > 0 && tgPick(fl.Value) == arg {
					whole := strconv.FormatInt(b.ID, 10)
					d.F["predio"] = slices.DeleteFunc(d.F["predio"], func(v string) bool { return v == whole })
					d.F["andar"] = toggle(d.F["andar"], fl.Value)
				}
			}
		}
	case "sem":
		on := d.F.Get("sem_local") != "1"
		d.F.Del("sem_local")
		d.F.Del("sem_local_ok")
		if on {
			d.F.Set("sem_local", "1")
			d.F.Set("sem_local_ok", "1")
		}
	case "onde-ok":
		if len(places) == 0 && tgUnlocated(o, d.F) == 0 {
			d.Note = "Escolha ao menos um lugar."
			return nil
		}
		if d.Ready || tgPilotable(places, tgUnlocated(o, d.F)) {
			d.next("piloto")
			return nil
		}
		d.next("quando")
	case "piloto":
		switch arg {
		case "nao":
			d.F.Del("piloto")
			d.next("quando")
		case "predio":
			d.open("piloto-predio")
		case "andar":
			d.open("piloto-andares")
			if with := tgWithFloors(places); len(with) == 1 {
				d.Building = with[0].b.ID
				d.open("piloto-andar")
			}
		}
	case "pp":
		if slices.ContainsFunc(places, func(p tgPlace) bool { return p.b.ID == id }) {
			d.F.Set("piloto", campaign.PilotBuilding)
			d.F.Set("piloto_predio", arg)
			d.open("observacao")
		}
	case "pab":
		if known {
			d.Building = id
			d.open("piloto-andar")
		}
	case "pa":
		if known = false; d.Building != 0 {
			b, known = o.building(d.Building)
		}
		if !known {
			return nil
		}
		for _, fl := range b.Floors {
			if tgPick(fl.Value) == arg {
				d.F.Set("piloto", campaign.PilotFloor)
				d.F.Set("piloto_andar", fl.Value)
				d.open("observacao")
			}
		}
	}
	return nil
}

func tgWithFloors(list []tgPlace) (out []tgPlace) {
	for _, p := range list {
		if len(p.floors) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// tgPilotable: o escopo tem uma parte que possa ir antes das outras.
func tgPilotable(list []tgPlace, unlocated int) bool {
	return len(list) > 1 || (len(list) == 1 && unlocated > 0) || slices.ContainsFunc(list, func(p tgPlace) bool {
		return len(p.floors) > 0 && p.floors[0].Machines < p.machines
	})
}

// --- As telas -------------------------------------------------------------------------------

func (a *api) tgDraftScreen(ctx context.Context, d *tgDraft) (h telegram.HTML, kb telegram.Keyboard, err error) {
	b := func(text, cmd, arg string) telegram.Button {
		return telegram.Button{Text: telegram.ClipTo(text, 60), Data: "w:" + d.ID + ":" + cmd + ":" + arg}
	}
	one := func(btn telegram.Button) { kb = append(kb, []telegram.Button{btn}) }
	mark := func(on bool, text string) string {
		if on {
			return "☑️ " + text
		}
		return "◻️ " + text
	}
	ask := func(n int, title, hint string) {
		h = "➕ <b>Nova campanha</b>"
		if !d.Ready && n > 0 {
			h += telegram.Fmt(" · %d de 4", n)
		}
		h += telegram.Fmt("\n\n<b>%s</b>", title)
		if hint != "" {
			h += "\n" + tgHint(hint)
		}
	}
	// paged: uma linha por opção, em páginas.
	paged := func(rows [][]telegram.Button) {
		pages := (len(rows) + tgDraftPage - 1) / tgDraftPage
		d.Page = max(0, min(d.Page, pages-1))
		kb = append(kb, rows[d.Page*tgDraftPage:min(len(rows), (d.Page+1)*tgDraftPage)]...)
		if pages < 2 {
			return
		}
		h += telegram.Fmt("\nPágina %d de %d.", d.Page+1, pages)
		var nav []telegram.Button
		if d.Page > 0 {
			nav = append(nav, b("‹ Anteriores", "pag", strconv.Itoa(d.Page-1)))
		}
		if d.Page < pages-1 {
			nav = append(nav, b("Mais ›", "pag", strconv.Itoa(d.Page+1)))
		}
		kb = append(kb, nav)
	}
	grid := func(list []telegram.Button, each int) {
		for row := range slices.Chunk(list, each) {
			kb = append(kb, row)
		}
	}
	finish := func() (telegram.HTML, telegram.Keyboard, error) {
		if d.Note != "" {
			h += "\n\n" + tgWarn(d.Note)
		}
		var last []telegram.Button
		switch back := tgCampBack[d.Step]; {
		case d.Ask != "":
			return h, append(kb, []telegram.Button{b("‹ Voltar", "ir", d.Step)}), nil
		case d.Ready && slices.Contains(tgCampMain, d.Step):
			last = append(last, b("‹ Voltar à conferência", "ir", "resumo"))
		case back != "":
			last = append(last, b("‹ Voltar", "ir", back))
		}
		return h, append(kb, append(last, b("🚫 Descartar", "sair", ""))), nil
	}
	switch d.Ask {
	case "nome":
		ask(0, "Escreva o nome da campanha", "Até 100 caracteres.")
		return finish()
	case "busca":
		ask(0, "Escreva uma parte do nome do prédio", "")
		return finish()
	case "hora":
		ask(0, "Escreva a hora de começar", "Como 02:00.")
		return finish()
	case "hora-repetir":
		ask(0, "Escreva a hora de executar", "Como 08:00.")
		return finish()
	case "itens":
		ask(0, "Escreva quais", tgCampItemHint(d.F.Get("tipo")))
		return finish()
	}
	typ := d.F.Get("tipo")
	switch d.Step {
	case "tipo":
		ask(1, "O que ela leva?", "Só sai o que estiver aprovado no painel. Remover programa nasce na página do programa, no painel.")
		for _, x := range a.tgCampTypes() {
			one(b(x.Label, "tipo", x.Value))
		}
	case "itens":
		chosen := tgCampItems(d.F)
		list, err := a.tgCampItemChoices(ctx, typ, chosen)
		if err != nil {
			return "", nil, err
		}
		title := "Quais pacotes?"
		if typ == jobs.TypeWinUpdate {
			title = "Quais KBs?"
		}
		ask(1, title, "Os aprovados em Patch, os mais recentes na frente. Dá para marcar mais de um.")
		if len(list) == 0 {
			h += "\n\nNenhum aprovado em Patch agora."
		}
		var rows [][]telegram.Button
		for _, x := range list {
			rows = append(rows, []telegram.Button{b(mark(x.Selected, x.Label), "item", tgPick(x.Value))})
		}
		paged(rows)
		one(b("✍️ Escrever", "texto", "itens"))
		if len(chosen) > 0 {
			one(b(fmt.Sprintf("Pronto, com %d ›", len(chosen)), "itens-ok", ""))
		}
	case "programa":
		key, list, err := a.tgCampPrograms(ctx, typ)
		if err != nil {
			return "", nil, err
		}
		ask(1, "Qual programa?", "")
		if len(list) == 0 {
			h += "\nNenhum aprovado, com o arquivo já no servidor. Aprove em Programas de terceiros, no painel."
		}
		var rows [][]telegram.Button
		for _, x := range list {
			text := x.Label
			if x.Value == d.F.Get(key) {
				text = "• " + text
			}
			rows = append(rows, []telegram.Button{b(text, "prog", tgPick(x.Value))})
		}
		paged(rows)
	case "aviso":
		ask(1, "Quanto tempo de aviso antes de reiniciar?", "Só reinicia quem tem reinício pendente. Quem estiver usando vê o aviso na tela e pode salvar o trabalho.")
		var list []telegram.Button
		for _, m := range rebootDelays {
			list = append(list, b(durationLabel(m), "aviso", strconv.Itoa(m)))
		}
		grid(list, 2)
	case "onde", "andares", "piloto", "piloto-predio", "piloto-andares", "piloto-andar", "quando":
		o, err := a.deployOverview(tgScreenRead(ctx))
		if err != nil {
			return "", nil, err
		}
		places, without := tgDraftPlaces(o, d.F), tgUnlocated(o, d.F)
		chosen := "\n\nEscolhidos: " + tgPlaceText(places, without)
		switch d.Step {
		case "onde":
			ask(2, "Onde?", "Toque nos prédios, ou nos andares deles.")
			h += telegram.Plain(chosen)
			all, n, m := d.F.Get("todos") == "1", 0, 0
			var rows [][]telegram.Button
			needle := foldText(d.Q)
			order := slices.Clone(o.Buildings)
			slices.SortStableFunc(order, func(x, y deployBuilding) int { return cmp.Compare(y.Machines, x.Machines) })
			for _, x := range order {
				if x.Machines == 0 {
					continue
				}
				n, m = n+1, m+x.Machines
				if name := texto.PlaceName(x.Name); !all && (strings.Contains(foldText(x.Name), needle) || strings.Contains(foldText(name), needle)) {
					id := strconv.FormatInt(x.ID, 10)
					row := []telegram.Button{b(mark(slices.Contains(d.F["predio"], id), fmt.Sprintf("%s (%s)", telegram.ClipTo(name, 45), thousands(x.Machines))), "predio", id)}
					if slices.ContainsFunc(x.Floors, func(fl deployFloor) bool { return fl.Machines > 0 }) {
						text, floors := "Andares ›", 0
						for _, v := range d.F["andar"] {
							if strings.HasPrefix(v, id+"|") {
								floors++
							}
						}
						if floors > 0 {
							text = "☑️ " + counted(floors, "andar", "andares") + " ›"
						}
						row = append(row, b(text, "andares", id))
					}
					rows = append(rows, row)
				}
			}
			one(b(mark(all, fmt.Sprintf("Todos: %s, %s", counted(n, "prédio", "prédios"), counted(m, "equipamento", "equipamentos"))), "todos", ""))
			if d.Q != "" {
				h += telegram.Fmt("\nCom “%s” no nome: %d.", d.Q, len(rows))
			}
			paged(rows)
			if d.Q != "" {
				one(b("✖️ Limpar a busca", "limpar", ""))
			} else if !all && n > tgDraftPage {
				one(b("🔎 Buscar prédio", "texto", "busca"))
			}
			if o.Unlocated > 0 {
				one(b(mark(without > 0, fmt.Sprintf("Sem localização (%s)", thousands(o.Unlocated))), "sem", ""))
			}
			if len(places) > 0 || without > 0 {
				one(b("Pronto ›", "onde-ok", ""))
			}
		case "andares":
			x, ok := o.building(d.Building)
			if !ok {
				d.open("onde")
				return a.tgDraftScreen(ctx, d)
			}
			ask(2, "Quais andares de "+texto.PlaceName(x.Name)+"?", "Só entram os equipamentos com o andar identificado.")
			var rows [][]telegram.Button
			for _, fl := range x.Floors {
				if fl.Machines > 0 {
					rows = append(rows, []telegram.Button{b(mark(slices.Contains(d.F["andar"], fl.Value), fmt.Sprintf("%s (%s)", telegram.ClipTo(fl.Label, 45), thousands(fl.Machines))), "andar", tgPick(fl.Value))})
				}
			}
			paged(rows)
		case "piloto":
			ask(3, "Começar por um grupo pequeno?", "Recomendado: o piloto recebe primeiro, e o resto só sai se ele for bem.")
			h += telegram.Plain(chosen)
			if len(places) > 1 || (len(places) == 1 && without > 0) {
				one(b("🧪 Um prédio primeiro", "piloto", "predio"))
			}
			if len(tgWithFloors(places)) > 0 {
				one(b("🧪 Um andar primeiro", "piloto", "andar"))
			}
			one(b("Não, todos de uma vez", "piloto", "nao"))
		case "piloto-predio", "piloto-andares":
			cmd := "pp"
			ask(3, "Qual prédio vai primeiro?", "")
			if d.Step == "piloto-andares" {
				cmd, places = "pab", tgWithFloors(places)
				ask(3, "O andar piloto fica em qual prédio?", "")
			}
			slices.Reverse(places) // os menores na frente: é o que se quer de um piloto
			var rows [][]telegram.Button
			for _, p := range places {
				rows = append(rows, []telegram.Button{b(fmt.Sprintf("%s (%s)", telegram.ClipTo(texto.PlaceName(p.b.Name), 45), thousands(p.machines)), cmd, strconv.FormatInt(p.b.ID, 10))})
			}
			paged(rows)
		case "piloto-andar":
			ask(3, "Qual andar vai primeiro?", "")
			var rows [][]telegram.Button
			for _, p := range places {
				if p.b.ID == d.Building {
					h += "\n" + telegram.Plain(texto.PlaceName(p.b.Name))
					for _, fl := range p.floors {
						rows = append(rows, []telegram.Button{b(fmt.Sprintf("%s (%s)", telegram.ClipTo(fl.Label, 45), thousands(fl.Machines)), "pa", tgPick(fl.Value))})
					}
				}
			}
			paged(rows)
		case "quando":
			ask(4, "Quando cada computador recebe?", "")
			one(b("⚡ Assim que falar com o servidor", "quando", "prazo"))
			var missing []string
			for _, p := range places {
				if p.b.WindowState != "ok" {
					missing = append(missing, texto.PlaceName(p.b.Name))
				}
			}
			switch {
			case without > 0:
				h += "\n" + tgHint("Com equipamentos sem localização, não dá para usar a janela de cada prédio.")
			case len(missing) > 0:
				h += "\n" + tgHint("Para usar a janela de cada prédio, falta cadastrá-la em: "+joinMore(missing, 5)+" (Automação › Prédios e implantação, no painel).")
			default:
				one(b("🏢 Na janela de cada prédio", "quando", "janela"))
			}
			one(b("🕑 Em horário fixo, todo dia", "quando", "horario"))
		}
	case "observacao":
		ask(3, "Quanto tempo observar o piloto antes de seguir?", "Conta depois que o último do piloto terminar. Com falhas, a campanha pausa e espera você.")
		var list []telegram.Button
		for _, x := range observeHours {
			list = append(list, b(texto.Capital(hoursLabel(x)), "obs", strconv.Itoa(x)))
		}
		grid(list, 2)
	case "prazo":
		ask(4, "Até quando esperar cada computador?", "Quem não falar com o servidor nesse prazo conta como falha, e dá para reenviar.")
		var list []telegram.Button
		for _, x := range ttlHours {
			list = append(list, b(texto.Capital(hoursLabel(x)), "prazo", strconv.Itoa(x)))
		}
		grid(list, 3)
	case "hora":
		ask(4, "A que horas?", "Vale para todos os prédios, todo dia, até a campanha terminar. O computador precisa estar ligado.")
		var list []telegram.Button
		for _, x := range tgCampHours {
			list = append(list, b(x, "hora", strings.ReplaceAll(x, ":", "")))
		}
		grid(list, 4)
		one(b("✍️ Outra hora", "texto", "hora"))
	case "duracao":
		ask(4, "Por quanto tempo, a partir das "+d.F.Get("hora")+"?", "")
		var list []telegram.Button
		for _, m := range windowDurations {
			list = append(list, b(durationLabel(m), "dur", strconv.Itoa(m)))
		}
		grid(list, 3)
	case "opcoes":
		ask(0, "Opções", "Todas têm um padrão seguro: mude só o que precisar.")
		n, _ := strconv.Atoi(d.F.Get("reenvios"))
		one(b("🔁 Reenviar sozinho: "+tgResendText(n), "ir", "reenvios"))
		timed := d.F.Get("quando") != "prazo"
		if typ == jobs.TypeThirdParty || typ == campaign.TypeThirdPartyAll {
			if timed {
				one(b("📦 Programa aberto: "+tgCloseText(d.F.Get("fechar")), "ir", "fechar"))
			}
		}
		if timed {
			one(b(mark(d.F.Get("ligar") == "1", "Ligar pela rede antes, e desligar depois"), "liga", "ligar"))
		} else {
			h += "\n\n" + tgHint("Ligar pela rede, e fechar o programa aberto, só com a janela do prédio ou o horário fixo.")
		}
		// Ligada numa campanha antiga e proibida depois: o botão continua, para dar para desligar.
		if (typ == jobs.TypeWinUpdate || typ == campaign.TypeOSAll) && (a.microsoftAllowed() || d.F.Get("microsoft") == "1") {
			one(b(mark(d.F.Get("microsoft") == "1", "Buscar na Microsoft se o WSUS falhar"), "liga", "microsoft"))
		}
	case "reenvios":
		ask(0, "Reenviar sozinho a quem falhar?", "Vale para o que expirou ou falhou. A campanha só pausa depois da última tentativa.")
		for _, n := range resendChoices {
			one(b(texto.Capital(tgResendText(n)), "reenvios", strconv.Itoa(n)))
		}
	case "fechar":
		ask(0, "Se o programa estiver aberto?", "Fechar avisa quem está usando; o que não for salvo se perde. No Mac, com algo por salvar, nada fecha.")
		one(b("Esperar a pessoa fechar", "fechar", "0"))
		for _, m := range rebootDelays {
			one(b("Fechar, com aviso de "+durationLabel(m), "fechar", strconv.Itoa(m)))
		}
	case "repetir":
		ask(0, "Repetir de quanto em quanto tempo?", "Cada vez refaz a lista de equipamentos e começa de novo pelo piloto.")
		one(b("Não repetir", "repetir", ""))
		one(b("🔁 Toda semana", "repetir", campaign.RepeatWeekly))
		one(b("🔁 Todo mês, num dia", "repetir", campaign.RepeatMonthly))
		one(b("🔁 Depois das correções da Microsoft", "repetir", campaign.RepeatPatch))
	case "repetir-dias":
		ask(0, "Em quais dias da semana?", "")
		var list []telegram.Button
		for _, x := range dayValues {
			list = append(list, b(mark(slices.Contains(d.F["repetir_dia"], x.Value), x.Label), "rdia", x.Value))
		}
		grid(list, 4)
		one(b("Pronto ›", "rdia-ok", ""))
	case "repetir-mes":
		ask(0, "Em qual dia do mês?", "")
		var list []telegram.Button
		for x := 1; x <= campaign.MaxRepeatDay; x++ {
			list = append(list, b(strconv.Itoa(x), "rmes", strconv.Itoa(x)))
		}
		grid(list, 7)
	case "repetir-patch":
		ask(0, "Quantos dias depois da segunda terça-feira?", "É o dia em que a Microsoft publica as correções do mês. 0 é no próprio dia.")
		var list []telegram.Button
		for x := 0; x <= campaign.MaxPatchDays; x++ {
			list = append(list, b(strconv.Itoa(x), "rpatch", strconv.Itoa(x)))
		}
		grid(list, 5)
	case "repetir-hora":
		ask(0, "A que horas ela executa?", "")
		var list []telegram.Button
		for _, x := range tgCampHours {
			list = append(list, b(x, "rhora", strings.ReplaceAll(x, ":", "")))
		}
		grid(list, 4)
		one(b("✍️ Outra hora", "texto", "hora-repetir"))
	case "repetir-mais":
		ask(0, "Mais alguma coisa na repetição?", "")
		one(b(mark(d.F.Get("repetir_todos") == "1", "Levar também os prédios novos"), "liga", "repetir_todos"))
		one(b(mark(d.F.Get("repetir_depois") == "1", "Não executar agora, só na data"), "liga", "repetir_depois"))
		one(b("Pronto ›", "ir", "resumo"))
	default:
		return a.tgDraftSummary(ctx, d, b)
	}
	return finish()
}

func tgResendText(n int) string {
	if n == 0 {
		return "não"
	}
	return "até " + counted(n, "vez", "vezes")
}

func tgCloseText(minutes string) string {
	if m, _ := strconv.Atoi(minutes); m > 0 {
		return "fecha com aviso de " + durationLabel(m)
	}
	return "espera a pessoa fechar"
}

// tgCampOptions: as opções fora do padrão, em uma linha cada.
func tgCampOptions(c campaign.Campaign) (out []string) {
	if c.AutoResend > 0 {
		out = append(out, "reenvia sozinho a quem falhar, "+tgResendText(c.AutoResend))
	}
	if c.CloseDelay > 0 {
		out = append(out, "fecha o programa aberto, com aviso de "+durationLabel(int(c.CloseDelay/time.Minute)))
	}
	if c.Wake {
		out = append(out, "liga pela rede antes, e desliga depois")
	}
	if c.MicrosoftFallback {
		out = append(out, "busca na Microsoft se o WSUS falhar")
	}
	return out
}

// tgCampName: o nome sugerido, com o que ela leva e a data.
func (a *api) tgCampName(ctx context.Context, f url.Values) (string, error) {
	typ := f.Get("tipo")
	name := map[string]string{campaign.TypeOSAll: "Atualizações do sistema", campaign.TypeThirdPartyAll: "Programas aprovados",
		jobs.TypeReboot: "Reinício pendente", jobs.TypeRescan: "Buscar atualizações"}[typ]
	switch typ {
	case jobs.TypeWinUpdate, jobs.TypeUpdate:
		name = map[string]string{jobs.TypeWinUpdate: "Windows: ", jobs.TypeUpdate: "Linux: "}[typ] + joinMore(tgCampItems(f), 2)
	case jobs.TypeThirdParty, jobs.TypeInstall:
		key, list, err := a.tgCampPrograms(ctx, typ)
		if err != nil {
			return "", err
		}
		for _, x := range list {
			if x.Value == f.Get(key) {
				name = x.Label
			}
		}
	}
	name = telegram.ClipTo(cmp.Or(name, "Campanha"), 85)
	if f.Get("repetir") != "" {
		return name, nil // vale para todas as vezes
	}
	return name + " · " + a.now().In(a.tgLocation()).Format("02/01"), nil
}

// tgDraftSummary: a conferência. Os números são os da criação, calculados no servidor agora.
func (a *api) tgDraftSummary(ctx context.Context, d *tgDraft, b func(text, cmd, arg string) telegram.Button) (h telegram.HTML, kb telegram.Keyboard, err error) {
	d.Step, d.Ready, d.Seen = "resumo", true, ""
	if !d.Named {
		name, err := a.tgCampName(ctx, d.F)
		if err != nil {
			return "", nil, err
		}
		d.F.Set("nome", name)
	}
	p, err := a.planCampaign(ctx, d.F)
	if err != nil {
		return "", nil, err
	}
	h = telegram.Fmt("📋 <b>Confira a campanha</b>\n\n<b>%s</b>", d.F.Get("nome"))
	edit := telegram.Keyboard{{b("O que leva", "ir", "tipo"), b("Onde", "ir", "onde")}, {b("Piloto", "ir", "piloto"), b("Quando", "ir", "quando")},
		{b("⚙️ Opções", "ir", "opcoes"), b("🔁 Repetir", "ir", "repetir")}, {b("✏️ Nome", "texto", "nome"), b("🚫 Descartar", "sair", "")}}
	if d.Note != "" {
		h += "\n\n" + tgWarn(d.Note)
	}
	if p.Problem != "" {
		return h + "\n\n" + tgWarn(p.Problem) + "\n\n" + tgHint("Mude pelos botões e confira de novo."), edit, nil
	}
	v, err := a.campaignConfirm(ctx, p)
	if err != nil {
		return "", nil, err
	}
	a.confirmRepeat(&v, p, d.Gone)
	d.Seen = p.digest()
	c := p.C
	what := cmp.Or(c.Target(), typeLabel(c.Type))
	if c.Type == jobs.TypeInstall {
		what = strings.TrimPrefix(v.ProgramL, "programa: ") + ", nos computadores com Linux"
	}
	where := make([]string, len(v.Scope.Buildings))
	for i, x := range v.Scope.Buildings {
		where[i] = fmt.Sprintf("%s (%s)", texto.PlaceName(x.Name), thousands(x.Total))
	}
	if n := v.Scope.UnlocatedN; n > 0 {
		where = append(where, fmt.Sprintf("sem localização (%s)", thousands(n)))
	}
	h += telegram.Fmt("\n\n<b>Leva:</b> %s\n<b>Onde:</b> %s: %s", texto.Clip(what, 400), counted(v.Scope.Total, "equipamento", "equipamentos"), joinMore(where, 6))
	for i, s := range v.Scope.Stages {
		if len(v.Scope.Stages) > 1 {
			h += telegram.Fmt("\n   %dº: %s, %s", i+1, s.Label, thousands(s.Machines))
		}
		if s.Preview != "" {
			h += telegram.Fmt("\n   <i>hoje: %s</i>", texto.Clip(s.Preview, 200))
		}
		if s.Pilot {
			h += telegram.Fmt("\n   <i>depois, %s</i>", strings.Replace("observa por "+v.ObserveL, "observa por sem", "sem", 1))
		}
	}
	h += telegram.Fmt("\n<b>Quando:</b> %s", tgCampWhen(c))
	if l := tgCampOptions(c); len(l) > 0 {
		h += telegram.Fmt("\n<b>Opções:</b> %s", strings.Join(l, "; "))
	}
	if v.RepeatL != "" {
		h += telegram.Fmt("\n<b>Repete:</b> %s", v.RepeatL)
		if p.Form.Repeat.Later {
			h += "\n   <i>agora nada sai: só na data</i>"
		}
	}
	warns, err := a.tgCampWarns(ctx, p, v, d.F.Get("parar") == "1")
	if err != nil {
		return "", nil, err
	}
	if len(d.Gone) > 0 {
		warns = append(warns, "Não existem mais, e ficaram de fora: "+joinMore(d.Gone, 6)+".")
	}
	if len(warns) > 0 {
		h += "\n"
	}
	for _, w := range warns {
		h += "\n" + tgWarn(w)
	}
	h += "\n\n" + tgHint("Nada saiu ainda. Criar pede o código do autenticador.")
	kb = telegram.Keyboard{{b("✅ Criar a campanha", "criar", "")}}
	if v.Ahead != nil {
		on, text := d.F.Get("parar") == "1", "◻️ Só a campanha leva: parar o envio sozinho"
		if on {
			text = "☑️ Só a campanha leva: parar o envio sozinho"
		}
		kb = append(kb, []telegram.Button{b(text, "liga", "parar")})
	} else {
		d.F.Del("parar")
	}
	return h, append(kb, edit...), nil
}

// tgCampWarns: o que a pessoa precisa saber antes de criar, em uma linha cada.
func (a *api) tgCampWarns(ctx context.Context, p campaignPlan, v campaignConfirmView, stop bool) (out []string, err error) {
	c := p.C
	if c.Scope.Pilot == nil && v.Scope.Total > 1 {
		out = append(out, "Sem piloto: todos recebem na primeira liberação.")
	}
	if c.Type == jobs.TypeReboot && !c.UseWindow && c.Daily == nil {
		out = append(out, "Cada computador reinicia assim que receber, em qualquer horário. Prefira a janela ou o horário fixo.")
	}
	if len(v.Scope.Excluded) > 0 {
		out = append(out, "Os equipamentos com o andar em conflito ficaram de fora dos andares escolhidos.")
	}
	if len(c.Sources) > 0 {
		approvals, err := a.store.PatchApprovals(ctx)
		if err != nil {
			return nil, err
		}
		if l := unapprovedSources(c, approvals); len(l) > 0 {
			out = append(out, "Sem aprovação em Patch, ninguém recebe hoje: "+joinMore(l, 6)+".")
		}
	}
	if v.Ahead != nil {
		text := "Já vai sozinho, sem esperar a campanha nem o piloto: " + v.Ahead.Names + "."
		if stop {
			text = "Ao criar, deixa de ir sozinho, em todo o parque: " + v.Ahead.Names + "."
		}
		out = append(out, text)
	}
	if p.Form.repeat != nil {
		switch c.Type {
		case jobs.TypeUpdate, jobs.TypeWinUpdate:
			out = append(out, "A repetição leva sempre estas mesmas atualizações. Para levar as novas a cada vez, escolha todas as atualizações do sistema.")
		case jobs.TypeThirdParty:
			out = append(out, "A repetição leva sempre esta mesma versão. Para levar a mais nova a cada vez, escolha todos os programas aprovados.")
		}
	}
	if p.Repeating != nil {
		out = append(out, "A campanha de origem repete "+p.Repeating.String()+": as próximas vezes levam o que for mudado aqui.")
	}
	return out, nil
}

// --- Criar ----------------------------------------------------------------------------------

// tgDraftCreate: o toque em Criar. Fica à espera do código, com os campos e os equipamentos que a tela mostrou.
func (a *api) tgDraftCreate(ctx context.Context, c *telegram.Client, l store.TelegramLink, who int64, d tgDraft) {
	if d.Step != "resumo" || d.Seen == "" {
		a.tgDraftShow(ctx, c, who, d)
		return
	}
	st, now := a.tgStateNow(), a.now()
	st.saveDraft(who, d, now)
	act := tgAction{Kind: tgCampCreate, A: d.Seen, B: d.ID, Form: d.F, Label: "Criar a campanha " + d.F.Get("nome"), Expires: now.Add(tgListTTL)}
	st.mu.Lock()
	st.waits[who] = tgWait{Action: act, ChatID: d.Chat, MsgID: d.Msg, Expires: now.Add(tgOTPWait)}
	st.mu.Unlock()
	a.tgEdit(ctx, c, d.Chat, d.Msg, tgCard(act.Label, telegram.Fmt("🔑 Para criar como <b>%s</b>, envie o <b>código de 6 dígitos</b> do autenticador (a mensagem será apagada).\n", l.Username)+tgHint("/cancelar desiste.")),
		telegram.Keyboard{{{Text: "‹ Voltar à conferência", Data: "w:" + d.ID + ":ir:resumo"}}})
}

// tgCampCreateRun cria, com o código já conferido. O que mudou desde a conferência volta para ela.
func (a *api) tgCampCreateRun(ctx context.Context, l store.TelegramLink, tg int64, act tgAction) (string, telegram.Keyboard) {
	again := telegram.Keyboard{{{Text: "Conferir de novo", Data: "w:" + act.B + ":ir:resumo"}}}
	if a.jobKey == nil {
		return "Nada foi criado: o servidor está sem a chave de jobs.", nil
	}
	p, err := a.planCampaign(ctx, act.Form)
	switch {
	case err != nil:
		a.logger.Error("Telegram: conferir a campanha", "error", err)
		return "Nada foi criado: não deu para conferir a campanha agora. Tente de novo em instantes.", again
	case p.Problem != "":
		return "Nada foi criado. " + p.Problem, again
	case p.digest() != act.A:
		return "Nada foi criado: os equipamentos mudaram desde a conferência. Veja como ficou e confirme.", again
	}
	who := a.telegramActor(ctx, l)
	id, repeatErr, err := a.createCampaign(ctx, who, p)
	if err != nil {
		a.logger.Error("Telegram: criar a campanha", "error", err)
		return "Erro ao gravar: veja em /campanhas se ela foi criada, antes de tentar de novo.", nil
	}
	a.tgStateNow().dropDraft(tg, act.B)
	a.chromeStale()
	out := fmt.Sprintf("Criada por %s: nº %d, com %s.", l.Username, id, counted(len(p.Targets), "equipamento", "equipamentos"))
	rep := p.Form.repeat
	if rep == nil || !p.Form.Repeat.Later {
		out += " A primeira etapa sai no próximo minuto, " + tgCampWhen(p.C) + "."
	}
	switch {
	case repeatErr != nil:
		out += " A repetição não foi gravada: ligue-a na página da campanha, no painel."
	case rep != nil:
		out += " Repete " + rep.String() + "; a próxima em " + a.stamp(rep.Next(a.now())) + "."
	}
	if act.Form.Get("parar") == "1" {
		// Depois de criar: se isto falhar, o que já ia sozinho continua indo, e ninguém fica sem.
		if n, err := a.stopAhead(ctx, who, p.C); err != nil {
			a.logger.Error("Telegram: parar a entrega", "error", err, "campaign_id", id)
			out += " O envio sozinho não parou: pare-o em Patch, no painel."
		} else if n > 0 {
			out += " " + counted(n, "atualização deixou de ir sozinha", "atualizações deixaram de ir sozinhas") + "."
		}
	}
	return out, telegram.Keyboard{{tgCampOpen("Acompanhar", id)}}
}
