package diag

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/protocol"
)

// maxStoreCerts: quantos certificados de um repositório são olhados.
const maxStoreCerts = 500

// winCerts: o repositório Pessoal do computador e o de cada pessoa com sessão aberta.
func winCerts(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	now := c.Now()
	var out []protocol.DiagCert
	take := func(person string, ders [][]byte) {
		for _, d := range ders {
			if x, ok := certOf(d, person, now); ok {
				out = append(out, x)
			}
		}
	}
	ders, failed := storeCerts(windows.CERT_SYSTEM_STORE_LOCAL_MACHINE)
	take("", ders)
	err := eachSession(ctx, func(person string, tok windows.Token) {
		ders, err := certsAs(tok)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("de %s: %w", person, err))
		}
		take(person, ders)
	})
	list := tidyCerts(out)
	return func(d *protocol.Diagnosis) { d.Certs = list }, errors.Join(failed, err)
}

// eachSession chama fn com a conta e o token de cada pessoa com sessão aberta, uma vez por conta.
func eachSession(ctx context.Context, fn func(person string, tok windows.Token)) error {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &list, &n); err != nil {
		return fmt.Errorf("WTSEnumerateSessions: %w", err)
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list))) // #nosec G103 -- a memória é da WTSEnumerateSessions
	var seen []string
	for _, s := range unsafe.Slice(list, n) { // #nosec G103 -- idem, com a contagem que ela deu
		if s.SessionID == 0 || ctx.Err() != nil || len(seen) == protocol.MaxDiagAccounts {
			continue
		}
		var tok windows.Token
		if windows.WTSQueryUserToken(s.SessionID, &tok) != nil {
			continue // a tela de login, ou uma sessão sem ninguém
		}
		if u, err := tok.GetTokenUser(); err == nil {
			account, domain, _, err := u.User.Sid.LookupAccount("")
			if person := domain + `\` + account; err == nil && !slices.ContainsFunc(seen, func(x string) bool { return strings.EqualFold(x, person) }) {
				seen = append(seen, person)
				fn(person, tok)
			}
		}
		_ = tok.Close()
	}
	return ctx.Err()
}

// certsAs lê o repositório Pessoal como a própria pessoa: ele mora no perfil dela, e o agente (SYSTEM)
// não abre por conta própria um caminho que ela controla. A thread fica presa à goroutine nesse
// meio-tempo; se o RevertToSelf falhar, ela continua presa e o Go a descarta com a goroutine.
func certsAs(tok windows.Token) ([][]byte, error) {
	var imp windows.Token
	if err := windows.DuplicateTokenEx(tok, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &imp); err != nil {
		return nil, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer imp.Close()
	type result struct {
		ders [][]byte
		err  error
	}
	ch := make(chan result, 1)
	go func() { // goroutine própria: se a thread não voltar a ser SYSTEM, ela morre aqui
		runtime.LockOSThread()
		if err := windows.SetThreadToken(nil, imp); err != nil {
			runtime.UnlockOSThread()
			ch <- result{nil, fmt.Errorf("SetThreadToken: %w", err)}
			return
		}
		ders, err := storeCerts(windows.CERT_SYSTEM_STORE_CURRENT_USER)
		if rerr := windows.RevertToSelf(); rerr != nil {
			ch <- result{ders, fmt.Errorf("RevertToSelf: %w", rerr)}
			return
		}
		runtime.UnlockOSThread()
		ch <- result{ders, err}
	}()
	r := <-ch
	return r.ders, r.err
}

// storeCerts: os certificados do repositório Pessoal ("My") do lugar dado, só para leitura.
func storeCerts(where uint32) ([][]byte, error) {
	name, err := windows.UTF16PtrFromString("My")
	if err != nil {
		return nil, err
	}
	h, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0, where|windows.CERT_STORE_READONLY_FLAG|windows.CERT_STORE_OPEN_EXISTING_FLAG,
		uintptr(unsafe.Pointer(name))) // #nosec G103 -- ponteiro para o nome, só durante a chamada
	runtime.KeepAlive(name)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil, nil // a pessoa nunca teve um
	}
	if err != nil {
		return nil, fmt.Errorf("abrir o repositório de certificados: %w", err)
	}
	defer func() { _ = windows.CertCloseStore(h, 0) }()
	var out [][]byte
	var cur *windows.CertContext
	for len(out) < maxStoreCerts {
		cur, err = windows.CertEnumCertificatesInStore(h, cur) // libera o anterior; no fim, devolve nil
		if cur == nil {
			if err != nil && !errors.Is(err, windows.Errno(windows.CRYPT_E_NOT_FOUND)) && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return out, fmt.Errorf("ler os certificados: %w", err)
			}
			return out, nil
		}
		out = append(out, slices.Clone(unsafe.Slice(cur.EncodedCert, cur.Length))) // #nosec G103 -- o conteúdo é do contexto, com o tamanho dele
	}
	_ = windows.CertFreeCertificateContext(cur)
	return out, nil
}
