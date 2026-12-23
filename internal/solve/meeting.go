package solve

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/sound"
)

const quiet = 15 // % do volume: quem ouve acha que está desligado

// volume: ", a 60%".
func volume(d *sound.Device) string {
	if d.Volume < 0 {
		return ""
	}
	return fmt.Sprintf(", a %d%%", d.Volume)
}

// change: o botão que abre a tela do sistema, quando ele tem uma.
func (j *judge) change(c *Check, side string) {
	if j.Sound.Settings {
		c.Act = ActOpen + ":" + side
	}
}

func (j *judge) sound() (fine string, try []string) {
	try = []string{
		"No programa da reunião, veja se o microfone não está riscado e se o fone escolhido lá é o mesmo daqui.",
		"Muitos fones têm uma tecla que desliga o microfone, no fio ou na concha.",
		"A reunião é no navegador? Clique no cadeado, ao lado do endereço, e permita o microfone.",
		"Tire o fone, espere dez segundos e ponha em outra entrada. O sem fio: desligue e ligue.",
	}
	s := j.Sound
	if s == nil {
		j.add(Unknown, "Não deu para ler o som deste computador agora", "")
		return "", try
	}
	fine = "O som e o microfone estão em ordem neste computador"
	switch d := s.Out; {
	case !s.OutRead:
		fine = ""
		j.add(Unknown, "Não deu para ler por onde o som sai", "")
	case d == nil:
		j.add(Bad, "O computador não acha alto-falante nem fone", "Tire o fone e ponha de novo, de preferência em outra entrada. O de USB leva até meio minuto para aparecer.")
	case d.Muted || d.Volume == 0:
		j.unmute("O som do computador está desligado", sound.Out, d)
	case d.Volume > 0 && d.Volume < quiet:
		j.unmute(fmt.Sprintf("O volume do computador está muito baixo (%d%%)", d.Volume), sound.Out, d)
	default:
		c := j.add(OK, "O som sai por "+named(d.Name, "uma saída sem nome")+volume(d), "")
		if len(s.Others) > 0 {
			c.Do = "Está ouvindo em outro lugar? Troque a saída. Também há: " + strings.Join(s.Others, ", ") + "."
			j.change(c, sound.Out)
		}
	}
	if len(s.MutedApps) > 0 && s.Out != nil && !s.Out.Muted {
		var names []string
		for _, a := range s.MutedApps {
			names = append(names, AppName(a))
		}
		j.add(Bad, "Sem som no mixer de volume: "+strings.Join(names, ", "), "O computador tem som, mas este programa foi silenciado.").Act = ActUnmute + ":" + sound.Out
	}
	switch d := s.Mic; {
	case j.denied(s.MicAccess, "O microfone está proibido", sound.Mic):
	case !s.MicRead:
		fine = ""
		j.add(Unknown, "Não deu para ler o microfone", "")
	case d == nil:
		j.add(Bad, "O computador não acha nenhum microfone", "Encaixe um fone com microfone. O de um plugue só, redondo, precisa da entrada com o desenho de fone e microfone; a verde só tem som.")
	case d.Muted || d.Volume == 0:
		j.unmute("O microfone está desligado no computador", sound.Mic, d)
	case d.Volume > 0 && d.Volume < quiet:
		j.unmute(fmt.Sprintf("O microfone está muito baixo (%d%%)", d.Volume), sound.Mic, d)
	default:
		j.add(OK, "O microfone é "+named(d.Name, "um sem nome")+volume(d), "")
	}
	return fine, try
}

// unmute: o que um clique resolve.
func (j *judge) unmute(title, side string, d *sound.Device) {
	c := j.add(Bad, title, "")
	c.Act, c.Note = ActUnmute+":"+side, d.Name
}

// denied: os programas estão proibidos de usar isto.
func (j *judge) denied(access, what, side string) bool {
	switch access {
	case sound.DeniedHere:
		j.change(j.add(Bad, what+" para os programas, nas configurações da sua conta", "Ligue as chaves do alto da tela, inclusive a dos aplicativos da área de trabalho."), side)
	case sound.DeniedAll:
		j.add(Bad, what+" neste computador", callTheDesk)
	default:
		return false
	}
	return true
}

func named(name, none string) string {
	if name == "" {
		return none
	}
	return name
}

func (j *judge) webcam() (fine string, try []string) {
	try = []string{
		"A imagem está preta? Veja se há uma tampa na câmera, ou uma tecla com o desenho dela.",
		"No programa da reunião, abra as configurações de vídeo e escolha esta câmera na lista.",
		"A reunião é no navegador? Clique no cadeado, ao lado do endereço, e permita a câmera.",
		"Feche os outros programas que usam a câmera e abra a reunião de novo.",
	}
	s := j.Sound
	if s == nil || !s.CamRead {
		j.add(Unknown, "Não deu para ler as câmeras deste computador agora", "")
		return "", try
	}
	j.denied(s.CamAccess, "A câmera está proibida", sound.Cam)
	ready := slices.DeleteFunc(slices.Clone(s.Cameras), func(c sound.Camera) bool { return c.Problem != "" })
	switch {
	case len(s.Cameras) == 0:
		j.add(Bad, "O computador não acha nenhuma câmera", "No notebook, procure uma tampa na câmera ou uma tecla que a desliga, com o desenho dela riscado. A de fora: tire o cabo e ponha em outra entrada.")
	case len(ready) == 0:
		c := s.Cameras[0]
		j.add(Bad, "A câmera "+named(c.Name, "deste computador")+" está "+c.Problem, callTheDesk)
	default:
		var names []string
		for _, c := range ready {
			names = append(names, named(c.Name, "sem nome"))
		}
		j.add(OK, "O computador vê a câmera: "+strings.Join(names, ", "), "")
	}
	if len(s.CamUse) > 0 {
		var names []string
		for _, a := range s.CamUse {
			names = append(names, AppName(a))
		}
		j.add(Warn, "A câmera está em uso agora: "+strings.Join(names, ", "), "Costuma ser um programa por vez: feche a câmera nele antes de abrir em outro.")
	}
	return "A câmera está em ordem neste computador", try
}
