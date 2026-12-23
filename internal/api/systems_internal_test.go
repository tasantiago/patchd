package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/uptime"
)

// sistemasDeTeste: um servidor que confere sistemas de mentira, com o relógio na mão do teste.
type sistemasDeTeste struct {
	*api
	t     *testing.T
	st    *store.Memory
	agora time.Time
	mu    sync.Mutex
	ruins map[string]string // endereço → motivo
	n     int               // conferências feitas
	certs map[string]time.Time
}

func novosSistemas(t *testing.T, canal TelegramBot) *sistemasDeTeste {
	x := &sistemasDeTeste{t: t, st: store.NewMemory(), agora: time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC), ruins: map[string]string{}, certs: map[string]time.Time{}}
	x.st.SetClock(func() time.Time { return x.agora })
	x.api = &api{store: x.st, tg: canal, now: func() time.Time { return x.agora }, params: paramsFalsos{v: map[string]string{"PATCHD_TIMEZONE": "America/Sao_Paulo"}},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	x.systems.check = func(_ context.Context, a uptime.Address) uptime.Result {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.n++
		if why := x.ruins[a.String()]; why != "" {
			return uptime.Result{Reason: why}
		}
		return uptime.Result{Up: true, Took: 80 * time.Millisecond, CertUntil: x.certs[a.String()]}
	}
	return x
}

func (x *sistemasDeTeste) poe(nome string, mostra, balao bool) (id int64, endereco string) {
	x.t.Helper()
	endereco = fmt.Sprintf("https://%s.exemplo.local/", strings.ToLower(nome))
	id, err := x.st.SaveSystem(x.t.Context(), store.System{Name: nome, Address: endereco, Shown: mostra, Balloon: balao, UpdatedAt: x.agora, UpdatedBy: "ana"})
	if err != nil {
		x.t.Fatal(err)
	}
	return id, endereco
}

// passa avança o relógio, de 15 em 15 segundos, como o laço faz.
func (x *sistemasDeTeste) passa(d time.Duration) {
	x.t.Helper()
	for end := x.agora.Add(d); x.agora.Before(end); x.agora = x.agora.Add(15 * time.Second) {
		if err := x.systemsPass(x.t.Context()); err != nil {
			x.t.Fatal(err)
		}
	}
}

func (x *sistemasDeTeste) avisos(balao bool) string {
	x.t.Helper()
	l, err := x.systemNotices(x.t.Context(), balao)
	if err != nil {
		x.t.Fatal(err)
	}
	var out []string
	for _, n := range l {
		out = append(out, n.Text)
		if n.ID <= protocol.SystemNoticeBase || !n.Until.After(x.agora) || n.Level != protocol.NoticeWarn {
			x.t.Errorf("aviso: %+v", n)
		}
	}
	return strings.Join(out, "|")
}

func TestSistemaCaiEVolta(t *testing.T) {
	x := novosSistemas(t, nil)
	_, pje := x.poe("Processo", true, true)
	x.poe("Correio", true, false)
	_, interno := x.poe("Banco", false, false)
	x.passa(10 * time.Minute)
	if x.n < 3*9 || x.n > 3*12 {
		t.Errorf("uma conferência por minuto em cada um: foram %d", x.n)
	}
	if s := x.avisos(false); s != "" {
		t.Errorf("tudo no ar: %s", s)
	}
	caiu := x.agora
	x.ruins[pje] = "recusou a conexão"
	x.passa(time.Minute + 30*time.Second)
	if d, err := x.systemsDown(t.Context()); err != nil || len(d) != 1 || d[0].Name != "Processo" || d[0].Reason != "recusou a conexão" || d[0].Since != "10:10" {
		t.Fatalf("em um minuto e meio já se sabe, desde %v: %+v %v", caiu, d, err)
	}
	if s := x.avisos(false); s != "Processo está fora do ar desde 10:10. A equipe de TI já sabe." {
		t.Errorf("aviso: %s", s)
	}
	if x.avisos(true) == "" {
		t.Error("com o balão marcado, sai no balão")
	}
	c, err := x.centralSystems(t.Context())
	if err != nil || len(c) != 2 || c[0].Name != "Processo" || c[0].State != protocol.SystemDown || c[0].Since == nil || c[1].State != protocol.SystemUp {
		t.Errorf("Central: %+v %v", c, err)
	}
	// O que é só da TI aparece para ela, e não na Central.
	x.ruins[interno] = "não respondeu em 10 segundos"
	x.passa(2 * time.Minute)
	if d, _ := x.systemsDown(t.Context()); len(d) != 2 {
		t.Errorf("o da TI também: %+v", d)
	}
	if s := x.avisos(false); strings.Contains(s, "Banco") {
		t.Errorf("só para a TI: %s", s)
	}
	delete(x.ruins, pje)
	x.passa(2 * time.Minute)
	if s := x.avisos(false); s != "" {
		t.Errorf("voltou: %s", s)
	}
	q, _ := x.st.SystemOutages(t.Context(), x.agora.Add(-time.Hour), 10)
	if len(q) != 2 || q[1].Name != "Processo" || q[1].End == nil {
		t.Errorf("histórico: %+v", q)
	}
	// Três ou mais, um aviso só, com o número da queda mais nova: o balão sai de novo quando cai mais um.
	for _, n := range []string{"Ponto", "Biblioteca", "Intranet"} {
		x.poe(n, true, false)
	}
	x.passa(2 * time.Minute)
	for _, n := range []string{"ponto", "biblioteca", "intranet"} {
		x.ruins["https://"+n+".exemplo.local/"] = "recusou"
	}
	x.passa(2 * time.Minute)
	if s := x.avisos(false); !strings.HasPrefix(s, "3 sistemas estão fora do ar: ") || strings.Contains(s, "|") {
		t.Errorf("vários: %s", s)
	}
}

// Nenhum responde: quem perdeu a rede foi este servidor. Ninguém é avisado, e a tela diz.
func TestSistemasServidorSemRede(t *testing.T) {
	x := novosSistemas(t, nil)
	var enderecos []string
	for _, n := range []string{"Processo", "Correio", "Ponto"} {
		_, e := x.poe(n, true, true)
		enderecos = append(enderecos, e)
	}
	x.passa(3 * time.Minute)
	for _, e := range enderecos {
		x.ruins[e] = "não há caminho de rede até ele"
	}
	x.passa(10 * time.Minute)
	if d, _ := x.systemsDown(t.Context()); len(d) != 0 || x.avisos(false) != "" {
		t.Errorf("alarme falso para todo mundo: %+v", d)
	}
	v, err := x.systemsData(t.Context(), pageBase{}, 0)
	if err != nil || v.Blind == "" || v.Rows[0].State != "sem conferência" {
		t.Errorf("a tela diz: %q %+v %v", v.Blind, v.Rows, err)
	}
	c, _ := x.centralSystems(t.Context())
	if len(c) != 3 || c[0].State != protocol.SystemUnknown {
		t.Errorf("sem conferência recente, a Central não afirma nada: %+v", c)
	}
	delete(x.ruins, enderecos[0]) // a rede voltou, e dois caíram mesmo
	x.passa(2 * time.Minute)
	if d, _ := x.systemsDown(t.Context()); len(d) != 2 {
		t.Errorf("os que caíram de verdade: %+v", d)
	}
}

// O endereço que nunca respondeu está errado: não vira queda para a instituição inteira.
func TestSistemaQueNuncaRespondeu(t *testing.T) {
	x := novosSistemas(t, nil)
	_, e := x.poe("Errado", true, true)
	x.ruins[e] = "o DNS não conhece o nome"
	x.passa(5 * time.Minute)
	if d, _ := x.systemsDown(t.Context()); len(d) != 0 || x.avisos(false) != "" {
		t.Error("não é queda")
	}
	if c, _ := x.centralSystems(t.Context()); len(c) != 0 {
		t.Errorf("nem aparece na Central: %+v", c)
	}
	v, _ := x.systemsData(t.Context(), pageBase{}, 0)
	if v.Rows[0].State != "nunca respondeu" || v.Rows[0].Detail != "o DNS não conhece o nome" {
		t.Errorf("quem cadastrou vê por quê: %+v", v.Rows[0])
	}
}

func TestDisponibilidadeDoSistema(t *testing.T) {
	x := novosSistemas(t, nil)
	s := store.System{ID: 1, Name: "Processo", CreatedAt: x.agora.Add(-100 * time.Hour), State: uptime.State{Status: uptime.Up, CheckedAt: x.agora}}
	fim := x.agora.Add(-9 * time.Hour)
	quedas := []store.SystemOutage{{SystemID: 1, Start: x.agora.Add(-10 * time.Hour), End: &fim}, {SystemID: 1, Start: x.agora.Add(-30 * time.Minute)}, {SystemID: 2, Start: x.agora.Add(-50 * time.Hour)}}
	if r := x.systemRowOf(s, quedas); r.Uptime != "98,50%" || r.UptimeNote != "2 quedas, 1 h 30 min fora" {
		t.Errorf("em 100 horas, 1h30 fora: %+v", r)
	}
	if r := x.systemRowOf(s, nil); r.Uptime != "100,00%" || r.UptimeNote != "" {
		t.Errorf("sem queda: %+v", r)
	}
	s.CreatedAt = x.agora.Add(-40 * 24 * time.Hour)
	velha := []store.SystemOutage{{SystemID: 1, Start: x.agora.Add(-33 * 24 * time.Hour), End: ptrHora(x.agora.Add(-27 * 24 * time.Hour))}}
	if r := x.systemRowOf(s, velha); r.Uptime != "90,00%" { // só os 3 dias que caem nos últimos 30
		t.Errorf("queda que começou antes da janela: %+v", r)
	}
	for dias, quer := range map[int]string{40: "", 20: "adiado", 5: "falhou", -1: "falhou"} {
		s.State.CertUntil = x.agora.Add(time.Duration(dias) * 24 * time.Hour)
		if r := x.systemRowOf(s, nil); r.CertClass != quer || r.Cert == "" {
			t.Errorf("certificado a %d dias: %+v", dias, r)
		}
	}
}

// lojaSemEscrita: o banco só de leitura (disco cheio).
type lojaSemEscrita struct {
	*store.Memory
	falha bool
}

func (l *lojaSemEscrita) SaveSystemChecks(ctx context.Context, c []store.SystemCheck) error {
	if l.falha {
		return errors.New("disco cheio")
	}
	return l.Memory.SaveSystemChecks(ctx, c)
}

func TestSistemasComOBancoFalhando(t *testing.T) {
	x := novosSistemas(t, nil)
	loja := &lojaSemEscrita{Memory: x.st}
	x.store = loja
	_, e := x.poe("Processo", true, false)
	x.passa(2 * time.Minute)
	x.ruins[e] = "recusou"
	loja.falha = true
	for range 8 {
		if err := x.systemsPass(t.Context()); err == nil {
			t.Fatal("a falha tem de aparecer no log")
		}
		x.agora = x.agora.Add(time.Minute)
	}
	loja.falha = false
	x.passa(3 * time.Minute)
	if d, _ := x.systemsDown(t.Context()); len(d) != 1 {
		t.Errorf("com o banco de volta, a queda é contada: %+v", d)
	}
	if q, _ := x.st.SystemOutages(t.Context(), x.agora, 10); len(q) != 1 {
		t.Errorf("uma queda só: %+v", q)
	}
}

func TestSistemasNoCanal(t *testing.T) {
	f := novoCanalFalso(t, alerts.KindSystems)
	x := novosSistemas(t, f)
	_, pje := x.poe("Processo", true, false)
	_, banco := x.poe("Banco", false, false)
	x.certs[pje] = x.agora.Add(29 * 24 * time.Hour)
	diz := func() []string {
		t.Helper()
		antes := len(f.enviadas())
		if err := x.tgSystems(t.Context(), f.c, "@canal_da_ti"); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range f.enviadas()[antes:] {
			out = append(out, fmt.Sprint(m["text"]))
		}
		return out
	}
	x.passa(2 * time.Minute)
	if m := diz(); len(m) != 1 || !strings.Contains(m[0], "Certificado para renovar") || !strings.Contains(m[0], "Processo") || !strings.Contains(m[0], "28 dias") {
		t.Errorf("certificado: %q", m)
	}
	if m := diz(); len(m) != 0 {
		t.Errorf("uma vez só: %q", m)
	}
	x.ruins[pje], x.ruins[banco] = "recusou a conexão", "não respondeu"
	x.passa(2 * time.Minute)
	m := diz()
	if len(m) != 1 || !strings.Contains(m[0], "🔴 <b>Processo está fora do ar</b> desde 10:02\nrecusou a conexão") || !strings.Contains(m[0], "Banco") || !strings.Contains(m[0], "já vê que a TI sabe") {
		t.Errorf("queda: %q", m)
	}
	delete(x.ruins, pje)
	x.passa(3 * time.Minute)
	if m := diz(); len(m) != 1 || !strings.Contains(m[0], "🟢 <b>Processo voltou</b> às ") || strings.Contains(m[0], "Banco") {
		t.Errorf("volta: %q", m)
	}
	if m := diz(); len(m) != 0 {
		t.Errorf("de novo: %q", m)
	}
	// O canal que ficou mudo por horas não conta a queda velha.
	x.ruins[pje] = "recusou"
	x.passa(3 * time.Hour)
	if m := diz(); len(m) != 0 {
		t.Errorf("queda de três horas atrás: %q", m)
	}
	// Na última semana do certificado, mais um lembrete.
	x.certs[pje] = x.agora.Add(5*24*time.Hour + time.Hour)
	delete(x.ruins, pje)
	x.passa(3 * time.Minute)
	if m := diz(); len(m) != 1 || !strings.Contains(m[0], "(5 dias)") {
		t.Errorf("última semana: %q", m)
	}
	// Sem o tipo ligado no canal, nada sai.
	f.kinds = []string{alerts.KindRequests}
	x.ruins[pje] = "recusou"
	x.passa(3 * time.Minute)
	if m := diz(); len(m) != 0 {
		t.Errorf("desligado: %q", m)
	}
	h := systemWeek([]store.SystemOutage{{Name: "Processo", Start: x.agora.Add(-90 * time.Minute)}, {Name: "Banco", Start: x.agora.Add(-3 * time.Hour), End: ptrHora(x.agora.Add(-time.Hour))}, {Name: "Processo", Start: x.agora.Add(-3 * time.Hour), End: ptrHora(x.agora.Add(-2 * time.Hour))}},
		x.agora.Add(-7*24*time.Hour), x.agora)
	if len(h) != 2 || h[0] != "<b>Processo</b>: 2 quedas, 2 h 30 min fora do ar" || h[1] != "<b>Banco</b>: 1 queda, 2 h 0 min fora do ar" {
		t.Errorf("semana: %q", h)
	}
}

func ptrHora(t time.Time) *time.Time { return &t }
