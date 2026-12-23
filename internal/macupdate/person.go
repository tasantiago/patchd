package macupdate

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A vez da pessoa: o que a Central mostra a ela, e de quanto em quanto tempo o ícone lembra. Quem decide é o
// agente, para valer com a Central fechada e aberta de novo, e com mais de uma pessoa no mesmo Mac.

const (
	// busyLimit: a reunião segura o lembrete até este tanto; um programa que deixa a tela sempre acesa não o
	// segura para sempre.
	busyLimit = 4 * time.Hour
	// MaxSnooze: até onde a pessoa empurra o lembrete.
	MaxSnooze = 48 * time.Hour
)

// nextReminder: quando lembrar de novo. Uma vez por dia; perto do prazo, a cada 8 e depois a cada 2 horas.
// Passado o prazo, a cada 4: é para lembrar, e não para infernizar.
func (o *order) nextReminder() time.Time {
	if !o.Snooze.IsZero() {
		return o.Snooze
	}
	if o.RemindedAt.IsZero() {
		return o.Since
	}
	every := 24 * time.Hour
	if o.Deadline != nil {
		switch left := o.Deadline.Sub(o.RemindedAt); {
		case left <= 0:
			every = 4 * time.Hour
		case left <= 24*time.Hour:
			every = 2 * time.Hour
		case left <= 72*time.Hour:
			every = 8 * time.Hour
		}
	}
	return o.RemindedAt.Add(every)
}

// Mine: a atualização como a pessoa a vê. nil: nada para ela (não há encomenda, ou é só o que não reinicia).
func (k *Keeper) Mine(ctx context.Context, account string) *protocol.MyMac {
	r := k.Report()
	if r == nil || !r.Restart {
		return nil
	}
	m := &protocol.MyMac{Update: *r, AppleSilicon: k.appleSilicon(ctx)}
	if o, ok := k.current(); ok && slices.Contains(o.Blockers, protocol.MacBlockTime) {
		m.Start = o.Start
	}
	if on, _, ok := k.battery(ctx); ok {
		m.OnBattery = &on
	}
	if m.AppleSilicon != nil && *m.AppleSilicon {
		if owners, ok := k.Owners(ctx); ok {
			can := owns(owners, account)
			if m.CanAuthorize = &can; !can {
				m.Owners = owners
			}
		}
	}
	return m
}

// Remind: está na hora de lembrar esta pessoa? Se está, anota que lembrou.
func (k *Keeper) Remind(ctx context.Context, account string) bool {
	o, ok := k.current()
	now := k.Now()
	if !ok || o.Phase != protocol.MacPerson || now.Before(o.nextReminder()) {
		return false
	}
	if o.Reminded > 0 && (slices.Contains(o.Blockers, protocol.MacBlockAccount) || slices.Contains(o.Blockers, protocol.MacBlockNoOwner)) {
		return false // ela não pode resolver: uma vez basta, e o resto é com a TI
	}
	if !k.atConsole(ctx, account) || now.Sub(o.nextReminder()) < busyLimit && k.busy(ctx) {
		return false
	}
	return k.set(o.JobID, func(o *order) {
		o.Reminded, o.RemindedAt, o.Snooze = o.Reminded+1, now.UTC(), time.Time{}
	})
}

// Later: a pessoa pediu para lembrar a essa hora. false: não há o que lembrar, ou a hora não serve.
func (k *Keeper) Later(at time.Time) bool {
	o, ok := k.current()
	now := k.Now()
	if !ok || o.Phase != protocol.MacPerson || !at.After(now) || at.Sub(now) > MaxSnooze {
		return false
	}
	return k.set(o.JobID, func(o *order) { o.Snooze = at.UTC() })
}

// owns: a conta está entre as que podem autorizar. A Central manda "ana" ou "EXEMPLO\\ana".
func owns(owners []string, account string) bool {
	if i := strings.LastIndexByte(account, '\\'); i >= 0 {
		account = account[i+1:]
	}
	return slices.ContainsFunc(owners, func(o string) bool { return strings.EqualFold(o, account) })
}

// strangers: há gente na frente do Mac, e ninguém dela pode autorizar.
func (k *Keeper) strangers(ctx context.Context, owners []string) bool {
	users, err := k.Users(ctx)
	if err != nil {
		return false
	}
	seen := false
	for _, u := range users {
		if u.Session != protocol.SessionConsole {
			continue
		}
		if seen = true; owns(owners, u.Account) {
			return false
		}
	}
	return seen
}

// atConsole: a conta é a que está na tela agora. Sem saber, vale lembrar.
func (k *Keeper) atConsole(ctx context.Context, account string) bool {
	users, err := k.Users(ctx)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(users, func(u protocol.LoggedUser) bool {
		return u.Session == protocol.SessionConsole && u.Active && owns([]string{u.Account}, account)
	})
}

var displayAwake = regexp.MustCompile(`(?m)^\s*PreventUserIdleDisplaySleep\s+1\s*$`)

// busy: algum programa pediu para a tela não apagar: é o que fazem as reuniões, as apresentações e os vídeos.
func (k *Keeper) busy(ctx context.Context) bool {
	out, err := k.Run.Run(ctx, pmsetPath, "-g", "assertions")
	return err == nil && displayAwake.Match(out)
}
