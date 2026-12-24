package cups

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// comandos: o CUPS de mentira, com as respostas que o 2.4 do Ubuntu 24.04 deu.
type comandos struct {
	filas string // a saída do lpstat -v -d
	erro  map[string]error
	fez   []string
}

func (c *comandos) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	c.fez = append(c.fez, name+" "+strings.Join(args, "|"))
	if strings.HasSuffix(name, "/lpstat") {
		return []byte(c.filas), c.erro["lpstat"]
	}
	return nil, c.erro[args[0]]
}

func tudo(string) bool { return true }

func atende(context.Context, string) error { return nil }

const (
	nenhuma = "lpstat: No destinations added.\nno system default destination\n"
	duas    = "device for Colorida: ipp://192.0.2.10/ipp/print\ndevice for PDF: cups-pdf:/\nsystem default destination: PDF\n"
)

func TestFilas(t *testing.T) {
	for nome, x := range map[string]struct {
		saida  string
		erro   error
		quer   []Queue
		padrao string
		volta  error
	}{
		"nenhuma": {nenhuma, errors.New("exit status 1"), nil, "", nil},
		"duas":    {duas, nil, []Queue{{"Colorida", "ipp://192.0.2.10/ipp/print"}, {"PDF", "cups-pdf:/"}}, "PDF", nil},
		"parado":  {"no system default destination\n", errors.New("lpstat: exit status 1 (stderr: lpstat: Scheduler is not running.)"), nil, "", ErrStopped},
	} {
		c := &CUPS{Run: &comandos{filas: x.saida, erro: map[string]error{"lpstat": x.erro}}, Exists: tudo}
		l, p, err := c.Queues(t.Context())
		if !slices.Equal(l, x.quer) || p != x.padrao || !errors.Is(err, x.volta) {
			t.Errorf("%s: %v %q %v", nome, l, p, err)
		}
	}
	if _, _, err := (&CUPS{Run: &comandos{}, Exists: func(string) bool { return false }}).Queues(t.Context()); !errors.Is(err, ErrNoCUPS) {
		t.Errorf("sem o CUPS: %v", err)
	}
}

func TestAdicionar(t *testing.T) {
	c := &comandos{filas: duas}
	var onde []string
	q := &CUPS{Run: c, Exists: tudo, Answer: func(_ context.Context, a string) error { onde = append(onde, a); return nil }}
	copa := protocol.SelfServicePrinter{ID: 7, Name: "Colorida", Path: "ipp://192.0.2.11", Place: "Edifício Sede · 3º andar"}
	nome, err := q.Add(t.Context(), copa)
	if err != nil || nome != "Colorida_2" {
		t.Fatalf("%q %v", nome, err)
	}
	if quer := "/usr/bin/lpadmin -p|Colorida_2|-E|-v|ipp://192.0.2.11/ipp/print|-m|everywhere|-D|Colorida|-L|Edifício Sede · 3º andar|-o|printer-is-shared=false"; c.fez[len(c.fez)-1] != quer {
		t.Errorf("%q", c.fez)
	}
	if len(onde) != 1 || onde[0] != "192.0.2.11:631" || address("ipps://copa.exemplo.local:8631/ipp/print") != "copa.exemplo.local:8631" {
		t.Errorf("perguntou em %q", onde)
	}
	// A que já está no computador, com qualquer nome, não vira outra fila.
	c.fez = nil
	copa.Path = "ipp://192.0.2.10/ipp/print"
	if nome, err := q.Add(t.Context(), copa); err != nil || nome != "Colorida" || len(c.fez) != 1 {
		t.Errorf("repetida: %q %v %q", nome, err, c.fez)
	}
	// O endereço vira argumento de comando: nada além de um endereço de impressora.
	for _, ruim := range []string{`\\srv\cor`, "-o", "ipp://ana:senha@192.0.2.10/ipp/print", "ipp://192.0.2.10/ipp/print?waitjob=false", "file:///etc/shadow", "ipp://192.0.2.10/a b", ""} {
		c.fez = nil
		if _, err := q.Add(t.Context(), protocol.SelfServicePrinter{Name: "x", Path: ruim}); err == nil || len(c.fez) > 0 {
			t.Errorf("%q passou: %q", ruim, c.fez)
		}
	}
}

func TestAdicionarQueFalha(t *testing.T) {
	p := protocol.SelfServicePrinter{Name: "Copa", Path: "ipp://192.0.2.12"}
	for diz, quer := range map[string]error{
		"lpadmin: Unable to connect to 192.0.2.12:631: Host is down":                      ErrNoAnswer,
		"lpadmin: Unable to connect to copa.exemplo.local:631: Name or service not known": ErrNoAnswer,
		"lpadmin: Unable to connect to \"192.0.2.12:631\": Connection timed out":          ErrNoAnswer,
		"lpadmin: Unable to create PPD: No IPP attributes.":                               ErrDriver,
		"lpadmin: Unable to connect to server: Bad file descriptor":                       ErrStopped,
		"lpadmin: The printer or class does not support the \"everywhere\" driver":        ErrDriver,
	} {
		c := &comandos{filas: nenhuma, erro: map[string]error{"-p": errors.New("exit status 1 (stderr: " + diz + ")")}}
		_, err := (&CUPS{Run: c, Exists: tudo, Answer: atende}).Add(t.Context(), p)
		if !errors.Is(err, quer) {
			t.Errorf("%q: %v", diz, err)
		}
		// O CUPS cria a fila mesmo sem a impressora responder: ela não pode ficar.
		if c.fez[len(c.fez)-1] != "/usr/bin/lpadmin -x|Copa" {
			t.Errorf("a fila que não imprime ficou: %q", c.fez)
		}
	}
	// O que ninguém previu volta como veio; o prazo que acabou é a impressora calada.
	c := &comandos{filas: nenhuma, erro: map[string]error{"-p": errors.New("lpadmin: disco cheio")}}
	if _, err := (&CUPS{Run: c, Exists: tudo, Answer: atende}).Add(t.Context(), p); err == nil || !strings.Contains(err.Error(), "disco cheio") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.erro["-p"] = errors.New("signal: killed")
	if _, err := (&CUPS{Run: c, Exists: tudo, Answer: atende}).Add(ctx, p); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("prazo: %v", err)
	}
	// Desligada: nem se chama o lpadmin. O do Debian 13 diria "Success", e o do Ubuntu 22.04, que deu certo.
	c = &comandos{filas: nenhuma}
	calada := func(context.Context, string) error { return errors.New("connect: no route to host") }
	if _, err := (&CUPS{Run: c, Exists: tudo, Answer: calada}).Add(t.Context(), p); !errors.Is(err, ErrNoAnswer) || len(c.fez) != 1 {
		t.Errorf("desligada: %v %q", err, c.fez)
	}
	// Atende na porta, mas não conta o que sabe fazer: o CUPS diz que deu certo, e a fila não imprimiria.
	semPPD := func(p string) bool { return !strings.HasPrefix(p, "/etc/cups/ppd/") }
	if _, err := (&CUPS{Run: c, Exists: semPPD, Answer: atende}).Add(t.Context(), p); !errors.Is(err, ErrDriver) || c.fez[len(c.fez)-1] != "/usr/bin/lpadmin -x|Copa" {
		t.Errorf("sem a descrição: %v %q", err, c.fez)
	}
	if err := dial(t.Context(), "127.0.0.1:1"); err == nil {
		t.Error("ninguém atende na porta 1")
	}
}

func TestPadrao(t *testing.T) {
	c := &comandos{filas: duas}
	q := &CUPS{Run: c, Exists: tudo}
	if err := q.SetDefault(t.Context(), "ipp://192.0.2.10"); err != nil || c.fez[len(c.fez)-1] != "/usr/bin/lpoptions -d|Colorida" {
		t.Errorf("%v %q", err, c.fez)
	}
	if err := q.SetDefault(t.Context(), "ipp://192.0.2.99"); !errors.Is(err, errNotAdded) {
		t.Errorf("que ela não tem: %v", err)
	}
}

func TestNomeDaFila(t *testing.T) {
	tem := []Queue{{"Laser", ""}, {"laser_2", ""}}
	for nome, quer := range map[string]string{"Colorida do 3º andar": "Colorida_do_3o_andar", "Recepção (térreo)": "Recepcao_terreo", "Laser": "Laser_3", "###": "impressora", "-x": "x",
		strings.Repeat("á", 80): strings.Repeat("a", maxQueueName), " a/b#c ": "a_b_c"} {
		if n := freeName(nome, tem); n != quer {
			t.Errorf("%q: %q; quero %q", nome, n, quer)
		}
	}
	if s := oneLine(" --  perto\n da copa "); s != "perto da copa" {
		t.Errorf("%q", s)
	}
}
