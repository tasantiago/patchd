package linuxmedia

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// Bench é um pen drive só para vários computadores com a mesma imagem. Dentro dele, cada ficha tem a pasta que teria num pen drive só dela; a resposta da raiz
// acha, pela série, qual é a deste computador, e a põe no lugar do pen drive. Quem não está na lista não passa daí.
type Bench struct {
	Kits []Kit // com a série, a mesma imagem e o mesmo modo de escolher o disco; sem o Agent
	At   time.Time
}

const chooseScript = `#!/bin/sh
# Um pen drive para varios computadores: acha a ficha deste pela serie e poe a pasta dela no lugar do pen drive.
{{COMUM}}A=$(dirname "$0"); F=
SERIE=$(cat /sys/class/dmi/id/product_serial 2>/dev/null | arruma)
case "$SERIE" in
{{FICHAS}}esac
[ -n "$F" ] && [ -f "$A/fichas/$F/patchd/confere.sh" ] || para "ESTE COMPUTADOR NAO ESTA NESTE PEN DRIVE." "A serie dele e: ${SERIE:-nenhuma, o fabricante nao gravou}."
D=$A/fichas/$F/patchd
cp "$D/nome" ` + benchName + ` && cp "$D/ficha.sed" ` + benchSed + ` && cp "$D/ficha.ks" ` + benchKS + ` && cp "$D/resumo" ` + benchSum + ` &&
  mount --bind "$A/fichas/$F" ` + mounted + ` || para "NAO DEU PARA LER A FICHA $F NO PEN DRIVE." "Copie os arquivos de novo."
exit 0
`

// Check confere tudo o que dá para conferir antes de escrever.
func (b Bench) Check() error {
	if len(b.Kits) == 0 {
		return errors.New("escolha pelo menos um computador")
	}
	first := b.Kits[0]
	var serials, names []string
	for _, k := range b.Kits {
		a := k.Answer
		switch {
		case k.Serial == "":
			return fmt.Errorf("%s: sem o número de série na ficha, o pen drive não sabe qual é o computador", a.Computer)
		case slices.Contains(serials, k.Serial):
			return fmt.Errorf("%s: outra ficha escolhida tem a mesma série, %s", a.Computer, k.Serial)
		case slices.Contains(names, strings.ToUpper(a.Computer)):
			return fmt.Errorf("duas fichas escolhidas dão o nome %s", a.Computer)
		}
		serials, names = append(serials, k.Serial), append(names, strings.ToUpper(a.Computer))
		a.Computer, a.PasswordHash = first.Answer.Computer, first.Answer.PasswordHash
		if a != first.Answer || k.Arch != first.Arch || k.Format != first.Format {
			return errors.New("um pen drive para vários computadores leva uma imagem só, e um modo só de escolher o disco")
		}
		k.Agent = []byte("x") // o de verdade só é montado na hora de escrever
		if _, err := k.files(); err != nil {
			return fmt.Errorf("%s: %w", k.Answer.Computer, err)
		}
	}
	return nil
}

// Write escreve o pacote. O agente de cada computador é montado na vez dele: juntos, na memória, seriam centenas de MB.
func (b Bench) Write(w io.Writer, agent func(i int) ([]byte, error)) error {
	if err := b.Check(); err != nil {
		return err
	}
	common := b.Kits[0].Answer
	common.Computer, common.many = benchHost, true
	var cases strings.Builder
	for _, k := range b.Kits {
		fmt.Fprintf(&cases, "  '%s') F=%d ;;\n", k.Serial, k.Order)
	}
	stop := strings.ReplaceAll(stopScript, "{{CONFIRA}}", "abra uma ficha para ele no painel")
	root := append(b.answers(common), file{folder + "/LEIA-ME.txt", "\ufeff" + b.readme()},
		file{folder + "/escolhe.sh", strings.NewReplacer("{{COMUM}}", stop, "{{FICHAS}}", cases.String()).Replace(chooseScript)})
	z := zip.NewWriter(w)
	if err := writeFiles(z, "", root, b.At); err != nil {
		return err
	}
	for i, k := range b.Kits {
		var err error
		if k.Agent, err = agent(i); err != nil {
			return err
		}
		files, err := k.files()
		if err != nil {
			return err
		}
		a := k.Answer
		files = append(files, file{folder + "/nome", a.Computer + "\n"}, file{folder + "/resumo", a.PasswordHash + "\n"}, file{folder + "/ficha.ks", a.kickstartOwn()},
			file{folder + "/ficha.sed", fmt.Sprintf("s|%s|%s|g\ns|%s|%s|g\n", benchHost, a.Computer, benchHash, a.PasswordHash)})
		if err := writeFiles(z, fmt.Sprintf("%s/fichas/%d/", folder, k.Order), files, b.At); err != nil {
			return err
		}
	}
	return z.Close()
}

// answers: a resposta da raiz, comum a todos.
func (b Bench) answers(common Answer) []file {
	switch common.Family {
	case Ubuntu:
		return []file{{"user-data", common.ubuntu()}, {"meta-data", fmt.Sprintf("instance-id: patchd-varios-%d\n", b.At.Unix())}}
	case Kickstart:
		return []file{{"ks.cfg", common.kickstart()}}
	}
	return []file{{"preseed.cfg", common.debian()}, {"boot/grub/grub.cfg", common.debianMenu(b.Kits[0].Arch)}}
}

func (b Bench) readme() string {
	var s strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&s, format+"\n", args...) }
	k := b.Kits[0]
	p("PEN DRIVE DE INSTALAÇÃO PARA %d COMPUTADORES", len(b.Kits))
	p("")
	p("Este pacote NÃO tem o Linux dentro. Ele responde às perguntas do instalador e põe o agente do patchd.")
	p("Cada computador acha a própria ficha pelo número de série. Quem não está na lista abaixo para antes de tocar no disco.")
	p("")
	p("1. Faça o pen drive de instalação com a ISO:")
	p("   %s", k.Image)
	if k.Source != "" {
		p("   Onde está: %s", k.Source)
	}
	if k.SHA256 != "" {
		p("   SHA-256 da ISO: %s", k.SHA256)
	}
	k.instructions(p)
	p("4. Um computador de cada vez por pen drive. Para fazer vários ao mesmo tempo, faça outros iguais.")
	if k.Answer.WipeOnlyDisk {
		p("   ATENÇÃO: o disco interno é APAGADO INTEIRO, sem perguntar. Com mais de um disco, a instalação para e avisa.")
		p("   Isso vale UMA VEZ por computador, e com ele na rede. Para apagar de novo, libere na ficha dele.")
	} else {
		p("   Escolha na tela o disco e a partição. O que estiver nela é apagado.")
	}
	p("5. Deixe os pen drives até o computador reiniciar.")
	p("")
	p("OS COMPUTADORES. A senha da conta de administrador de cada um está em patchd/fichas/<ficha>/patchd/LEIA-ME.txt.")
	p("")
	p("%-8s %-24s %-12s %s", "FICHA", "NOME", "TOMBO", "SÉRIE")
	for _, k := range b.Kits {
		p("%-8d %-24s %-12s %s", k.Order, k.Answer.Computer, or(k.Tombo, "-"), k.Serial)
	}
	p("")
	p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem o token e a senha de todos eles. Terminou, apague o que copiou.")
	return strings.ReplaceAll(s.String(), "\n", "\r\n")
}
