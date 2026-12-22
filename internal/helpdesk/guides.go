package helpdesk

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Guide é um guia "Como fazer" (docs/como-fazer.md), com os votos de quem leu.
type Guide struct {
	ID             int64
	Title, Text    string
	Category       string
	UpdatedAt      time.Time
	By             string
	Helped, Failed int
}

// guideReview: a partir de tantos "não ajudou", e com mais deles que "ajudou", o guia pede revisão.
const guideReview = 3

// NeedsReview: quem leu diz que não serve mais.
func (g Guide) NeedsReview() bool { return g.Failed >= guideReview && g.Failed > g.Helped }

// SearchGuides: os guias que têm todas as palavras da busca, os com elas no título na frente. Busca
// vazia: todos, na ordem em que vieram.
func SearchGuides(q string, list []Guide) []Guide {
	terms := strings.Fields(plain(q))
	if len(terms) == 0 {
		return list
	}
	var title, body []Guide
	for _, g := range list {
		t, all := plain(g.Title), plain(g.Title+"\n"+g.Text)
		inTitle, in := true, true
		for _, w := range terms {
			inTitle = inTitle && strings.Contains(t, w)
			in = in && strings.Contains(all, w)
		}
		switch {
		case inTitle:
			title = append(title, g)
		case in:
			body = append(body, g)
		}
	}
	return append(title, body...)
}

// MatchGuides: até n guias que combinam com o que a pessoa escreveu: uma palavra do título, ou duas
// do texto. O mesmo assunto desempata, e sozinho não basta.
func MatchGuides(category, text string, list []Guide, n int) []Guide {
	want := words(text)
	type hit struct {
		g     Guide
		score int
	}
	var hits []hit
	for _, g := range list {
		title, score := words(g.Title), 0
		for w := range words(g.Title + "\n" + g.Text) {
			switch {
			case want[w] && title[w]:
				score += 2
			case want[w]:
				score++
			}
		}
		if score < 2 || g.NeedsReview() {
			continue
		}
		if g.Category == category {
			score++
		}
		hits = append(hits, hit{g, score})
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.g.Helped-b.g.Failed, a.g.Helped-a.g.Failed), cmp.Compare(a.g.ID, b.g.ID))
	})
	out := make([]Guide, 0, n)
	for _, h := range hits[:min(n, len(hits))] {
		out = append(out, h.g)
	}
	return out
}

func plain(s string) string { return semAcento.Replace(strings.ToLower(s)) }
