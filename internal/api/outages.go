package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/outage"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// A queda em massa (docs/quedas.md): quem percebe é este detector, com ou sem Telegram. O painel
// mostra o lugar sem contato a quem atende; o canal recebe o aviso (telegram_tower.go).

const (
	towerEvery  = time.Minute      // uma passada do detector
	towerPlaces = 10 * time.Minute // quanto o mapa de lugares vale
	towerShown  = 8                // nomes no aviso
	// towerPlanned: a máquina com reinício ou desligamento entregue nesse tempo não é queda.
	towerPlanned = 30 * time.Minute
	// towerRetry: o aviso que o Telegram não recebeu (a rede que caiu pode ser a do servidor)
	// tenta de novo a cada passada, por este tempo.
	towerRetry = 2 * time.Hour
)

// tower é o detector, só na memória deste servidor: ao reiniciar, ele começa sem ter visto
// ninguém (e não avisa nada até ver).
type tower struct {
	mu     sync.Mutex
	track  outage.Tracker
	last   time.Time
	at     time.Time // do mapa de lugares
	places map[string]string
	names  map[string]string
	told   map[string]bool // os lugares com a queda avisada: só desses se avisa a volta
	queue  []towerNote     // os avisos por mandar ao canal, em ordem
}

type towerNote struct {
	at    time.Time
	ev    outage.Event
	names string // os primeiros que caíram
}

// placeOf: o prédio do patrimônio; sem ele, a rede (/24) do IP principal.
func placeOf(e equip) string {
	if e.Asset.Building != "" {
		return texto.PlaceName(e.Asset.Building)
	}
	if e.ip.Is4() {
		b := e.ip.As4()
		return fmt.Sprintf("rede %d.%d.%d.0/24", b[0], b[1], b[2])
	}
	return ""
}

// outageLoop roda o detector a cada minuto até o ctx acabar.
func (a *api) outageLoop(ctx context.Context) {
	t := time.NewTicker(towerEvery)
	defer t.Stop()
	for {
		if err := a.outagePass(ctx); err != nil && ctx.Err() == nil {
			a.logger.Warn("queda em massa: a passada falhou; tento de novo na próxima", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// outagePass é uma passada, no máximo uma por minuto (o robô também chama, antes de avisar).
func (a *api) outagePass(ctx context.Context) error {
	hours, err := ParseTelegramHours(a.tgParam(TelegramOutageKey), true, false)
	t, now := &a.tower, a.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil || hours.Off || !a.channelOn() {
		t.track, t.queue = outage.Tracker{}, nil // desligado: o painel também não mostra
		return nil
	}
	if now.Sub(t.last) < towerEvery-time.Second {
		return nil
	}
	if now.Sub(t.last) > outage.Window { // ficou parado: o que se viu antes não vale
		t.track, t.told = outage.Tracker{}, nil
	}
	if t.told == nil {
		t.told = map[string]bool{}
	}
	t.last = now
	if t.places == nil || now.Sub(t.at) > towerPlaces {
		all, err := a.fleetEquip(ctx)
		if err != nil {
			return err
		}
		t.places, t.names, t.at = make(map[string]string, len(all)), make(map[string]string, len(all)), now
		for _, e := range all {
			t.places[e.ID], t.names[e.ID] = placeOf(e), e.Name
		}
	}
	planned := map[string]bool{}
	js, err := a.store.Jobs(ctx, "", 1000)
	if err != nil {
		return err
	}
	for _, j := range js {
		if (j.Type == jobs.TypeReboot || j.Type == jobs.TypeShutdown) && j.DeliveredAt != nil && now.Sub(*j.DeliveredAt) < towerPlanned {
			planned[j.MachineID] = true
		}
	}
	local := now.In(a.tgLocation())
	weekend := local.Weekday() == time.Saturday || local.Weekday() == time.Sunday
	for _, e := range t.track.Step(now, t.places, a.channel.IsConnected, func(id string) bool { return planned[id] }) {
		a.logger.Warn("queda em massa", "lugar", e.Place, "voltou", e.Back, "maquinas", len(e.Down), "total", e.Total)
		switch {
		case e.Back && !t.told[e.Place]:
			continue // a queda foi fora do horário, e ninguém soube dela
		case e.Back:
			delete(t.told, e.Place)
		case !hours.Always && (weekend || !hours.Has(local)):
			a.logger.Info("queda em massa fora do horário de aviso", "lugar", e.Place, "maquinas", len(e.Down))
			continue
		default:
			t.told[e.Place] = true
		}
		t.queue = append(t.queue, towerNote{at: now, ev: e, names: t.nameList(e.Down)})
	}
	t.queue = slices.DeleteFunc(t.queue, func(n towerNote) bool { return now.Sub(n.at) > towerRetry })
	return nil
}

func (t *tower) nameList(ids []string) string {
	names := make([]string, 0, towerShown)
	for _, id := range ids[:min(len(ids), towerShown)] {
		n := t.names[id]
		if n == "" {
			n = short(id)
		}
		names = append(names, n)
	}
	list := strings.Join(names, ", ")
	if n := len(ids) - towerShown; n > 0 {
		list += fmt.Sprintf(" e mais %d", n)
	}
	return list
}

// outageView é um lugar sem contato agora, para o painel.
type outageView struct {
	Place, Since, For string
	Missing, Total    int
	Names             string
	Here              bool // na página de uma máquina: ela está entre as que caíram
}

// outagesNow: os lugares sem contato agora. id não vazio: só o da máquina (o lugar dela, ou ela
// entre as que caíram).
func (a *api) outagesNow(id string) []outageView {
	t := &a.tower
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.now().Sub(t.last) > outage.Window {
		return nil // o detector parou: o que ele viu não diz nada de agora
	}
	var out []outageView
	for _, e := range t.track.Open(a.channel.IsConnected) {
		here := id != "" && slices.Contains(e.Down, id)
		if id != "" && !here && t.places[id] != e.Place {
			continue
		}
		out = append(out, outageView{Place: e.Place, Since: e.Since.In(a.tgLocation()).Format("15:04"), For: span(a.now().Sub(e.Since)),
			Missing: e.Partial, Total: e.Total, Names: t.nameList(e.Down), Here: here})
	}
	return out
}

// outageTemplate: o quadro das quedas, nas páginas de quem atende.
const outageTemplate = `{{define "quedas"}}{{if gt (len .) 3}}<p class="aviso erro" role="status">🚨 <b>{{len .}} lugares estão sem contato</b>. Parece o link central, a energia ou a rede deste servidor. {{range $i, $o := .}}{{if $i}}; {{end}}{{.Place}} ({{.Missing}} de {{.Total}}, desde as {{.Since}}){{end}}</p>
{{else}}{{range .}}<p class="aviso erro" role="status">🚨 <b>{{.Place}} está sem contato</b> desde as {{.Since}} (há {{.For}}): {{.Missing}} de {{.Total}} computadores, que caíram quase juntos. Parece rede ou energia{{if .Here}}, e não só este computador{{end}}. <span class="muted">{{.Names}}</span></p>{{end}}{{end}}{{end}}`

// --- No canal ----------------------------------------------------------------------------

// tgOutages manda ao canal as quedas e as voltas (chamada sob a trava da passada, resultsMu).
func (a *api) tgOutages(ctx context.Context, c *telegram.Client, chat string) error {
	if err := a.outagePass(ctx); err != nil || chat == "" {
		return err
	}
	t := &a.tower
	for {
		t.mu.Lock()
		// As do mesmo tipo, seguidas, saem juntas: 40 prédios sem o link central são uma notícia só.
		n := 0
		for n < len(t.queue) && t.queue[n].ev.Back == t.queue[0].ev.Back {
			n++
		}
		notes := slices.Clone(t.queue[:n])
		t.mu.Unlock()
		if n == 0 {
			return nil
		}
		h, kb := a.tgOutageText(notes)
		if err := a.tgChannelSend(ctx, c, chat, h, kb, true); err != nil {
			return err
		}
		t.mu.Lock()
		t.queue = slices.DeleteFunc(t.queue, func(q towerNote) bool {
			return slices.ContainsFunc(notes, func(n towerNote) bool {
				return n.at.Equal(q.at) && n.ev.Place == q.ev.Place && n.ev.Back == q.ev.Back
			})
		})
		t.mu.Unlock()
	}
}

// towerTogether: a partir de quantos lugares a mensagem é uma lista.
const (
	towerTogether = 3
	towerListed   = 15
)

func (a *api) tgOutageText(notes []towerNote) (h telegram.HTML, kb telegram.Keyboard) {
	loc, now, back := a.tgLocation(), a.now(), notes[0].ev.Back
	if !back {
		// Um toque, na conversa privada, conta a todos que a TI já sabe.
		tok := a.tgStateNow().put(tgAction{Kind: tgNoticeNew, Label: tgNoticeLabel(), Expires: now.Add(tgChannelTTL)}, now)
		kb = telegram.Keyboard{{{Text: "📣 Avisar quem usa os computadores", Data: "a:" + tok}}}
	}
	if len(notes) >= towerTogether {
		if back {
			h = telegram.Fmt("🟢 <b>%d lugares voltaram</b>\n", len(notes))
		} else {
			h = telegram.Fmt("🚨 <b>%d lugares perderam o contato ao mesmo tempo</b>\nParece o link central, a energia ou a rede deste servidor.\n", len(notes))
		}
		for i, n := range notes {
			if i == towerListed {
				h += telegram.Fmt("\n<i>… e mais %d</i>", len(notes)-i)
				break
			}
			since := n.ev.Since.In(loc).Format("15:04")
			if back {
				h += telegram.Fmt("\n• %s: %s sem contato, desde as %s", n.ev.Place, span(n.at.Sub(n.ev.Since)), since)
				if n.ev.Partial > 0 {
					h += telegram.Fmt("; faltam %d", n.ev.Partial)
				}
			} else {
				h += telegram.Fmt("\n• %s: <b>%d</b> de %d, às %s", n.ev.Place, len(n.ev.Down), n.ev.Total, since)
			}
		}
	} else {
		for i, n := range notes {
			if i > 0 {
				h += "\n\n"
			}
			since := n.ev.Since.In(loc).Format("15:04")
			if back {
				h += telegram.Fmt("🟢 <b>%s voltou</b>\nFicou %s sem contato (desde as %s).", n.ev.Place, span(n.at.Sub(n.ev.Since)), since)
				if n.ev.Partial > 0 {
					h += telegram.Fmt(" Ainda faltam %d de %d.", n.ev.Partial, len(n.ev.Down))
				}
			} else {
				h += telegram.Fmt("🚨 <b>%s: %d de %d computadores perderam o contato</b>\nQuase juntos, às %s: parece rede ou energia, e não gente desligando.\n%s", n.ev.Place, len(n.ev.Down), n.ev.Total, since, n.names)
			}
		}
	}
	if !back {
		h += "\n\n" + tgHint("Aviso aqui quando voltar.")
	}
	return h, kb
}
