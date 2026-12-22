package api

import (
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Quem usa cada computador, por dia (docs/computador-novo.md): só a conta do domínio com a sessão
// aberta na hora do check-in, uma vez por dia.

type peopleSeen struct {
	mu   sync.Mutex
	day  string
	seen map[string]bool // máquina\x00conta
}

// notePeople soma o dia de quem está usando a máquina. Uma falha não derruba o check-in.
func (a *api) notePeople(r *http.Request, id string, st *protocol.MachineState) {
	if st == nil {
		return
	}
	now := a.now().UTC()
	day := now.Format("2006-01-02")
	var fresh []string
	p := &a.peopleSeen
	p.mu.Lock()
	if p.day != day {
		p.day, p.seen = day, map[string]bool{}
	}
	for _, u := range st.Users {
		k := strings.ToLower(u.Account)
		if personAccount(u, k) && !p.seen[id+"\x00"+k] && !slices.Contains(fresh, k) {
			fresh = append(fresh, k)
		}
	}
	p.mu.Unlock()
	if len(fresh) == 0 {
		return
	}
	if err := a.store.NoteMachinePeople(r.Context(), id, fresh, now); err != nil {
		a.logger.Error("quem usa o computador: não deu para gravar", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.day == day {
		for _, k := range fresh {
			p.seen[id+"\x00"+k] = true
		}
	}
}

// personAccount: alguém do domínio na frente do computador (ou na Área de Trabalho Remota), e não uma
// conta do sistema.
func personAccount(u protocol.LoggedUser, lower string) bool {
	domain, user, ok := strings.Cut(lower, `\`)
	if !ok || domain == "" || user == "" || strings.HasSuffix(user, "$") || (u.Session != protocol.SessionConsole && u.Session != protocol.SessionRDP) {
		return false
	}
	return domain != "nt authority" && domain != "autoridade nt" && domain != "window manager" && domain != "font driver host"
}
