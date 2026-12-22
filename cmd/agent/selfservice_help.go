package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os pedidos de ajuda e os avisos da TI pela linha de comando: para o Linux sem a Central aberta e
// para quem está numa sessão remota (docs/ajuda.md).

const selfServiceHelpUsage = `  help                                   os seus pedidos de ajuda, com as respostas da TI
  help -subject ASSUNTO -detail TEXTO [-contact RAMAL]
                                         pede ajuda à TI (assuntos: %s)
  help-fix [-fix NOME]                   tenta resolver sem abrir pedido, com o que a TI liberou (sem -fix, mostra a lista)
  help-reply -id N -detail TEXTO         responde à TI, ou diz que ainda não resolveu
  help-close -id N                       encerra: já resolveu
  help-rate -id N -rating bom|ruim [-detail TEXTO]
                                         diz o que achou do atendimento de um pedido resolvido
  guides [-name BUSCA]                   os guias "Como fazer" da TI (com -name, só os que combinam)
  notices                                os avisos da TI que valem agora
`

func helpSubjects() string {
	var ids []string
	for _, c := range protocol.HelpCategories {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, ", ")
}

// helpFlags são as opções dos comandos de ajuda.
type helpFlags struct {
	subject, contact *string
	fix              *string
	rating           *string
	id               *int64
}

func newHelpFlags(fs *flag.FlagSet) helpFlags {
	return helpFlags{
		subject: fs.String("subject", "", "help: o assunto ("+helpSubjects()+")"),
		contact: fs.String("contact", "", "help: como falar com você, ex.: ramal (opcional)"),
		fix:     fs.String("fix", "", "help-fix: o nome, como na lista"),
		id:      fs.Int64("id", 0, "help-reply, help-close e help-rate: o número do pedido"),
		rating:  fs.String("rating", "", "help-rate: bom ou ruim"),
	}
}

// request monta o pedido do canal.
func (h helpFlags) request(cmd, detail string) (req localapi.Request, err error) {
	switch cmd {
	case "guides":
		return localapi.Request{Op: localapi.OpGuides}, nil
	case "notices":
		return localapi.Request{Op: localapi.OpNotices}, nil
	case "help":
		if *h.subject == "" && detail == "" && *h.contact == "" {
			return localapi.Request{Op: localapi.OpCatalog}, nil // os pedidos vêm com a loja
		}
		if *h.subject == "" || detail == "" {
			return req, errors.New("o help leva -subject e -detail (sem nada, lista os seus pedidos)")
		}
		return localapi.Request{Op: localapi.OpHelp, Name: *h.subject, Detail: detail, Contact: *h.contact}, nil
	case "help-fix":
		if *h.fix == "" {
			return localapi.Request{Op: localapi.OpCatalog}, nil // a lista vem com a loja
		}
		return localapi.Request{Op: localapi.OpHelpFix, Name: *h.fix}, nil
	case "help-reply":
		if *h.id <= 0 || detail == "" {
			return req, errors.New("o help-reply leva -id e -detail")
		}
		return localapi.Request{Op: localapi.OpHelpReply, ID: *h.id, Detail: detail}, nil
	case "help-close":
		if *h.id <= 0 {
			return req, errors.New("o help-close leva -id")
		}
		return localapi.Request{Op: localapi.OpHelpClose, ID: *h.id}, nil
	}
	if cmd == "help-rate" {
		if *h.id <= 0 || *h.rating != protocol.HelpGood && *h.rating != protocol.HelpBad {
			return req, errors.New("o help-rate leva -id e -rating (bom ou ruim)")
		}
		return localapi.Request{Op: localapi.OpHelpClose, ID: *h.id, Name: *h.rating, Detail: detail}, nil
	}
	return req, errors.New("comando desconhecido")
}

// printHelp escreve a resposta dos comandos de ajuda.
func printHelp(w io.Writer, cmd string, r localapi.Response) int {
	switch {
	case cmd == "notices":
		if len(r.Notices) == 0 {
			fmt.Fprintln(w, "nenhum aviso da TI agora")
		}
		for _, n := range r.Notices {
			fmt.Fprintf(w, "%s · até %s\n  %s\n", n.At.Local().Format("02/01 15:04"), n.Until.Local().Format("02/01 15:04"), indent(n.Text))
		}
	case r.Result != nil:
		fmt.Fprintln(w, r.Result.Message)
		if s := r.Result.Status; s != protocol.SelfServiceHelpOpened && s != protocol.SelfServiceHelpCancelled && s != protocol.SelfServiceHelpAnswered && s != protocol.SelfServiceHelpRated && s != protocol.SelfServiceFixAsked {
			return exitRuntime
		}
	case r.Catalog == nil || r.Catalog.Help == nil:
		fmt.Fprintln(w, "a TI ainda não recebe pedidos de ajuda por aqui")
		return exitRuntime
	case cmd == "help-fix":
		h := r.Catalog.Help
		if h.Fixing != nil {
			fmt.Fprintf(w, "%s · %s: %s\n  %s\n\n", h.Fixing.At.Local().Format("02/01 15:04"), h.Fixing.Label, h.Fixing.State, h.Fixing.Text)
		}
		if len(h.Fixes) == 0 {
			fmt.Fprintln(w, "a TI não liberou nenhuma correção por aqui; para pedir ajuda: help -subject ASSUNTO -detail TEXTO")
		}
		for _, f := range h.Fixes {
			fmt.Fprintf(w, "%s · %s\n  %s\n", f.ID, f.Label, f.Hint)
		}
	default:
		h := r.Catalog.Help
		if h.Note != "" {
			fmt.Fprintf(w, "%s\n\n", h.Note)
		}
		if len(h.Tickets) == 0 {
			fmt.Fprintln(w, "nenhum pedido seu; para pedir: help -subject ASSUNTO -detail TEXTO")
		}
		for _, t := range h.Tickets {
			printTicket(w, t)
		}
	}
	return exitOK
}

// printGuides escreve os guias da busca.
func printGuides(w io.Writer, search string, list []protocol.SelfServiceGuide) int {
	var all []helpdesk.Guide
	for _, g := range list {
		all = append(all, helpdesk.Guide{Title: g.Title, Text: g.Text})
	}
	found := helpdesk.SearchGuides(search, all)
	if len(found) == 0 {
		fmt.Fprintln(w, "nenhum guia da TI por aqui")
	}
	for _, g := range found {
		fmt.Fprintf(w, "%s\n  %s\n\n", g.Title, indent(g.Text))
	}
	return exitOK
}

func printTicket(w io.Writer, t protocol.SelfServiceHelpView) {
	state := t.State
	switch t.State {
	case protocol.HelpNew:
		state = "esperando a TI"
	case protocol.HelpAttending:
		state = "em atendimento"
		if t.By != "" {
			state += " com " + t.By
		}
	case protocol.HelpCancelled:
		state = "encerrado por você"
	}
	fmt.Fprintf(w, "nº %d · %s · %s · %s\n  %s\n", t.ID, t.CreatedAt.Local().Format("02/01 15:04"), protocol.HelpCategoryLabel(t.Category), state, indent(t.Text))
	for _, l := range t.Talk {
		who := l.By
		if who == "" {
			who = "você"
		}
		fmt.Fprintf(w, "    %s %s: %s\n", l.At.Local().Format("02/01 15:04"), who, indent(l.Text))
	}
	if len(t.Talk) == 0 && t.Reply != "" {
		fmt.Fprintf(w, "    TI: %s\n", indent(t.Reply))
	}
}

// indent alinha as outras linhas de um texto.
func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n      ") }
