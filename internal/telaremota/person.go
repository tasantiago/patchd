//go:build windows || linux

package telaremota

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// question é a pergunta a quem está na máquina.
func question(p jobs.ScreenParams) (title, text string) {
	what := "VER"
	if p.Mode == jobs.ScreenControl {
		what = "VER E CONTROLAR (mouse e teclado)"
	}
	return "patchd: pedido para ver a sua tela", fmt.Sprintf("%s, do suporte, quer %s a tela deste computador.\n\nMotivo: %s\n\n"+
		"Vale até as %s. Enquanto durar, um aviso fica no alto da tela, com o botão Encerrar.\n\n"+
		"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, what, p.Reason, p.Until.Local().Format("15:04"))
}

// HelperArgs: a linha de comando do auxiliar (o que o aviso na tela mostra).
func HelperArgs(p jobs.ScreenParams) []string {
	return []string{"tela-auxiliar", "-por", p.By, "-modo", p.Mode, "-ate", p.Until.UTC().Format(time.RFC3339)}
}

// helperOptions é a linha de comando, do lado do auxiliar.
type helperOptions struct {
	by      string
	control bool // senão, só ver: o auxiliar recusa toda entrada
	until   time.Time
}

func parseHelperArgs(args []string) (o helperOptions, err error) {
	fs := flag.NewFlagSet("tela-auxiliar", flag.ContinueOnError)
	fs.StringVar(&o.by, "por", "", "quem vê a tela")
	mode := fs.String("modo", "", "ver ou controlar")
	until := fs.String("ate", "", "o fim da sessão (RFC 3339)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.control = *mode == jobs.ScreenControl
	if o.until, err = time.Parse(time.RFC3339, *until); err != nil {
		return o, fmt.Errorf("-ate inválido: %w", err)
	}
	return o, nil
}

// notice: o texto do aviso na tela, numa linha.
func (o helperOptions) notice() string {
	what := "vendo"
	if o.control {
		what = "vendo e controlando"
	}
	return fmt.Sprintf("patchd: %s está %s a sua tela, até as %s.", strings.Join(strings.Fields(o.by), " "), what, o.until.Local().Format("15:04"))
}

var errViewOnly = errors.New("sessão só para ver: entrada recusada")
