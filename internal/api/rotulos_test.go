package api_test

import (
	"strings"

	"golang.org/x/net/html"
)

// semRotulo devolve os campos de formulário da página sem nome acessível: nem aria-label,
// aria-labelledby ou title, nem um <label> em volta, nem um <label for> com o id. Sem
// navegador: vale também para os formulários dentro de <details> fechados.
func semRotulo(page string) []string {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return []string{"HTML ilegível: " + err.Error()}
	}
	attr := func(n *html.Node, k string) string {
		for _, a := range n.Attr {
			if a.Key == k {
				return a.Val
			}
		}
		return ""
	}
	labelFor := map[string]bool{}
	var campos []*html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "label":
				if f := attr(n, "for"); f != "" {
					labelFor[f] = true
				}
			case "input", "select", "textarea":
				campos = append(campos, n)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	var out []string
	for _, n := range campos {
		switch strings.ToLower(attr(n, "type")) {
		case "hidden", "submit", "button", "reset", "image":
			continue
		}
		if strings.TrimSpace(attr(n, "aria-label")) != "" || attr(n, "aria-labelledby") != "" || strings.TrimSpace(attr(n, "title")) != "" ||
			(attr(n, "id") != "" && labelFor[attr(n, "id")]) {
			continue
		}
		dentro := false
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Type == html.ElementNode && p.Data == "label" {
				dentro = true
				break
			}
		}
		if !dentro {
			out = append(out, n.Data+"[name="+attr(n, "name")+"]")
		}
	}
	return out
}

// acoesPost devolve o action de cada <form method="post"> da página (só o caminho).
func acoesPost(page string) []string {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" {
			var method, action string
			for _, a := range n.Attr {
				switch a.Key {
				case "method":
					method = strings.ToLower(a.Val)
				case "action":
					action = a.Val
				}
			}
			if method == "post" {
				if i := strings.IndexAny(action, "?#"); i >= 0 {
					action = action[:i]
				}
				out = append(out, action)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}
