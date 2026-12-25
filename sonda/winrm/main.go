// Descartável: o que a estação responde, cru, com e sem espera, pela biblioteca do WinRM.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/masterzen/winrm"
	"github.com/masterzen/winrm/soap"
)

type duas struct{ a, b winrm.ClientNTLM }

func (d *duas) Transport(e *winrm.Endpoint) error {
	if err := d.a.Transport(e); err != nil {
		return err
	}
	return d.b.Transport(e)
}
func (d *duas) Post(c *winrm.Client, m *soap.SoapMessage) (string, error) {
	s, nome := m.String(), "?"
	for _, n := range []string{"transfer/Create", "shell/Command", "shell/Receive", "shell/Send", "shell/Signal", "transfer/Delete"} {
		if strings.Contains(s, n+"<") {
			nome = n
		}
	}
	t := time.Now()
	l := &d.a
	if nome == "shell/Send" && os.Getenv("UMA") == "" {
		l = &d.b
	}
	r, err := l.Post(c, m)
	e := ""
	if err != nil {
		e = err.Error()
	}
	fmt.Printf("   %s %5.1fs %s\n", nome, time.Since(t).Seconds(), strings.Join(strings.Fields(e), " "))
	return r, err
}

func roda(nome, script string, entrada []byte, limite time.Duration) {
	fmt.Println("FATO ==", nome)
	p := winrm.NewParameters("PT15S", "en-US", 153600)
	p.TransportDecorator = func() winrm.Transporter { return &duas{} }
	c, err := winrm.NewClientWithParameters(winrm.NewEndpoint(os.Getenv("PATCHD_TEST_WINRM"), 5986, true, false, nil, nil, nil, 45*time.Second), os.Getenv("PATCHD_TEST_WINRM_USUARIO"), os.Getenv("PATCHD_TEST_WINRM_SENHA"), p)
	if err != nil {
		fmt.Println("FATO", err)
		return
	}
	ctx, fim := context.WithTimeout(context.Background(), limite)
	defer fim()
	var o, e bytes.Buffer
	t := time.Now()
	n, err := c.RunWithContextWithInput(ctx, `powershell.exe -NoLogo -NoProfile -NonInteractive -Command "`+script+`"`, &o, &e, bytes.NewReader(entrada))
	fmt.Printf("FATO %s: %.1fs saiu %d erro %v\nFATO disse %q %q\n", nome, time.Since(t).Seconds(), n, err, o.String(), e.String())
}

func main() {
	le := `$m = New-Object System.IO.MemoryStream; [Console]::OpenStandardInput().CopyTo($m); $m.Position = 0; $m.Length; (Get-FileHash -InputStream $m -Algorithm SHA256).Hash.ToLower()`
	b := make([]byte, 7_200_000)
	_, _ = rand.Read(b)
	for _, n := range []int{100, 1_000_000, len(b)} {
		fmt.Printf("FATO certo: %d %x\n", n, sha256.Sum256(b[:n]))
		roda(fmt.Sprint(n, " bytes"), le, b[:n], 100*time.Second)
	}
	roda("quarenta segundos calado", `Start-Sleep 40; 'fim'`, nil, 70*time.Second)
}
