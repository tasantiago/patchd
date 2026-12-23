// Package uptime diz se os sistemas da instituição estão no ar (docs/sistemas.md). Confere um endereço
// (uma página ou só uma porta) e decide, de uma conferência para a outra, quando um sistema caiu e quando
// voltou. Não conhece o banco nem o relógio: quem chama guarda o estado e diz a hora.
package uptime

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	// Every: de quanto em quanto tempo cada sistema é conferido.
	Every = time.Minute
	// Recheck: a espera quando falta confirmar uma mudança (a primeira falha, a primeira resposta).
	Recheck = 15 * time.Second
	// DownAfter e UpAfter: quantas conferências seguidas para dizer que caiu, ou que voltou. Uma falha
	// isolada é a rede; três em meio minuto são o sistema.
	DownAfter = 3
	UpAfter   = 2
	// SlowTime e SlowAfter: a demora que quem usa percebe, e quantas seguidas para dizer "lento".
	SlowTime  = 4 * time.Second
	SlowAfter = 3
	// Stale: a conferência mais velha que isto não diz nada de agora.
	Stale = 5 * time.Minute
	// BlindMin: com pelo menos estes sistemas, todos falhando juntos quer dizer que quem perdeu a rede
	// foi este servidor.
	BlindMin = 3

	MaxAddress = 300
)

// As situações de um sistema. Vazia: ainda não respondeu nenhuma vez.
const (
	Up   = "ok"
	Down = "fora"
)

// Address é o que se confere.
type Address struct {
	URL  *url.URL // a página; nil: só a porta
	Host string   // host:porta, quando é só a porta
}

// String é o endereço como fica guardado.
func (a Address) String() string {
	if a.URL != nil {
		return a.URL.String()
	}
	return a.Host
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]{0,251}[A-Za-z0-9_.])?$`)

func checkHost(h string) error {
	if a, err := netip.ParseAddr(h); err == nil {
		if a = a.Unmap(); a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsMulticast() {
			return errors.New("esse endereço é do próprio servidor, e não de um sistema")
		}
		return nil
	}
	switch {
	case !hostName.MatchString(h) || strings.Contains(h, ".."):
		return errors.New("o nome do servidor não parece válido")
	case strings.EqualFold(strings.TrimSuffix(h, "."), "localhost"):
		return errors.New("esse endereço é do próprio servidor, e não de um sistema")
	}
	return nil
}

func checkPort(p string) error {
	if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return errors.New("a porta vai de 1 a 65535")
	}
	return nil
}

// Typed lê o endereço como quem usa o computador o escreve, ou copia da barra do navegador: com ou sem
// https://, com acento no nome, com a página. O que vem depois do "?" fica de fora: pode ter um dado da
// pessoa, e não muda se o site abre. Sem o https:// escrito, o http:// vem como segunda tentativa.
func Typed(v string) ([]Address, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return nil, errors.New("escreva o endereço do site, ou escolha um sistema da lista")
	case strings.HasPrefix(v, `\\`) || len(v) > 2 && v[1] == ':' && v[2] == '\\':
		return nil, errors.New("isso é uma pasta, e não um site")
	case len(v) > 4*MaxAddress || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f }):
		return nil, errors.New("isso não parece um endereço: copie da barra do navegador, como intranet.exemplo.local")
	}
	scheme, rest, found := strings.Cut(v, "://")
	if !found {
		if strings.Contains(strings.SplitN(v, "/", 2)[0], "@") {
			return nil, errors.New("isso parece um e-mail, e não um site")
		}
		scheme, rest = "https", v
	}
	scheme = strings.ToLower(scheme)
	u, err := url.Parse(scheme + "://" + rest)
	if err != nil || u.Host == "" || scheme != "https" && scheme != "http" {
		return nil, errors.New("isso não parece um endereço de site: use algo como intranet.exemplo.local")
	}
	host := u.Hostname()
	if _, err := netip.ParseAddr(host); err != nil {
		if host, err = idna.Lookup.ToASCII(host); err != nil || !hostName.MatchString(host) || strings.Contains(host, "..") {
			return nil, errors.New("o nome do site tem um caractere que não vale: confira letra por letra")
		}
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" {
		if err := checkPort(p); err != nil {
			return nil, err
		}
		host += ":" + p
	}
	at := url.URL{Scheme: scheme, Host: host, Path: cmp.Or(u.Path, "/"), RawPath: u.RawPath}
	list := []Address{{URL: &at}}
	if !found {
		plain := at
		plain.Scheme = "http"
		list = append(list, Address{URL: &plain})
	}
	return list, nil
}

// Parse lê o endereço digitado: https://nome/caminho, http://nome ou nome:porta (só a porta).
func Parse(v string) (Address, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return Address{}, errors.New("diga o endereço do sistema")
	case len(v) > MaxAddress:
		return Address{}, fmt.Errorf("o endereço passa de %d caracteres", MaxAddress)
	case strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f || strings.ContainsRune("\"'<>\\`{}|^", r) }):
		return Address{}, errors.New("o endereço tem um caractere que não vale")
	}
	scheme, rest, found := strings.Cut(v, "://")
	if found && !strings.EqualFold(scheme, "tcp") {
		u, err := url.Parse(v)
		switch {
		case err != nil:
			return Address{}, errors.New("não entendi o endereço: use https://sistema.exemplo.local/ ou servidor:porta")
		case u.Scheme != "https" && u.Scheme != "http":
			return Address{}, errors.New("use https://, http:// ou servidor:porta")
		case u.User != nil:
			return Address{}, errors.New("o endereço não pode levar usuário nem senha")
		case u.Port() != "":
			if err := checkPort(u.Port()); err != nil {
				return Address{}, err
			}
		}
		if err := checkHost(u.Hostname()); err != nil {
			return Address{}, err
		}
		u.Fragment, u.RawFragment = "", ""
		return Address{URL: u}, nil
	}
	if found {
		v = strings.TrimSuffix(rest, "/")
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		name := strings.Trim(strings.SplitN(v, "/", 2)[0], "[]")
		return Address{}, fmt.Errorf("diga como conferir: https://%s (a página) ou %s:443 (só a porta)", name, name)
	}
	if err := checkHost(host); err != nil {
		return Address{}, err
	}
	if err := checkPort(port); err != nil {
		return Address{}, err
	}
	return Address{Host: net.JoinHostPort(host, port)}, nil
}

// Result é uma conferência.
type Result struct {
	Up     bool
	Took   time.Duration
	Reason string // por que não está no ar, para quem atende
	Note   string // está no ar, mas há algo a olhar
	// CertUntil: até quando vale o certificado; zero: sem HTTPS, ou não deu para ver.
	CertUntil time.Time
	// O mesmo em pedaços, para quem escreve outro texto (docs/resolver.md): Step diz onde parou (Step*; vazio:
	// abriu), Code é o que o servidor respondeu, e CertBad, por que o navegador recusaria o certificado (Cert*).
	Step, CertBad string
	Code          int
	Answered      bool // do outro lado veio alguma coisa, nem que seja um erro ou a recusa: há rede até ele
	UnknownCA     bool // quem assinou o certificado não é conhecido daqui
	AsksCert      bool // só abre com o certificado digital de quem entra
}

// Por que o certificado de um site não serve.
const (
	CertExpired = "vencido"
	CertFuture  = "futuro"
	CertName    = "nome"
)

// Change é o que uma conferência mudou.
type Change int

const (
	None Change = iota
	Fell        // caiu
	Back        // voltou
)

// State é a situação de um sistema. Os campos minúsculos só existem na memória de quem confere: perdidos
// num reinício, a contagem recomeça, e a situação continua a mesma.
type State struct {
	Status    string
	Since     time.Time // desde quando está assim: a primeira falha, ou a primeira resposta
	CheckedAt time.Time
	Took      time.Duration
	Slow      bool
	Reason    string // por que está fora; sem estar, a última falha, ainda sem confirmar
	Note      string
	CertUntil time.Time

	fails, oks, slows int
	firstFail         time.Time
	firstOK           time.Time
}

// Pending: a última conferência discordou da situação, e falta confirmar.
func (s State) Pending() bool {
	return s.Status != Down && s.fails > 0 || s.Status == Down && s.oks > 0
}

// Fresh: a conferência ainda vale em now.
func (s State) Fresh(now time.Time) bool { return now.Sub(s.CheckedAt) < Stale }

// Next junta uma conferência à situação. Quem nunca respondeu não "cai": é um endereço errado, e não uma
// queda para contar a todo mundo.
func (s State) Next(r Result, at time.Time) (State, Change) {
	s.CheckedAt, s.Took = at, r.Took
	if !r.CertUntil.IsZero() {
		s.CertUntil = r.CertUntil
	}
	if !r.Up {
		if s.fails == 0 {
			s.firstFail = at
		}
		s.fails, s.oks, s.slows, s.Slow = min(s.fails+1, DownAfter), 0, 0, false
		s.Reason, s.Note = r.Reason, ""
		if s.Status != Up || s.fails < DownAfter {
			return s, None
		}
		s.Status, s.Since = Down, s.firstFail
		return s, Fell
	}
	if s.oks == 0 {
		s.firstOK = at
	}
	s.oks, s.fails, s.Note = min(s.oks+1, UpAfter), 0, r.Note
	if r.Took >= SlowTime {
		s.slows = min(s.slows+1, SlowAfter)
	} else {
		s.slows = 0
	}
	s.Slow = s.slows >= SlowAfter
	switch {
	case s.Status == Up:
		s.Reason = ""
		return s, None
	case s.Status == Down && s.oks < UpAfter:
		return s, None
	}
	change := None
	if s.Status == Down {
		change = Back
	}
	s.Status, s.Since, s.Reason = Up, s.firstOK, ""
	return s, change
}

// sameCert: até quanto tempo depois de vencer um certificado ainda se acredita na data.
const sameCert = 7 * 24 * time.Hour

// reached diz se o resultado prova que este servidor tem rede. O certificado que não vale pela data não prova nada: com
// o relógio daqui errado, todos teriam vencido. Vencido há poucos dias, é o certificado mesmo: um só costuma servir a
// todos os sistemas da casa.
func (r Result) reached(now time.Time) bool {
	switch r.CertBad {
	case CertFuture:
		return false
	case CertExpired:
		return now.Sub(r.CertUntil) < sameCert
	}
	return r.Up || r.Answered
}

// Blind: nada chegou de nenhum dos sistemas que já responderam alguma vez. Com BlindMin ou mais, quem está sem rede é
// este servidor, e dizer que tudo caiu seria um alarme falso para a instituição inteira. Todos respondendo com erro é
// outra coisa: a rede funciona, e o que caiu serve a todos (o banco, o balanceador). Se todos já estavam fora, não há o
// que proteger.
func Blind(states []State, results []Result, now time.Time) bool {
	known, up := 0, 0
	for i, s := range states {
		if s.Status == "" {
			continue
		}
		if results[i].reached(now) {
			return false
		}
		if known++; s.Status != Down {
			up++
		}
	}
	return known >= BlindMin && up > 0
}
