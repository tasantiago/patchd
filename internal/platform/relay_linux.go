package platform

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
)

// O intermediário do systemd-run (docs/linux.md). O systemd-run --pipe manda a entrada e a saída pelo barramento do sistema, e o SELinux do RHEL e do
// Fedora não deixa o barramento receber os canos de um serviço: tudo o que o agente roda fora das proteções dele falhava com "Connection reset by peer".
// O RHEL 9 e o Fedora ainda aceitam um par de soquetes; o RHEL 8, nem isso. Por isso, com o SELinux ligado, nada passa pelo barramento: o agente entrega a
// entrada e as saídas direto a quem está dentro da unidade, que é ele mesmo, e que então vira o programa.
//
//	agente ── patchd-agent fora ── systemd-run ── systemd ── patchd-agent fora-dentro ═> o programa
//	                   └──── um soquete que só o root alcança ─────┘

const selinuxPath = "/sys/fs/selinux/enforce"

// Os testes os trocam.
var (
	systemdRun = systemdRunPath
	relayDir   = "/run" // onde mora o soquete, até ser usado
)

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
	relayInsideCommand = "fora-dentro"

	exitNoStart = 127 // o que o shell devolve quando o programa não roda
	exitSignal  = 128 // mais o número do sinal
)

// Relay é o "patchd-agent fora ARGUMENTOS DO systemd-run": devolve o código de saída do programa.
func Relay(args []string, stdin, stdout, stderr *os.File) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitNoStart
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	dir, err := os.MkdirTemp(relayDir, "patchd-fora-") // 0700
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	socket := filepath.Join(dir, "s")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return fail(err)
	}
	handed := make(chan error, 1)
	go func() { handed <- handOver(l, dir, stdin, stdout, stderr) }()

	runtime.LockOSThread() // o Pdeathsig vale para a linha de execução que abre o processo, e não para o processo inteiro
	defer runtime.UnlockOSThread()
	cmd := exec.Command(systemdRun, throughAgent(args, self, socket)...) // #nosec G204 -- o systemd-run, com os argumentos que o próprio agente montou
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}   // se o agente encerrar este processo, o systemd-run não fica esperando sozinho
	cmd.Stderr = stderr                                                  // o que o próprio systemd-run tem a dizer
	err = cmd.Run()
	_ = l.Close() // se a unidade nem começou, ninguém vai chamar
	notHanded := <-handed
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) { // o systemd-run não rodou
		return fail(err)
	}
	if notHanded != nil && ee.ExitCode() == exitNoStart {
		return fail(fmt.Errorf("o programa não recebeu a entrada e a saída (o motivo está no journal): %w", notHanded))
	}
	return exitCode(ee)
}

// throughAgent troca, nos argumentos do systemd-run, o --pipe e o programa pelo agente, que recebe tudo pelo soquete.
func throughAgent(args []string, self, socket string) []string {
	i := slices.Index(args, "--")
	if i < 0 {
		return args
	}
	run := slices.DeleteFunc(slices.Clone(args[:i]), func(a string) bool { return a == "--pipe" })
	return append(append(run, "--", self, relayInsideCommand, socket), args[i+1:]...)
}

// handOver espera quem está dentro da unidade chamar e lhe entrega os arquivos. O soquete só serve uma vez.
func handOver(l *net.UnixListener, dir string, files ...*os.File) error {
	c, err := l.AcceptUnix()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	_ = os.RemoveAll(dir)
	fds := make([]int, len(files))
	for i, f := range files {
		fds[i] = int(f.Fd()) // #nosec G115 -- um descritor cabe num int
	}
	_, _, err = c.WriteMsgUnix([]byte{1}, syscall.UnixRights(fds...), nil)
	return err
}

// RelayInside é o "patchd-agent fora-dentro SOQUETE PROGRAMA ARGUMENTOS": recebe a entrada e as saídas e vira o programa. Só volta se não deu.
func RelayInside(args []string) int {
	err := errors.New("faltam o soquete e o programa")
	if len(args) >= 2 {
		err = takeOver(args[0], 3)
	}
	if err == nil {
		var program string
		if program, err = exec.LookPath(args[1]); err == nil {
			err = syscall.Exec(program, args[1:], os.Environ()) // #nosec G204 -- o programa que o agente mandou rodar
		}
	}
	fmt.Fprintf(os.Stderr, "patchd-agent: %v\n", err)
	return exitNoStart
}

// takeOver põe no lugar da entrada e das saídas deste processo os n arquivos que vêm pelo soquete.
func takeOver(socket string, n int) error {
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	rights := make([]byte, syscall.CmsgSpace(4*n))
	_, size, _, _, err := c.ReadMsgUnix(make([]byte, 1), rights)
	if err != nil {
		return err
	}
	var fds []int
	if messages, _ := syscall.ParseSocketControlMessage(rights[:size]); len(messages) == 1 {
		fds, _ = syscall.ParseUnixRights(&messages[0])
	}
	if len(fds) != n {
		return fmt.Errorf("vieram %d de %d arquivos", len(fds), n)
	}
	for i, fd := range fds {
		if err := syscall.Dup3(fd, i, 0); err != nil { // sem o CLOEXEC, para o programa os herdar
			return fmt.Errorf("receber a entrada e as saídas: %w", err)
		}
		_ = syscall.Close(fd)
	}
	return nil
}

func exitCode(ee *exec.ExitError) int {
	if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		return exitSignal + int(st.Signal())
	}
	return ee.ExitCode()
}
