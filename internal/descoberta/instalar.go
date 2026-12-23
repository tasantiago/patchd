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

// InstallHints monta os comandos de instalação para um host, pelo palpite de SO. O IP vai
// concreto; o usuário administrador e o token ficam a preencher — o patchd não guarda
// credencial. O token sai de Configuração › Agente, salvo em patchd-token.txt.
//
// osGuess: "windows" → PowerShell remoto, PsExec e GPO; "ssh" → SSH; vazio → os dois lados.
func InstallHints(ip, server, osGuess string, ca bool) []Hint {
	if server == "" {
		server = "https://<endereço-do-servidor>"
	}
	win := osGuess == "windows" || osGuess == ""
	nix := osGuess == "ssh" || osGuess == ""
	var out []Hint
	if win {
		out = append(out, winHints(ip, server, ca)...)
	}
	if nix {
		out = append(out, sshHint(ip, server, ca))
	}
	return out
}

// Os arquivos passam por uma pasta nova, criada na hora, com nome que ninguém adivinha: com nomes fixos em
// C:\Windows\Temp ou no /tmp, onde qualquer usuário cria arquivos, alguém da máquina podia deixar o
// "instalador" lá antes, continuar dono dele e trocá-lo antes de rodar como administrador; no /tmp, também
// lia o token. O install guarda a CA na pasta de dados: a pasta de passagem pode sumir.
func winHints(ip, server string, ca bool) []Hint {
	const exe = "patchd-agent-windows-amd64.exe"
	caCopy, caRemote, caTemp, caShare := "", "", "", ""
	if ca {
		caCopy = ", ca.crt"
		caRemote = ` -ca-file "$using:d\ca.crt"`
		caTemp = ` -ca-file "C:\$d\ca.crt"`
		caShare = ` -ca-file \\servidor\patchd$\ca.crt`
	}
	// PowerShell remoto (WinRM): copia os arquivos pela sessão e roda o install.
	ps := strings.Join([]string{
		"# PowerShell; crie um token em Configuração › Agente e salve patchd-token.txt na pasta atual",
		"$ip = '" + ip + "'",
		"$s = New-PSSession -ComputerName $ip -Credential (Get-Credential)   # usuário com admin local na máquina",
		`$d = Invoke-Command -Session $s { (New-Item -ItemType Directory "C:\Windows\Temp\patchd-$([guid]::NewGuid())").FullName }`,
		"Copy-Item " + exe + ", patchd-token.txt" + caCopy + " -Destination $d -ToSession $s",
		`Invoke-Command -Session $s { & "$using:d\` + exe + `" install -server ` + server + ` -enroll-token-file "$using:d\patchd-token.txt"` + caRemote + " }",
		"Invoke-Command -Session $s { Remove-Item $using:d -Recurse -Force }; Remove-PSSession $s",
	}, "\n")
	// PsExec: estaciona os arquivos no C$ e executa.
	pe := strings.Join([]string{
		"# PsExec (Sysinternals) no PATH; " + exe + ", patchd-token.txt" + caCopy + " na pasta atual",
		"$ip = '" + ip + "'",
		`$d = "Windows\Temp\patchd-$([guid]::NewGuid())"; New-Item -ItemType Directory "\\$ip\C$\$d" | Out-Null`,
		"Copy-Item " + exe + ", patchd-token.txt" + caCopy + ` -Destination "\\$ip\C$\$d"`,
		`PsExec.exe \\$ip -u DOMINIO\SEU_USUARIO -h "C:\$d\` + exe + `" install -server ` + server + ` -enroll-token-file "C:\$d\patchd-token.txt"` + caTemp,
		`Remove-Item "\\$ip\C$\$d" -Recurse -Force`,
	}, "\n")
	gpo := strings.Join([]string{
		"1. Copie " + exe + caCopy + ` para um compartilhamento que só as contas de computador (Domain Computers) leiam e só vocês gravem (ex.: \\servidor\patchd$).`,
		"2. Em Configuração › Agente, crie um token de validade curta e vários usos; salve patchd-token.txt no mesmo compartilhamento.",
		"3. Numa GPO de Script de Inicialização (Computador) na OU das máquinas, chame:",
		`   \\servidor\patchd$\` + exe + " install -server " + server + ` -enroll-token-file \\servidor\patchd$\patchd-token.txt` + caShare,
		"4. Tire a GPO e troque o token depois que as máquinas se registrarem.",
	}, "\n")
	return []Hint{
		{Method: "powershell", Label: "PowerShell remoto (WinRM)", Command: ps, Note: "Pede WinRM ligado na máquina (Enable-PSRemoting). O token some ao final; nenhuma senha fica no servidor."},
		{Method: "psexec", Label: "PsExec", Command: pe, Note: "Pede o compartilhamento C$ e admin local. Rode no PowerShell. O token fica em arquivo, não na linha de comando, e some ao final."},
		{Method: "gpo", Label: "GPO (em massa)", Command: gpo, Note: "Para muitas máquinas de uma OU de uma vez, sem tocar em cada uma."},
	}
}

func sshHint(ip, server string, ca bool) Hint {
	caScp, caInstall, caFlag := "", "", ""
	if ca {
		caScp = " ca.crt"
		caInstall = "sudo install -d -m 0755 /etc/patchd && sudo install -m 0644 ca.crt /etc/patchd/ca.crt && "
		caFlag = " -ca-file /etc/patchd/ca.crt"
	}
	cmd := strings.Join([]string{
		"# crie um token em Configuração › Agente e salve patchd-token.txt na pasta atual",
		"ip=" + ip,
		`d=$(ssh SEU_USUARIO@$ip 'mktemp -d') &&`,
		"scp patchd-agent-linux-amd64 patchd-token.txt" + caScp + ` SEU_USUARIO@$ip:"$d/" &&`,
		`ssh -t SEU_USUARIO@$ip "cd $d && chmod +x patchd-agent-linux-amd64 && ` + caInstall + "sudo ./patchd-agent-linux-amd64 install -server " + server + " -enroll-token-file $d/patchd-token.txt" + caFlag + `; cd / && rm -rf $d"`,
	}, "\n")
	return Hint{Method: "ssh", Label: "SSH", Command: cmd, Note: "Para Linux ou macOS. Pede um usuário com sudo. O token é apagado ao final."}
}
