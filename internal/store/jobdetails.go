package store

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// failedStates: os jobs que não fizeram o que foi pedido.
var failedStates = []string{jobs.StateFailed, jobs.StateRejected, jobs.StatePostponed}

// errorPattern: o código como ele sai no resultado. O hexadecimal vale em qualquer lugar; o número, só depois de
// "código", "erro" ou "exit status": "1603 arquivos" não é o erro 1603. Vale no Go e no PostgreSQL.
func errorPattern(code string) string {
	q := regexp.QuoteMeta(code)
	if strings.HasPrefix(strings.ToLower(code), "0x") {
		return q + `($|[^0-9A-Fa-f])`
	}
	return `(c.digo|sa.da|erro|exit status|exit code)[ :]{1,3}` + q + `($|[^0-9])`
}

// MachinesWithError: em quantas máquinas o resultado de um job que falhou, desde since, traz este código
// (docs/codigos.md).
func (p *Postgres) MachinesWithError(ctx context.Context, code string, since time.Time) (n int, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(DISTINCT machine_id) FROM jobs WHERE created_at >= $1 AND state = ANY($2) AND detail ~* $3`, since, failedStates, errorPattern(code)).Scan(&n)
	return n, err
}

func (m *Memory) MachinesWithError(_ context.Context, code string, since time.Time) (int, error) {
	re, err := regexp.Compile("(?i)" + errorPattern(code))
	if err != nil {
		return 0, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := map[string]bool{}
	for _, j := range m.jobs {
		if !j.CreatedAt.Before(since) && slices.Contains(failedStates, j.State) && re.MatchString(j.Detail) {
			seen[j.MachineID] = true
		}
	}
	return len(seen), nil
}
