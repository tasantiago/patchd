package api

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O envio dos eventos de segurança ao SIEM (docs/siem.md, internal/siem). Desligado por padrão: sem o endereço em Parâmetros, nada é guardado nem sai.

// siemConfig: o destino de agora. O que está gravado já passou pela conferência; se não passar, é como desligado.
func (a *api) siemConfig() siem.Config {
	if a.params == nil {
		return siem.Config{}
	}
	c, err := siem.ParseAddr(a.params.Value(siem.AddrKey))
	if err != nil || !c.On() {
		return siem.Config{}
	}
	if c.Format = siem.CEF; a.params.Value(siem.FormatKey) == siem.JSON {
		c.Format = siem.JSON
	}
	return c
}

// security guarda um evento que não é ação de ninguém, para o SIEM. A falha vai para o log: o pedido segue.
func (a *api) security(ctx context.Context, e store.SecurityEvent) {
	if !a.siemConfig().On() {
		return
	}
	e.At = a.now()
	e.RequestID = cmp.Or(e.RequestID, RequestID(ctx))
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	if err := a.store.RecordSecurity(ctx, e); err != nil {
		a.logger.Error("SIEM: evento não guardado", "action", e.Action, "machine_id", e.MachineID, "error", err, "request_id", e.RequestID)
	}
}

// siemSeen: o que já virou evento há pouco. O agente recusado insiste a cada 5 minutos, e o SIEM não precisa saber de cada vez.
type siemSeen struct {
	mu   sync.Mutex
	last map[string]time.Time
}

const maxSIEMSeen = 10_000

// once: esta é a primeira vez de key em every.
func (s *siemSeen) once(key string, every time.Duration, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.last[key]; ok && now.Sub(t) < every {
		return false
	}
	if len(s.last) >= maxSIEMSeen || s.last == nil { // nomes inventados não acumulam; o pior é repetir um evento
		s.last = map[string]time.Time{}
	}
	s.last[key] = now
	return true
}

// siemHost: este servidor, no cabeçalho de cada evento.
func (a *api) siemHost() string {
	if u, err := url.Parse(a.publicURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	h, _ := os.Hostname()
	return cmp.Or(h, "patchd")
}

func (a *api) shipper() *siem.Shipper {
	return &siem.Shipper{Store: a.store, Config: a.siemConfig, Label: AuditLabel, Host: a.siemHost(), Version: buildinfo.Get().Version, CA: a.agentCA, Logger: a.logger, Now: a.now,
		Names: func(ctx context.Context) (map[string]string, error) {
			l, err := a.store.Machines(ctx)
			names := make(map[string]string, len(l))
			for _, m := range l {
				names[m.ID] = m.Hostname
			}
			return names, err
		}}
}

// siemLoop manda enquanto este servidor tiver a vez: com vários no mesmo banco, um só.
func (a *api) siemLoop(ctx context.Context) {
	a.security(ctx, store.SecurityEvent{Action: siem.ServerStarted, Target: a.siemHost(), Detail: "versão " + buildinfo.Get().Version})
	ship := func(ctx context.Context) error {
		s := a.shipper()
		defer s.Close()
		for ctx.Err() == nil {
			if err := s.Step(ctx); err != nil && ctx.Err() == nil {
				return err
			}
			pause(ctx, siem.Every)
		}
		return nil
	}
	locker, shared := a.store.(interface {
		WithAdvisoryLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error)
	})
	for ctx.Err() == nil {
		var err error
		if shared {
			_, err = locker.WithAdvisoryLock(ctx, store.LockSIEM, ship)
		} else {
			err = ship(ctx)
		}
		if err != nil && ctx.Err() == nil {
			a.logger.Warn("SIEM: sem o banco para ler os eventos; tento de novo", "error", err)
		}
		pause(ctx, 30*time.Second)
	}
}

// siemView é o quadro da aba Auditoria.
type siemView struct {
	On, Bad     bool
	To, Format  string
	Last, Since string // o último envio; desde quando não consegue
	Problem     string
	Sent        int64
	Test        string // o resultado do teste
	TestBad     bool
}

// siemStale: quanto o envio pode falhar antes de a página inicial dizer. Um SIEM que reinicia volta antes.
const siemStale = 10 * time.Minute

func (a *api) siemViewOf(ctx context.Context, q url.Values) (v siemView, err error) {
	c := a.siemConfig()
	if v.On = c.On(); !v.On {
		return v, nil
	}
	v.To, v.Format = c.String(), strings.ToUpper(c.Format)
	switch t := q.Get("siem"); {
	case t == "ok":
		v.Test = "Evento de teste mandado. Procure por siem.testar no SIEM: o syslog não confirma a chegada, só o SIEM pode dizer."
		if c.Scheme == "udp" {
			v.Test += " Por UDP, nem a conexão é conferida."
		}
	case t != "":
		v.Test, v.TestBad = "O teste não saiu: "+shortError(t, 250)+".", true
	}
	st, ok, err := a.store.SIEMState(ctx)
	if err != nil || !ok {
		return v, err
	}
	v.Sent = st.Sent
	if st.SentAt != nil {
		v.Last = a.stamp(*st.SentAt)
	}
	if st.Failing != nil {
		v.Bad, v.Since, v.Problem = true, a.stamp(*st.Failing), st.Problem
	}
	return v, nil
}

// siemSignal: na página inicial de quem administra, o envio parado.
func (a *api) siemSignal(ctx context.Context) (v dashboardSignal, err error) {
	if !a.siemConfig().On() {
		return v, nil
	}
	st, ok, err := a.store.SIEMState(ctx)
	if err != nil || !ok || st.Failing == nil || a.now().Sub(*st.Failing) < siemStale {
		return v, err
	}
	return dashboardSignal{Label: "O SIEM não recebe os eventos desde " + a.stamp(*st.Failing), Detail: texto.Capital(st.Problem) + ".", N: 1, Href: "/painel/configuracao?aba=auditoria#siem", Color: "atencao"}, nil
}

// siemTestAction: POST /painel/configuracao/auditoria/siem.
func (a *api) siemTestAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	result := "ok"
	if c := a.siemConfig(); !c.On() {
		result = "o envio está desligado"
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := siem.Test(ctx, c, a.agentCA, a.siemHost(), buildinfo.Get().Version, s.Username, a.now()); err != nil {
			a.logger.Warn("SIEM: o teste não saiu", "destino", c.String(), "error", err, "username", s.Username, "request_id", RequestID(r.Context()))
			result = siem.Explain(err)
		}
		a.audit(r, s, "siem.testar", c.String(), result)
	}
	http.Redirect(w, r, "/painel/configuracao?"+url.Values{"aba": {"auditoria"}, "siem": {result}}.Encode()+"#siem", http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("siem").Parse(`{{define "siem"}}<div class="card" id="siem"><div class="card-cab"><h2>Envio ao SIEM</h2>{{if .On}}<span class="nivel-pill {{if .Bad}}grave{{else}}ok{{end}}">{{if .Bad}}parado{{else}}ligado{{end}}</span>{{end}}</div>
{{if .Test}}<p class="aviso {{if .TestBad}}erro{{else}}ok{{end}}" role="status">{{.Test}}</p>{{end}}
{{if not .On}}<p class="muted">Desligado. Com o endereço do SIEM em <a href="/painel/configuracao?aba=parametros">Parâmetros</a> › SIEM, esta trilha e os eventos de segurança dos computadores passam a ir para ele, na hora: login recusado, senha revelada, proteção que caiu, isca mexida. Mesmo que alguém apague o banco, a cópia de lá fica.</p>
{{else}}<p>{{.To}}, em {{.Format}}. {{if .Sent}}{{.Sent}} {{if eq .Sent 1}}evento mandado{{else}}eventos mandados{{end}}; o último em {{.Last}}.{{else}}Nenhum evento mandado ainda.{{end}}</p>
{{if .Bad}}<p class="aviso erro" role="alert">Desde {{.Since}}, os eventos não saem: {{.Problem}}. Eles esperam, e vão todos quando o SIEM voltar (os dos computadores, por até 7 dias).</p>{{end}}
<form class="acao" method="post" action="/painel/configuracao/auditoria/siem"><button class="sec" type="submit">Mandar um evento de teste</button></form>{{end}}</div>{{end}}`))
}
