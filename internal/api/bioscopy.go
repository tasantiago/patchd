package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/escrowcopy"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// A cópia de emergência pelo painel (docs/bios-senha.md, seção 9): o mesmo arquivo do `patchd-server bios export`, com tudo ainda cifrado. A página diz quando a
// última saiu e quantas senhas mudaram depois dela.

const biosCopyAction = "bios.copia.baixar"

// biosCopyState: a última cópia que a trilha conhece, e o que ela já não tem.
type biosCopyState struct {
	Total   int // as senhas que valem hoje
	When    string
	By      string
	Missing int // as que mudaram depois dela
	Never   bool
}

func (a *api) biosCopyState(ctx context.Context, list []guardedPassword) (c biosCopyState, err error) {
	events, err := a.store.AuditEvents(ctx, store.AuditFilter{Actions: []string{biosCopyAction, "cli.bios.export"}, Limit: 50})
	if err != nil {
		return c, err
	}
	disks, err := a.store.ActiveDiskKeys(ctx)
	if err != nil {
		return c, err
	}
	i := slices.IndexFunc(events, func(e store.AuditEvent) bool { return e.Action == biosCopyAction || strings.HasSuffix(e.Detail, "ok") }) // a do terminal pode ter falhado
	c.Total, c.Never = len(list)+len(disks), i < 0
	var at time.Time
	if i >= 0 {
		at, c.When, c.By = events[i].At, a.stamp(events[i].At), events[i].Username
	}
	for _, g := range list {
		if g.Since.After(at) {
			c.Missing++
		}
	}
	for _, k := range disks {
		if k.CreatedAt.After(at) {
			c.Missing++
		}
	}
	return c, nil
}

// biosCopyDownload: POST /painel/bios/copia. O arquivo só sai com o pedido na trilha.
func (a *api) biosCopyDownload(w http.ResponseWriter, r *http.Request, s panel.Session) {
	now := a.now().UTC()
	file, err := escrowcopy.Build(r.Context(), a.store, now)
	if a.canceled(r, err) {
		return
	}
	var data []byte
	if err == nil {
		data, err = file.Encode()
	}
	if err != nil {
		a.internalError(w, r, "montar a cópia de emergência", err)
		return
	}
	if file.Total() == 0 {
		http.Redirect(w, r, biosRotateURL+"?erro=vazia", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, store.AuditEvent{At: now, Username: s.Username, Source: s.Source, Action: biosCopyAction, Remote: remoteIP(r), RequestID: RequestID(ctx),
		Detail: fmt.Sprintf("%d da BIOS, %d do administrador local e %d do FileVault, cifradas, de %d computadores", len(file.Passwords), len(file.LocalAdmin), len(file.FileVault), file.Machines())}); err != nil {
		a.internalError(w, r, "registrar na auditoria", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Disposition", `attachment; filename="patchd-guarda-`+now.Format("20060102-1504")+`.json"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
