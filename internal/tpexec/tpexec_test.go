package tpexec

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/wintrust"
)

type saida int

func (s saida) Error() string { return fmt.Sprintf("exit status %d", int(s)) }
func (s saida) ExitCode() int { return int(s) }

// runnerFalso grava o comando e devolve o código pedido; confere que o arquivo existe na hora.
type runnerFalso struct {
	prog    string
	args    []string
	code    int
	err     error
	existe  bool
	trava   bool // fica rodando até o prazo (o msiexec que não termina)
	rodadas int
}

func (r *runnerFalso) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	r.prog, r.args = name, args
	r.rodadas++
	if r.trava {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	file := name
	if strings.HasSuffix(name, "msiexec.exe") {
		file = args[1]
	}
	_, err := os.Stat(file)
	r.existe = err == nil
	if r.err != nil {
		return nil, r.err
	}
	if r.code != 0 {
		return nil, fmt.Errorf("x: %w", saida(r.code))
	}
	return nil, nil
}

func executor(t *testing.T, conteudo []byte, run *runnerFalso, sig wintrust.Signature, sigErr error) (*Executor, *string) {
	t.Helper()
	var pedido string
	dir := t.TempDir()
	return &Executor{
		Download: func(_ context.Context, path string, w io.Writer, limit int64) (int64, error) {
			pedido = path
			n, err := io.Copy(w, io.LimitReader(bytes.NewReader(conteudo), limit+1))
			return n, err
		},
		Run:     run,
		Verify:  func(string) (wintrust.Signature, error) { return sig, sigErr },
		Dir:     filepath.Join(dir, "pacotes"),
		LogDir:  filepath.Join(dir, "logs"),
		Msiexec: `C:\Windows\System32\msiexec.exe`,
	}, &pedido
}

func params(conteudo []byte, inst string, args ...string) jobs.ThirdPartyParams {
	h := sha256.Sum256(conteudo)
	return jobs.ThirdPartyParams{App: "x", Version: "1.0", SHA256: hex.EncodeToString(h[:]), Size: int64(len(conteudo)), Installer: inst, Args: args,
		ReturnCodes: map[string]string{"5": "packageInUse"}}
}

var google = wintrust.Signature{Chain: []wintrust.Cert{{CommonName: "Google LLC", Organization: "Google LLC"}, {CommonName: "Raiz"}}}

func TestInstalarExe(t *testing.T) {
	inst := []byte("MZ instalador nsis")
	run := &runnerFalso{}
	e, pedido := executor(t, inst, run, google, nil)
	p := params(inst, "nullsoft", "/S")
	detail, err := e.Install(context.Background(), 41, p)
	if err != nil || !strings.HasPrefix(detail, "código 0 (ok) em ") || !strings.Contains(detail, "assinatura válida: Google LLC (O=Google LLC)") {
		t.Fatalf("exe: %q %v", detail, err)
	}
	// O próprio arquivo baixado, com os argumentos do job; existia na hora e sumiu depois.
	if run.prog != filepath.Join(e.Dir, p.SHA256+".exe") || strings.Join(run.args, " ") != "/S" || !run.existe {
		t.Errorf("comando: %s %v (existia: %t)", run.prog, run.args, run.existe)
	}
	if _, err := os.Stat(run.prog); !errors.Is(err, os.ErrNotExist) {
		t.Error("o instalador ficou na máquina")
	}
	if *pedido != ContentPath+p.SHA256+".exe" {
		t.Errorf("caminho pedido: %s", *pedido)
	}
}

func TestInstalarMSI(t *testing.T) {
	inst := []byte("MSI do chrome")
	run := &runnerFalso{code: 3010}
	e, pedido := executor(t, inst, run, google, nil)
	p := params(inst, "wix", "/quiet", "/norestart")
	p.Signer = "Google LLC"
	detail, err := e.Install(context.Background(), 42, p)
	if err != nil || !strings.Contains(detail, "código 3010 (rebootRequiredToFinish)") || !strings.HasSuffix(detail, "reinício pendente para concluir") ||
		!strings.Contains(detail, "log do msiexec: "+filepath.Join(e.LogDir, "instalar-job-42.log")) {
		t.Fatalf("msi: %q %v", detail, err)
	}
	want := []string{"/i", filepath.Join(e.Dir, p.SHA256+".msi"), "/quiet", "/norestart", "/l*v", filepath.Join(e.LogDir, "instalar-job-42.log")}
	if run.prog != e.Msiexec || strings.Join(run.args, "|") != strings.Join(want, "|") {
		t.Errorf("comando: %s %v", run.prog, run.args)
	}
	if *pedido != ContentPath+p.SHA256+".msi" {
		t.Errorf("caminho: %s", *pedido)
	}
}

func TestInstalarRecusas(t *testing.T) {
	inst := []byte("instalador")
	ctx := context.Background()
	// Arquivo diferente do job: nada é executado.
	run := &runnerFalso{}
	e, _ := executor(t, []byte("outro conteúdo"), run, google, nil)
	p := params(inst, "nullsoft", "/S")
	p.Size = int64(len("outro conteúdo"))
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "não o do job") || run.prog != "" {
		t.Errorf("hash: %v (executou %q)", err, run.prog)
	}
	// Tamanho diferente.
	e, _ = executor(t, inst, run, google, nil)
	p = params(inst, "nullsoft")
	p.Size++
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRefused) || run.prog != "" {
		t.Errorf("tamanho: %v", err)
	}
	// Assinante exigido e outro assinou.
	e, _ = executor(t, inst, run, google, nil)
	p = params(inst, "nullsoft")
	p.Signer = "Mozilla Corporation"
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), `não por "Mozilla Corporation"`) || run.prog != "" {
		t.Errorf("assinante: %v", err)
	}
	// Assinante exigido e sem assinatura.
	e, _ = executor(t, inst, run, wintrust.Signature{}, errors.New("o arquivo não tem assinatura"))
	if _, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRefused) || run.prog != "" {
		t.Errorf("sem assinatura: %v", err)
	}
	// A cadeia não fechou, mas o Windows leu quem assinou: o detalhe diz (para acertar o O=).
	lido := wintrust.Signature{Chain: []wintrust.Cert{{CommonName: "VAULTID CRIPTOGRAFIA", Organization: "VAULTID CRIPTOGRAFIA E IDENTIFICACAO S.A."}}}
	e, _ = executor(t, inst, run, lido, errors.New("a cadeia do certificado não chega a uma raiz confiável (WinVerifyTrust: 0x800B010A)"))
	if d, err := e.Install(ctx, 1, p); !errors.Is(err, jobs.ErrRefused) || run.prog != "" ||
		!strings.Contains(d, "; assinado por VAULTID CRIPTOGRAFIA (O=VAULTID CRIPTOGRAFIA E IDENTIFICACAO S.A.)") {
		t.Errorf("cadeia: %q %v", d, err)
	}
	// Sem assinante exigido, a falta de assinatura só é informada.
	e, _ = executor(t, inst, run, wintrust.Signature{}, errors.New("o arquivo não tem assinatura"))
	p.Signer = ""
	if d, err := e.Install(ctx, 1, p); err != nil || !strings.Contains(d, "assinatura: o arquivo não tem assinatura") {
		t.Errorf("informada: %q %v", d, err)
	}
}

func TestInstalarCodigos(t *testing.T) {
	inst := []byte("instalador")
	ctx := context.Background()
	// O código 5 do manifesto (Notepad++ aberto): tentar depois.
	e, _ := executor(t, inst, &runnerFalso{code: 5}, google, nil)
	d, err := e.Install(ctx, 1, params(inst, "nullsoft", "/S"))
	if !errors.Is(err, ErrRetry) || !strings.Contains(d, "código 5 (packageInUse)") {
		t.Errorf("5: %q %v", d, err)
	}
	// Código sem significado: falhou.
	e, _ = executor(t, inst, &runnerFalso{code: 2}, google, nil)
	if _, err := e.Install(ctx, 1, params(inst, "nullsoft", "/S")); err == nil || errors.Is(err, ErrRetry) || errors.Is(err, jobs.ErrRefused) {
		t.Errorf("2: %v", err)
	}
	// Download falhou: não rodou (ErrNotStarted), e nada foi executado.
	run := &runnerFalso{}
	e, _ = executor(t, inst, run, google, nil)
	e.Download = func(context.Context, string, io.Writer, int64) (int64, error) {
		return 0, errors.New("404 content_not_found")
	}
	if _, err := e.Install(ctx, 1, params(inst, "nullsoft")); !errors.Is(err, jobs.ErrNotStarted) || !strings.Contains(err.Error(), "404") || run.prog != "" {
		t.Errorf("download: %v", err)
	}
	// Prazo esgotado: falhou, sem código.
	e, _ = executor(t, inst, &runnerFalso{err: errors.New("prazo de 30m0s esgotado")}, google, nil)
	if _, err := e.Install(ctx, 1, params(inst, "inno")); err == nil || !strings.Contains(err.Error(), "o instalador não terminou") {
		t.Errorf("prazo: %v", err)
	}
	// Fora do Windows: a assinatura não é conferida, e o detalhe diz.
	e, _ = executor(t, inst, &runnerFalso{}, wintrust.Signature{}, wintrust.ErrUnsupported)
	if d, _ := e.Install(ctx, 1, params(inst, "inno")); !strings.Contains(d, "assinatura não conferida") {
		t.Errorf("sem WinVerifyTrust: %q", d)
	}
}

// Aula 14.6b: o Inno grava o log do agente, e o programa aberto impede o job antes do download.
func TestInstalarInnoEProgramaAberto(t *testing.T) {
	inst := []byte("MZ instalador inno do vscode")
	ctx := context.Background()
	run := &runnerFalso{code: 5}
	e, _ := executor(t, inst, run, google, nil)
	p := params(inst, "inno", "/VERYSILENT", "/mergetasks=!runcode")
	p.ReturnCodes = nil
	log := filepath.Join(e.LogDir, "instalar-job-33.log")
	d, err := e.Install(ctx, 33, p)
	if !errors.Is(err, ErrRetry) || errors.Is(err, jobs.ErrNotStarted) || !strings.Contains(d, "código 5 (fileInUse)") || !strings.Contains(d, "log do Inno: "+log) {
		t.Errorf("inno 5: %q %v", d, err)
	}
	if strings.Join(run.args, "|") != "/VERYSILENT|/mergetasks=!runcode|/LOG="+log || strings.Join(p.Args, "|") != "/VERYSILENT|/mergetasks=!runcode" {
		t.Errorf("argumentos: %v (job: %v)", run.args, p.Args)
	}
	// Pasta de log com espaço: sem /LOG (o argumento iria sem aspas).
	e.LogDir = `C:\Program Data\patchd\logs`
	if prog, args := e.command(1, "x.exe", p); prog != "x.exe" || len(args) != 2 {
		t.Errorf("com espaço: %v", args)
	}

	// Programa aberto: nem baixa nem executa; o erro diz quantos, quais e em que sessão.
	p.Processes = []string{"Code.exe"}
	run = &runnerFalso{}
	e, pedido := executor(t, inst, run, google, nil)
	e.Processes = func() ([]platform.Process, error) {
		return []platform.Process{{Name: "Code.exe", PID: 1, Session: 1}, {Name: "code.exe", PID: 2, Session: 1}, {Name: "explorer.exe", PID: 3, Session: 1}}, nil
	}
	_, err = e.Install(ctx, 34, p)
	if !errors.Is(err, jobs.ErrNotStarted) || !errors.Is(err, ErrRetry) || *pedido != "" || run.prog != "" ||
		!strings.Contains(err.Error(), "programa aberto (1 Code.exe, 1 code.exe na sessão 1)") {
		t.Errorf("aberto: %v (baixou %q, executou %q)", err, *pedido, run.prog)
	}
	// Lista indisponível: também não roda.
	e.Processes = func() ([]platform.Process, error) { return nil, platform.ErrNoProcessList }
	if _, err := e.Install(ctx, 35, p); !errors.Is(err, jobs.ErrNotStarted) || run.prog != "" {
		t.Errorf("sem lista: %v", err)
	}
	e.Processes = nil
	if _, err := e.Install(ctx, 36, p); !errors.Is(err, jobs.ErrNotStarted) || run.prog != "" {
		t.Errorf("sem função: %v", err)
	}
	// Fechado: segue normalmente.
	e.Processes = func() ([]platform.Process, error) { return []platform.Process{{Name: "explorer.exe", Session: 1}}, nil }
	if d, err := e.Install(ctx, 37, p); err != nil || !strings.HasPrefix(d, "código 0 (ok)") || run.prog == "" {
		t.Errorf("fechado: %q %v", d, err)
	}
}

// Aula 20.5b (F1): a lista da máquina vale acima do job. Quem tem a chave de jobs não
// instala um executável sem assinatura, nem assinado por outra organização, mesmo pondo
// (ou tirando) o Signer do job.
func TestListaDaMaquina(t *testing.T) {
	inst := []byte("instalador")
	ctx := context.Background()
	lista := []string{"Mozilla Corporation", "Google LLC"}
	semAssinatura := errors.New("o arquivo não tem assinatura")
	for nome, c := range map[string]struct {
		sig    wintrust.Signature
		sigErr error
		signer string // o que o job exige
		ok     bool
		msg    string
	}{
		"assinado por uma da lista, job sem exigência": {google, nil, "", true, ""},
		"assinado por uma da lista, job exige a mesma": {google, nil, "Google LLC", true, ""},
		"sem assinatura, job sem exigência":            {wintrust.Signature{}, semAssinatura, "", false, "não pôde ser conferida"},
		"assinado por outra, job sem exigência": {wintrust.Signature{Chain: []wintrust.Cert{{CommonName: "x", Organization: "Fulano Ltda"}}},
			nil, "", false, `assinado por "Fulano Ltda", fora da lista`},
		"assinado por outra, job exige a outra": {wintrust.Signature{Chain: []wintrust.Cert{{CommonName: "x", Organization: "Fulano Ltda"}}},
			nil, "Fulano Ltda", false, "fora da lista"},
		"da lista, mas o job exige outra da lista": {google, nil, "Mozilla Corporation", false, `não por "Mozilla Corporation"`},
	} {
		run := &runnerFalso{}
		e, _ := executor(t, inst, run, c.sig, c.sigErr)
		e.AllowedSigners = lista
		p := params(inst, "nullsoft", "/S")
		p.Signer = c.signer
		_, err := e.Install(ctx, 1, p)
		switch {
		case c.ok && (err != nil || run.prog == ""):
			t.Errorf("%s: recusou: %v", nome, err)
		case !c.ok && (!errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), c.msg) || run.prog != ""):
			t.Errorf("%s: %v (executou %q)", nome, err, run.prog)
		}
	}
}

// runnerComEnv: o runnerFalso que aceita ambiente (como o platform.SilentRunner).
type runnerComEnv struct {
	runnerFalso
	env []string
}

func (r *runnerComEnv) RunEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	r.env = env
	return r.Run(ctx, name, args...)
}

// Aula 20.6 (S7): o instalador fica seguro da conferência ao fim da execução, é conferido de
// novo depois de seguro, e o TEMP do instalador é uma pasta do job.
func TestSeguroAteRodar(t *testing.T) {
	inst := []byte("instalador")
	ctx := context.Background()

	// Trocado entre o download e o Hold: recusado, nada roda.
	run := &runnerFalso{}
	e, _ := executor(t, inst, run, google, nil)
	e.Hold = func(path string) (func(), error) {
		_ = os.WriteFile(path, []byte("instalad0r"), 0o600) // mesmo tamanho, outro conteúdo
		return func() {}, nil
	}
	if _, err := e.Install(ctx, 7, params(inst, "nullsoft", "/S")); !errors.Is(err, jobs.ErrRefused) ||
		!strings.Contains(err.Error(), "mudou depois do download") || run.prog != "" {
		t.Errorf("trocado: %v (executou %q)", err, run.prog)
	}

	// Caminho normal: segura antes de rodar, solta depois, e só então o arquivo sai.
	rodando := &runnerComEnv{}
	e, _ = executor(t, inst, &rodando.runnerFalso, google, nil)
	e.Run = rodando
	var ordem []string
	e.Hold = func(path string) (func(), error) {
		ordem = append(ordem, "segura")
		return func() {
			if _, err := os.Stat(path); err != nil {
				t.Error("o arquivo sumiu antes de soltar")
			}
			ordem = append(ordem, "solta")
		}, nil
	}
	e.TempDir = filepath.Join(t.TempDir(), "tmp")
	velha := filepath.Join(e.TempDir, "job-1")
	_ = os.MkdirAll(velha, 0o700)
	_ = os.Chtimes(velha, time.Now().Add(-8*24*time.Hour), time.Now().Add(-8*24*time.Hour))
	if _, err := e.Install(ctx, 7, params(inst, "nullsoft", "/S")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.TempDir, "job-7")
	if strings.Join(ordem, ",") != "segura,solta" || !rodando.existe {
		t.Errorf("ordem %v, existia ao rodar: %v", ordem, rodando.existe)
	}
	if strings.Join(rodando.env, "|") != "TEMP="+dir+"|TMP="+dir {
		t.Errorf("ambiente: %q", rodando.env)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Error("a pasta do job não foi criada")
	}
	if _, err := os.Stat(velha); !os.IsNotExist(err) {
		t.Error("a pasta de um job de mais de 7 dias ficou")
	}
}

// Outra instalação MSI em andamento: o job volta "adiado" (tentar depois) na hora, sem esperar
// o prazo na fila do Windows Installer, antes do download ou já com o instalador baixado.
func TestInstalarComWindowsInstallerOcupado(t *testing.T) {
	inst := []byte("MZ msi do libreoffice")
	ctx := context.Background()
	run := &runnerFalso{}
	e, pedido := executor(t, inst, run, google, nil)
	e.InstallerBusy = func() (bool, error) { return true, nil }
	_, err := e.Install(ctx, 7, params(inst, "msi"))
	if !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) || !strings.Contains(err.Error(), "nada foi baixado nem executado") ||
		*pedido != "" || run.rodadas != 0 {
		t.Fatalf("ocupado antes: %v (baixou %q, rodou %d)", err, *pedido, run.rodadas)
	}
	// Livre no começo, ocupado depois do download: baixa e confere, mas não executa.
	vezes := 0
	e.InstallerBusy = func() (bool, error) { vezes++; return vezes > 1, nil }
	d, err := e.Install(ctx, 8, params(inst, "msi"))
	if !errors.Is(err, jobs.ErrRetry) || !strings.Contains(err.Error(), "baixado e conferido, mas não executado") || run.rodadas != 0 ||
		!strings.Contains(d, "assinatura válida") {
		t.Fatalf("ocupado depois: %v %q (rodou %d)", err, d, run.rodadas)
	}
	// Sem saber (erro ao conferir), segue.
	e.InstallerBusy = func() (bool, error) { return false, errors.New("sem acesso") }
	if _, err := e.Install(ctx, 9, params(inst, "msi")); err != nil || run.rodadas != 1 {
		t.Errorf("sem saber: %v (rodou %d)", err, run.rodadas)
	}
}

// O instalador que não termina: o agente encerra no prazo, e a falha diz o prazo e onde está o
// log do msiexec (antes, o log só aparecia quando o instalador terminava).
func TestInstalarPrazoEsgotadoComLog(t *testing.T) {
	inst := []byte("MZ msi grande")
	e, _ := executor(t, inst, &runnerFalso{trava: true}, google, nil)
	e.Timeout = func(jobs.ThirdPartyParams) time.Duration { return 20 * time.Millisecond }
	d, err := e.Install(context.Background(), 12, params(inst, "msi"))
	if err == nil || !strings.Contains(err.Error(), "msiexec.exe: prazo de 20ms esgotado") {
		t.Fatalf("prazo: %v", err)
	}
	if !strings.Contains(d, "assinatura válida") || !strings.Contains(d, "log do msiexec: ") || !strings.Contains(d, "instalar-job-12.log") {
		t.Errorf("detalhe: %q", d)
	}
	// O prazo pelo tamanho: 60 min; 90 min a partir de 200 MB (o MSI do LibreOffice).
	if TimeoutFor(jobs.ThirdPartyParams{Size: 150 << 20}) != time.Hour || TimeoutFor(jobs.ThirdPartyParams{Size: 350 << 20}) != 90*time.Minute {
		t.Error("prazos")
	}
}

// Os logs dos instaladores ficam 30 dias e no máximo 50; o agent.log e outros arquivos da
// pasta não são tocados. A limpeza roda no começo do job.
func TestLimpezaDosLogsDeInstalacao(t *testing.T) {
	inst := []byte("MZ instalador nsis")
	e, _ := executor(t, inst, &runnerFalso{}, google, nil)
	if err := os.MkdirAll(e.LogDir, 0o700); err != nil {
		t.Fatal(err)
	}
	agora := time.Now()
	escreve := func(nome string, idade time.Duration) {
		t.Helper()
		p := filepath.Join(e.LogDir, nome)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, agora.Add(-idade), agora.Add(-idade)); err != nil {
			t.Fatal(err)
		}
	}
	escreve("instalar-job-1.log", 40*24*time.Hour) // vencido
	escreve("agent.log", 90*24*time.Hour)          // não é log de instalação
	escreve("instalar-job-x.log", 90*24*time.Hour) // fora do padrão
	for i := range 55 {
		escreve(fmt.Sprintf("instalar-job-%d.log", 100+i), time.Duration(i)*time.Hour) // 100 é o mais novo
	}
	if _, err := e.Install(context.Background(), 200, params(inst, "nullsoft", "/S")); err != nil {
		t.Fatal(err)
	}
	existe := func(nome string) bool { _, err := os.Stat(filepath.Join(e.LogDir, nome)); return err == nil }
	if existe("instalar-job-1.log") || !existe("agent.log") || !existe("instalar-job-x.log") {
		t.Error("vencido, ou arquivo de fora tocado")
	}
	if !existe("instalar-job-100.log") || !existe("instalar-job-149.log") || existe("instalar-job-150.log") || existe("instalar-job-154.log") {
		t.Error("os 50 mais novos ficam, os outros saem")
	}
}

// redeFora imita o erro de rede do cliente do agente (agent.TransientError).
type redeFora struct{}

func (redeFora) Error() string   { return "read tcp: connection reset by peer" }
func (redeFora) Temporary() bool { return true }

// O download que cai pela rede (depois das tentativas do próprio download) volta adiado, sem
// executar nada: a campanha tenta de novo mais tarde, em vez de pausar por uma falha que não
// é da máquina. O que não é da rede (o servidor recusou) continua falha.
func TestDownloadDoInstaladorCaiPelaRede(t *testing.T) {
	inst := []byte("instalador")
	run := &runnerFalso{}
	e, _ := executor(t, inst, run, google, nil)
	e.Download = func(context.Context, string, io.Writer, int64) (int64, error) {
		return 0, fmt.Errorf("Get: %w", redeFora{})
	}
	_, err := e.Install(context.Background(), 1, params(inst, "nullsoft", "/S"))
	if !errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) || errors.Is(err, jobs.ErrRefused) || run.prog != "" ||
		!strings.Contains(err.Error(), "download do instalador") || !strings.Contains(err.Error(), "connection reset") {
		t.Errorf("rede: %v (executou %q)", err, run.prog)
	}
	e.Download = func(context.Context, string, io.Writer, int64) (int64, error) {
		return 0, errors.New("o servidor recusou o envio: 404")
	}
	_, err = e.Install(context.Background(), 1, params(inst, "nullsoft", "/S"))
	if errors.Is(err, jobs.ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) || run.prog != "" {
		t.Errorf("recusa do servidor continua falha: %v", err)
	}
	// O job cancelado (o agente parando) não vira "adiado por rede".
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Download = func(context.Context, string, io.Writer, int64) (int64, error) {
		return 0, fmt.Errorf("Get: %w", redeFora{})
	}
	if _, err = e.Install(ctx, 1, params(inst, "nullsoft", "/S")); errors.Is(err, jobs.ErrRetry) {
		t.Errorf("contexto cancelado: %v", err)
	}
}

// Tentar com o programa aberto (try_open): com o programa aberto, o instalador roda; deu
// certo, o job conclui dizendo que foi com ele aberto. Não deu (o código 5 do arquivo em uso,
// ou outro), o job volta adiado por programa aberto (o agente vigia o fechar), não falhado.
// Com close, a segunda tentativa vem depois de fechar. A regularização não tenta.
func TestTentarComOProgramaAberto(t *testing.T) {
	inst := []byte("MZ instalador nsis do chrome")
	ctx := context.Background()
	aberto := func() ([]platform.Process, error) {
		return []platform.Process{{Name: "chrome.exe", PID: 7, Session: 1}}, nil
	}
	p := params(inst, "nullsoft", "/S")
	p.Processes, p.TryOpen = []string{"chrome.exe"}, true

	run := &runnerFalso{}
	e, _ := executor(t, inst, run, google, nil)
	e.Processes = aberto
	d, err := e.Install(ctx, 50, p)
	if err != nil || run.rodadas != 1 || !strings.Contains(d, "instalado com o programa aberto (1 chrome.exe na sessão 1)") {
		t.Fatalf("aberto, deu certo: %q %v (%d rodadas)", d, err, run.rodadas)
	}
	for _, code := range []int{5, 2} {
		run = &runnerFalso{code: code}
		e, _ = executor(t, inst, run, google, nil)
		e.Processes = aberto
		d, err = e.Install(ctx, 51, p)
		if !errors.Is(err, ErrRetry) || !errors.Is(err, jobs.ErrProgramOpen) || errors.Is(err, jobs.ErrNotStarted) || run.rodadas != 1 ||
			!strings.Contains(err.Error(), "tentou com o programa aberto (1 chrome.exe na sessão 1) e não deu") {
			t.Errorf("aberto, código %d: %q %v", code, d, err)
		}
	}
	// Sem try_open: nem baixa (como sempre).
	q := p
	q.TryOpen = false
	run = &runnerFalso{}
	e, _ = executor(t, inst, run, google, nil)
	e.Processes = aberto
	if _, err := e.Install(ctx, 52, q); !errors.Is(err, jobs.ErrNotStarted) || run.rodadas != 0 {
		t.Errorf("sem try_open: %v", err)
	}
	// Com a regularização: não tenta com o programa aberto.
	q = p
	q.Replace = &jobs.ReplaceEntry{Name: "Google Chrome", Version: "1", Key: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\x`, Method: "quiet"}
	e, _ = executor(t, inst, run, google, nil)
	e.Processes = aberto
	if _, err := e.Install(ctx, 53, q); !errors.Is(err, jobs.ErrNotStarted) || run.rodadas != 0 {
		t.Errorf("regularização: %v", err)
	}
	if err := (jobs.ThirdPartyParams{App: "x", Version: "1", SHA256: p.SHA256, Size: 1, Installer: "exe", TryOpen: true}).Validate(); err == nil {
		t.Error("try_open sem processos passou")
	}
}

// O programa por usuário (job com user): acha a sessão de quem pediu, copia o instalador para a
// pasta dele e roda como ele, sem os logs do agente; o programa aberto que conta é o da sessão
// dele; sem ele conectado, adia sem baixar; o agente sem a função recusa.
func TestInstalarNoPerfilDoUsuario(t *testing.T) {
	inst := []byte("MZ instalador nsis do canva")
	ctx := context.Background()
	p := params(inst, "nullsoft", "/S")
	p.User, p.UserSID, p.Processes = `EXEMPLO\ana`, "S-1-5-21-1-2-3-1001", []string{"Canva.exe"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	run := &runnerFalso{}
	e, pedido := executor(t, inst, run, google, nil)
	var rodou struct {
		session uint32
		prog    string
		args    []string
	}
	staged := filepath.Join(t.TempDir(), "copia.exe")
	limpou := false
	e.AsUser = &UserRunner{
		Session: func(sid, account string) (uint32, string, error) {
			if sid != p.UserSID {
				return 0, "", platform.ErrNoUserSession
			}
			return 2, sid, nil
		},
		Stage: func(src, sid string) (string, func(), error) {
			b, err := os.ReadFile(src)
			if err != nil || !bytes.Equal(b, inst) || sid != p.UserSID {
				return "", nil, fmt.Errorf("cópia: %v", err)
			}
			return staged, func() { limpou = true }, os.WriteFile(staged, b, 0o600)
		},
		Run: func(_ context.Context, s uint32, prog string, args []string) (int, error) {
			rodou.session, rodou.prog, rodou.args = s, prog, args
			return 0, nil
		},
	}
	// Outro usuário (sessão 1) com o programa aberto não impede.
	e.Processes = func() ([]platform.Process, error) {
		return []platform.Process{{Name: "Canva.exe", PID: 9, Session: 1}}, nil
	}
	d, err := e.Install(ctx, 60, p)
	if err != nil || rodou.session != 2 || rodou.prog != staged || strings.Join(rodou.args, " ") != "/S" || !limpou || run.rodadas != 0 ||
		!strings.Contains(d, `como EXEMPLO\ana (sessão 2)`) || strings.Contains(d, "log do") {
		t.Fatalf("usuário: %q %v %+v (limpou %t)", d, err, rodou, limpou)
	}
	// Na sessão dele, aberto: adia, sem baixar.
	e.Processes = func() ([]platform.Process, error) {
		return []platform.Process{{Name: "Canva.exe", PID: 9, Session: 2}}, nil
	}
	*pedido = ""
	if _, err := e.Install(ctx, 61, p); !errors.Is(err, jobs.ErrProgramOpen) || *pedido != "" {
		t.Errorf("aberto na sessão dele: %v", err)
	}
	// Código de saída do instalador do usuário: o mesmo mapa dos outros.
	e.Processes = nil
	q := p
	q.Processes = nil
	e.AsUser.Run = func(context.Context, uint32, string, []string) (int, error) { return 5, nil }
	if d, err := e.Install(ctx, 62, q); !errors.Is(err, ErrRetry) || !strings.Contains(d, "código 5 (packageInUse)") {
		t.Errorf("código 5: %q %v", d, err)
	}
	// Não conectado: adia, sem baixar.
	q.UserSID = "S-1-5-21-9-9-9-9"
	*pedido = ""
	if _, err := e.Install(ctx, 63, q); !errors.Is(err, ErrRetry) || !errors.Is(err, jobs.ErrNotStarted) || *pedido != "" ||
		!strings.Contains(err.Error(), "não está conectado") {
		t.Errorf("desconectado: %v", err)
	}
	// O MSI como o usuário: msiexec /i com a cópia, sem /l*v.
	if prog, args := e.command(1, staged, jobs.ThirdPartyParams{Installer: "msi", User: `EXEMPLO\ana`, Args: []string{"/qn"}}); prog != e.Msiexec ||
		strings.Join(args, " ") != "/i "+staged+" /qn" {
		t.Errorf("msi: %s %v", prog, args)
	}
	e.AsUser = nil
	if _, err := e.Install(ctx, 64, q); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("sem AsUser: %v", err)
	}
	// O job: usuário fora do formato, ou com close/replace, não passa.
	for _, ruim := range []jobs.ThirdPartyParams{{User: `a"b`}, {User: `EXEMPLO\ana`, UserSID: "x"}, {UserSID: "S-1-5-21-1"},
		{User: `EXEMPLO\ana`, Close: &jobs.CloseApps{NoticeMinutes: 5}, Processes: []string{"a.exe"}}} {
		r := p
		r.User, r.UserSID, r.Close = ruim.User, ruim.UserSID, ruim.Close
		if ruim.Processes != nil {
			r.Processes = ruim.Processes
		}
		if err := r.Validate(); err == nil {
			t.Errorf("passou: %+v", ruim)
		}
	}
}

// O MSI que já estava instalado (o mesmo ProductCode): o msiexec sai com 0 sem instalar nada
// (modo de manutenção). O detalhe do job diz isso, para o "inventário não mudou" ter explicação.
func TestMSIEmModoDeManutencao(t *testing.T) {
	inst := []byte("msi do chrome")
	run := &runnerFalso{}
	e, _ := executor(t, inst, run, google, nil)
	if err := os.MkdirAll(e.LogDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.LogDir, "instalar-job-70.log"), []byte("MSI (s) (D8:AC) [08:53:58:112]: Product registered: entering maintenance mode\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := e.Install(context.Background(), 70, params(inst, "msi"))
	if err != nil || !strings.Contains(d, "o msiexec não instalou nada: este MSI (o mesmo ProductCode) já estava instalado") {
		t.Errorf("manutenção: %q %v", d, err)
	}
}
