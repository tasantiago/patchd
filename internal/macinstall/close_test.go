package macinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/protocol"
)

type naSessao func(name string, args []string) (string, error)

func (f naSessao) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	out, err := f(name, args)
	return []byte(out), err
}

// macComGIMP é um Mac com o GIMP aberto na sessão de uma pessoa.
type macComGIMP struct {
	aberto, naSessao bool          // o processo existe; e é da sessão dela
	teimoso          bool          // tem algo por salvar: não fecha com o pedido
	demora           int           // quantas olhadas o processo ainda leva para sair
	ajudante         bool          // um ajudante de dentro do programa nunca sai
	fecha            time.Duration // a pessoa o fecha neste ponto do prazo
	semPs            time.Duration // o ps para de responder neste ponto
	falha            bool          // o Installomator não consegue baixar
	quebrado         string
	feito            []string // o que aconteceu, na ordem
	esperou          time.Duration
	recado           string
	semAviso         bool // a janela do aviso não abre
}

func (m *macComGIMP) executor(t *testing.T) *Executor {
	const exe = "/Applications/GIMP.app/Contents/MacOS/gimp"
	return &Executor{Dir: t.TempDir(), Shell: "/bin/zsh", Root: t.TempDir(), now: func() time.Time { return time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC) },
		Download: func(_ context.Context, _ string, w io.Writer, _ int64) (int64, error) {
			return io.Copy(w, strings.NewReader(rotulosDoGIMP))
		},
		Run: func(_ context.Context, nome string, _ []string, _ io.Writer) ([]byte, int, error) {
			switch nome {
			case plutilPath:
				return []byte("gimp\n"), 0, nil
			case psPath:
				if m.semPs > 0 && m.esperou >= m.semPs {
					return nil, -1, errors.New("prazo")
				}
				lista := "/sbin/launchd\n/Applications/GIMP.app.velho/Contents/MacOS/gimp\n" // a cópia de outra pasta não é ele
				if m.aberto || m.demora > 0 {
					if !m.aberto {
						m.demora--
					}
					lista += exe + "\n"
				}
				if m.ajudante {
					lista += "/Applications/GIMP.app/Contents/Helpers/ajudante\n"
				}
				return []byte(lista), 0, nil
			case "/bin/zsh":
				m.feito = append(m.feito, "instalou")
				if m.falha {
					return []byte("ERROR: error downloading"), 2, nil
				}
				return []byte("All done!"), 0, nil
			}
			return nil, 0, nil
		},
		Closer: &Closer{
			Mac: macsession.Mac{Users: func(context.Context) ([]protocol.LoggedUser, error) {
				return []protocol.LoggedUser{{Account: "ana.souza", Session: protocol.SessionConsole, Active: true}}, nil
			}, Run: naSessao(func(nome string, args []string) (string, error) {
				js := args[len(args)-1]
				if m.quebrado != "" && strings.Contains(nome+js, m.quebrado) {
					return "", errors.New("falhou")
				}
				if nome == "/usr/bin/id" {
					return "501\n", nil
				}
				if strings.Join(args, " ") == "asuser 501 /usr/bin/sudo -u #501 /usr/bin/open -g /Applications/GIMP.app" {
					m.feito = append(m.feito, "abriu")
					return "", nil
				}
				if !strings.Contains(js, `INSIDE = "/Applications/GIMP.app"`) {
					t.Errorf("olhou outro programa: %s", js)
				}
				lista := "[]"
				if m.aberto && m.naSessao {
					lista = fmt.Sprintf(`[{"id":"org.gimp.gimp","name":"GIMP","path":"/Applications/GIMP.app","pid":%d}]`, 42)
				}
				if strings.Contains(js, "CLOSE = true") {
					m.feito = append(m.feito, "pediu")
					m.aberto = m.aberto && (m.teimoso || !m.naSessao)
				}
				return lista, nil
			})},
			Tell: func(_ context.Context, titulo, texto string) (string, error) {
				m.feito = append(m.feito, "avisou")
				m.recado = titulo + "|" + texto
				if m.semAviso {
					return "", errors.New("ninguém na tela")
				}
				return "ana.souza", nil
			},
			Sleep: func(ctx context.Context, d time.Duration) bool {
				if m.esperou += d; m.fecha > 0 && m.esperou >= m.fecha {
					m.aberto = false
				}
				return ctx.Err() == nil
			},
		},
	}
}

// A campanha que pede para fechar com aviso, num Mac: avisa, espera o prazo, pede que o programa feche como o Encerrar do menu, e só
// então atualiza. O que tem algo por salvar continua aberto, e o pedido é adiado.
func TestFechaComAvisoNoMac(t *testing.T) {
	soma := sha256.Sum256([]byte(rotulosDoGIMP))
	for _, c := range []struct {
		nome    string
		mac     macComGIMP
		pede    bool
		feito   string
		espera  time.Duration
		detalhe string
		erro    string
	}{
		{"fechou", macComGIMP{aberto: true, naSessao: true}, true, "avisou pediu instalou abriu", 5 * time.Minute, "GIMP estava aberto e fechou, com aviso de 5 min; Installomator gimp: All done!", ""},
		{"leva um instante para sair", macComGIMP{aberto: true, naSessao: true, demora: 3}, true, "avisou pediu instalou abriu", 5*time.Minute + 6*time.Second, "GIMP estava aberto e fechou, com aviso de 5 min; ", ""},
		{"a pessoa fecha antes: segue na hora, e não o abre de novo", macComGIMP{aberto: true, naSessao: true, fecha: 40 * time.Second}, true, "avisou pediu instalou", 45 * time.Second, "GIMP estava aberto e fechou, com aviso de 5 min; ", ""},
		{"um ajudante que não sai não segura", macComGIMP{aberto: true, naSessao: true, ajudante: true}, true, "avisou pediu instalou abriu", 5*time.Minute + 10*time.Second, "GIMP estava aberto e fechou, com aviso de 5 min; ", ""},
		{"sem ninguém na tela: fecha do mesmo jeito, e o detalhe diz", macComGIMP{aberto: true, naSessao: true, semAviso: true}, true, "avisou pediu instalou abriu", 5 * time.Minute, "GIMP estava aberto e fechou; o aviso não apareceu na tela (ninguém na tela); Installomator gimp: All done!", ""},
		{"já estava fechado", macComGIMP{}, true, "instalou", 0, "Installomator gimp: All done!", ""},
		{"a campanha não pede", macComGIMP{aberto: true, naSessao: true}, false, "", 0, "", "programa aberto (GIMP)"},
		{"por salvar", macComGIMP{aberto: true, naSessao: true, teimoso: true}, true, "avisou pediu", 6 * time.Minute, "", "programa aberto (GIMP): continuou aberto depois do aviso de 5 min: há algo por salvar, ou uma pergunta dele na tela"},
		{"não é da sessão de ninguém", macComGIMP{aberto: true}, true, "avisou pediu", 5*time.Minute + 10*time.Second, "", "programa aberto (GIMP): continuou aberto depois do aviso de 5 min"},
		{"o ps para de responder: sem saber, conta como aberto", macComGIMP{aberto: true, naSessao: true, semPs: time.Minute}, true, "avisou pediu abriu", 5*time.Minute + 10*time.Second, "", "programa aberto (GIMP): continuou aberto depois do aviso de 5 min"},
		{"sem saber quem usa o Mac", macComGIMP{aberto: true, naSessao: true, quebrado: "/usr/bin/id"}, true, "", 0, "", "ver quem está usando o Mac"},
		{"o pedido não chega", macComGIMP{aberto: true, naSessao: true, quebrado: "CLOSE = true"}, true, "avisou", 5 * time.Minute, "", "ver os programas abertos de ana.souza"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			m := &c.mac
			p := jobs.ThirdPartyParams{App: "gimp", Version: "3.2.8", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(rotulosDoGIMP)), Installer: jobs.InstallerInstallomator, Args: []string{"gimp"}}
			if c.pede {
				p.Close = &jobs.CloseApps{NoticeMinutes: 5}
			}
			detalhe, err := m.executor(t).Install(t.Context(), 1, p)
			if got := strings.Join(m.feito, " "); got != c.feito || !strings.HasPrefix(detalhe, c.detalhe) || m.esperou != c.espera {
				t.Errorf("fez %q, disse %q, e esperou %s", got, detalhe, m.esperou)
			}
			if slices.Contains(m.feito, "avisou") && m.recado != CloseTitle+"|O programa GIMP fecha sozinho às 02:05, em 5 minutos, para ser atualizado.\n\n"+
				"Salve agora o que estiver aberto nele. Se ele fechar sozinho, abre de novo depois da atualização." {
				t.Errorf("recado %q", m.recado)
			}
			if c.erro == "" {
				if err != nil {
					t.Errorf("%v", err)
				}
				return
			}
			// O adiado diz qual programa vigiar, para o pedido ir de novo quando ele fechar.
			var aberto *jobs.OpenError
			if !errors.Is(err, jobs.ErrRetry) || !errors.As(err, &aberto) || !strings.Contains(err.Error(), c.erro) || errors.Is(err, jobs.ErrRefused) {
				t.Errorf("%v", err)
			}
			if c.nome == "não é da sessão de ninguém" && strings.Contains(err.Error(), "salvar") {
				t.Errorf("não há o que salvar: %v", err)
			}
		})
	}

	p := jobs.ThirdPartyParams{App: "gimp", Version: "3.2.8", SHA256: hex.EncodeToString(soma[:]), Size: int64(len(rotulosDoGIMP)), Installer: jobs.InstallerInstallomator,
		Args: []string{"gimp"}, Close: &jobs.CloseApps{NoticeMinutes: 5}}
	// O que o agente fechou volta a abrir mesmo quando a atualização falha, e o detalhe do job diz as duas coisas.
	m := &macComGIMP{aberto: true, naSessao: true, falha: true}
	if detalhe, err := m.executor(t).Install(t.Context(), 1, p); !errors.Is(err, jobs.ErrNotStarted) || strings.Join(m.feito, " ") != "avisou pediu instalou abriu" || !strings.Contains(detalhe, "GIMP estava aberto e fechou") {
		t.Errorf("falhou depois de fechar: %q %v; fez %q", detalhe, err, m.feito)
	}

	// Com prazo longo, o aviso volta 5 minutos antes: a janela do primeiro some sozinha, e quem voltou do almoço não o viu.
	for minutos, quer := range map[int][]string{2: {"em 2 minutos"}, 10: {"em 10 minutos"}, 15: {"em 15 minutos", "em 5 minutos"}, 60: {"em 60 minutos", "em 5 minutos"}} {
		m := &macComGIMP{aberto: true, naSessao: true}
		e, recados, quando := m.executor(t), []string(nil), []time.Duration(nil)
		e.Closer.Tell = func(_ context.Context, _, texto string) (string, error) {
			recados, quando = append(recados, texto), append(quando, m.esperou)
			return "", nil
		}
		longo := p
		longo.Close = &jobs.CloseApps{NoticeMinutes: minutos}
		if _, err := e.Install(t.Context(), 1, longo); err != nil || len(recados) != len(quer) {
			t.Errorf("%d min: %v; recados %q", minutos, err, recados)
			continue
		}
		hora := time.Date(2026, 12, 23, 2, minutos, 0, 0, time.UTC).Format("15:04")
		for i, r := range recados {
			if !strings.Contains(r, "fecha sozinho às "+hora+", "+quer[i]+",") {
				t.Errorf("%d min: recado %d %q", minutos, i, r)
			}
		}
		if len(quer) == 2 && quando[1] != time.Duration(minutos-5)*time.Minute {
			t.Errorf("%d min: o segundo aviso saiu aos %s", minutos, quando[1])
		}
	}

	// O agente parou durante o aviso: ninguém recebeu o pedido de fechar.
	m = &macComGIMP{aberto: true, naSessao: true}
	e := m.executor(t)
	ctx, cancela := context.WithCancel(t.Context())
	defer cancela()
	e.Closer.Sleep = func(context.Context, time.Duration) bool { cancela(); return false }
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, context.Canceled) || strings.Join(m.feito, " ") != "avisou" {
		t.Errorf("%v; fez %q", err, m.feito)
	}
	// Parou com o programa saindo: ele já recebeu o pedido, e abre de novo mesmo assim.
	m = &macComGIMP{aberto: true, naSessao: true, demora: 9}
	e = m.executor(t)
	ctx, cancela = context.WithCancel(t.Context())
	defer cancela()
	dorme := e.Closer.Sleep
	e.Closer.Sleep = func(ctx context.Context, d time.Duration) bool {
		if m.esperou >= 5*time.Minute {
			cancela()
		}
		return dorme(ctx, d)
	}
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, context.Canceled) || strings.Join(m.feito, " ") != "avisou pediu abriu" {
		t.Errorf("%v; fez %q", err, m.feito)
	}
}
