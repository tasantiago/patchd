package userapp

import (
	"context"
	"fmt"
	"html/template"
	"math"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Atende+ Shield (docs/shield.md): a aba "Minha Proteção". Tudo vem do canal local (operação
// shield): o servidor calcula, a Central só desenha. Sem JavaScript e sem estilo inline: o
// anel é um SVG com stroke-dasharray (atributo, não estilo), e as cores vêm de classes, sempre
// acompanhadas de ícone e texto (a cor nunca é a única pista).

const tabShield = "protecao"

// shieldTTL: a Central reaproveita a última resposta por esse tempo (o menu de toda página
// precisa saber se a aba existe).
const shieldTTL = 2 * time.Minute

// IcEscudo é o ícone da aba (o mesmo do painel).
var IcEscudo = ui.IcEscudo

// shieldFetch devolve a "Minha Proteção" (nil: o agente, o servidor ou a política não têm),
// do cache curto, ou do agente com force.
func (a *App) shieldFetch(ctx context.Context, force bool) *protocol.ShieldView {
	a.shieldMu.Lock()
	if !force && !a.shieldAt.IsZero() && a.now().Sub(a.shieldAt) < shieldTTL {
		v := a.shieldView
		a.shieldMu.Unlock()
		return v
	}
	a.shieldMu.Unlock()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpShield})
	var v *protocol.ShieldView
	if err == nil && resp.OK && resp.Shield != nil && resp.Shield.Enabled && resp.Shield.Check() == nil {
		v = resp.Shield
	}
	a.shieldMu.Lock()
	a.shieldView, a.shieldAt = v, a.now()
	a.shieldMu.Unlock()
	return v
}

// ringCircumference: 2πr do anel (r = 52).
var ringCircumference = 2 * math.Pi * 52

// shieldPage é o que a aba desenha.
type shieldPage struct {
	Brand, Mission, Slogan string
	Display                int
	Dash                   string // o trecho preenchido do anel (stroke-dasharray)
	Ring                   string // classe: protegida, quase, atencao, risco, sem_dado
	Sealed, Pending        bool
	OverallLabel           string
	Evaluated              string
	Blockers               []string
	Criteria               []shieldCrit
	Actions                []shieldCrit // os que a pessoa resolve na própria Central
	Player                 *protocol.ShieldPlayerView
	LevelMax, LevelValue   int // para o <meter> do próximo nível
	Badges, Locked         []protocol.ShieldBadgeView
	Recent                 []shieldXP
	Missions               []shieldMission
	Rankings               []shieldRanking
	UpdatesHref            string
}

type shieldCrit struct {
	Label, Status, StatusLabel, Icon, Detail, Blame, Deadline, Action, ActionLabel, ActionHref string
	Mandatory                                                                                  bool
	Points                                                                                     string
}

type shieldXP struct {
	Reason, Day string
	Points      int
}

type shieldMission struct {
	Title, Description, Status, StatusLabel, Progress, Period string
	Percent, XP                                               int
	Collective                                                bool
}

// statusIcon: o símbolo de cada situação (junto do texto).
func statusIcon(s string) string {
	switch s {
	case "conforme":
		return "✓"
	case "dentro_do_prazo":
		return "◷"
	case "aguardando_usuario":
		return "!"
	case "aguardando_ti", "parcial":
		return "…"
	case "nao_conforme":
		return "✕"
	case "excecao":
		return "≈"
	case "nao_aplicavel":
		return "–"
	}
	return "?"
}

func missionLabel(s string) string {
	switch s {
	case "ativa":
		return "em andamento"
	case "agendada":
		return "começa em breve"
	case "concluida":
		return "cumprida"
	}
	return s
}

// shieldPageOf monta a aba.
func (a *App) shieldPageOf(v *protocol.ShieldView) *shieldPage {
	p := &shieldPage{Brand: v.Brand, Mission: v.Mission, Slogan: v.Slogan, Player: v.Player, Pending: v.Machine == nil,
		UpdatesHref: a.base() + "?aba=" + tabUpdates}
	for _, place := range v.Places {
		p.Rankings = append(p.Rankings, shieldRankingOf(place))
	}
	if len(v.Groups) > 0 {
		group := protocol.ShieldPlaceView{Kind: "grupo", Title: "grupos", Rows: v.Groups}
		for _, row := range v.Groups {
			if row.Mine {
				group.Mine, group.Pos = row.Name, row.Pos
			}
		}
		p.Rankings = append(p.Rankings, shieldRankingOf(group))
	}
	loc := a.loc()
	if m := v.Machine; m != nil {
		p.Display, p.Sealed, p.Pending, p.OverallLabel, p.Blockers = m.Display, m.Sealed, m.Pending, m.OverallLabel, m.Blockers
		p.Ring = m.Overall
		if !m.EvaluatedAt.IsZero() {
			p.Evaluated = m.EvaluatedAt.In(loc).Format("02/01 15:04")
		}
		p.Dash = fmt.Sprintf("%.1f %.1f", ringCircumference*float64(m.Display)/100, ringCircumference)
		for _, c := range m.Criteria {
			x := shieldCrit{Label: c.Label, Status: c.Status, StatusLabel: c.StatusLabel, Icon: statusIcon(c.Status), Detail: c.Detail,
				Blame: c.BlameLabel, Mandatory: c.Mandatory, Action: c.Action}
			if c.Status != "nao_aplicavel" && c.Status != "excecao" {
				x.Points = fmt.Sprintf("%s de %s", trimFloat(c.Obtained), trimFloat(c.Weight))
			}
			if c.Deadline != nil {
				x.Deadline = c.Deadline.In(loc).Format("02/01 15:04")
			}
			switch c.Action {
			case "reiniciar":
				x.ActionLabel, x.ActionHref = "Escolher a hora do reinício", a.base()+"?aba="+tabReboot
			case "atualizar":
				x.ActionLabel, x.ActionHref = "Ver as atualizações", a.base()+"?aba="+tabUpdates
			}
			p.Criteria = append(p.Criteria, x)
			if x.ActionHref != "" {
				p.Actions = append(p.Actions, x)
			}
		}
	}
	if pl := v.Player; pl != nil {
		p.Badges, p.Locked = pl.Badges, pl.Locked
		if pl.NextLevelDays > 0 {
			p.LevelMax, p.LevelValue = pl.Protected+pl.NextLevelDays, pl.Protected
		}
		for _, e := range pl.Recent {
			p.Recent = append(p.Recent, shieldXP{Reason: e.Reason, Points: e.Points, Day: e.Day.Format("02/01")})
		}
	}
	for _, m := range v.Missions {
		p.Missions = append(p.Missions, shieldMission{Title: m.Title, Description: m.Description, Status: m.Status, StatusLabel: missionLabel(m.Status),
			Progress: m.Progress, Percent: m.Percent, XP: m.XP, Collective: m.Scope == "coletiva",
			Period: m.StartsAt.In(loc).Format("02/01") + " a " + m.EndsAt.In(loc).Format("02/01")})
	}
	return p
}

func trimFloat(f float64) string {
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
	return strings.Replace(s, ".", ",", 1)
}

// shieldTip é o texto do ícone perto do relógio.
func shieldTip(v *protocol.ShieldView) string {
	if v == nil || v.Machine == nil || v.Machine.Pending {
		return Title
	}
	if v.Machine.Sealed {
		return Title + " — 100% protegido"
	}
	return fmt.Sprintf("%s — proteção %d%% (%s)", Title, v.Machine.Display, v.Machine.OverallLabel)
}

// shieldNotifier decide os avisos do Shield: cada fato uma vez (pelo ID), no máximo um a cada
// MinHours, e só no expediente.
type shieldNotifier struct {
	seen map[string]bool
	last time.Time
}

func (s *shieldNotifier) pick(v *protocol.ShieldView, now time.Time) *protocol.ShieldNotice {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if v == nil || !v.Notify.Enabled {
		return nil
	}
	if h := now.Hour(); h < v.Notify.WorkStart || h >= v.Notify.WorkEnd {
		return nil
	}
	if !s.last.IsZero() && now.Sub(s.last) < time.Duration(max(v.Notify.MinHours, 1))*time.Hour {
		return nil
	}
	for _, n := range v.Notices {
		if !s.seen[n.ID] {
			s.seen[n.ID] = true
			s.last = now
			return &n
		}
	}
	return nil
}

// WatchShield confere a "Minha Proteção" a cada every: atualiza o texto do ícone e manda os
// avisos que passam pelas regras (shieldNotifier). Sem Shield, só mantém o texto padrão.
func (a *App) WatchShield(ctx context.Context, first, every time.Duration, out chan<- Notice) {
	var n shieldNotifier
	wait := first
	lastTip := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		v := a.shieldFetch(cctx, true)
		cancel()
		var notice Notice
		if tip := shieldTip(v); tip != lastTip {
			notice.Tip, lastTip = tip, tip
		}
		if s := n.pick(v, a.now().In(a.loc())); s != nil {
			notice.Shield = s
		}
		if notice.Tip != "" || notice.Shield != nil {
			select {
			case out <- notice:
			default:
			}
		}
	}
}

var _ = template.Must(pageTmpl.New("protecao").Parse(`{{with .Shield}}
<div class="shield-dashboard">
<section class="shield">
  <div class="shield-topo">
    <svg class="anel {{.Ring}}" viewBox="0 0 120 120" width="132" height="132" role="img" aria-label="{{if .Pending}}proteção em avaliação{{else}}proteção {{.Display}}%{{end}}">
      <circle class="trilho" cx="60" cy="60" r="52" fill="none" stroke-width="10"/>
      {{if and (not .Pending) .Display}}<circle class="valor" cx="60" cy="60" r="52" fill="none" stroke-width="10" stroke-linecap="round" stroke-dasharray="{{.Dash}}" transform="rotate(-90 60 60)"/>{{end}}
      <text x="60" y="68" text-anchor="middle" class="num">{{if .Pending}}—{{else}}{{.Display}}%{{end}}</text>
    </svg>
    <div>
      {{if .Brand}}<span class="shield-eyebrow">{{.Brand}}</span>{{end}}
      <h1>{{if .Mission}}{{.Mission}}{{else}}Minha Proteção{{end}}</h1>
      {{if .Pending}}<p class="estado sem_dado">Este computador ainda está sendo avaliado. Volte em alguns minutos.</p>
      {{else if .Sealed}}<p class="estado protegida">✓ <b>Selo 100%</b> · Todos os critérios aplicáveis foram comprovados.</p>
      {{else}}<p class="estado {{.Ring}}"><b>{{.OverallLabel}}</b>{{if eq (len .Blockers) 1}} · Falta um item para o selo 100%.{{else if .Blockers}} · Faltam {{len .Blockers}} itens para o selo 100%.{{end}}</p>{{end}}
      {{if .Evaluated}}<p class="nota">Última avaliação do servidor em {{.Evaluated}}</p>{{end}}
    </div>
  </div>
  {{if .Actions}}<div class="acoes"><h2>O que você pode fazer agora</h2><ul class="lista">{{range .Actions}}
    <li><div><strong>{{if eq .Action "reiniciar"}}Reinício pendente{{else}}{{.Label}}{{end}}</strong><span class="ver">{{.Detail}}{{if .Deadline}} · até {{.Deadline}}{{end}}</span></div><a class="btn" href="{{.ActionHref}}">{{.ActionLabel}}</a></li>
  {{end}}</ul></div>{{end}}
</section>
{{if or .Missions .Badges .Locked .Rankings .Recent}}
<nav class="shield-atalhos" aria-label="Nesta página">
  {{if .Player}}<a href="#progresso">Progresso</a>{{end}}
  {{if .Criteria}}<a href="#criterios">Critérios</a>{{end}}
  {{if .Missions}}<a href="#missoes">Missões</a>{{end}}
  {{if or .Badges .Locked}}<a href="#conquistas">Conquistas</a>{{end}}
  {{if .Rankings}}<a href="#ranking">Ranking</a>{{end}}
  {{if .Recent}}<a href="#historico-xp">Histórico de XP</a>{{end}}
</nav>
{{end}}
{{with .Player}}<section id="progresso"><h2>Seu progresso</h2><ul class="kpis-c">
<li><span class="rot">` + ui.IcAlertas + `Sequência</span><b>{{.Streak}}</b><small>dias úteis seguidos (melhor: {{.Best}})</small></li>
<li><span class="rot">` + ui.IcEscudo + `Dias protegidos</span><b>{{.Protected}}</b><small>no total</small></li>
<li><span class="rot">` + ui.IcGeral + `XP</span><b>{{.XP}}</b><small>pontos de experiência</small></li>
<li><span class="rot">` + ui.IcAneis + `Nível</span><b>{{if .Level}}{{.Level}}{{else}}—{{end}}</b><small>{{if .NextLevel}}{{if eq .NextLevelDays 1}}falta 1 dia{{else}}faltam {{.NextLevelDays}} dias{{end}} para {{.NextLevel}}{{else if .Level}}nível máximo{{end}}</small></li></ul>
{{if $.Shield.LevelMax}}<label class="nivel">Rumo a {{.NextLevel}} <meter min="0" max="{{$.Shield.LevelMax}}" value="{{$.Shield.LevelValue}}">{{$.Shield.LevelValue}} de {{$.Shield.LevelMax}}</meter></label>{{end}}
<p class="nota">Você ganha um dia na sequência ao terminar o dia útil com o selo 100%. Pendências da TI ou da automação pausam a contagem. Se você perder o prazo de uma ação sua, a sequência recomeça.</p></section>{{end}}
{{if .Criteria}}<section id="criterios"><h2>Como a pontuação é formada</h2><ul class="lista crit">{{range .Criteria}}<li><div><strong>{{.Label}}{{if .Mandatory}} <span class="ver">(obrigatório para o selo)</span>{{end}}</strong>
<span class="ver">{{.Detail}}{{if .Blame}} · responsável: {{.Blame}}{{end}}{{if .Deadline}} · prazo: {{.Deadline}}{{end}}</span></div>
<span class="st {{.Status}}"><span><span aria-hidden="true">{{.Icon}}</span> {{.StatusLabel}}</span>{{if .Points}}<small>{{.Points}} pontos</small>{{end}}</span></li>{{end}}</ul></section>{{end}}
{{if .Missions}}<section id="missoes"><h2>Missões</h2><ul class="lista">{{range .Missions}}<li><div><strong>{{.Title}}</strong><span class="ver">{{if .Collective}}missão coletiva · {{end}}{{.Period}} · {{.StatusLabel}}{{if .XP}} · {{.XP}} XP{{end}}</span>{{if .Description}}<span class="ver">{{.Description}}</span>{{end}}
<progress aria-label="{{.Title}}" max="100" value="{{.Percent}}">{{.Percent}}%</progress><span class="ver">{{.Progress}}</span></div></li>{{end}}</ul></section>{{end}}
{{if or .Badges .Locked}}<section id="conquistas"><h2>Conquistas</h2><ul class="medalhas">{{range .Badges}}<li class="ganha"><span class="sr">Conquistada</span><span class="shield-medal" aria-hidden="true"><svg viewBox="0 0 64 72" width="54" height="60"><path d="M12 3h16l9 26-15 8zM36 3h16L42 37l-15-8z" fill="#2563eb"/><circle cx="32" cy="46" r="23" fill="#f5c451" stroke="#a66c13" stroke-width="2"/><circle cx="32" cy="46" r="17" fill="#fff1b8" stroke="#d69e2e"/><path d="m23 46 6 6 12-13" fill="none" stroke="#81520d" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/></svg></span><strong>{{.Name}}</strong><small>{{.Description}}</small></li>{{end}}
{{range .Locked}}<li class="falta"><span class="sr">A conquistar</span><span class="shield-medal" aria-hidden="true"><svg viewBox="0 0 64 72" width="54" height="60"><path d="M12 3h16l9 26-15 8zM36 3h16L42 37l-15-8z" fill="#94a3b8"/><circle cx="32" cy="46" r="23" fill="#e2e8f0" stroke="#94a3b8" stroke-width="2"/><rect x="24" y="43" width="16" height="13" rx="3" fill="#64748b"/><path d="M27 43v-5a5 5 0 0 1 10 0v5" fill="none" stroke="#64748b" stroke-width="3"/></svg></span><strong>{{.Name}}</strong><small>{{.Description}}</small></li>{{end}}</ul></section>{{end}}
{{if .Rankings}}{{template "shield-ranking" .}}{{end}}
{{if .Recent}}<section id="historico-xp"><h2>De onde veio seu XP</h2><ul class="lista">{{range .Recent}}<li><div><strong>{{.Reason}}</strong><span class="ver">{{.Day}}</span></div><span class="selo {{if lt .Points 0}}atencao{{else}}sucesso{{end}}">{{if gt .Points 0}}+{{end}}{{.Points}} XP</span></li>{{end}}</ul></section>{{end}}
{{if .Slogan}}<p class="slogan">{{.Slogan}}</p>{{end}}
</div>{{end}}` + shieldRankingTemplate))

// shieldCSS: o estilo da aba (no estilo.css, sem inline).
const shieldCSS = `
.shield-dashboard{display:grid;grid-template-columns:minmax(0,1fr);gap:1.1rem;overflow-wrap:anywhere}
.shield-dashboard>section{margin:0;padding:1.4rem}
.shield-dashboard h2{color:var(--texto);font-size:1.12rem;letter-spacing:-.02em;margin:0 0 .9rem}
.shield-dashboard .shield{padding:0;overflow:hidden}
.shield-topo{display:flex;align-items:center;gap:1.7rem;padding:1.5rem 2rem;background:linear-gradient(115deg,#10213b,#173b70 65%,#185b7b);color:#fff}
.shield-topo>div{min-width:0}
.shield-topo h1{margin:.25rem 0 .6rem;font-size:clamp(1.55rem,3.2vw,2rem);letter-spacing:-.035em;color:#fff}
.shield-eyebrow{display:block;font-size:.71rem;letter-spacing:.1em;font-weight:700;text-transform:uppercase;color:#c2dbff}
.shield-topo .anel{width:8.8rem;height:8.8rem;flex:none}
.shield-topo .trilho{stroke:#ffffff30}.shield-topo .num{fill:#fff;font-size:25px;font-weight:700}
.shield-topo .valor{stroke:#a8c0d9}.shield-topo .protegida .valor{stroke:#5ee3a1}.shield-topo .quase .valor{stroke:#8bcaff}
.shield-topo .atencao .valor{stroke:#fbd36e}.shield-topo .risco .valor{stroke:#ff9c9c}
.shield-topo .estado{margin:0;color:#fff;font-size:.95rem}
.shield-topo .estado b{display:inline-block}.shield-topo .estado b::first-letter{text-transform:uppercase}
.shield-topo .nota{color:#c2dbff;margin-top:.35rem;font-size:.8rem}
.shield .acoes{padding:1.2rem 1.4rem}.shield .acoes h2{font-size:.95rem;margin:0 0 .4rem}
.shield .acoes li{flex-wrap:wrap}.shield .acoes li:first-child{padding-top:0}.shield .acoes li:last-child{padding-bottom:0}
.shield .acoes li>div{flex:1 1 16rem}.shield .acoes a.btn{white-space:normal}
.shield-atalhos{display:flex;flex-wrap:wrap;gap:.25rem .45rem}
.shield-atalhos a{display:flex;align-items:center;min-height:2.4rem;padding:.35rem .85rem;border:1px solid var(--borda);background:#fff;color:var(--azul);font-weight:600;font-size:.84rem;text-decoration:none;border-radius:999px}
.shield-atalhos a:hover{background:#eef5fd;border-color:var(--azul)}
.shield-dashboard .kpis-c{list-style:none;padding:0;margin:0;display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:.75rem}
.shield-dashboard .kpis-c li{display:flex;gap:.35rem;flex-direction:column;padding:.9rem 1rem;border:1px solid var(--borda);border-radius:12px;background:#f7f9fd}
.shield-dashboard .kpis-c .rot{display:flex;align-items:center;justify-content:space-between;gap:.2rem;color:var(--muted);font-size:.83rem;font-weight:600}
.shield-dashboard .kpis-c .ic{order:1;flex:none;width:1.2rem;height:1.2rem;color:var(--azul)}
.shield-dashboard .kpis-c b{font-size:1.65rem;letter-spacing:-.035em;line-height:1.2;font-variant-numeric:tabular-nums}
.shield-dashboard .kpis-c li:last-child b{font-size:1.1rem}
.shield-dashboard .kpis-c small{font-size:.78rem;line-height:1.4;color:var(--muted)}
.shield-dashboard .nivel{display:flex;flex-wrap:wrap;align-items:center;gap:.3rem .85rem;margin-top:1rem;font-size:.88rem;font-weight:600}
.shield-dashboard .nivel meter{flex:1 1 10rem;min-width:0;height:1rem}
.shield-dashboard .nivel meter::-webkit-meter-bar{border:0;background:#e5edfa}
.shield-dashboard .nivel meter::-webkit-meter-optimum-value{background:#2479d9;border-radius:8px}
.shield-dashboard .nivel meter::-moz-meter-bar{background:#2479d9}
.shield-dashboard progress{width:100%;height:.8rem;margin:.35rem 0 .1rem;accent-color:var(--azul)}
.shield-dashboard #missoes li>div{width:100%}
.shield-dashboard .st{display:flex;flex-direction:column;align-items:flex-end;gap:.2rem;text-align:right;font-size:.82rem;flex:none;max-width:45%}
.shield-dashboard .st small{color:var(--muted);font-size:.78rem}
.shield-dashboard .st>span{font-weight:600;background:#edf1fa;color:#30486f;padding:.18rem .6rem;border-radius:12px}
.shield-dashboard .st.conforme>span{background:#e4f8f0;color:#116347}
.shield-dashboard .st.nao_conforme>span{background:#ffecec;color:#96252a}
.shield-dashboard .st.aguardando_usuario>span{background:#fff3dc;color:#80520c}
.shield-dashboard .medalhas{list-style:none;margin:0;padding:0;display:grid;grid-template-columns:repeat(auto-fit,minmax(min(10rem,100%),1fr));gap:.85rem}
.shield-dashboard .medalhas li{display:flex;flex-direction:column;align-items:center;text-align:center;padding:1rem .65rem;border:1px solid var(--borda);border-radius:12px;gap:.4rem}
.shield-dashboard .medalhas .ganha{background:#fffbef;border-color:#ecd49b}
.shield-dashboard .medalhas .falta{background:#f7f9fd;color:var(--muted);border-style:dashed}
.shield-dashboard .medalhas strong{font-size:.92rem}.shield-dashboard .medalhas small{font-size:.8rem;line-height:1.4}
.shield-dashboard .slogan{text-align:center;color:var(--muted);font-style:italic;margin:.5rem 0 1rem}
@media(max-width:1100px) and (min-width:961px),(max-width:800px){
.shield-dashboard .kpis-c{grid-template-columns:repeat(2,minmax(0,1fr))}
}
@media(max-width:600px){
.shield-dashboard>section,.shield .acoes{padding:1rem}
.shield-topo{flex-direction:column;gap:.75rem;text-align:center;padding:1.2rem 1rem}.shield-topo .anel{width:7rem;height:7rem}
.shield-atalhos{gap:.4rem}.shield-atalhos a{padding:.4rem .7rem;min-height:2.75rem}
.shield .acoes a.btn{width:100%;text-align:center}.shield .acoes li{gap:.55rem}
.shield-dashboard .kpis-c{gap:.55rem}.shield-dashboard .kpis-c li{padding:.7rem}
.shield-dashboard .crit li{flex-direction:column;align-items:stretch;gap:.5rem}
.shield-dashboard .st{max-width:none;align-items:center;flex-direction:row;gap:.5rem;flex-wrap:wrap;text-align:left}
}
@media(max-width:380px){.shield-dashboard .kpis-c .ic{display:none}}
` + shieldRankingCSS
