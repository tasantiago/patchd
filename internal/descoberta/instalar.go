package descoberta

import (
	"regexp"
	"strings"
)

// Hint é uma forma de instalar o agente numa máquina descoberta: o rótulo do método, o
// comando pronto (ou o passo a passo, no caso da GPO) e uma observação curta.
type Hint struct {
	Method  string // "powershell" | "gpo" | "ferramenta" | "ssh"
	Label   string
	Command string
	Note    string
}

// hostName: o que cabe num nome de computador. O nome vem da rede, e o comando é colado por um administrador: nada além disto entra nele.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// InstallHints monta os comandos de instalação para um host, pelo palpite de SO. O nome (vazio: a rede não disse) ou o IP vai concreto; o usuário
// administrador fica a preencher: o patchd não guarda credencial. Todos usam o instalador que o painel monta na página do token (Configuração › Agente): um arquivo só, que já leva o
// endereço do servidor, a CA e o token.
//
// osGuess: "windows" → PowerShell remoto, GPO e a ferramenta da casa; "ssh" → SSH; vazio → os dois lados.
func InstallHints(ip, name, osGuess string) []Hint {
	win := osGuess == "windows" || osGuess == ""
	nix := osGuess == "ssh" || osGuess == ""
	var out []Hint
	if win {
		out = append(out, winHints(ip, name)...)
	}
	if nix {
		out = append(out, sshHint(ip))
	}
	return out
}

// Só entra o que o Windows já tem: o PsExec e parecidos são o que os antivírus mais acusam (docs/antivirus.md).
//
// O instalador passa por uma pasta nova, criada na hora, com nome que ninguém adivinha: com nome fixo em C:\Windows\Temp ou no /tmp, onde qualquer
// usuário cria arquivos, alguém da máquina podia deixar o "instalador" lá antes, continuar dono dele e trocá-lo antes de rodar como administrador;
// no /tmp, também lia o token.
// StartupScript é o instalar.cmd da GPO, com o caminho do instalador na rede. Sai logo onde o agente está inteiro, sem abrir o arquivo da rede. Onde falta a credencial, o
// programa ou o serviço (docs/recuperacao.md), instala por cima.
func StartupScript(msi string) string {
	return `if exist "%ProgramData%\patchd\credential.json" if exist "%ProgramFiles%\patchd\patchd-agent.exe" sc query patchd-agent >nul 2>&1 && exit /b 0
msiexec /i "` + msi + `" /qn`
}

func winHints(ip, name string) []Hint {
	// Pelo nome, o domínio confere que é mesmo o computador. Pelo IP, o PowerShell se recusa a mandar a credencial, a não ser aos hosts confiáveis.
	pc, note := "$pc = '"+name+"'   # "+ip, "Pede WinRM ligado na máquina (Enable-PSRemoting)."
	if !hostName.MatchString(name) {
		pc = "$pc = '" + ip + "'   # se souber o nome dele, troque: pelo IP, só com ele nos hosts confiáveis (a nota abaixo)"
		note += ` Pelo IP, também que ele esteja nos hosts confiáveis do seu computador: Set-Item WSMan:\localhost\Client\TrustedHosts ` + ip + "."
	}
	ps := strings.Join([]string{
		"# PowerShell, na pasta com o instalador do Windows baixado em Configuração › Agente (leva o token dentro)",
		pc,
		`$f = Get-Item .\patchd-agente-*.msi | Select-Object -Last 1`,
		`$s = New-PSSession -ComputerName $pc -Credential DOMINIO\SEU_USUARIO   # com admin local na máquina`,
		`$d = Invoke-Command -Session $s { (New-Item -ItemType Directory "C:\Windows\Temp\patchd-$([guid]::NewGuid())").FullName }`,
		`Copy-Item $f -Destination "$d\instalador.msi" -ToSession $s`,
		`Invoke-Command -Session $s { msiexec.exe /i "$using:d\instalador.msi" /qn | Out-Null; "saiu com $LASTEXITCODE (0: deu certo)" }`,
		"Invoke-Command -Session $s { Remove-Item $using:d -Recurse -Force }; Remove-PSSession $s",
	}, "\n")
	gpo := strings.Join([]string{
		"1. Em Configuração › Agente, crie um token de vários usos e baixe o instalador do Windows: é um arquivo só, com o token dentro.",
		`2. Copie-o para um compartilhamento que só as contas de computador (Domain Computers) leiam e só vocês gravem (ex.: \\servidor\patchd$).`,
		"3. Ao lado dele, crie o instalar.cmd, com estas linhas:",
		"   " + strings.ReplaceAll(StartupScript(`\\servidor\patchd$\patchd-agente-VERSÃO.msi`), "\n", "\n   "),
		"4. Numa GPO na OU das máquinas, em Configuração do Computador › Políticas › Configurações do Windows › Scripts › Inicialização, adicione o instalar.cmd.",
		"5. A GPO pode ficar: o computador em que o agente está inteiro não é tocado, o novo entra sozinho, e o que perdeu o programa ou o serviço é consertado. Quando o token estiver para vencer, renove-o em Configuração › Agente: o arquivo continua o mesmo.",
	}, "\n")
	return []Hint{
		{Method: "powershell", Label: "PowerShell remoto (WinRM)", Command: ps, Note: note + " O instalador some ao final; nenhuma senha fica no servidor."},
		{Method: "gpo", Label: "GPO (em massa)", Command: gpo, Note: "Para muitas máquinas de uma OU de uma vez, sem tocar em cada uma. É pelo script de inicialização: a parte Instalação de software da GPO não serve para este pacote."},
		{Method: "ferramenta", Label: "Pela ferramenta que vocês já usam", Command: "msiexec /i patchd-agente-VERSÃO.msi /qn", Note: "Intune, SCCM, a distribuição de programas do ITSM: o instalador é um .msi, e este é o comando silencioso."},
	}
}

func sshHint(ip string) Hint {
	cmd := strings.Join([]string{
		"# na pasta com o instalador baixado em Configuração › Agente: o .deb, o .rpm ou, para o Mac, o .pkg (leva o token dentro)",
		"ip=" + ip,
		"f=$(ls patchd-*.deb patchd-*.rpm patchd-*.pkg 2>/dev/null | tail -1)",
		`d=$(ssh SEU_USUARIO@$ip 'mktemp -d') &&`,
		`scp "$f" SEU_USUARIO@$ip:"$d/" &&`,
		`ssh -t SEU_USUARIO@$ip "cd $d; case $f in *.deb) sudo apt-get install -y ./$f ;; *.pkg) sudo installer -pkg ./$f -target / ;; *) if command -v zypper >/dev/null; then sudo zypper -n install --allow-unsigned-rpm ./$f; else sudo dnf install -y ./$f; fi ;; esac; cd / && rm -rf $d"`,
	}, "\n")
	return Hint{Method: "ssh", Label: "SSH", Command: cmd, Note: "Para Linux ou macOS. Pede um usuário com sudo. O instalador, com o token, é apagado ao final."}
}
