package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/store"
)

// KindEnroll: os computadores que tentam se registrar com um token que não vale mais, o token de um instalador em uso que está para vencer
// (docs/registros-recusados.md), a Central que sumiu de vários computadores de uma vez (docs/antivirus.md) e o agente que para e não volta (docs/recuperacao.md). No canal, quem manda é o robô, com o
// botão que renova o token.
const KindEnroll = "registros"

const (
	// enrollSettle: quem abriu o instalador, viu a recusa e já resolveu não vira aviso.
	enrollSettle = 10 * time.Minute
	// enrollRecent: quem não tenta há mais que isso não é novidade.
	enrollRecent = 24 * time.Hour
	// enrollDay: o dia dos avisos vira às 11h UTC, as 8h de Brasília. Cada token avisa no máximo uma vez por dia, e só se houver gente nova.
	enrollDay = 11 * time.Hour
	// centralMany: a Central que some de um computador ou dois é assunto da página; de três em diante, em centralRecent, é o antivírus.
	centralMany   = 3
	centralRecent = 7 * 24 * time.Hour
)

const enrollLink = "/painel/configuracao?aba=agente#recusados"

// EnrollStore é o que EnrollNotices lê.
type EnrollStore interface {
	RefusedEnrollments(ctx context.Context) ([]identity.RefusedEnrollment, error)
	EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error)
	CentralsGone(ctx context.Context) ([]store.CentralGone, error)
	Recoveries(ctx context.Context, f store.RecoveryFilter) ([]store.Recovery, error)
}

// EnrollNotice é um aviso sobre os registros.
type EnrollNotice struct {
	Icon                string // na frente do assunto, no canal
	Subject, Body, Path string
	Keys                []string // o que marcar depois de mandar
	TokenID             int64    // o token que resolve, renovado; zero: renovar não resolve
}

// enrollments: um e-mail por aviso.
func (w *Watcher) enrollments(ctx context.Context, now time.Time) ([]message, error) {
	list, err := EnrollNotices(ctx, w.Store, func(keys []string) (map[string]bool, error) { return w.sent.Sent(ctx, w.Store, keys) }, now)
	out := make([]message, 0, len(list))
	for _, n := range list {
		out = append(out, message{kind: KindEnroll, subject: n.Subject, body: n.Body + w.link(n.Path), keys: n.Keys})
	}
	return out, err
}

// EnrollNotices monta um aviso por token que barra computadores, com os que apareceram desde o último, e um por token em uso que vai vencer.
// sent diz quais chaves já saíram.
func EnrollNotices(ctx context.Context, st EnrollStore, sent func(keys []string) (map[string]bool, error), now time.Time) ([]EnrollNotice, error) {
	tokens, err := st.EnrollmentTokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("tokens de registro: %w", err)
	}
	refused, err := st.RefusedEnrollments(ctx)
	if err != nil {
		return nil, fmt.Errorf("registros recusados: %w", err)
	}
	byID := make(map[int64]identity.EnrollmentToken, len(tokens))
	for _, t := range tokens {
		byID[t.ID] = t
	}
	var order []int64
	groups := map[int64][]identity.RefusedEnrollment{}
	for _, r := range refused {
		if now.Sub(r.LastAt) > enrollRecent || now.Sub(r.FirstAt) < enrollSettle {
			continue
		}
		if t, ok := byID[r.TokenID]; ok && t.Refuses(now) == nil {
			continue // já renovaram: entra sozinho na próxima tentativa
		}
		if groups[r.TokenID] == nil {
			order = append(order, r.TokenID)
		}
		groups[r.TokenID] = append(groups[r.TokenID], r)
	}
	day := now.Add(-enrollDay).Format(time.DateOnly)
	var out []EnrollNotice
	for _, id := range order {
		n, err := refusedNotice(byID[id], groups[id], fmt.Sprintf("registro:%d:%s", id, day), sent, now)
		if err != nil {
			return out, err
		}
		if n != nil {
			out = append(out, *n)
		}
	}
	for _, t := range tokens {
		if !t.Soon(now) {
			continue
		}
		key := fmt.Sprintf("token-vence:%d:%d", t.ID, t.ExpiresAt.Unix())
		done, err := sent([]string{key})
		if err != nil {
			return out, err
		}
		if !done[key] {
			out = append(out, expiringNotice(t, key, now))
		}
	}
	gone, err := st.CentralsGone(ctx)
	if err != nil {
		return out, fmt.Errorf("computadores sem a Central: %w", err)
	}
	n, err := centralNotice(gone, "central-sumiu:"+day, sent, now)
	if err != nil {
		return out, err
	}
	if n != nil {
		out = append(out, *n)
	}
	stopped, err := recoveries(ctx, st, now)
	if err != nil {
		return out, err
	}
	more, err := RecoveryNotices(stopped, day, sent, now)
	return append(out, more...), err
}

// centralNotice: a Central sumiu de vários computadores nos últimos dias. nil: são poucos, já avisou hoje, ou ninguém é novo.
func centralNotice(gone []store.CentralGone, dayKey string, sent func([]string) (map[string]bool, error), now time.Time) (*EnrollNotice, error) {
	keys := []string{dayKey}
	var rows []store.CentralGone
	for _, c := range gone {
		if now.Sub(c.Since) < centralRecent {
			rows, keys = append(rows, c), append(keys, fmt.Sprintf("central-sumiu:%s:%d", c.MachineID, c.Since.Unix()))
		}
	}
	if len(rows) < centralMany {
		return nil, nil
	}
	done, err := sent(keys)
	if err != nil {
		return nil, err
	}
	var fresh []store.CentralGone
	mark := []string{dayKey}
	for i, c := range rows {
		if !done[keys[i+1]] {
			fresh, mark = append(fresh, c), append(mark, keys[i+1])
		}
	}
	if done[dayKey] || len(fresh) == 0 {
		return nil, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "O arquivo da Central sumiu de %d computadores", len(rows))
	if len(fresh) < len(rows) {
		fmt.Fprintf(&b, " (%d desde o último aviso)", len(fresh))
	}
	b.WriteString(". Em geral é o antivírus, com um alarme falso:\n")
	for _, c := range fresh[:min(len(fresh), maxListed)] {
		fmt.Fprintf(&b, "\n- %s · agente %s · %s", oneLine(cmp.Or(c.Hostname, c.MachineID), 80), oneLine(cmp.Or(c.AgentVersion, "?"), 40), stamp(c.Since))
	}
	b.WriteString(more(len(fresh)))
	b.WriteString("\n\nVeja na console do antivírus o que ele acusou. Se foi logo depois de publicar uma versão do agente, não a publique para mais gente até resolver. O agente põe a Central de volta sozinho, uma vez por dia.")
	return &EnrollNotice{Icon: "🛡", Subject: fmt.Sprintf("A Central sumiu de %d computadores", len(rows)), Body: b.String(), Path: "/painel/inventario/sem-agente?ver=sem-central", Keys: mark}, nil
}

// refusedNotice: os computadores recusados com um token. t vazio: um token que o servidor não conhece. nil: já avisou hoje, ou ninguém é novo.
func refusedNotice(t identity.EnrollmentToken, rows []identity.RefusedEnrollment, dayKey string, sent func([]string) (map[string]bool, error), now time.Time) (*EnrollNotice, error) {
	keys := []string{dayKey}
	for _, r := range rows {
		keys = append(keys, fmt.Sprintf("registro-recusado:%d", r.ID))
	}
	done, err := sent(keys)
	if err != nil {
		return nil, err
	}
	var fresh []identity.RefusedEnrollment
	mark := []string{dayKey}
	for i, r := range rows {
		if !done[keys[i+1]] {
			fresh, mark = append(fresh, r), append(mark, keys[i+1])
		}
	}
	if done[dayKey] || len(fresh) == 0 {
		return nil, nil
	}
	n := &EnrollNotice{Subject: "1 computador não consegue se registrar", Path: enrollLink, Keys: mark}
	if len(rows) > 1 {
		n.Subject = fmt.Sprintf("%d computadores não conseguem se registrar", len(rows))
	}
	if t.ID != 0 && t.Renewable() {
		n.TokenID = t.ID
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s, e %s:\n", tokenProblem(t, now), waitingText(len(rows), len(fresh)))
	for i, r := range fresh {
		if i == maxListed {
			break
		}
		fmt.Fprintf(&b, "\n- %s · %s", oneLine(cmp.Or(r.Hostname, r.Address, "sem nome"), 80), cmp.Or(systemNames[r.OSFamily], "outro sistema"))
		if r.ViaRelay {
			b.WriteString(" · pelo relé")
		} else if r.Address != "" {
			b.WriteString(" · " + r.Address)
		}
	}
	b.WriteString(more(len(fresh)))
	b.WriteString("\n\n" + tokenFix(t))
	n.Body = b.String()
	return n, nil
}

var systemNames = map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}

// waitingText: quantos esperam e, dos já avisados antes, quantos são novos.
func waitingText(all, fresh int) string {
	s := "1 computador tenta se registrar com ele"
	if all > 1 {
		s = fmt.Sprintf("%d computadores tentam se registrar com ele", all)
	}
	if fresh < all {
		s += fmt.Sprintf(" (%d desde o último aviso)", fresh)
	}
	return s
}

func tokenName(t identity.EnrollmentToken) string {
	s := fmt.Sprintf("O token %d", t.ID)
	if t.Note != "" {
		s += " (" + oneLine(t.Note, 100) + ")"
	}
	return s
}

// tokenProblem: o que houve com o token.
func tokenProblem(t identity.EnrollmentToken, now time.Time) string {
	if t.ID == 0 {
		return "O token de um instalador não é deste servidor"
	}
	s := tokenName(t)
	switch {
	case t.RevokedAt != nil:
		return s + " foi revogado em " + stamp(*t.RevokedAt)
	case t.Status(now) == identity.RefusedExpired:
		return s + " venceu em " + stamp(t.ExpiresAt)
	}
	return s + " já registrou todos os computadores que podia"
}

// tokenFix: o que fazer.
func tokenFix(t identity.EnrollmentToken) string {
	switch {
	case t.ID == 0:
		return "Em Configuração › Agente, crie um token, baixe o instalador e use-o nestes computadores."
	case t.Order != 0:
		return fmt.Sprintf("Ele é do pen drive da ficha %d de provisionamento. Baixe os arquivos de novo na página da ficha.", t.Order)
	case !t.Renewable():
		return "Este token não volta. Em Configuração › Agente, crie outro, baixe o instalador de novo e troque o arquivo."
	}
	return "Renove o token em Configuração › Agente, sem trocar o instalador: quem já tem o agente instalado entra sozinho em até 5 minutos, e os outros, quando o instalador rodar de novo."
}

// expiringNotice: o token em uso que está para vencer.
func expiringNotice(t identity.EnrollmentToken, key string, now time.Time) EnrollNotice {
	left := "em menos de um dia"
	if d := int(t.ExpiresAt.Sub(now).Hours() / 24); d == 1 {
		left = "em 1 dia"
	} else if d > 1 {
		left = fmt.Sprintf("em %d dias", d)
	}
	body := fmt.Sprintf("%s vence em %s. ", tokenName(t), stamp(t.ExpiresAt))
	if t.Uses == 1 {
		body += "Um computador já se registrou com ele"
	} else {
		body += fmt.Sprintf("%d computadores já se registraram com ele", t.Uses)
	}
	if t.LastUseAt != nil {
		body += ", o último em " + stamp(*t.LastUseAt)
	}
	body += ".\n\nSe o instalador que o leva ainda está em uso (numa GPO, numa pasta da rede), renove o token em Configuração › Agente: ele continua o mesmo, e nada muda no instalador. Se não está mais, deixe vencer."
	return EnrollNotice{Subject: fmt.Sprintf("O token %d vence %s", t.ID, left), Body: body, Path: "/painel/configuracao?aba=agente", Keys: []string{key}, TokenID: t.ID}
}
