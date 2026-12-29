package winmedia

import "strings"

// A instalação pela ISO (docs/provisionamento-iso.md): a imagem da casa e os arquivos da ficha vêm pela rede, e não do pen drive. Quem prepara o disco e aplica
// a imagem é o inicio.ps1 da ISO (iso.go); daqui saem os arquivos que ele deixa no disco para a primeira partida.

// NetFile é um arquivo da ficha que o computador busca no servidor.
type NetFile struct {
	Name string // "resposta.xml", ou o que vai para C:\patchd
	Data []byte // nil: o instalador do agente, montado na hora de entregar
}

const (
	// NetAnswer: as respostas da primeira partida (vão para Windows\Panther\unattend.xml).
	NetAnswer = "resposta.xml"
	// NetAgent: o instalador do agente.
	NetAgent = "patchd-agente.msi"

	netSetup = `cmd /q /c if exist C:\patchd\agente.cmd call C:\patchd\agente.cmd C:`
	// netEnd: na primeira partida, os arquivos da ficha saem do disco. Se o pacote do agente não chegou ao lugar dele, ficam, para alguém ver.
	netEnd = `rem O pacote do agente ja esta guardado: os arquivos da ficha saem do disco.
copy /y %1\patchd\instalacao.txt "%WINDIR%\Logs\patchd-instalacao.txt" >nul
if not exist "%D%\{{MSI}}" exit /b 0
(goto) 2>nul & rd /s /q %1\patchd
`
)

// Network são os arquivos da ficha para quem instala pela rede. O sinal de "o sistema está no disco" quem dá é a ISO: o token dela não vai para o disco.
func (k Kit) Network() ([]NetFile, error) {
	k.Agent = []byte("-")
	files, err := k.agentFiles("", strings.ReplaceAll(netEnd, "{{MSI}}", NetAgent))
	if err != nil {
		return nil, err
	}
	a := k.Answer
	a.Applied, a.Check, a.WipeDisk0, a.Setup, a.First = true, "", false, netSetup, firstLogon
	answer, err := a.XML()
	if err != nil {
		return nil, err
	}
	out := []NetFile{{NetAnswer, answer}}
	for _, f := range files {
		name := strings.TrimPrefix(f.name, folder+"/")
		if name == NetAgent {
			f.data = nil
		}
		out = append(out, NetFile{name, f.data})
	}
	return out, nil
}
