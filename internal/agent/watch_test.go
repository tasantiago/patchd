package agent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TestSentinela (docs/monitoramento.md, seção 3): a primeira leitura é a base; usuário, IP,
// software e desempenho adiantam o check-in, no máximo um a cada 5 minutos; o check-in feito
// leva as amostras e traz os limites.
func TestSentinela(t *testing.T) {
	agora := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	usuarios := []protocol.LoggedUser{{Account: `EXEMPLO\ana`, Session: protocol.SessionConsole, Active: true}}
	ip := "10.0.0.5/24"
	software := []protocol.Software{{Name: "7-Zip", Version: "24.08"}}
	cpu := 10.0
	veth := "172.17.0.2/16"
	a := &Agent{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		now: func() time.Time { return agora }, rand: func(n int64) int64 { return 0 },
		Watch: &Watch{
			State: func(context.Context) protocol.MachineState {
				return protocol.MachineState{Users: usuarios, Interfaces: []protocol.NetInterface{
					{Name: "eth0", Up: true, IPv4: []string{ip}}, {Name: "veth1", Up: true, IPv4: []string{veth}}},
					Disks: []protocol.Disk{{Mount: "C:", TotalBytes: 100, FreeBytes: 50}}}
			},
			Sample: func(_ context.Context, at time.Time, d []protocol.Disk) (protocol.PerfSample, error) {
				return protocol.PerfSample{At: at, CPU: cpu, Mem: 20, Disks: map[string]float64{"C:": 50}}, nil
			},
			Software:      func(context.Context) ([]protocol.Software, error) { return software, nil },
			SoftwareEvery: 15 * time.Minute,
		}}
	acordou := func() string {
		select {
		case <-a.wakeChan():
			r, _ := a.wakeReason.Load().(string)
			return r
		default:
			return ""
		}
	}
	minuto := func() string {
		a.watchOnceTick(context.Background())
		agora = agora.Add(time.Minute)
		return acordou()
	}
	if r := minuto(); r != "" {
		t.Fatalf("a base não pode adiantar: %s", r)
	}
	usuarios = append(usuarios, protocol.LoggedUser{Account: `EXEMPLO\bruno`, Session: protocol.SessionRDP})
	if r := minuto(); r != ReasonUser {
		t.Fatalf("usuário: %q", r)
	}
	veth = "172.17.0.3/16" // interface de container: não conta
	if r := minuto(); r != "" {
		t.Fatalf("veth: %q", r)
	}
	ip = "10.0.0.9/24"
	if r := minuto(); r != "" {
		t.Fatalf("antes de 5 min do anterior: %q", r)
	}
	for i := 0; i < 2; i++ {
		if r := minuto(); r != "" {
			t.Fatalf("antes de 5 min do anterior: %q", r)
		}
	}
	if r := minuto(); r != ReasonNetwork {
		t.Fatalf("rede, 5 min depois: %q", r)
	}
	// O check-in feito leva as amostras e os limites novos.
	if n := len(a.perfBatch()); n != 7 {
		t.Fatalf("amostras: %d", n)
	}
	a.perfSent(7, &protocol.MonitorPolicy{CPUPct: 80, MemPct: 90, DiskFreePct: 10, Minutes: 2})
	if len(a.perfBatch()) != 0 || a.ws.policy.CPUPct != 80 {
		t.Fatal("perfSent")
	}
	// Desempenho: 2 minutos acima de 80% (o limite novo).
	agora = agora.Add(10 * time.Minute)
	cpu = 85
	minuto()
	if r := minuto(); r != ReasonPerf {
		t.Fatalf("desempenho: %q", r)
	}
	// Software: só na conferência de 15 em 15 minutos.
	software = append(software, protocol.Software{Name: "Firefox", Version: "140"})
	cpu = 10
	agora = agora.Add(20 * time.Minute)
	if r := minuto(); r != ReasonSoftware {
		t.Fatalf("software: %q", r)
	}
	// Fila cheia: as mais velhas saem.
	for range protocol.MaxPerfSamples + 5 {
		a.watchOnceTick(context.Background())
		agora = agora.Add(time.Minute)
	}
	if n := len(a.perfBatch()); n != protocol.MaxPerfSamples {
		t.Fatalf("fila: %d", n)
	}
}

// P4: com o carimbo do banco de pacotes igual ao da última lista, a sentinela não lista de novo;
// carimbo novo (instalaram algo), lista e adianta o check-in se a lista mudou; sem carimbo
// (""), lista sempre; uma lista que falhou não guarda o carimbo.
func TestSentinelaListaSoftwareSoQuandoOBancoMuda(t *testing.T) {
	agora := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	carimbo, listas, falha := "dpkg:1:100", 0, false
	software := []protocol.Software{{Name: "vim", Version: "9.1"}}
	a := &Agent{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		now: func() time.Time { return agora }, rand: func(n int64) int64 { return 0 },
		Watch: &Watch{
			Software: func(context.Context) ([]protocol.Software, error) {
				listas++
				if falha {
					return nil, context.DeadlineExceeded
				}
				return software, nil
			},
			SoftwareEvery: 15 * time.Minute,
			SoftwareStamp: func() string { return carimbo },
		}}
	quinze := func(n int) {
		for range n {
			a.watchOnceTick(context.Background())
			agora = agora.Add(15 * time.Minute)
		}
	}
	quinze(4)
	if listas != 1 {
		t.Fatalf("carimbo igual: %d listas em uma hora, queria 1", listas)
	}
	carimbo, software = "dpkg:2:120", append(software, protocol.Software{Name: "curl", Version: "8.18"})
	quinze(1)
	motivo := ""
	select {
	case <-a.wakeChan():
		motivo, _ = a.wakeReason.Load().(string)
	default:
	}
	if listas != 2 || motivo != ReasonSoftware {
		t.Fatalf("carimbo novo: %d listas, motivo %q", listas, motivo)
	}
	falha, carimbo = true, "dpkg:3:130"
	quinze(1)
	falha = false
	quinze(1) // o carimbo é o mesmo da lista que falhou: lista de novo
	if listas != 4 {
		t.Fatalf("depois da falha: %d listas, queria 4", listas)
	}
	carimbo = ""
	quinze(2)
	if listas != 6 {
		t.Fatalf("sem carimbo: %d listas, queria 6", listas)
	}
}

// O Mac: a lista com erro mas não vazia vale (um recibo quebrado não deixa a lista de fora
// para sempre); e a lista lenta roda em segundo plano, sem parar o minuto da sentinela, e o
// resultado entra no minuto seguinte ao fim.
func TestSentinelaNoMacListaParcialEEmSegundoPlano(t *testing.T) {
	agora := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	carimbo, listas := "mac:1", 0
	software := []protocol.Software{{Name: "Google Chrome", Version: "154"}}
	liberar := make(chan struct{})
	a := &Agent{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		now: func() time.Time { return agora }, rand: func(n int64) int64 { return 0 },
		Watch: &Watch{
			Software: func(context.Context) ([]protocol.Software, error) {
				<-liberar
				listas++
				return software, errors.New("pkgutil: recibo com.exemplo.quebrado ilegível")
			},
			SoftwareEvery: 15 * time.Minute,
			SoftwareStamp: func() string { return carimbo },
			SoftwareAsync: true,
		}}
	pronto := func() bool {
		a.ws.mu.Lock()
		defer a.ws.mu.Unlock()
		return a.ws.swDone != nil
	}
	feito := make(chan struct{})
	go func() {
		a.watchOnceTick(context.Background()) // não espera a lista
		close(feito)
	}()
	select {
	case <-feito:
	case <-time.After(5 * time.Second):
		t.Fatal("o minuto da sentinela esperou a lista")
	}
	close(liberar)
	for i := 0; !pronto(); i++ {
		if i > 500 {
			t.Fatal("a lista em segundo plano não terminou")
		}
		time.Sleep(10 * time.Millisecond)
	}
	agora = agora.Add(time.Minute)
	a.watchOnceTick(context.Background())
	a.ws.mu.Lock()
	listada, gravado := a.ws.software != "", a.ws.swStamp
	a.ws.mu.Unlock()
	if !listada || gravado != "mac:1" || listas != 1 {
		t.Fatalf("lista parcial: listada %v, carimbo %q, %d listas", listada, gravado, listas)
	}
	// Carimbo igual: não lista de novo.
	agora = agora.Add(15 * time.Minute)
	a.watchOnceTick(context.Background())
	time.Sleep(50 * time.Millisecond)
	if listas != 1 {
		t.Fatalf("carimbo igual listou de novo: %d", listas)
	}
}
