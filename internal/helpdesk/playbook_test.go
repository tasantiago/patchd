package helpdesk

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Todo assunto, menos "outro", tem roteiro; as correções citadas existem e são as do atendimento
// (as de segurança são só do admin).
func TestRoteiros(t *testing.T) {
	assuntos := map[string]bool{}
	for _, c := range protocol.HelpCategories {
		assuntos[c.ID] = true
		p, ok := PlaybookFor(c.ID)
		if ok != (c.ID != "outro") || ok && len(p.Steps) < 2 {
			t.Errorf("%s: %v", c.ID, p)
		}
		for _, id := range p.Fixes {
			if q, ok := jobs.QuickFixByID(id); !ok || q.Check != "" {
				t.Errorf("%s: correção %q", c.ID, id)
			}
		}
	}
	for id := range playbooks {
		if !assuntos[id] {
			t.Errorf("roteiro de um assunto que não existe: %s", id)
		}
	}
	for _, c := range DefaultCanned {
		if c.ID >= 0 || !strings.Contains(c.Text, "{nome}") || protocol.CheckSuggestionText(c.Text, 5, protocol.MaxHelpNote, true) != nil || utf8.RuneCountInString(c.Title) > 60 {
			t.Errorf("%+v", c)
		}
	}
	for quem, quer := range map[string]string{"Ana Souza": "Oi, Ana", `EXEMPLO\ana.souza`: "Oi, ana.souza", " bia": "Oi, bia", "": "Oi, tudo bem"} {
		if got := (Canned{Text: "Oi, {nome}"}).Fill(quem); got != quer {
			t.Errorf("%q: %q", quem, got)
		}
	}
}
