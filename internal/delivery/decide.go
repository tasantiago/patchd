// Package delivery leva sozinho a cada computador o que a TI aprovou (docs/entrega-automatica.md): no contato dele com o servidor, o que está
// aprovado e pendente ali vira um job na mesma resposta. Quem monta e assina o job são as regras das campanhas (campaign.Engine); aqui se
// decide se é hora: um pedido de cada vez, as novas tentativas, e a parada quando a mesma correção falha em muitos computadores.
package delivery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

// Quando entregar (o parâmetro da tela, um para as estações e outro para os servidores).
const (
	ModeContact = "contato" // no próximo contato do computador
	ModeWindow  = "janela"  // na janela de manutenção do prédio dele
	ModeManual  = "manual"  // só quando alguém pede
)

// Novas tentativas.
const (
	// RetryAfter: depois de uma falha, ou de um job que deu certo e não resolveu tudo.
	RetryAfter = 24 * time.Hour
	// MaxFailures: falhas da mesma aprovação num computador; depois, a entrega espera alguém olhar.
	MaxFailures = 3
	// TTL: o prazo do job sem janela. Ele sai na resposta do contato, e o agente já o recebe.
	TTL = 24 * time.Hour
)

// Types: os tipos de job da entrega: os do sistema (um em aberto segura os outros) e o dos programas.
var (
	SystemTypes = []string{jobs.TypeUpdate, jobs.TypeWinUpdate, jobs.TypeMacUpdate}
	AppTypes    = []string{jobs.TypeThirdParty}
)

// Decision é a resposta para um computador: sai agora (Why vazio), ou por que não e quando se tenta de novo.
type Decision struct {
	Why  string
	At   time.Time // zero: não tenta mais sozinho
	Stop bool      // parou, e só volta com uma aprovação nova ou alguém mandando
}

// Decide olha os jobs do mesmo fim num computador, do mais novo para o mais antigo: os em aberto, de quem for, e os da entrega. wants é o que
// iria agora (Keys); since, a mais nova das aprovações envolvidas: o que a entrega tentou antes dela não conta.
func Decide(past []store.DeliveryJob, wants []string, since, now time.Time) Decision {
	var last *store.DeliveryJob
	failures, postponed, counting := 0, 0, true
	for i, j := range past {
		if !jobs.Final(j.State) {
			return Decision{Why: fmt.Sprintf("o job %d está em andamento", j.ID), At: j.NotAfter}
		}
		if !counting || !tried(j, since) {
			continue
		}
		if last == nil {
			last = &past[i]
		}
		switch j.State {
		case jobs.StateFailed, jobs.StateRejected, jobs.StateExpired:
			failures++
		case jobs.StatePostponed:
			postponed++
		case jobs.StateDone:
			counting = false // o que falhou antes de dar certo não conta
		}
	}
	if last == nil {
		return Decision{}
	}
	end := last.CreatedAt
	if last.FinishedAt != nil {
		end = *last.FinishedAt
	}
	wait := func(why string, at time.Time) Decision {
		if now.Before(at) {
			return Decision{Why: why, At: at}
		}
		return Decision{}
	}
	switch {
	case last.State == jobs.StateCanceled:
		return Decision{Why: fmt.Sprintf("o job %d foi %s", last.ID, last.Detail), Stop: true}
	case last.State == jobs.StatePostponed && postponed >= campaign.MaxAttempts && last.Unblocked == nil: // daí em diante, uma vez por dia
		return wait(fmt.Sprintf("adiado %d vezes; a última: %s", postponed, last.Detail), end.Add(RetryAfter))
	case last.State == jobs.StatePostponed:
		at := campaign.RetryAt(campaign.JobState{State: last.State, Detail: last.Detail, FinishedAt: last.FinishedAt, Unblocked: last.Unblocked}, now)
		return wait("adiado: "+last.Detail, at)
	case failures >= MaxFailures:
		return Decision{Why: fmt.Sprintf("não deu certo %d vezes; a última, no job %d: %s", failures, last.ID, last.Detail), Stop: true}
	case last.State == jobs.StateFailed || last.State == jobs.StateRejected:
		return wait(fmt.Sprintf("o job %d não deu certo: %s", last.ID, last.Detail), end.Add(RetryAfter))
	case last.State == jobs.StateExpired: // o computador saiu do ar no meio: agora ele voltou
		return Decision{}
	}
	// Deu certo (ou foi dispensado) e ainda há o que levar: o que não estava naquele job vai já.
	if had := KeysOf(last); slices.ContainsFunc(wants, func(k string) bool { return !slices.Contains(had, k) }) {
		return Decision{}
	}
	return wait(fmt.Sprintf("o job %d terminou, e a pendência continua na avaliação", last.ID), end.Add(RetryAfter))
}

// tried: a entrega tentou com as aprovações de agora.
func tried(j store.DeliveryJob, since time.Time) bool {
	return j.CreatedBy == store.DeliveryAuthor && !j.CreatedAt.Before(since) && !(j.State == jobs.StateCanceled && j.Detail == store.DeliveryChanged)
}

// A parada: dos últimos brakeWindow resultados da mesma correção no parque, pelo menos brakeFailures falharam, e são metade ou mais.
const (
	brakeWindow   = 20
	brakeFailures = 5
)

// Brake é a conta de uma entrega. Held: falha demais, e para.
type Brake struct {
	Held bool
	store.DeliveryStop
}

// Result é um job da entrega com o que ele levou.
type Result struct {
	store.DeliveryJob
	Keys []string
}

// Results lê o que cada job levou.
func Results(list []store.DeliveryJob) []Result {
	out := make([]Result, len(list))
	for i := range list {
		out[i] = Result{list[i], KeysOf(&list[i])}
	}
	return out
}

// Check olha os resultados da entrega no parque, do mais novo para o mais antigo, desde a aprovação: só os jobs que levaram o que covers diz, e
// o último de cada computador, que pode ter tentado mais de uma vez.
func Check(results []Result, covers func(keys []string) bool, since time.Time) (b Brake) {
	reasons, seen := map[string]int{}, map[string]bool{}
	for _, j := range results {
		if b.Total == brakeWindow {
			break
		}
		failed := j.State == jobs.StateFailed || j.State == jobs.StateRejected
		if !failed && j.State != jobs.StateDone || seen[j.MachineID] || !tried(j.DeliveryJob, since) || !covers(j.Keys) {
			continue
		}
		seen[j.MachineID] = true
		b.Total++
		if !failed {
			continue
		}
		b.Failed++
		if reasons[j.Detail]++; b.Reason == "" || reasons[j.Detail] > reasons[b.Reason] {
			b.Reason = j.Detail
		}
	}
	b.Held = b.Failed >= brakeFailures && b.Failed*2 >= b.Total
	return b
}

// StopText: por que a entrega parou.
func StopText(s store.DeliveryStop) string {
	return fmt.Sprintf("a entrega parou sozinha: %d dos últimos %d computadores não conseguiram (%s)", s.Failed, s.Total, s.Reason)
}

var kbName = regexp.MustCompile(`KB[0-9]{4,8}`)

// TypeOf: o tipo do job que leva a correção de um item aprovado em Patch. A do Windows diz o KB, a do Mac é a de uma CVE, e a do Linux é a de
// um pacote.
func TypeOf(item, fixedIn string) string {
	switch {
	case kbName.MatchString(fixedIn):
		return jobs.TypeWinUpdate
	case strings.HasPrefix(item, "CVE-"):
		return jobs.TypeMacUpdate
	}
	return jobs.TypeUpdate
}

// FixName: a correção de um item, pelo nome. No Windows é o KB e no Mac é a versão, e uma só fecha muitas CVEs; no Linux, ela é do pacote.
func FixName(item, fixedIn string) string {
	switch TypeOf(item, fixedIn) {
	case jobs.TypeWinUpdate:
		return strings.Join(kbName.FindAllString(fixedIn, -1), ", ")
	case jobs.TypeMacUpdate:
		return "macOS " + fixedIn
	}
	return item + " " + fixedIn
}

// Covers: um job com essas chaves leva a correção do item. No Linux vale a versão: o pacote do job é o instalado, que nem sempre tem o nome da
// fonte aprovada (a curl instala a libcurl4).
func Covers(item, fixedIn string, keys []string) bool { return covering(item, fixedIn)(keys) }

func covering(item, fixedIn string) func(keys []string) bool {
	if fixedIn == "" {
		return func([]string) bool { return false }
	}
	has := func(k string) bool { return strings.HasSuffix(k, " "+fixedIn) }
	switch TypeOf(item, fixedIn) {
	case jobs.TypeWinUpdate:
		kbs := kbName.FindAllString(fixedIn, -1)
		has = func(k string) bool { return slices.Contains(kbs, k) }
	case jobs.TypeMacUpdate:
		has = func(k string) bool { return strings.Contains(k, fixedIn) }
	}
	return func(keys []string) bool { return slices.ContainsFunc(keys, has) }
}

// Mark: o que todo job que leva a correção traz escrito no pedido, para o banco só devolver os dela: o número do KB ou a versão. Vazio: não dá
// para dizer (mais de um KB), e vêm todos do tipo.
func Mark(fixedIn string) string {
	switch kbs := kbName.FindAllString(fixedIn, 2); len(kbs) {
	case 0:
		return fixedIn
	case 1:
		return strings.TrimPrefix(kbs[0], "KB")
	}
	return ""
}

// KeysOf: o que um job levou.
func KeysOf(j *store.DeliveryJob) []string {
	var p jobs.Job
	if json.Unmarshal([]byte(j.Payload), &p) != nil {
		return nil
	}
	return Keys(j.Type, p.Params)
}

// Keys: o que os parâmetros levam: o pacote e a versão, o KB, a atualização do macOS, o programa e a versão.
func Keys(typ string, params json.RawMessage) []string {
	switch typ {
	case jobs.TypeUpdate:
		p, _ := jobs.ParseUpdateParams(params)
		out := make([]string, len(p.Packages))
		for i, pk := range p.Packages {
			out[i] = pk.Name + " " + pk.MinVersion
		}
		return out
	case jobs.TypeWinUpdate:
		p, _ := jobs.ParseWinUpdateParams(params)
		return p.Labels()
	case jobs.TypeMacUpdate:
		p, _ := jobs.ParseMacUpdateParams(params)
		return p.Labels()
	case jobs.TypeThirdParty:
		if p, err := jobs.ParseThirdPartyParams(params); err == nil {
			return []string{p.App + " " + p.Version}
		}
	}
	return nil
}
