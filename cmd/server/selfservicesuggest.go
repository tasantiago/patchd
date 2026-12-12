package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
)

// As sugestões de programa pelo terminal: listar e responder, com o mesmo serviço do painel
// (selfservice.Answer); a resposta vai para a trilha com a mesma ação, origem "linha de comando".
func selfServiceSuggestions(ctx context.Context, st selfServiceCLIStore, svc *selfservice.Service, args []string, who string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("selfservice "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.Int64("id", 0, "answer: o número da sugestão (a coluna Nº do suggestions)")
	state := fs.String("state", "", "answer: avaliando, adicionado ou recusado")
	note := fs.String("note", "", fmt.Sprintf("answer: o que o usuário lê na Central (até %d letras; obrigatório na recusa)", protocol.MaxSuggestionNote))
	all := fs.Bool("all", false, "suggestions: também as respondidas (as 50 mais novas)")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return exitConfig
	}
	if args[0] == "suggestions" {
		if *id != 0 || *state != "" || *note != "" {
			fmt.Fprintln(stderr, "patchd-server: o suggestions só aceita -all")
			return exitConfig
		}
		return listSuggestions(ctx, st, *all, stdout, stderr)
	}
	if *id <= 0 || *state == "" || *all {
		fmt.Fprintln(stderr, "patchd-server: o answer leva -id N e -state avaliando|adicionado|recusado (e -note; selfservice suggestions lista)")
		return exitConfig
	}
	sug, why, err := svc.Answer(ctx, *id, *state, who, *note)
	switch {
	case errors.Is(err, selfservice.ErrNotFound):
		fmt.Fprintf(stderr, "patchd-server: a sugestão nº %d não existe\n", *id)
		return exitRuntime
	case err != nil:
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if why != "" {
		fmt.Fprintf(stderr, "patchd-server: sugestão nº %d: %s\n", *id, why)
		return exitRuntime
	}
	recordDecision(ctx, st, who, "autoatendimento.sugestao_resposta", sug.MachineID, selfservice.AnswerAudit(sug), stderr)
	fmt.Fprintf(stdout, "sugestão nº %d (%s, de %s): %s; o usuário vê em Meus pedidos, na Central\n", sug.ID, sug.Name, sug.Account,
		strings.ToLower(selfservice.SuggestionLabel(sug.State)))
	return exitOK
}

func listSuggestions(ctx context.Context, st selfServiceCLIStore, all bool, stdout, stderr io.Writer) int {
	const shown = 50
	list, err := st.SelfServiceSuggestions(ctx, store.SuggestionFilter{Open: !all, Limit: shown + 1})
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	more := len(list) > shown // há mais que as listadas: o rodapé não conta como se fossem todas
	if more {
		list = list[:shown]
	}
	if len(list) == 0 {
		if all {
			fmt.Fprintln(stdout, "nenhuma sugestão de programa guardada")
		} else {
			fmt.Fprintln(stdout, "nenhuma sugestão de programa esperando a resposta")
		}
		return exitOK
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "Nº\tSITUAÇÃO\tMÁQUINA\tCONTA\tPROGRAMA\tEM\tRESPOSTA")
	open := 0
	for _, s := range list {
		if protocol.SuggestionOpen(s.State) {
			open++
		}
		answer := "—"
		if s.AnsweredBy != "" {
			answer = s.AnsweredBy + ": " + orDash(oneLine(s.Note))
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.State, orDash(short(s.MachineID)), s.Account, oneLine(s.Name),
			s.CreatedAt.Local().Format("02/01 15:04"), answer)
	}
	_ = tw.Flush()
	for _, s := range list {
		if s.Detail != "" && protocol.SuggestionOpen(s.State) {
			fmt.Fprintf(stdout, "nº %d, para que precisa: %s\n", s.ID, oneLine(s.Detail))
		}
	}
	switch {
	case more && !all:
		fmt.Fprintf(stdout, "mais de %d sugestões esperando a resposta; aqui as %d mais novas", shown, shown)
	case all:
		fmt.Fprintf(stdout, "%d sugestão(ões) esperando a resposta entre as %d listadas", open, len(list))
		if more {
			fmt.Fprint(stdout, " (há mais antigas)")
		}
	default:
		fmt.Fprintf(stdout, "%d sugestão(ões) esperando a resposta", open)
	}
	fmt.Fprintln(stdout)
	return exitOK
}

// oneLine: o texto de várias linhas numa linha só (a tabela do terminal).
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
