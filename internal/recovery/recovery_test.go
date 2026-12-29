package recovery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// bancada: um computador de mentira, com o relógio na mão.
type bancada struct {
	t      *testing.T
	k      *Keeper
	s      Service
	agora  time.Time
	feito  []string
	erro   map[string]error
	livre  bool
	porque string
	some   bool // o antivírus: o executável posto de volta some de novo
	cai    bool // inicia e cai
	versao string
}

func (b *bancada) Look(context.Context) (Service, error) { return b.s, b.erro["olhar"] }
func (b *bancada) faz(n string, f func()) error {
	b.feito = append(b.feito, n)
	if err := b.erro[n]; err != nil {
		return err
	}
	f()
	return nil
}
func (b *bancada) PutProgram(context.Context) error {
	return b.faz("arquivo", func() {
		b.s.Program = !b.some
		if b.versao != b.k.Mine {
			b.versao, b.cai = b.k.Mine, false
		}
	})
}
func (b *bancada) Create(context.Context) error {
	return b.faz("criar", func() { b.s.Installed, b.s.Enabled = true, true })
}
func (b *bancada) Enable(context.Context) error { return b.faz("ligar", func() { b.s.Enabled = true }) }
func (b *bancada) Kill(context.Context) error {
	return b.faz("encerrar", func() { b.s.Running = false })
}
func (b *bancada) Start(context.Context) error {
	return b.faz("iniciar", func() { b.s.Running = !b.cai && b.s.Program })
}
func (b *bancada) Version(context.Context) string        { return b.versao }
func (b *bancada) Why(context.Context, time.Time) string { return b.porque }

var tudoBem = Service{Program: true, Installed: true, Enabled: true, Running: true}

func novaBancada(t *testing.T) *bancada {
	b := &bancada{t: t, s: tudoBem, agora: time.Date(2026, 12, 29, 12, 0, 0, 123456, time.UTC), erro: map[string]error{}, livre: true}
	b.versao = "v1"
	b.k = &Keeper{Host: b, Mine: "v1", Dir: t.TempDir(), Every: time.Minute, Now: func() time.Time { return b.agora },
		Sleep: func(_ context.Context, d time.Duration) { b.agora = b.agora.Add(d) },
		Lock:  func() (func(), bool, error) { return func() {}, b.livre, nil }, Log: func(string, ...any) {}}
	return b
}

// passa: d de relógio, com o vigia olhando a cada minuto. Devolve o que havia para contar no fim, e conta.
func (b *bancada) passa(d time.Duration) []protocol.RecoveryIncident {
	b.t.Helper()
	var out []protocol.RecoveryIncident
	for fim := b.agora.Add(d); b.agora.Before(fim); {
		b.agora = b.agora.Add(time.Minute)
		l, err := b.k.Step(b.t.Context())
		if err != nil {
			b.t.Fatal(err)
		}
		if len(l) > 0 {
			if err := (protocol.RecoveryReport{Incidents: l}).Validate(b.agora); err != nil {
				b.t.Fatalf("o servidor recusaria: %v %+v", err, l)
			}
			if err := b.k.Told(l); err != nil {
				b.t.Fatal(err)
			}
			out = append(out, l...)
		}
	}
	return out
}

func (b *bancada) quer(que string, feito ...string) {
	b.t.Helper()
	if !slices.Equal(b.feito, feito) {
		b.t.Errorf("%s: %q, e não %q", que, b.feito, feito)
	}
	b.feito = nil
}

func TestVoltaSozinho(t *testing.T) {
	for nome, c := range map[string]struct {
		s     Service
		quer  string
		feito []string
	}{
		"parado":                {Service{Program: true, Installed: true, Enabled: true}, protocol.RecoveryStopped, []string{"iniciar"}},
		"desativado":            {Service{Program: true, Installed: true}, protocol.RecoveryDisabled, []string{"ligar", "iniciar"}},
		"rodando, e desativado": {Service{Program: true, Installed: true, Running: true}, protocol.RecoveryDisabled, []string{"ligar", "iniciar"}},
		"apagado":               {Service{Program: true}, protocol.RecoveryNoService, []string{"criar", "iniciar"}},
		"sem arquivo":           {Service{Installed: true, Enabled: true}, protocol.RecoveryNoProgram, []string{"arquivo", "iniciar"}},
		"sem nada":              {Service{}, protocol.RecoveryNoProgram, []string{"arquivo", "criar", "iniciar"}},
	} {
		b := novaBancada(t)
		if l := b.passa(10 * time.Minute); len(l) != 0 || len(b.feito) != 0 {
			t.Fatalf("%s: com tudo bem, %q %+v", nome, b.feito, l)
		}
		b.s, b.porque = c.s, "evento 7031"
		parou := b.agora.Add(time.Minute).Truncate(time.Second)
		if l := b.passa(5 * time.Minute); len(l) != 0 {
			t.Errorf("%s: antes da hora: %+v", nome, l)
		}
		b.quer(nome + ", antes da hora")
		l := b.passa(time.Minute)
		b.quer(nome, c.feito...)
		if len(l) != 1 || l[0].Problem != c.quer || !l[0].Since.Equal(parou) || l[0].Tries != 1 || !l[0].Ours || l[0].FixedAt == nil || l[0].Why != "evento 7031" || l[0].Failure != "" {
			t.Errorf("%s: o servidor soube %+v", nome, l)
		}
		if b.s != tudoBem {
			t.Errorf("%s: ficou %+v", nome, b.s)
		}
		if l := b.passa(time.Hour); len(l) != 0 || len(b.feito) != 0 {
			t.Errorf("%s: depois, %q %+v", nome, b.feito, l)
		}
	}
}

// O que não é da conta do vigia: o reinício de alguém, a atualização, a pausa pedida, o serviço bloqueado.
func TestNaoSeMete(t *testing.T) {
	b := novaBancada(t)
	b.s.Running = false
	b.passa(4 * time.Minute)
	b.s.Running = true
	if l := b.passa(10 * time.Minute); len(l) != 0 {
		t.Errorf("reiniciado à mão: %+v", l)
	}
	b.s.Running, b.livre = false, false
	b.passa(time.Hour)
	b.livre = true
	b.passa(5 * time.Minute)
	b.quer("durante a atualização, e logo depois dela")
	b.passa(time.Minute)
	b.quer("a atualização acabou e deixou o serviço parado", "iniciar")

	b = novaBancada(t)
	b.s.Running = false
	if err := Pause(b.k.Dir, b.agora.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.passa(2 * time.Hour)
	b.quer("em pausa")
	b.passa(6 * time.Minute)
	b.quer("a pausa acabou", "iniciar")
	if err := Pause(b.k.Dir, b.agora.Add(2*MaxPause)); err != nil {
		t.Fatal(err)
	}
	if _, on := Paused(b.k.Dir, b.agora); on {
		t.Error("pausa sem fim aceita")
	}
	if err := errors.Join(Resume(b.k.Dir), Resume(b.k.Dir)); err != nil {
		t.Error(err)
	}

	b = novaBancada(t)
	b.s = Service{Program: true, Installed: true, Blocked: true}
	l := b.passa(48 * time.Hour)
	b.quer("bloqueado")
	if len(l) != 1 || l[0].Problem != protocol.RecoveryBlocked || l[0].FixedAt != nil || l[0].Failure == "" {
		t.Errorf("bloqueado: avisa uma vez: %+v", l)
	}
}

// O antivírus tira o arquivo de novo: uma vez por dia, e o servidor sabe por quê.
func TestAntivirusTiraDeNovo(t *testing.T) {
	b := novaBancada(t)
	b.s, b.some = Service{Installed: true, Enabled: true}, true
	l := b.passa(47 * time.Hour)
	b.quer("em dois dias", "arquivo", "iniciar", "arquivo", "iniciar")
	if len(l) != 2 || l[1].Tries != 2 || l[1].FixedAt != nil || !strings.Contains(l[1].Failure, "antivírus") || !l[0].Since.Equal(l[1].Since) {
		t.Fatalf("o servidor soube %+v", l)
	}
	b.some = false // a equipe de segurança fez a exceção
	l = b.passa(5 * time.Hour)
	b.quer("no dia seguinte", "arquivo", "iniciar")
	if len(l) != 1 || l[0].FixedAt == nil || l[0].Tries != 3 {
		t.Errorf("%+v", l)
	}
	// Sem outra cópia, também não insiste.
	b = novaBancada(t)
	b.s, b.erro["arquivo"] = Service{Installed: true, Enabled: true}, errors.New("disco cheio")
	l = b.passa(23 * time.Hour)
	b.quer("sem cópia", "arquivo")
	if len(l) != 1 || !strings.Contains(l[0].Failure, "disco cheio") {
		t.Errorf("%+v", l)
	}
	// E, se o arquivo volta por fora, o serviço não espera um dia.
	b.s.Program = true
	b.passa(16 * time.Minute)
	b.quer("alguém restaurou da quarentena", "iniciar")
}

// Quem é parado sempre: volta, cada vez mais espaçado, e nunca desiste.
func TestParaSempre(t *testing.T) {
	b := novaBancada(t)
	var quando []time.Duration
	inicio := b.agora
	for b.agora.Sub(inicio) < 24*time.Hour {
		b.s.Running = false
		b.passa(time.Minute)
		if len(b.feito) > 0 {
			quando, b.feito = append(quando, b.agora.Sub(inicio).Round(time.Minute)), nil
		}
	}
	if len(quando) < 5 || len(quando) > 8 || quando[1]-quando[0] < 15*time.Minute || quando[2]-quando[1] < time.Hour || quando[4]-quando[3] < 6*time.Hour {
		t.Errorf("em um dia: %v", quando)
	}
	b.s.Running = true
	b.passa(25 * time.Hour)
	b.s.Running = false
	b.feito = nil
	b.passa(7 * time.Minute)
	b.quer("depois de um dia de sossego, de novo na hora", "iniciar")
}

func TestNaoFicaDePe(t *testing.T) {
	b := novaBancada(t)
	b.s.Running, b.cai = false, true
	l := b.passa(10 * time.Minute)
	if len(l) != 1 || l[0].FixedAt != nil || !strings.Contains(l[0].Failure, "não ficou de pé") {
		t.Fatalf("%+v", l)
	}
	b.erro["iniciar"] = errors.New("acesso negado")
	if l = b.passa(20 * time.Minute); len(l) != 1 || !strings.Contains(l[0].Failure, "acesso negado") || l[0].Tries != 2 {
		t.Errorf("%+v", l)
	}
	b.s.Running = true // alguém resolveu
	if l = b.passa(2 * time.Minute); len(l) != 1 || l[0].FixedAt == nil || l[0].Ours {
		t.Errorf("resolvido por outra pessoa: %+v", l)
	}
}

// O agente que cai ao abrir, e que o sistema reabre a cada minuto, é visto de pé por um instante: isso não é ter voltado.
func TestDePePorUmInstante(t *testing.T) {
	b := novaBancada(t)
	b.s.Running, b.cai = false, true
	if l := b.passa(10 * time.Minute); len(l) != 1 || l[0].FixedAt != nil {
		t.Fatalf("%+v", l)
	}
	espera := b.k.Sleep
	b.k.Sleep = func(ctx context.Context, d time.Duration) { b.s.Running = false; espera(ctx, d) }
	b.s.Running = true
	if l := b.passa(time.Minute); len(l) != 0 || b.k.load().Open == nil {
		t.Errorf("de pé por um instante contou como resolvido: %+v", l)
	}
	b.k.Sleep = espera
	b.s.Running = true
	if l := b.passa(time.Minute); len(l) != 1 || l[0].FixedAt == nil {
		t.Errorf("de pé de verdade: %+v", l)
	}
}

func TestTravado(t *testing.T) {
	b := novaBancada(t)
	vivo := func(next time.Time) {
		if err := WriteAlive(b.k.Dir, Alive{At: b.agora, Next: next, Version: "v1"}); err != nil {
			t.Fatal(err)
		}
	}
	vivo(time.Time{})
	b.passa(3 * time.Hour)
	b.quer("à espera do registro, não há prazo")
	vivo(b.agora.Add(time.Hour))
	b.passa(90 * time.Minute)
	b.quer("passou da hora há pouco")
	l := b.passa(10 * time.Minute)
	b.quer("travado", "encerrar", "iniciar")
	if len(l) != 1 || l[0].Problem != protocol.RecoveryHung || !l[0].Ours {
		t.Errorf("%+v", l)
	}
	vivo(b.agora.Add(time.Hour))
	b.agora = b.agora.Add(30 * time.Hour) // o notebook dormiu
	b.passa(20 * time.Minute)
	b.quer("acabou de acordar")
	vivo(b.agora.Add(time.Hour))
	b.passa(30 * time.Minute)
	b.quer("e voltou a andar")
}

// Sem servidor, o que houve fica guardado, com limite; o arquivo estragado não derruba o vigia.
func TestGuardaEContaDepois(t *testing.T) {
	b := novaBancada(t)
	for range 30 {
		b.s.Running = false
		for fim := b.agora.Add(7 * time.Hour); b.agora.Before(fim); b.agora = b.agora.Add(time.Minute) {
			if _, err := b.k.Step(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	l, err := b.k.Step(t.Context())
	if err != nil || len(l) != maxClosed || (protocol.RecoveryReport{Incidents: l}).Validate(b.agora) != nil {
		t.Fatalf("%d %v", len(l), err)
	}
	if err := b.k.Told(l[:5]); err != nil {
		t.Fatal(err)
	}
	if l, _ = b.k.Step(t.Context()); len(l) != maxClosed-5 {
		t.Errorf("%d", len(l))
	}
	if err := writeJSON(b.k.Dir+"/"+recordFile, "x"); err != nil {
		t.Fatal(err)
	}
	if l, err = b.k.Step(t.Context()); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
	b.erro["olhar"] = errors.New("o gerenciador não respondeu")
	if _, err = b.k.Step(t.Context()); err == nil {
		t.Error("sem olhar, não dá para dizer que está tudo bem")
	}
}

// A versão nova que não fica de pé: volta a anterior, e ela não é instalada de novo tão cedo.
func TestVersaoNovaNaoFicaDePe(t *testing.T) {
	b := novaBancada(t)
	b.versao, b.cai, b.s.Running = "v2", true, false
	l := b.passa(2 * time.Hour)
	b.quer("não inicia", "iniciar", "iniciar", "encerrar", "arquivo", "iniciar")
	fim := l[len(l)-1]
	if fim.Problem != protocol.RecoveryUpdate || fim.FixedAt == nil || !strings.Contains(fim.Why, "v2 não ficou de pé; voltou a v1") || b.versao != "v1" {
		t.Errorf("%+v", l)
	}
	if !Rejected(b.k.Dir, "v2", b.agora) || Rejected(b.k.Dir, "v3", b.agora) || Rejected(b.k.Dir, "v2", b.agora.Add(8*24*time.Hour)) {
		t.Error("a versão que não ficou de pé")
	}

	// Inicia, cai um minuto depois e o sistema a inicia de novo: quem olha de vez em quando a vê rodando.
	b = novaBancada(t)
	b.versao = "v2"
	for range maxShort {
		if err := Started(b.k.Dir, "v2", b.agora); err != nil {
			t.Fatal(err)
		}
		b.passa(2 * time.Minute)
	}
	b.quer("ainda não é caso para isso")
	if err := Started(b.k.Dir, "v2", b.agora); err != nil {
		t.Fatal(err)
	}
	if l = b.passa(6 * time.Minute); len(l) != 1 || l[0].Problem != protocol.RecoveryUpdate || b.versao != "v1" {
		t.Errorf("%+v", l)
	}
	b.quer("cai sempre", "encerrar", "arquivo", "iniciar")

	// A mesma versão da cópia, ou quem reinicia o computador: não há para onde voltar, nem por quê.
	b = novaBancada(t)
	for range 10 {
		if err := errors.Join(Started(b.k.Dir, "v1", b.agora), Started(b.k.Dir, "v2", b.agora)); err != nil {
			t.Fatal(err)
		}
		b.agora = b.agora.Add(time.Minute)
	}
	b.passa(time.Hour)
	b.quer("versões que se alternam não contam")
}

func TestPorQueParou(t *testing.T) {
	for stopped, quer := range map[bool]string{true: "pediu ao sistema para parar", false: "encerrado à força"} {
		b := novaBancada(t)
		if err := WriteAlive(b.k.Dir, Alive{At: b.agora, Version: "v1", Stopped: stopped}); err != nil {
			t.Fatal(err)
		}
		b.s.Running, b.porque = false, "o Windows registrou"
		if l := b.passa(7 * time.Minute); len(l) != 1 || !strings.Contains(l[0].Why, quer) || !strings.HasSuffix(l[0].Why, "; o Windows registrou") {
			t.Errorf("%+v", l)
		}
	}
	b := novaBancada(t)
	b.s.Running = false
	if err := SetOff(b.k.Dir, true); err != nil || !Off(b.k.Dir) {
		t.Fatal(err)
	}
	b.passa(time.Hour)
	b.quer("desligada pelo servidor")
	if err := errors.Join(SetOff(b.k.Dir, false), SetOff(b.k.Dir, false)); err != nil || Off(b.k.Dir) {
		t.Fatal(err)
	}
}

// Parando, e nunca para: o Windows espera para sempre, e só encerrar o processo resolve. O que demora menos que isso é com ele.
func TestPresoEmParando(t *testing.T) {
	b := novaBancada(t)
	b.passa(5 * time.Minute)
	b.s = Service{Program: true, Installed: true, Enabled: true, Busy: true}
	b.passa(29 * time.Minute)
	b.quer("ainda pode acabar")
	b.agora = b.agora.Add(8 * time.Hour) // dormiu: a conta recomeça
	b.passa(29 * time.Minute)
	b.quer("depois de dormir")
	b.s.Busy = false
	b.s.Running = true
	b.passa(2 * time.Minute)
	b.quer("acabou sozinho")

	b.s.Running, b.s.Busy = false, true
	b.erro["encerrar"] = errors.New("acesso negado")
	l := b.passa(33 * time.Minute)
	b.quer("não deu para encerrar", "encerrar")
	if len(l) != 1 || l[0].Problem != protocol.RecoveryHung || l[0].FixedAt != nil || !strings.Contains(l[0].Failure, "acesso negado") {
		t.Fatalf("%+v", l)
	}
	delete(b.erro, "encerrar")
	parou := b.k.Host
	b.k.Host = &encerraEAnda{b}
	l = b.passa(20 * time.Minute)
	b.k.Host = parou
	b.quer("na segunda", "encerrar", "iniciar")
	if len(l) != 1 || !l[0].Ours || l[0].Tries != 2 || l[0].FixedAt == nil {
		t.Fatalf("%+v", l)
	}
	b.passa(time.Hour)
	b.quer("de pé")
}

type encerraEAnda struct{ *bancada }

func (b *encerraEAnda) Kill(ctx context.Context) error {
	b.s.Busy = false
	return b.bancada.Kill(ctx)
}
