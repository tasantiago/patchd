package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// O intermediário do systemd-run (docs/linux.md). O systemd-run --pipe manda a entrada e a saída pelo barramento do sistema, e o SELinux do RHEL e do
// Fedora não deixa o barramento receber um cano (pipe) de um serviço: tudo o que o agente roda fora das proteções dele falhava com "Connection reset
// by peer". Um par de soquetes ele aceita. Por isso, com o SELinux ligado, o agente roda a si mesmo no lugar do systemd-run:
//
//	agente ── canos ── patchd-agent fora ── soquetes ── systemd ── patchd-agent fora-dentro ── canos ── programa
//
// A volta aos canos, já dentro da unidade, é para o programa: um script que escreve em /dev/stderr não abre um soquete.

const selinuxPath = "/sys/fs/selinux/enforce"

// systemdRun é o programa; os testes o trocam.
var systemdRun = systemdRunPath

// relayNeeded: o próprio agente, quando é preciso passar por ele; vazio, o systemd-run serve.
func relayNeeded() string {
	if os.Getenv("PATCHD_SERVICE_MANAGER") != "systemd" {
		return ""
	}
	if _, err := os.Stat(selinuxPath); err != nil {
		return ""
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	return self
}

const (
	exitNoStart = 127 // o que o shell devolve quando o programa não roda
	exitSignal  = 128 // mais o número do sinal
)

// Relay é o "patchd-agent fora ARGUMENTOS DO systemd-run": devolve o código de saída do programa.
func Relay(args []string, stdin, stdout, stderr *os.File) int {
	runtime.LockOSThread() // o Pdeathsig vale para a linha de execução que abre o processo, e não para o processo inteiro
	defer runtime.UnlockOSThread()
	cmd := exec.Command(systemdRun, args...)                           // #nosec G204 -- o systemd-run, com os argumentos que o próprio agente montou
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM} // se o agente encerrar este processo, o systemd-run não fica esperando sozinho
	in, inThere, err := socketPair()
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitNoStart
	}
	cmd.Stdin = inThere
	var outputs sync.WaitGroup
	there := []*os.File{inThere}
	here := []*os.File{in}
	output := func(to *os.File) (*os.File, error) {
		from, there1, err := socketPair()
		if err != nil {
			return nil, err
		}
		there, here = append(there, there1), append(here, from)
		outputs.Go(func() { _, _ = io.Copy(to, from) })
		return there1, nil
	}
	out, err := output(stdout)
	errs := out
	if err == nil && !sameFile(stdout, stderr) { // as duas saídas no mesmo lugar: num soquete só, para as linhas saírem na ordem
		errs, err = output(stderr)
	}
	if err == nil {
		cmd.Stdout, cmd.Stderr = out, errs
		err = cmd.Start()
	}
	for _, f := range there { // quem fala por eles agora é o programa: fechados lá, a leitura daqui acaba
		_ = f.Close()
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitNoStart
	}
	go func() {
		_, _ = io.Copy(in, stdin)
		_ = in.Close() // o fim da entrada
	}()
	code := exitCode(cmd.Wait())
	done := make(chan struct{})
	go func() { outputs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(lingerWait): // um processo que ficou para trás segura a saída
	}
	for _, f := range here {
		_ = f.Close()
	}
	return code
}

// RelayInside é o "patchd-agent fora-dentro PROGRAMA ARGUMENTOS": roda o programa com canos no lugar dos soquetes.
func RelayInside(args []string, stdin, stdout, stderr *os.File) int {
	if len(args) == 0 {
		return exitNoStart
	}
	cmd := exec.Command(args[0], args[1:]...) // #nosec G204 -- o programa que o agente mandou rodar
	cmd.WaitDelay = lingerWait
	var out io.Writer = struct{ io.Writer }{stdout} // embrulhado, o Go não passa o soquete adiante: abre um cano
	cmd.Stdout, cmd.Stderr = out, out
	if !sameFile(stdout, stderr) {
		cmd.Stderr = struct{ io.Writer }{stderr}
	}
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitNoStart
	}
	go func() {
		_, _ = io.Copy(in, stdin)
		_ = in.Close()
	}()
	err = cmd.Wait()
	if errors.Is(err, exec.ErrWaitDelay) { // o programa terminou bem; só a saída ficou aberta
		return 0
	}
	return exitCode(err)
}

func exitCode(err error) int {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case !errors.As(err, &ee):
		return exitNoStart
	}
	if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		return exitSignal + int(st.Signal())
	}
	return ee.ExitCode()
}

// socketPair: here fica neste processo; there vai para o outro.
func socketPair() (here, there *os.File, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("abrir os soquetes: %w", err)
	}
	_ = syscall.SetNonblock(fds[0], true)                                              // para o Close soltar quem lê
	return os.NewFile(uintptr(fds[0]), "aqui"), os.NewFile(uintptr(fds[1]), "lá"), nil // #nosec G115 -- descritores que o núcleo acabou de dar
}

func sameFile(a, b *os.File) bool {
	x, err := a.Stat()
	if err != nil {
		return false
	}
	y, err := b.Stat()
	return err == nil && os.SameFile(x, y)
}
