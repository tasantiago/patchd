package userapp

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Sugestão de programa: o usuário que não acha o programa na Loja sugere à equipe de TI (o
// formulário no fim da Loja) e acompanha a resposta em Meus pedidos.

// suggestDraft: o que o usuário escreveu na sugestão que não foi aceita, para ele não
// perder o texto (a página volta preenchida).
type suggestDraft struct{ Name, Detail string }

// sugView é uma sugestão em "Minhas sugestões".
type sugView struct {
	ID                   int64
	Name, Detail, When   string
	Label, Class, Answer string
}

// suggestionLabel: o rótulo e a cor do estado da sugestão.
func suggestionLabel(state string) (label, class string) {
	switch state {
	case protocol.SuggestionNew:
		return "Enviada à TI", "neutro"
	case protocol.SuggestionReviewing:
		return "Em avaliação pela TI", "andamento"
	case protocol.SuggestionAdded:
		return "Aceita pela TI", "sucesso"
	case protocol.SuggestionRefused:
		return "Recusada pela TI", "erro"
	default:
		return state, "neutro"
	}
}

// suggestionViews: as sugestões da loja, como a página mostra.
func (a *App) suggestionViews(list []protocol.SelfServiceSuggestionView) []sugView {
	out := make([]sugView, 0, len(list))
	for _, s := range list {
		v := sugView{ID: s.ID, Name: s.Name, Detail: s.Detail, Answer: s.Note, When: s.CreatedAt.In(a.loc()).Format("02/01 15:04")}
		v.Label, v.Class = suggestionLabel(s.State)
		out = append(out, v)
	}
	return out
}

// suggestionNotice: a resposta da TI que mudou desde a última conferência, para o balão do ícone.
func suggestionNotice(s protocol.SelfServiceSuggestionView) string {
	what := "Sugestão de " + s.Name
	s.Note = strings.Join(strings.Fields(s.Note), " ") // o balão numa linha; inteira, a resposta está na Central
	switch s.State {
	case protocol.SuggestionReviewing:
		return what + ": em avaliação pela TI"
	case protocol.SuggestionAdded:
		if s.Note != "" {
			return what + ": aceita pela TI (" + s.Note + ")"
		}
		return what + ": aceita pela TI"
	case protocol.SuggestionRefused:
		if s.Note != "" {
			return what + ": recusada pela TI (" + s.Note + ")"
		}
		return what + ": recusada pela TI"
	}
	return ""
}

// suggest: POST sugerir, o formulário "Não achou o programa?" da Loja.
func (a *App) suggest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	name, detail := protocol.CleanSuggestion(r.PostForm.Get("nome"), r.PostForm.Get("detalhe"))
	back := func(f flash, ok bool) {
		a.mu.Lock()
		a.flash = &f
		a.draft = nil
		if !ok {
			a.draft = &suggestDraft{Name: clip(name, protocol.MaxSuggestionName), Detail: clip(detail, protocol.MaxSuggestionDetail)}
		}
		a.mu.Unlock()
		if ok {
			http.Redirect(w, r, a.base()+"?aba="+tabRequests+"#sugestoes", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, a.base()+"?aba="+tabStore+"#sugerir", http.StatusSeeOther)
	}
	// A conferência de sempre, antes de ir ao agente (que confere de novo), com a frase para quem
	// está na frente do computador.
	if err := protocol.CheckSuggestionText(name, protocol.MinSuggestionName, protocol.MaxSuggestionName, false); err != nil {
		back(flash{"erro", "Escreva o nome do programa (de 2 a 100 letras)."}, false)
		return
	}
	if err := protocol.CheckSuggestionText(detail, 0, protocol.MaxSuggestionDetail, true); err != nil {
		back(flash{"erro", "O texto de “para que você precisa” passou de 500 letras ou tem caractere inválido."}, false)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpSuggest, Name: name, Detail: detail})
	switch {
	case err != nil:
		back(flash{"erro", "Não foi possível falar com o patchd neste computador: " + err.Error()}, false)
	case !resp.OK && resp.Code == localapi.CodeInvalid:
		back(flash{"erro", sentence(resp.Error)}, false)
	case !resp.OK && resp.Code == localapi.CodeServer:
		back(flash{"erro", sentence(resp.Error)}, false)
	case !resp.OK:
		back(flash{"erro", userError(resp)}, false)
	case resp.Result == nil || resp.Result.Status != protocol.SelfServiceSuggested:
		msg := "A sugestão não foi enviada."
		if resp.Result != nil && resp.Result.Message != "" {
			msg = resp.Result.Message
		}
		back(flash{"atencao", msg}, false)
	default:
		back(flash{"sucesso", resp.Result.Message}, true)
		a.kickWatch() // o ícone passa a acompanhar a resposta
	}
}

// clip corta o texto em n caracteres (o rascunho que volta ao formulário).
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// suggestPrefill: o nome que o formulário traz pronto: o rascunho, ou a busca que não achou nada.
func suggestPrefill(d *pageData, draft *suggestDraft) {
	switch {
	case draft != nil:
		d.SuggestName, d.SuggestDetail = draft.Name, draft.Detail
	case d.Search != "" && len(d.Install) == 0 && len(d.Installed) == 0 && len(d.Unavailable) == 0:
		d.SuggestName = strings.TrimSpace(d.Search)
	}
}
