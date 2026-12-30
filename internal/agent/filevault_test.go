package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/filevault"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O que não é uma busca nem uma instalação, e responde na hora: aceito por quem sabe, recusado por quem não sabe, e cada fim com o
// estado certo.
func TestJobsDaSegurancaDoComputador(t *testing.T) {
	fim := func(_ context.Context, id int64) (string, error) {
		switch id {
		case 2:
			return "", fmt.Errorf("%w: não dá", jobs.ErrRefused)
		case 3:
			return "", errors.New("deu errado")
		}
		return "feito", nil
	}
	novo := func() *Agent {
		a := &Agent{Logger: slog.New(slog.DiscardHandler), MachineID: "m1"}
		a.defaults()
		return a
	}
	pub, priv, _ := jobs.GenerateKey()
	envelope := strings.Repeat("A", 160)
	for tipo, c := range map[string]struct {
		params any
		liga   func(a *Agent)
		roda   func(a *Agent, acc acceptedJobs) []PendingJobResult
	}{
		jobs.TypeLocalAdmin: {jobs.LocalAdminParams{Guard: 1, New: envelope, BoxKey: "0123456789ab"},
			func(a *Agent) {
				a.LocalAdmin = func(ctx context.Context, id int64, _ jobs.LocalAdminParams) (string, error) { return fim(ctx, id) }
			},
			func(a *Agent, acc acceptedJobs) []PendingJobResult {
				return a.runLocalAdmin(t.Context(), acc.localAdmins)
			}},
		jobs.TypeLocalAdminOn: {jobs.LocalAdminOnParams{Guard: 1, Seconds: 300},
			func(a *Agent) {
				a.LocalAdminOn = func(ctx context.Context, id int64, _ jobs.LocalAdminOnParams) (string, error) { return fim(ctx, id) }
			},
			func(a *Agent, acc acceptedJobs) []PendingJobResult {
				return a.runLocalAdminOn(t.Context(), acc.localAdminsOn)
			}},
		jobs.TypeTempAdmin: {jobs.TempAdminParams{Account: "ana.souza", Minutes: 15},
			func(a *Agent) {
				a.TempAdmin = func(ctx context.Context, id int64, _ jobs.TempAdminParams) (string, error) { return fim(ctx, id) }
			},
			func(a *Agent, acc acceptedJobs) []PendingJobResult {
				return a.runTempAdmins(t.Context(), acc.tempAdmins)
			}},
		jobs.TypeFileVault: {jobs.FileVaultParams{Action: jobs.FileVaultCancel},
			func(a *Agent) {
				a.FileVault = func(ctx context.Context, id int64, _ jobs.FileVaultParams) (string, error) { return fim(ctx, id) }
			},
			func(a *Agent, acc acceptedJobs) []PendingJobResult {
				return a.runFileVaults(t.Context(), acc.fileVaults)
			}},
	} {
		var lista []protocol.SignedJob
		raw, _ := json.Marshal(c.params)
		for id := range int64(3) {
			env, err := jobs.Sign(priv, jobs.Job{ID: id + 1, MachineID: "m1", Type: tipo, Params: raw, IssuedAt: time.Now(), NotAfter: time.Now().Add(jobs.MinTTL)})
			if err != nil {
				t.Fatal(tipo, err)
			}
			lista = append(lista, env)
		}
		a, st := novo(), State{}
		a.JobKey = pub
		if acc := a.acceptJobs(lista, &st); len(c.roda(a, acc)) != 0 || len(st.PendingJobResults) != 3 || st.PendingJobResults[0].Result.Status != protocol.JobResultRejected ||
			!strings.HasPrefix(st.PendingJobResults[0].Result.Detail, "este computador não") {
			t.Errorf("%s: quem não sabe devia recusar: %+v", tipo, st.PendingJobResults)
		}
		a, st = novo(), State{}
		a.JobKey = pub
		c.liga(a)
		out := c.roda(a, a.acceptJobs(lista, &st))
		var fins []string
		for _, r := range out {
			fins = append(fins, r.Result.Status)
		}
		if !slices.Equal(fins, []string{protocol.JobResultOK, protocol.JobResultRejected, protocol.JobResultFailed}) || len(st.PendingJobResults) != 0 || out[0].Result.Detail != "feito" || out[2].Result.Detail != "deu errado" {
			t.Errorf("%s: %+v", tipo, out)
		}
	}
}

// De ponta a ponta, com o servidor e o agente de verdade: a TI pede no painel, a pessoa liga no Mac, a chave chega fechada à
// guarda, e quem precisa dela a revela.
func TestFileVaultDePontaAPonta(t *testing.T) {
	ctx := t.Context()
	pub, priv, _ := jobs.GenerateKey()
	guarda, _ := machinebox.Generate()
	srv, id, cred := novoServidor(t, api.WithJobKey(priv), api.WithBIOSEscrow(guarda))
	cookie, hash := identity.NewSecret(panel.SessionPrefix)
	if err := srv.st.CreatePanelSession(ctx, hash, panel.Session{Username: "ana", Role: panel.RoleAdmin, Source: panel.SourceLocal, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), LastSeenAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// clica manda o formulário do quadro FileVault, e devolve a página ou para onde a tela volta.
	cliente := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	clica := func(onde string, f url.Values) (corpo, volta string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/painel/maquinas/"+id+"/filevault/"+onde, strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: cookie})
		resp, err := cliente.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), resp.Header.Get("Location")
	}

	// O Mac: o fdesetup só sabe do pedido adiado, e de quando a pessoa o atende.
	const chave = "AAAA-1111-CCCC-2222-EEEE-3333"
	var adiado string
	ligado := false
	caixa, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixa)
	var buscas atomic.Int32
	a := agenteDeTeste(t, srv, cred, &buscas, io.Discard)
	a.MachineID, a.JobKey = id, pub
	a.Client.Capabilities = append(a.Client.Capabilities, protocol.CapabilityFileVault)
	k := filevault.New(a.DataDir)
	k.Machine, k.BoxKeyID, k.Send = id, machinebox.KeyID(caixaPub), a.Client.SendDiskKey
	k.Open = func(p string, s []byte) ([]byte, error) { return machinebox.Open(caixa, p, s) }
	k.Owners = func(context.Context) ([]string, bool) { return []string{"ana.souza"}, true }
	k.Users = func(context.Context) ([]protocol.LoggedUser, error) {
		return []protocol.LoggedUser{{Account: "ana.souza", Session: protocol.SessionConsole, Active: true}}, nil
	}
	k.Tell = func(context.Context, string, string) (string, error) { return "", nil }
	k.Exec = func(_ context.Context, _, _, name string, args ...string) (string, error) {
		switch args[0] {
		case "status":
			if ligado {
				return "FileVault is On.\n", nil
			}
			return "FileVault is Off.\n", nil
		case "enable":
			adiado = args[2]
			return "", nil
		case "-extract":
			b, err := os.ReadFile(args[len(args)-1])
			return string(b), err
		}
		return "", fmt.Errorf("comando inesperado: %s %q", name, args)
	}
	a.FileVault = k.Do
	a.State = func(context.Context) protocol.MachineState {
		return protocol.MachineState{CollectedAt: time.Now().UTC(), BoxKey: machinebox.EncodePublic(caixaPub), Mac: &protocol.MacState{Owners: []string{"ana.souza"}, FileVault: k.Report()},
			Posture: &protocol.Posture{CollectedAt: time.Now().UTC(), OS: "darwin", Volumes: []protocol.PostureVolume{{Mount: "/", System: true, Encrypted: &ligado}}}}
	}
	ciclo := func() {
		t.Helper()
		if out := a.CheckIn(ctx); out != outcomeOK {
			t.Fatalf("ciclo: %v", out)
		}
	}
	espera := func() *protocol.MacFileVault {
		t.Helper()
		h, _, err := srv.st.HostState(ctx, id)
		if err != nil || h.State == nil || h.State.Mac == nil {
			t.Fatal("o estado não chegou: ", err)
		}
		return h.State.Mac.FileVault
	}
	ciclo()
	if _, volta := clica("pedir", url.Values{"exigir": {"0"}}); !strings.HasSuffix(volta, "?aba=seguranca#filevault") {
		t.Fatalf("o pedido não saiu: %s", volta)
	}
	ciclo() // recebe o job, e responde
	ciclo() // conta que espera a pessoa
	if e := espera(); adiado == "" || e == nil || e.Waiting != protocol.FileVaultLogin {
		t.Fatalf("o macOS não foi avisado, ou o painel não sabe: %+v", e)
	}
	l, _ := srv.st.Jobs(ctx, id, 10)
	if len(l) != 1 || l[0].State != jobs.StateDone || !strings.Contains(l[0].Detail, "ana.souza") {
		t.Errorf("o job: %+v", l)
	}

	// A pessoa entra de novo na conta e liga. O servidor cai bem nessa hora.
	if err := os.WriteFile(adiado, []byte(chave), 0o600); err != nil {
		t.Fatal(err)
	}
	ligado = true
	srv.fora.Store(true)
	k.Tick(ctx)
	if r := k.Report(); r == nil || !r.Unsent {
		t.Fatalf("a chave devia esperar no Mac: %+v", r)
	}
	srv.fora.Store(false)
	k.Now = func() time.Time { return time.Now().Add(filevault.Every) }
	k.Tick(ctx)
	ciclo()
	if n := srv.conta(protocol.DiskKeyPath); n != 1 || espera() != nil { // a tentativa com o servidor fora não chega a ele
		t.Errorf("%d entregas; %+v", n, espera())
	}
	guardadas, _ := srv.st.DiskKeys(ctx, id)
	if len(guardadas) != 1 || strings.Contains(string(guardadas[0].Escrow), chave) || guardadas[0].JobID != l[0].ID {
		t.Fatalf("a guarda: %+v", guardadas)
	}
	if b, volta := clica("1/revelar", url.Values{"motivo": {"chamado 1234 do suporte"}}); !strings.Contains(b, chave) {
		t.Errorf("a chave revelada não é a do Mac: %s", volta)
	}
}
