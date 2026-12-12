package selfservice

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Sugestões de programa: o usuário que não acha o programa na loja sugere à TI. Nada é
// instalado: a sugestão fica guardada até a TI responder no painel.

// SuggestOutcome é o resultado da sugestão, para a auditoria e o log.
type SuggestOutcome struct {
	Response protocol.SelfServiceResponse
	ID       int64  // a sugestão gravada (0: não gravada)
	Why      string // o motivo de não gravar
}

// Suggest grava a sugestão do usuário, conferida (protocol.SelfServiceSuggestion.Check). Não
// grava a repetida (o mesmo nome, de quem ainda espera a resposta) nem passa de
// protocol.MaxOpenSuggestions sem resposta final por conta.
func (s *Service) Suggest(ctx context.Context, machineID string, sug protocol.SelfServiceSuggestion) (SuggestOutcome, error) {
	if s.Manifest == nil {
		return SuggestOutcome{}, ErrOff
	}
	mine, err := s.Store.SelfServiceSuggestions(ctx, accountScope(machineID, sug.Account, 100))
	if err != nil {
		return SuggestOutcome{}, err
	}
	refuse := func(why, msg string) (SuggestOutcome, error) {
		return SuggestOutcome{Why: why, Response: protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: msg}}, nil
	}
	open := 0
	for _, m := range mine {
		if !protocol.SuggestionOpen(m.State) {
			continue
		}
		open++
		if strings.EqualFold(m.Name, sug.Name) {
			return refuse(fmt.Sprintf("repetida (sugestão %d)", m.ID),
				fmt.Sprintf("Você já sugeriu %s. A equipe de TI ainda vai responder; acompanhe em Minhas sugestões.", m.Name))
		}
	}
	if open >= protocol.MaxOpenSuggestions {
		return refuse("sugestões demais sem resposta",
			fmt.Sprintf("Você já tem %d sugestões esperando a equipe de TI. Quando ela responder, você pode sugerir outras.", open))
	}
	fromMachine, err := s.Store.SelfServiceSuggestions(ctx, store.SuggestionFilter{Open: true, MachineID: machineID,
		Limit: protocol.MaxOpenSuggestionsPerMachine})
	if err != nil {
		return SuggestOutcome{}, err
	}
	if len(fromMachine) >= protocol.MaxOpenSuggestionsPerMachine {
		return refuse(fmt.Sprintf("sugestões demais sem resposta vindas desta máquina (%d)", len(fromMachine)),
			"Este computador já mandou muitas sugestões que a equipe de TI ainda não respondeu. Tente de novo depois que ela responder.")
	}
	id, err := s.Store.CreateSelfServiceSuggestion(ctx, store.SelfServiceSuggestion{MachineID: machineID, Account: sug.Account,
		Name: sug.Name, Detail: sug.Detail})
	if err != nil {
		return SuggestOutcome{}, err
	}
	return SuggestOutcome{ID: id, Response: protocol.SelfServiceResponse{Status: protocol.SelfServiceSuggested, SuggestionID: id,
		Message: fmt.Sprintf("Sugestão enviada à equipe de TI: %s. A resposta aparece em Minhas sugestões.", sug.Name)}}, nil
}

// accountScope: as sugestões "da pessoa". A conta com domínio (EXEMPLO\ana, ou PC-01\aluno
// numa conta local do Windows) é a mesma pessoa em qualquer máquina. A conta sem domínio (Mac e
// Linux: "ana") é só daquela máquina: a "ana" de outro Mac é outra pessoa, e não vê as
// sugestões desta nem divide o limite com ela.
func accountScope(machineID, account string, limit int) store.SuggestionFilter {
	f := store.SuggestionFilter{Account: account, Limit: limit}
	if !strings.Contains(account, `\`) {
		f.MachineID = machineID
	}
	return f
}

// userSuggestions: as sugestões recentes da conta, para a Central.
func (s *Service) userSuggestions(ctx context.Context, machineID, account string) ([]protocol.SelfServiceSuggestionView, error) {
	list, err := s.Store.SelfServiceSuggestions(ctx, accountScope(machineID, account, protocol.MaxSuggestionsShown))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	out := make([]protocol.SelfServiceSuggestionView, 0, len(list))
	for _, x := range list {
		out = append(out, protocol.SelfServiceSuggestionView{ID: x.ID, Name: x.Name, Detail: x.Detail, State: x.State, Note: x.Note,
			CreatedAt: x.CreatedAt, AnsweredAt: x.AnsweredAt})
	}
	return out, nil
}

// SuggestionAnswers: as respostas que a TI pode dar, com o rótulo do painel e da Central.
var SuggestionAnswers = []struct{ State, Label string }{
	{protocol.SuggestionReviewing, "Vamos avaliar"},
	{protocol.SuggestionAdded, "Incluído"},
	{protocol.SuggestionRefused, "Recusado"},
}

// SuggestionLabel: o rótulo do estado da sugestão.
func SuggestionLabel(state string) string {
	if state == protocol.SuggestionNew {
		return "Esperando a TI"
	}
	for _, a := range SuggestionAnswers {
		if a.State == state {
			return a.Label
		}
	}
	return state
}

// CheckAnswer confere a resposta da TI: um estado da lista e a nota (obrigatória na recusa,
// para o usuário saber o porquê).
func CheckAnswer(state, note string) error {
	ok := false
	for _, a := range SuggestionAnswers {
		ok = ok || a.State == state
	}
	if !ok {
		return fmt.Errorf("resposta %q: use avaliando, adicionado ou recusado", state)
	}
	min := 0
	if state == protocol.SuggestionRefused {
		min = 1
	}
	if err := protocol.CheckSuggestionText(note, min, protocol.MaxSuggestionNote, true); err != nil {
		if state == protocol.SuggestionRefused && note == "" {
			return fmt.Errorf("na recusa, escreva o motivo: o usuário vê na Central")
		}
		return fmt.Errorf("resposta ao usuário: %w", err)
	}
	return nil
}

// Answer grava a resposta da TI à sugestão (o painel e o terminal). why: o motivo de não
// gravar (resposta fora da lista, recusa sem nota, já respondida), para mostrar a quem respondeu.
func (s *Service) Answer(ctx context.Context, id int64, state, by, note string) (store.SelfServiceSuggestion, string, error) {
	sug, found, err := s.Store.SelfServiceSuggestionByID(ctx, id)
	if err != nil {
		return sug, "", err
	}
	if !found {
		return sug, "", ErrNotFound
	}
	note = protocol.CleanText(note)
	if err := CheckAnswer(state, note); err != nil {
		return sug, err.Error(), nil
	}
	err = s.Store.AnswerSelfServiceSuggestion(ctx, id, state, by, note, s.Now())
	if errors.Is(err, store.ErrSuggestionAnswered) {
		return sug, "já foi respondida (incluído ou recusado); a resposta final não muda", nil
	}
	if err != nil {
		return sug, "", err
	}
	sug.State, sug.Note, sug.AnsweredBy = state, note, by
	return sug, "", nil
}

// AnswerAudit é o detalhe da resposta na trilha (o mesmo no painel e no terminal).
func AnswerAudit(s store.SelfServiceSuggestion) string {
	note := s.Note
	if note == "" {
		note = "—"
	}
	return fmt.Sprintf("sugestão %d · %s · de %s · %s · %s", s.ID, s.Name, s.Account, SuggestionLabel(s.State), note)
}
