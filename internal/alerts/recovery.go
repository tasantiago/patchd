package alerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/recovery"
	"github.com/tasantiago/patchd/internal/store"
)

// Os avisos da recuperação do agente (docs/recuperacao.md). O que voltou sozinho não vira aviso: está na página. Avisa-se quando falta uma pessoa, e quando a
// causa parece ser uma só para vários computadores (o antivírus, ou uma versão nova). Vão com os dos registros: é a mesma equipe, e o mesmo assunto.

const (
	// RecoveryOften: tantas vezes em RecoveryWindow, no mesmo computador, é alguém ou alguma coisa que insiste.
	RecoveryOften  = 3
	RecoveryWindow = 7 * 24 * time.Hour
	// recoverySettle: o que a segunda tentativa costuma resolver não vira aviso.
	recoverySettle = 30 * time.Minute
	recoveryMany   = 3
	RecoveryPath   = "/painel/inventario/sem-agente?ver=recuperacao#recuperacao"
)

// RecoveryStuck: não voltou, e o agente não falou depois disso.
func RecoveryStuck(r store.Recovery) bool {
	return r.FixedAt == nil && !r.LastSeenAt.After(r.ReportedAt)
}

// RecoveryNotices monta os avisos de agora.
func RecoveryNotices(list []store.Recovery, day string, sent func([]string) (map[string]bool, error), now time.Time) (out []EnrollNotice, err error) {
	times, seen := map[string]int{}, map[string]bool{}
	var stuck, version, gone, often []store.Recovery
	for _, r := range list { // da mais recente para a mais antiga
		if now.Sub(r.Since) > RecoveryWindow {
			continue
		}
		if times[r.MachineID]++; times[r.MachineID] == RecoveryOften {
			often = append(often, list[slices.IndexFunc(list, func(o store.Recovery) bool { return o.MachineID == r.MachineID })])
		}
		if first := !seen[r.MachineID]; first && RecoveryStuck(r) && now.Sub(r.Since) >= recoverySettle {
			stuck = append(stuck, r)
		}
		seen[r.MachineID] = true
		switch r.Problem {
		case protocol.RecoveryUpdate:
			version = append(version, r)
		case protocol.RecoveryNoProgram:
			gone = append(gone, r)
		}
	}
	gone = oneEach(gone)
	version = oneEach(version)
	if len(gone) < recoveryMany {
		gone = nil
	}
	for _, g := range []struct {
		key  string
		rows []store.Recovery
		n    func(n int) EnrollNotice
	}{
		{"versao", version, func(n int) EnrollNotice {
			return EnrollNotice{Icon: "⏪", Subject: "A versão nova do agente não ficou de pé em " + computers(n),
				Body: "O agente voltou sozinho para a versão anterior, e não tenta esta de novo por uma semana. Não a publique para mais gente antes de saber por quê."}
		}},
		{"programa", gone, func(n int) EnrollNotice {
			return EnrollNotice{Icon: "🛡", Subject: "O programa do agente sumiu de " + computers(n),
				Body: "Em vários de uma vez, em geral é o antivírus, com um alarme falso. Veja na console dele o que foi acusado, compare o SHA-256 com o publicado e peça a exceção à equipe de segurança. O agente volta sozinho onde puder, uma vez por dia."}
		}},
		{"nao-voltou", stuck, func(n int) EnrollNotice {
			return EnrollNotice{Icon: "🩺", Subject: "O agente não consegue voltar em " + computers(n),
				Body: "A recuperação tentou e não conseguiu. Ela continua tentando, com intervalos cada vez maiores, mas é provável que falte uma pessoa."}
		}},
		{"sempre", often, func(n int) EnrollNotice {
			return EnrollNotice{Icon: "🔁", Subject: "O agente para a toda hora em " + computers(n),
				Body: fmt.Sprintf("Ele voltou, mas parou %d vezes ou mais em 7 dias. É alguém que o para, uma ferramenta de limpeza ou um defeito. Se for de propósito, quem administra o computador pode dizer isso: patchd-agent service pause.", RecoveryOften)}
		}},
	} {
		n, err := recoveryNotice(g.key, g.rows, g.n, day, sent)
		if err != nil {
			return out, err
		}
		if n != nil {
			out = append(out, *n)
		}
	}
	return out, nil
}

// oneEach: a mais recente de cada computador.
func oneEach(l []store.Recovery) (out []store.Recovery) {
	seen := map[string]bool{}
	for _, r := range l {
		if !seen[r.MachineID] {
			out = append(out, r)
		}
		seen[r.MachineID] = true
	}
	return out
}

func computers(n int) string {
	if n == 1 {
		return "1 computador"
	}
	return fmt.Sprintf("%d computadores", n)
}

// recoveryNotice: um por assunto e por dia, e só se houver computador novo nele. nil: nada a dizer.
func recoveryNotice(kind string, rows []store.Recovery, make func(int) EnrollNotice, day string, sent func([]string) (map[string]bool, error)) (*EnrollNotice, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	dayKey := "recuperacao:" + kind + ":" + day
	keys := []string{dayKey}
	for _, r := range rows {
		k := fmt.Sprintf("recuperacao:%s:%s", kind, r.MachineID)
		if kind != "sempre" { // quem para sempre teria uma ocorrência nova a cada dia
			k += fmt.Sprintf(":%d", r.Since.Unix())
		}
		keys = append(keys, k)
	}
	done, err := sent(keys)
	if err != nil || done[dayKey] {
		return nil, err
	}
	mark := []string{dayKey}
	var b strings.Builder
	fresh := 0
	for i, r := range rows {
		if done[keys[i+1]] {
			continue
		}
		mark = append(mark, keys[i+1])
		if fresh++; fresh > maxListed {
			continue
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s", oneLine(cmp.Or(r.Hostname, r.MachineID), 80), stamp(r.Since), recovery.Label(r.Problem))
		if why := cmp.Or(r.Failure, r.Why); why != "" {
			b.WriteString(" (" + oneLine(why, 160) + ")")
		}
	}
	if fresh == 0 {
		return nil, nil
	}
	n := make(len(rows))
	if fresh < len(rows) {
		n.Subject += fmt.Sprintf(" (%d desde o último aviso)", fresh)
	}
	n.Body += "\n" + b.String() + more(fresh)
	n.Path, n.Keys = RecoveryPath, mark
	return &n, nil
}

// recoveries lê o que serve aos avisos.
func recoveries(ctx context.Context, st EnrollStore, now time.Time) ([]store.Recovery, error) {
	l, err := st.Recoveries(ctx, store.RecoveryFilter{Since: now.Add(-RecoveryWindow)})
	if err != nil {
		return nil, fmt.Errorf("recuperações do agente: %w", err)
	}
	return l, nil
}
