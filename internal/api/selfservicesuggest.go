package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
)

// Sugestões de programa no painel: o que os usuários não acharam na loja da Central de
// software, em Automação › Autoatendimento. O admin responde (vamos avaliar, incluído ou
// recusado, com a nota que o usuário vê).

const (
	ssSuggestOpen     = 100 // sugestões esperando a resposta final, mostradas de uma vez
	ssSuggestAnswered = 20  // respondidas recentes, mostradas embaixo
)

type ssSuggestRow struct {
	ID                              int64
	When, User, UserName, MachineID string
	Short, Name, Program, Detail    string
	State, Label, Class, Note       string
	AnsweredBy, AnsweredWhen        string
	Open                            bool
}

type optAnswer struct{ Value, Label string }

// ssSuggestClass: a cor do estado, com as classes dos jobs.
func ssSuggestClass(state string) string {
	switch state {
	case protocol.SuggestionAdded:
		return "concluido"
	case protocol.SuggestionRefused:
		return "falhou"
	case protocol.SuggestionReviewing:
		return "entregue"
	default:
		return "adiado"
	}
}

// ssSuggestions monta as linhas: as que esperam a resposta final e as respondidas recentes.
func (a *api) ssSuggestions(r *http.Request, names map[string]string, person func(string) string) ([]ssSuggestRow, int, error) {
	open, err := a.store.SelfServiceSuggestions(r.Context(), store.SuggestionFilter{Open: true, Limit: ssSuggestOpen})
	if err != nil {
		return nil, 0, err
	}
	recent, err := a.store.SelfServiceSuggestions(r.Context(), store.SuggestionFilter{Limit: ssSuggestOpen + ssSuggestAnswered})
	if err != nil {
		return nil, 0, err
	}
	now, loc := a.now(), a.panelLocation()
	list := open
	answered := 0
	for _, s := range recent {
		if !protocol.SuggestionOpen(s.State) && answered < ssSuggestAnswered {
			list = append(list, s)
			answered++
		}
	}
	rows := make([]ssSuggestRow, 0, len(list))
	news := 0
	for _, s := range list {
		row := ssSuggestRow{ID: s.ID, When: ago(now.Sub(s.CreatedAt)), User: s.Account, UserName: person(s.Account), MachineID: s.MachineID,
			Short: short(s.MachineID), Name: "—", Program: s.Name, Detail: s.Detail, State: s.State, Label: selfservice.SuggestionLabel(s.State),
			Class: ssSuggestClass(s.State), Note: s.Note, AnsweredBy: s.AnsweredBy, Open: protocol.SuggestionOpen(s.State)}
		if n, ok := names[s.MachineID]; ok {
			row.Name = n
		}
		if s.AnsweredAt != nil {
			row.AnsweredWhen = s.AnsweredAt.In(loc).Format("02/01 15:04")
		}
		if s.State == protocol.SuggestionNew {
			news++
		}
		rows = append(rows, row)
	}
	return rows, news, nil
}

// ssAnswers: as respostas do formulário.
func ssAnswers() []optAnswer {
	out := make([]optAnswer, 0, len(selfservice.SuggestionAnswers))
	for _, x := range selfservice.SuggestionAnswers {
		out = append(out, optAnswer{x.State, x.Label})
	}
	return out
}

// answerSuggestionAction: POST /painel/autoatendimento/sugestoes/{id}/responder (admin).
func (a *api) answerSuggestionAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	sug, found, err := a.store.SelfServiceSuggestionByID(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler a sugestão", err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	state := r.PostFormValue("resposta")
	note := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("nota"), "\r\n", "\n"))
	fail := func(why string) {
		b := a.baseFor(r.Context(), s, "Autoatendimento", "autoatendimento")
		b.Error = fmt.Sprintf("Sugestão nº %d: %s", id, why)
		a.renderSSReport(w, r, http.StatusUnprocessableEntity, b)
	}
	if err := selfservice.CheckAnswer(state, note); err != nil {
		fail(err.Error())
		return
	}
	err = a.store.AnswerSelfServiceSuggestion(r.Context(), id, state, s.Username, note, a.now())
	if errors.Is(err, store.ErrSuggestionAnswered) {
		fail("já foi respondida (incluído ou recusado); a resposta final não muda")
		return
	}
	if err != nil {
		a.internalError(w, r, "responder a sugestão", err)
		return
	}
	a.audit(r, s, "autoatendimento.sugestao_resposta", sug.MachineID,
		fmt.Sprintf("sugestão %d · %s · de %s · %s · %s", id, sug.Name, sug.Account, selfservice.SuggestionLabel(state), dash(note)))
	http.Redirect(w, r, "/painel/autoatendimento?msg=sugestao#sugestoes", http.StatusSeeOther)
}
