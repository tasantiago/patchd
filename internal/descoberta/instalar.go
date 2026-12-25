package descoberta

import "strings"

// Hint é uma forma de instalar o agente numa máquina descoberta: o rótulo do método, o
// comando pronto (ou o passo a passo, no caso da GPO) e uma observação curta.
type Hint struct {
	Method  string // "psexec" | "powershell" | "ssh" | "gpo"
	Label   string
	Command string
	Note    string
}

// InstallHints monta os comandos de instalação para um host, pelo palpite de SO. O IP vai concreto; o usuário administrador fica a preencher: o
// patchd não guarda credencial. Todos usam o instalador que o painel monta na página do token (Configuração › Agente): um arquivo só, que já leva o
// endereço do servidor, a CA e o token.
//
// osGuess: "windows" → PowerShell remoto, PsExec e GPO; "ssh" → SSH; vazio → os dois lados.
func InstallHints(ip, osGuess string) []Hint {
	win := osGuess == "windows" || osGuess == ""
	nix := osGuess == "ssh" || osGuess == ""
	var out []Hint
	if win {
		out = append(out, winHints(ip)...)
	}
	if nix {
		out = append(out, sshHint(ip))
	}
	return out
}

// O instalador passa por uma pasta nova, criada na hora, com nome que ninguém adivinha: com nome fixo em C:\Windows\Temp ou no /tmp, onde qualquer
// usuário cria arquivos, alguém da máquina podia deixar o "instalador" lá antes, continuar dono dele e trocá-lo antes de rodar como administrador;
// no /tmp, também lia o token. O PsExec -c copia para a pasta do Windows, que é só dos administradores, e apaga no fim.
func winHints(ip string) []Hint {
	const (
		where = ", na pasta com o instalador do Windows baixado em Configuração › Agente (leva o token dentro)"
		pick  = `$f = Get-Item .\patchd-agente-*.exe | Select-Object -Last 1`
	)
	ps := strings.Join([]string{
		"# PowerShell" + where,
		"$ip = '" + ip + "'",
		pick,
		"$s = New-PSSession -ComputerName $ip -Credential (Get-Credential)   # usuário com admin local na máquina",
		`$d = Invoke-Command -Session $s { (New-Item -ItemType Directory "C:\Windows\Temp\patchd-$([guid]::NewGuid())").FullName }`,
		`Copy-Item $f -Destination "$d\instalador.exe" -ToSession $s`,
		`Invoke-Command -Session $s { & "$using:d\instalador.exe" /quiet; "saiu com $LASTEXITCODE (0: deu certo)" }`,
		"Invoke-Command -Session $s { Remove-Item $using:d -Recurse -Force }; Remove-PSSession $s",
	}, "\n")
	pe := strings.Join([]string{
		"# PowerShell, com o PsExec (Sysinternals) no PATH" + where,
		pick,
		`PsExec.exe \\` + ip + ` -u DOMINIO\SEU_USUARIO -h -c $f.FullName /quiet`,
	}, "\n")
	gpo := strings.Join([]string{
		"1. Em Configuração › Agente, crie um token de vários usos e baixe o instalador do Windows: é um arquivo só, com o token dentro.",
		`2. Copie-o para um compartilhamento que só as contas de computador (Domain Computers) leiam e só vocês gravem (ex.: \\servidor\patchd$).`,
		"3. Numa GPO na OU das máquinas, em Configuração do Computador › Políticas › Configurações do Windows › Scripts › Inicialização, adicione:",
		`   \\servidor\patchd$\patchd-agente-VERSÃO.exe   com o parâmetro   /quiet`,
		"4. A GPO pode ficar: onde o agente já está, o instalador não muda nada, e o computador novo entra sozinho. Quando o token vencer, troque o arquivo.",
	}, "\n")
	return []Hint{
		{Method: "powershell", Label: "PowerShell remoto (WinRM)", Command: ps, Note: "Pede WinRM ligado na máquina (Enable-PSRemoting). O instalador some ao final; nenhuma senha fica no servidor."},
		{Method: "psexec", Label: "PsExec", Command: pe, Note: "Pede o compartilhamento ADMIN$ e admin local. O PsExec copia o instalador, roda e apaga."},
		{Method: "gpo", Label: "GPO (em massa)", Command: gpo, Note: "Para muitas máquinas de uma OU de uma vez, sem tocar em cada uma."},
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
