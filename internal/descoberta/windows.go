package descoberta

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/masterzen/winrm"
	"github.com/masterzen/winrm/soap"
)

// WindowsInstall é o instalador de uma estação (o .msi do internal/winpkg, com o token dentro) e a conta que o põe lá.
type WindowsInstall struct {
	IP, Username, Password string
	Package                []byte
}

type WindowsInstaller func(context.Context, WindowsInstall) error

var (
	// ErrInstall: a conta entrou na estação, e o Windows não terminou a instalação.
	ErrInstall = errors.New("o Windows não terminou a instalação")
	// ErrNotEnrolled: o agente ficou instalado, e não chegou ao servidor no tempo da espera.
	ErrNotEnrolled = errors.New("o agente foi instalado, mas não chegou ao servidor")
)

// exitNotEnrolled é como o comando da estação diz que instalou, e que o registro não aconteceu.
const exitNotEnrolled = 3

// InstallWindows instala o agente numa estação pelo WinRM, com HTTPS e certificado conferido. O comando é fixo: quem administra não escreve nada
// nele. O instalador vai pela entrada da sessão, e nada que seja segredo aparece na linha de comando.
func InstallWindows(ctx context.Context, in WindowsInstall) error {
	ip, err := netip.ParseAddr(in.IP)
	if err != nil || !ip.Is4() || in.Username == "" || in.Password == "" || len(in.Package) == 0 {
		return errors.New("configuração de instalação inválida")
	}
	return installAt(ctx, winrm.NewEndpoint(ip.String(), 5986, true, false, nil, nil, nil, 90*time.Second), ntlmLine, in)
}

// ntlmLine é uma conexão com a estação, autenticada. Leva uma pergunta de cada vez. Vai direto, como a varredura: o proxy do servidor é para a
// internet, e a estação está na rede de dentro.
func ntlmLine() winrm.Transporter {
	return winrm.NewClientNTLMWithProxyFunc(func(*http.Request) (*url.URL, error) { return nil, nil })
}

func installAt(ctx context.Context, endpoint *winrm.Endpoint, line func() winrm.Transporter, in WindowsInstall) error {
	// A estação tem um minuto para cada resposta: a primeira entrada da conta cria o perfil dela, e passa de quinze segundos. A conexão espera mais
	// que isso: cortada antes, a pergunta seguinte encontraria a anterior ainda aberta.
	params := winrm.NewParameters("PT60S", "en-US", 153600)
	params.TransportDecorator = func() winrm.Transporter { return &twoLines{ask: line(), send: line()} }
	client, err := winrm.NewClientWithParameters(endpoint, in.Username, in.Password, params)
	if err != nil {
		return errors.New("não foi possível preparar WinRM")
	}
	code, err := client.RunWithContextWithInput(ctx, WindowsCommand(in.Package), io.Discard, io.Discard, bytes.NewReader(in.Package))
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return &stationError{err}
	case code == exitNotEnrolled:
		return ErrNotEnrolled
	case code != 0:
		return ErrInstall
	}
	return nil
}

// stationError guarda o que a estação respondeu, sem o mostrar: a resposta pode repetir o que recebeu.
type stationError struct{ cause error }

func (*stationError) Error() string {
	return "WinRM indisponível, certificado não confiável ou credencial sem permissão"
}

func (e *stationError) Unwrap() error { return e.cause }

// twoLines fala com a estação por duas conexões. O NTLM autentica a conexão, e por isso a biblioteca usa uma só, com uma pergunta de cada vez. Mas a
// que pede o resultado fica presa enquanto o comando não escreve nada, e o instalador iria um pedaço por minuto. Ele vai pela outra.
type twoLines struct{ ask, send winrm.Transporter }

func (t *twoLines) Transport(e *winrm.Endpoint) error {
	return errors.Join(t.ask.Transport(e), t.send.Transport(e))
}

func (t *twoLines) Post(c *winrm.Client, m *soap.SoapMessage) (string, error) {
	if strings.Contains(m.String(), "/windows/shell/Send</") {
		return t.send.Post(c, m)
	}
	return t.ask.Post(c, m)
}

// WindowsCommand é o que a estação roda, com o instalador na entrada: guarda-o numa pasta que só o sistema e os administradores abrem, confere,
// instala, espera o registro e apaga a pasta, e também a de uma vez em que a conexão caiu no meio. Vai às claras: quem olha os processos, e o antivírus, leem o que ele faz.
func WindowsCommand(pkg []byte) string {
	sum := sha256.Sum256(pkg)
	script := strings.Join(strings.Fields(windowsScript), " ") // uma linha só: quem a recebe é o cmd
	return `powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy RemoteSigned -Command "` +
		strings.Replace(script, "SHA256-DO-INSTALADOR", hex.EncodeToString(sum[:]), 1) + `"`
}

// windowsScript passa pelo cmd entre aspas: nele não cabem aspas duplas nem sinal de porcentagem.
const windowsScript = `
$ErrorActionPreference = 'Stop'; $code = 1; $dir = $null;
try {
  Get-ChildItem -Path $env:ProgramData -Filter 'patchd-instalador-*' | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue;
  $dir = Join-Path $env:ProgramData ('patchd-instalador-' + [guid]::NewGuid().ToString('N'));
  $acl = New-Object System.Security.AccessControl.DirectorySecurity;
  $acl.SetSecurityDescriptorSddlForm('D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)');
  [void][System.IO.Directory]::CreateDirectory($dir, $acl);
  $msi = Join-Path $dir 'patchd-agente.msi';
  $file = [System.IO.File]::Create($msi);
  try { [Console]::OpenStandardInput().CopyTo($file) } finally { $file.Close() };
  if ((Get-FileHash -LiteralPath $msi -Algorithm SHA256).Hash -ne 'SHA256-DO-INSTALADOR') { throw 'sha256' };
  msiexec.exe /i $msi /qn | Out-Null;
  if ($LASTEXITCODE -ne 0) { throw 'msiexec' };
  $code = 3;
  foreach ($i in 1..60) {
    if (Test-Path -LiteralPath (Join-Path $env:ProgramData 'patchd\credential.json')) { $code = 0; break };
    Start-Sleep -Seconds 1
  }
} catch { } finally {
  if ($dir) { Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue }
};
exit $code`
