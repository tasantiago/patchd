// Package siem manda os eventos de segurança do patchd ao SIEM da instituição (docs/siem.md): a trilha de auditoria inteira e o que os computadores
// contam. Só o próprio servidor, sem programa a mais: syslog (RFC 5424), com o texto em CEF ou em JSON.
package siem

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// Os formatos do texto.
const (
	CEF  = "cef"  // o que mais produtos leem: Trend Micro, ArcSight, QRadar, Sentinel
	JSON = "json" // com os campos do Elastic Common Schema: Elastic, Wazuh, Splunk, Graylog
)

// Event é um evento, já com o que o SIEM precisa para correlacionar.
type Event struct {
	ID      string // único: quem recebe dois iguais fica com um
	At      time.Time
	Action  string
	Label   string
	User    string
	Origin  string // de onde é a conta: local, ad, oidc
	Remote  string // o endereço de quem fez
	Host    string // o computador atingido
	HostID  string
	Target  string
	Detail  string
	Request string
	Hash    string // o da trilha encadeada: prova que o evento do banco é este
	kind
}

var machineID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// FromAudit monta o evento de uma ação da trilha. names: o nome de cada computador. label: o da ação.
func FromAudit(e store.AuditEvent, names map[string]string, label func(string) string) Event {
	x := Event{ID: "auditoria-" + strconv.FormatInt(e.ID, 10), At: e.At, Action: e.Action, Label: label(e.Action), User: e.Username, Origin: e.Source, Remote: e.Remote,
		Target: e.Target, Detail: e.Detail, Request: e.RequestID, Hash: e.Hash, kind: kindOf(e.Action)}
	if machineID.MatchString(e.Target) {
		x.HostID, x.Host = e.Target, names[e.Target]
	}
	switch {
	case e.Action == "terminal.comando":
		// O comando pode ter uma senha, e quem lê o SIEM não é quem lê a trilha. Quem, onde e quando vão; o texto fica no painel.
		if i := strings.Index(x.Detail, " s · "); i >= 0 {
			x.Detail = x.Detail[:i+2] + " · o comando está na trilha do patchd"
		}
	case e.Action == "auditoria.conferir" && strings.HasPrefix(e.Detail, "QUEBRADA"):
		x.kind = kindOf("auditoria.conferir.quebrada")
	case strings.Contains(e.Target, AddrKey) || strings.Contains(e.Detail, AddrKey):
		x.kind = kindOf("parametro.alterar." + destination)
	}
	return x
}

// FromSecurity monta o evento de um computador, da rede ou do servidor.
func FromSecurity(e store.SecurityEvent, names map[string]string) Event {
	return Event{ID: "seguranca-" + strconv.FormatInt(e.ID, 10), At: e.At, Action: e.Action, Label: label(e.Action), Remote: e.Remote, Host: cmp.Or(names[e.MachineID], e.Target), HostID: e.MachineID,
		Target: e.Target, Detail: e.Detail, Request: e.RequestID, kind: kindOf(e.Action)}
}

func (e Event) outcome() string {
	if e.failure {
		return "failure"
	}
	return "success"
}

// ip: o endereço, se for um. A ação pelo robô vem de "telegram".
func (e Event) ip() string {
	if a, err := netip.ParseAddr(e.Remote); err == nil {
		return a.Unmap().String()
	}
	return ""
}

var cefHeader = strings.NewReplacer(`\`, `\\`, `|`, `\|`, "\r", " ", "\n", " ")
var cefValue = strings.NewReplacer(`\`, `\\`, `=`, `\=`, "\r\n", `\n`, "\r", `\n`, "\n", `\n`)

// cef: CEF:0|fabricante|produto|versão|ação|nome|gravidade|campos.
func (e Event) cef(version string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CEF:0|patchd|patchd-server|%s|%s|%s|%d|", cefHeader.Replace(version), cefHeader.Replace(e.Action), cefHeader.Replace(e.Label), e.severity)
	put := func(k, v string) {
		if v != "" {
			if b.String()[b.Len()-1] != '|' {
				b.WriteByte(' ')
			}
			b.WriteString(k + "=" + cefValue.Replace(v))
		}
	}
	custom := func(n int, name, v string) {
		if v != "" {
			put(fmt.Sprintf("cs%dLabel", n), name)
			put(fmt.Sprintf("cs%d", n), v)
		}
	}
	put("rt", strconv.FormatInt(e.At.UnixMilli(), 10))
	put("externalId", e.ID)
	put("act", e.Action)
	put("cat", e.category)
	put("outcome", e.outcome())
	put("src", e.ip())
	put("suser", e.User)
	put("dhost", e.Host)
	put("deviceExternalId", e.HostID)
	put("msg", e.Detail)
	custom(1, "alvo", e.Target)
	custom(2, "mitreAttack", strings.Join(e.attack, ","))
	custom(3, "origemDaConta", e.Origin)
	custom(4, "requestId", e.Request)
	custom(5, "hashDaTrilha", e.Hash)
	if e.ip() == "" {
		custom(6, "por", e.Remote)
	}
	return b.String()
}

// ecs: os campos do Elastic Common Schema; o que é só do patchd fica em patchd.
func (e Event) ecs(version string) string {
	type m = map[string]any
	put := func(x m, k string, v string) {
		if v != "" {
			x[k] = v
		}
	}
	out := m{"@timestamp": e.At.UTC().Format("2006-01-02T15:04:05.000Z"), "ecs": m{"version": "8.17.0"}, "message": strings.TrimSuffix(e.Label+": "+e.Detail, ": "),
		"observer": m{"vendor": "patchd", "product": "patchd-server", "version": version},
		"event":    m{"kind": "event", "dataset": "patchd.seguranca", "id": e.ID, "action": e.Action, "category": []string{e.category}, "severity": e.severity, "outcome": e.outcome()}}
	if e.User != "" {
		out["user"] = m{"name": e.User}
	}
	if ip := e.ip(); ip != "" {
		out["source"] = m{"ip": ip}
	}
	host, own := m{}, m{}
	put(host, "name", e.Host)
	put(host, "id", e.HostID)
	if len(host) > 0 {
		out["host"] = host
	}
	if len(e.attack) > 0 {
		out["threat"] = m{"framework": "MITRE ATT&CK", "technique": m{"id": e.attack}}
	}
	put(own, "nome", e.Label)
	put(own, "alvo", e.Target)
	put(own, "detalhe", e.Detail)
	put(own, "origem_da_conta", e.Origin)
	put(own, "hash_da_trilha", e.Hash)
	if e.ip() == "" {
		put(own, "por", e.Remote)
	}
	out["patchd"] = own
	if e.Request != "" {
		out["http"] = m{"request": m{"id": e.Request}}
	}
	b, _ := json.Marshal(out) // só textos e números
	return string(b)
}

// pri: a prioridade do syslog. 13 é a facilidade de auditoria.
func (e Event) pri() int {
	level := 6 // informativo
	switch {
	case e.severity >= 9:
		level = 2 // crítico
	case e.severity >= 7:
		level = 3 // erro
	case e.severity >= 5:
		level = 4 // aviso
	case e.severity >= 4:
		level = 5 // a notar
	}
	return 13*8 + level
}

// header: um campo do cabeçalho do syslog, que só leva ASCII visível.
func header(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r <= ' ' || r > '~' {
			return -1
		}
		return r
	}, s)
	if s = s[:min(len(s), max)]; s == "" {
		return "-"
	}
	return s
}

// Line é o evento numa linha de syslog (RFC 5424), sem quebra no meio.
func (e Event) Line(format, host, version string) []byte {
	text := e.cef(version)
	if format == JSON {
		text = e.ecs(version)
	}
	return []byte(fmt.Sprintf("<%d>1 %s %s patchd - %s - %s", e.pri(), e.At.UTC().Format("2006-01-02T15:04:05.000Z"), header(host, 255), header(e.Action, 32), text))
}
