package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/store"
)

// Limites dos tokens de enrollment. Um token vazado registra máquinas falsas até
// vencer ou esgotar: prazo curto e poucos usos limitam o estrago.
const (
	tokenMaxTTL  = 30 * 24 * time.Hour
	tokenMaxUses = 10000
)

// #nosec G101 -- texto de ajuda do comando, não é credencial
const tokenUsage = `uso: patchd-server token <comando> [opções]

comandos:
  create   cria um token de enrollment e o mostra uma única vez
           (-relay: só pelo relé, uso único; -both: na rede interna e pelo relé, quantidade configurável; 0 = ilimitado)
  list     lista os tokens (nunca os segredos)
  renew    dá prazo e usos novos a um token pelo ID, com o mesmo valor: o instalador já distribuído volta a servir
  revoke   revoga um token pelo ID; o revogado não volta
  refused  lista os computadores que tentaram se registrar e não puderam, e por quê

A URL do banco vem da mesma configuração do servidor (PATCHD_DATABASE_URL ou _FILE).
`

// runToken administra os tokens de enrollment direto no banco, sem passar pela API.
// O segredo do token criado vai sozinho para a saída padrão (para scripts); o resto, para stderr.
func runToken(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, tokenUsage)
		return exitConfig
	}

	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: os tokens de enrollment exigem o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Só avisos e erros: a saída da ferramenta precisa ser limpa.
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	// O token pode ser criado antes da primeira partida do servidor: as tabelas vêm daqui também.
	if err := store.Migrate(ctx, pool, logger); err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	st := store.NewPostgres(pool)

	switch args[0] {
	case "create":
		return tokenCreate(ctx, st, args[1:], stdout, stderr)
	case "list":
		return tokenList(ctx, st, stdout, stderr)
	case "renew":
		return tokenRenew(ctx, st, args[1:], time.Now(), stderr)
	case "revoke":
		return tokenRevoke(ctx, st, args[1:], stderr)
	case "refused":
		return tokenRefused(ctx, st, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "patchd-server: comando desconhecido %q\n\n%s", args[0], tokenUsage)
		return exitConfig
	}
}

func tokenCreate(ctx context.Context, st *store.Postgres, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("token create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	uses := fs.Int("uses", 1, "número máximo de máquinas; 0 = ilimitado")
	ttl := fs.Duration("ttl", 24*time.Hour, "validade: 0 = sem vencimento, ex.: 2h, 72h (máximo 720h)")
	note := fs.String("note", "", "descrição para a lista, ex.: \"piloto do prédio sede\"")
	relay := fs.Bool("relay", false, "token pelo relé (docs/rele.md): uso único, só vale pela porta do relé, validade de até 168h")
	both := fs.Bool("both", false, "vale na rede interna e pelo relé (docs/rele.md): quantidade configurável; 0 = ilimitado, validade de até 168h")
	if err := fs.Parse(args); err != nil {
		return exitConfig
	}
	if *relay && *both {
		fmt.Fprintln(stderr, "patchd-server: escolha -relay (só pelo relé) ou -both (rede interna e relé)")
		return exitConfig
	}
	if *both {

		if *ttl <= 0 || *ttl > 168*time.Hour {
			fmt.Fprintln(stderr, "patchd-server: o token -both vence em até 168h (7 dias); -ttl 0 não vale")
			return exitConfig
		}
	}
	if *relay {
		given := false
		fs.Visit(func(f *flag.Flag) { given = given || f.Name == "uses" })
		if given && *uses != 1 {
			fmt.Fprintln(stderr, "patchd-server: o token -relay é de uso único (-uses 1)")
			return exitConfig
		}
		*uses = 1
		if *ttl <= 0 || *ttl > 168*time.Hour {
			fmt.Fprintln(stderr, "patchd-server: o token -relay vence em até 168h (7 dias); -ttl 0 não vale")
			return exitConfig
		}
	}
	if *uses < 0 || *uses > tokenMaxUses {
		fmt.Fprintf(stderr, "patchd-server: -uses deve ficar entre 0 (ilimitado) e %d\n", tokenMaxUses)
		return exitConfig
	}
	if *ttl < 0 || *ttl > tokenMaxTTL {
		fmt.Fprintln(stderr, "patchd-server: -ttl deve ser de 0 (sem vencimento) até 720h (30 dias)")
		return exitConfig
	}

	plain, hash := identity.NewSecret(identity.EnrollmentPrefix)
	expires := time.Time{}
	if *ttl > 0 {
		expires = time.Now().Add(*ttl).UTC()
	}
	var id int64
	var err error
	switch {
	case *relay:
		id, err = st.CreateRelayEnrollmentToken(ctx, hash, *note, expires)
	case *both:
		id, err = st.CreateBothEnrollmentToken(ctx, hash, *note, expires, *uses)
	default:
		id, err = st.CreateEnrollmentToken(ctx, hash, *note, expires, *uses)
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: criar token: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stderr, "token %d criado: limite de usos %s, validade %s. Guarde-o agora: ele não será mostrado de novo.\n",
		id, tokenUsesText(*uses), tokenExpiryText(expires))
	fmt.Fprintln(stdout, plain)
	return exitOK
}

func tokenList(ctx context.Context, st *store.Postgres, stdout, stderr io.Writer) int {
	list, err := st.EnrollmentTokens(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: listar tokens: %v\n", err)
		return exitRuntime
	}
	now := time.Now()
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSITUAÇÃO\tUSOS\tVENCE (UTC)\tRELÉ\tNOTA")
	for _, t := range list {
		via := "-"
		switch {
		case t.Relay:
			via = "só o relé"
		case t.Both:
			via = "rede e relé"
		}
		fmt.Fprintf(tw, "%d\t%s\t%d/%s\t%s\t%s\t%s\n", t.ID, t.Status(now), t.Uses, tokenUsesText(t.MaxUses), tokenExpiryText(t.ExpiresAt), via, t.Note)
	}
	_ = tw.Flush()
	return exitOK
}

// tokenRenew dá prazo e usos novos a um token (docs/registros-recusados.md).
func tokenRenew(ctx context.Context, st *store.Postgres, args []string, now time.Time, stderr io.Writer) int {
	fs := flag.NewFlagSet("token renew", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.Int64("id", 0, "ID do token (veja \"token list\")")
	ttl := fs.Duration("ttl", 24*time.Hour, "validade a partir de agora: 0 = sem vencimento, ex.: 72h (máximo 720h; com o relé, 168h)")
	uses := fs.Int("uses", 1, "quantas máquinas mais, a partir de agora; 0 = ilimitado")
	if err := fs.Parse(args); err != nil {
		return exitConfig
	}
	switch {
	case *id <= 0:
		fmt.Fprintln(stderr, "patchd-server: informe -id")
		return exitConfig
	case *uses < 0 || *uses > tokenMaxUses:
		fmt.Fprintf(stderr, "patchd-server: -uses deve ficar entre 0 (ilimitado) e %d\n", tokenMaxUses)
		return exitConfig
	case *ttl < 0 || *ttl > tokenMaxTTL:
		fmt.Fprintln(stderr, "patchd-server: -ttl deve ser de 0 (sem vencimento) até 720h (30 dias)")
		return exitConfig
	}
	list, err := st.EnrollmentTokens(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: listar tokens: %v\n", err)
		return exitRuntime
	}
	i := slices.IndexFunc(list, func(t identity.EnrollmentToken) bool { return t.ID == *id })
	if i < 0 {
		fmt.Fprintf(stderr, "patchd-server: token %d não existe\n", *id)
		return exitRuntime
	}
	t := list[i]
	switch {
	case !t.Renewable():
		fmt.Fprintf(stderr, "patchd-server: o token %d não volta: foi revogado, ou é do relé e já serviu à única máquina que podia; crie outro\n", *id)
		return exitRuntime
	case (t.Relay || t.Both) && (*ttl <= 0 || *ttl > 168*time.Hour):
		fmt.Fprintln(stderr, "patchd-server: o token que vale pelo relé vence em até 168h (7 dias); -ttl 0 não vale")
		return exitConfig
	case t.Relay && *uses != 1:
		fmt.Fprintln(stderr, "patchd-server: o token -relay é de uso único (-uses 1)")
		return exitConfig
	}
	expires := time.Time{}
	if *ttl > 0 {
		expires = now.Add(*ttl).UTC()
	}
	ok, err := st.RenewEnrollmentToken(ctx, *id, expires, *uses)
	if err != nil || !ok {
		fmt.Fprintf(stderr, "patchd-server: renovar token: %v\n", cmp.Or(err, errors.New("ele foi revogado agora há pouco")))
		return exitRuntime
	}
	fmt.Fprintf(stderr, "token %d renovado: mais %s máquina(s), validade %s. O valor é o mesmo: o instalador já distribuído volta a servir.\n", *id, tokenUsesText(*uses), tokenExpiryText(expires))
	return exitOK
}

// tokenRefused lista quem tentou se registrar e não pôde. O nome e o endereço são o que cada computador disse de si.
func tokenRefused(ctx context.Context, st *store.Postgres, stdout, stderr io.Writer) int {
	list, err := st.RefusedEnrollments(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: listar os registros recusados: %v\n", err)
		return exitRuntime
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MÁQUINA\tSISTEMA\tDE ONDE\tTOKEN\tMOTIVO\tÚLTIMA TENTATIVA (UTC)\tTENTATIVAS")
	for _, r := range list {
		tok, from := "-", r.Address
		if r.TokenID != 0 {
			tok = fmt.Sprint(r.TokenID)
		}
		if r.ViaRelay {
			from = "pelo relé"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\n", cmp.Or(r.Hostname, "-"), cmp.Or(r.OSFamily, "-"), cmp.Or(from, "-"), tok, r.Reason, r.LastAt.UTC().Format("2006-01-02 15:04"), r.Tries)
	}
	_ = tw.Flush()
	return exitOK
}

func tokenRevoke(ctx context.Context, st *store.Postgres, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("token revoke", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.Int64("id", 0, "ID do token (veja \"token list\")")
	if err := fs.Parse(args); err != nil {
		return exitConfig
	}
	if *id <= 0 {
		fmt.Fprintln(stderr, "patchd-server: informe -id")
		return exitConfig
	}
	ok, err := st.RevokeEnrollmentToken(ctx, *id)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: revogar token: %v\n", err)
		return exitRuntime
	}
	if !ok {
		fmt.Fprintf(stderr, "patchd-server: token %d não existe\n", *id)
		return exitRuntime
	}
	fmt.Fprintf(stderr, "token %d revogado; as máquinas já registradas com ele continuam com as suas credenciais\n", *id)
	return exitOK
}

func tokenExpiryText(t time.Time) string {
	if t.IsZero() {
		return "sem vencimento"
	}
	return t.UTC().Format("2006-01-02 15:04")
}
func tokenUsesText(n int) string {
	if n == 0 {
		return "ilimitado"
	}
	return fmt.Sprint(n)
}
