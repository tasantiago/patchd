package solve

import "github.com/tasantiago/patchd/internal/screens"

// screen: a outra tela que não aparece. Ou o computador não a vê (cabo, entrada, adaptador), ou vê e não usa, ou usa como
// continuação da primeira, e ela mostra só o fundo.
func (j *judge) screen() (fine string, try []string) {
	try = []string{
		"Veja se a TV ou o projetor está ligado, e aperte nele o botão da entrada (Source, Input) até aparecer a do cabo: HDMI 1, HDMI 2.",
		"Tire o cabo, espere dez segundos e ponha de novo, firme nas duas pontas.",
		"Usa adaptador, hub ou base? Ligue o cabo direto no computador, ou tente outro adaptador.",
		"Tente outro cabo: é o que mais estraga numa sala de reunião.",
	}
	switch j.OS {
	case "windows":
		try = append(try, "Aperte Windows+P e escolha Duplicar, ou Estender.")
	case "darwin":
		try = append(try, "No menu da maçã, Ajustes do Sistema › Telas.")
	default:
		try = append(try, "Aperte Super+P (a tecla do Windows) para trocar entre os modos.")
	}
	s := j.Screens
	if s != nil && s.Remote {
		j.add(Unknown, "Você está usando este computador de longe", "As telas são as do computador que está na sua frente: confira nele.")
		return "", try
	}
	if s == nil || len(s.Screens) == 0 {
		j.add(Unknown, "Não deu para ver as telas deste computador", "")
		return "", try
	}
	act := func(mode string) string {
		if !s.CanSet {
			return ""
		}
		return ActScreen + ":" + mode
	}
	also := func(title, mode string) {
		if s.CanSet {
			c := j.add(OK, title, "")
			c.Act, c.Tip = act(mode), true
		}
	}
	idle, on := s.Idle(), s.Active()
	other := func(x screens.Screen) string {
		if l := x.Label(); l != "" {
			return " (" + l + ")"
		}
		return ""
	}
	switch {
	case len(idle) > 0:
		j.add(Warn, "O computador vê a outra tela"+other(idle[0])+", mas não a está usando", "").Act = act(screens.Repeat)
		also("Prefere mais espaço? A outra tela pode ser uma continuação desta", screens.Extend)
		return "", try
	case on < 2:
		j.add(Warn, "O computador só vê uma tela", "A outra não chega até ele: é o cabo, o adaptador, ou a entrada escolhida na TV ou no projetor.")
		return "", try
	}
	second := s.Screens[len(s.Screens)-1]
	for _, x := range s.Screens {
		if !x.Own {
			second = x
		}
	}
	switch s.Mode {
	case screens.Extend:
		j.add(Warn, "A outra tela"+other(second)+" está ligada, como continuação desta", "É por isso que ela mostra só o fundo. Para ver nela o mesmo que aqui, repita a tela.").Act = act(screens.Repeat)
		return "", try
	case screens.Repeat:
		j.add(OK, "As duas telas mostram a mesma imagem", "")
		also("Prefere mais espaço? A outra tela pode ser uma continuação desta", screens.Extend)
	default:
		j.add(OK, "O computador está usando a outra tela"+other(second), "")
	}
	return "Para o computador, a outra tela está ligada: falta ela mostrar", try
}
