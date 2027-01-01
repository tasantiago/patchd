package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/bait"
	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/cleanup"
	"github.com/tasantiago/patchd/internal/cmdexec"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/localadmin"
	"github.com/tasantiago/patchd/internal/meeting"
	"github.com/tasantiago/patchd/internal/mycomputer"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/perf"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/posturescan"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/quickfix"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/remoteaccess"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/scriptexec"
	"github.com/tasantiago/patchd/internal/sensor"
	"github.com/tasantiago/patchd/internal/shortcuts"
	"github.com/tasantiago/patchd/internal/tempadmin"
	"github.com/tasantiago/patchd/internal/usbstore"
	"github.com/tasantiago/patchd/internal/vizinhos"
	"github.com/tasantiago/patchd/internal/wol"
)

// loopOptions é o que o laço de check-in precisa da configuração.
type loopOptions struct {
	DataDir        string
	ServerURL      string // vazio: usa o servidor gravado na credencial
	OfflineCatalog string
	CAFile         string // Aula 9.2: CA do servidor; vazio = as do sistema
	Interval       time.Duration
	AllowContainer bool       // PATCHD_ALLOW_CONTAINER=1: só para desenvolvimento
	Beat           *heartbeat // só como serviço: o sinal de vida (docs/recuperacao.md)
	// AutoUpdate: só como serviço (Aula 5.4). ServiceArgs são as opções do "service run",
	// repassadas ao install da versão nova para o serviço continuar com as mesmas opções.
	AutoUpdate  bool
	ServiceArgs []string
	// UserApp: põe ou tira o aplicativo de sessão no logon, nos três sistemas.
	UserApp bool
	// NoTerminal: recusa o terminal do administrador (docs/terminal.md).
	NoTerminal bool
	// NoScreen: recusa a Tela remota (docs/tela-remota.md).
	NoScreen bool
	// AllowedSigners (Aula 20.5b): a lista de organizações aceitas nos instaladores.
	AllowedSigners []string
	// FirstTry fica sabendo como foi a primeira tentativa de registro (msi.go). nil: ninguém espera.
	FirstTry func(error)
}

// inContainer é a detecção de container; os testes a substituem.
var inContainer = platform.InContainer

// allowContainer lê a exceção de desenvolvimento PATCHD_ALLOW_CONTAINER=1.
func allowContainer(look config.Lookup) bool {
	v, ok := look("PATCHD_ALLOW_CONTAINER")
	return ok && v == "1"
}

// containerCheck diz se o agente está num container (why) e se deve recusar (refuse).
// Dentro de um container, os arquivos são os da imagem e o kernel é o do host (Aula 2.1):
// o inventário, a busca e o reinício pendente descreveriam uma máquina que não existe, e
// o enrollment criaria no servidor uma "máquina" que é só um container.
func containerCheck(allow bool) (why string, refuse bool) {
	in, why := inContainer()
	if !in {
		return "", false
	}
	return why, !allow
}

// runLoop roda o laço de check-in até o contexto acabar. É o mesmo laço no terminal
// (Ctrl+C) e como serviço (parada pedida pelo gerenciador de serviços).
func runLoop(ctx context.Context, logger *slog.Logger, opts loopOptions) int {
	info := buildinfo.Get()

	if why, refuse := containerCheck(opts.AllowContainer); refuse {
		logger.Error("o agente não roda dentro de container: inventário, busca e reinício pendente descreveriam a imagem e o host",
			"evidence", why)
		return exitConfig
	} else if why != "" {
		logger.Warn("rodando dentro de container por PATCHD_ALLOW_CONTAINER=1 (só para desenvolvimento)", "evidence", why)
	}

	cred, damaged, err := credential.Recover(opts.DataDir)
	if damaged {
		logger.Error("a credencial deste computador estava estragada e saiu do caminho: abra o instalador do patchd de novo, e ele volta a ser o mesmo computador no servidor", "arquivo", credential.DamagedFile)
	}
	if errors.Is(err, credential.ErrNotEnrolled) {
		cred, err = waitOfflineEnrollment(ctx, logger, opts.DataDir, info.Version, opts.FirstTry)
		if ctx.Err() != nil {
			return exitOK
		}
	}
	if errors.Is(err, credential.ErrNotEnrolled) {
		logger.Error("máquina não registrada: execute \"patchd-agent enroll\" antes", "data_dir", opts.DataDir)
		return exitRuntime
	}
	if err != nil {
		logger.Error("credencial ilegível", "error", err)
		return exitRuntime
	}
	// A credencial só vale no servidor que a emitiu (no endereço atual ou no anterior a um
	// job server_url, Aula 9.2).
	if opts.ServerURL != "" && !cred.Matches(opts.ServerURL) {
		logger.Error("o servidor configurado não é o que emitiu a credencial",
			"configured", opts.ServerURL, "credential_server", cred.ServerURL)
		return exitConfig
	}
	// Recover a successful registration interrupted before bootstrap-file cleanup.
	if err := os.Remove(filepath.Join(opts.DataDir, offlineFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warn("não foi possível remover o arquivo de preparação offline")
	}

	central := centralGuard()
	collector := inventory.New(platform.ExecRunner{})
	scanner := patch.New(platform.ExecRunner{Timeout: scanCommandTimeout})
	scanOpts := patch.Options{OfflineCatalog: opts.OfflineCatalog}

	client := agent.NewClient(cred.ServerURL, cred.Credential, info.Version)
	rt, certs, err := agentTransport(opts.CAFile)
	if err != nil {
		logger.Error("CA do servidor", "error", err)
		return exitConfig
	}
	if rt != nil {
		client.HTTP.Transport = rt
		logger.Info("CA do servidor: só a do arquivo", "ca_file", opts.CAFile, "certificados", certs)
	}
	// docs/rele.md: o relé para fora da rede, que o servidor manda no check-in. O transporte
	// disca o relé quando o servidor não responde direto; o TLS confere o nome do servidor.
	route := agent.NewRoute(logger)
	client.HTTP.Transport = route.Wrap(client.HTTP.Transport)
	cab := newOfflineCab(logger, client, opts)
	// A fonte reserva do Windows (a Microsoft), como o servidor anunciou no último check-in.
	var msFallback atomic.Bool
	// As chaves aceitas (Aula 20.7): a de jobs e a seguinte; as impressões delas e as das de
	// release vão no estado de cada check-in, para o painel contar a frota antes de uma troca.
	jobPub, jobNext := jobKey(logger), jobKeyNext(logger)
	jobIDs := keyIDs(jobs.KeyID, jobPub, jobNext)
	releaseIDs := keyIDs(release.KeyID, releaseKeys(logger)...)
	boxPriv, boxKey := machineBox(logger, opts.DataDir)   // Aula 21.3: a caixa desta máquina
	biosPW := biosRunner(logger, boxPriv, cred.MachineID) // Aula 21.5: nil fora do Windows ou sem a caixa
	// O RustDesk saiu do patchd: só a janela da senha temporária que um agente anterior tenha
	// deixado aberta é fechada (internal/remoteaccess). nil fora do Windows.
	go closeRustDeskLeftover(ctx, remoteaccess.New(opts.DataDir), logger)
	// Vizinhos (docs/vizinhos.md): a tabela ARP e a varredura da rede, em todo sistema; o
	// servidor liga e desliga no check-in.
	neighbors := vizinhos.New()
	neighbors.Away = route.ViaRelay // fora da rede, a rede em volta não é da instituição
	posture := posturescan.New()
	iscas := bait.New(opts.DataDir)
	drives := &usbstore.Watch{} // docs/pen-drives.md
	isolation := func() *protocol.Isolation { return nil }
	experience := func() *protocol.Experience { return nil }
	var support *localadmin.Watch                                        // docs/admin-local.md
	var temps *tempadmin.Keeper                                          // docs/admin-temporario.md
	mac := newMacUpdate(opts.DataDir, boxPriv, logger)                   // docs/macos.md: nil fora do macOS
	vault := newFileVault(opts.DataDir, cred.MachineID, boxPriv, logger) // docs/filevault.md: idem
	linuxState := newLinuxState()                                        // docs/linux.md: nil fora do Linux
	ag := &agent.Agent{
		Client: client,
		// O inventário passa pela mesma função do "-inventory": o check-in envia exatamente
		// o JSON que você conferiu nas aulas do Módulo 2.
		Inventory: func(ctx context.Context) (protocol.InventoryReport, error) {
			var buf bytes.Buffer
			if err := printInventory(ctx, &buf, collector, info.Version); err != nil {
				return protocol.InventoryReport{}, err
			}
			var rep protocol.InventoryReport
			err := json.Unmarshal(buf.Bytes(), &rep)
			return rep, err
		},
		Scan: func(ctx context.Context) protocol.PatchScanReport {
			o := scanOpts
			o.MicrosoftFallback = msFallback.Load()
			if o.OfflineCatalog == "" && cab != nil {
				o.OfflineCatalog = cab.Path() // o último baixado e conferido; "" se ainda não há
			}
			return collectScan(ctx, scanner, o, info.Version)
		},
		// Rede e discos (Aula 12.1): a mesma coleta do "-state".
		State: func(ctx context.Context) protocol.MachineState {
			secure := posture.Report(ctx) // docs/seguranca-dispositivos.md: com o prazo dela, e guardada por 4 h
			ctx, cancel := context.WithTimeout(ctx, stateTimeout)
			defer cancel()
			s := hoststate.Collect(ctx)
			if runtime.GOOS == "windows" { // Aula 20.5b: o painel mostra a lista (vazia: [] e não null)
				s.AllowedSigners = append([]string{}, opts.AllowedSigners...)
			}
			s.JobKeys, s.ReleaseKeys = jobIDs, releaseIDs
			s.BoxKey = boxKey
			s.BIOSCopy = biosPW != nil                   // docs/bios-senha.md, seção 9: guarda a cópia no Registro
			s.BIOSLegacy = biosPW != nil && biosLegacy() // seção 11: o marcador do .bat tem a senha em uso
			s.WakeRelay = true                           // docs/wake-on-lan.md, Aula 22.2: repete o pacote mágico
			s.TempAdmins = temps.Report()
			s.Posture = markTemps(secure, s.TempAdmins)
			s.Neighbors = neighbors.Report()          // docs/vizinhos.md: quem está em volta (nil: desligado)
			s.Isolation = isolation()                 // docs/isolar.md: nil: não está isolada
			s.Baits = iscas.Report()                  // docs/isca.md
			s.Experience = experience()               // docs/lentidao.md: nil: ainda não lida
			s.USB = drives.Report()                   // docs/pen-drives.md: nil: desligado, ou nenhum
			if s.Mac = mac.State(ctx); s.Mac != nil { // docs/macos.md: nil fora do macOS
				s.Mac.FileVault = vault.Report()
			}
			s.Linux = linuxState(ctx)       // docs/linux.md: nil fora do Linux
			s.Support = support.Report(ctx) // docs/admin-local.md: nil: não há conta de suporte a conferir
			s.Central = central.Report()    // docs/antivirus.md: nil: está no lugar, ou não é um arquivo à parte
			return s
		},
		DataDir:   opts.DataDir,
		Interval:  opts.Interval,
		ScanEvery: scanEvery,
		Logger:    logger,
	}

	ag.BIOSPassword = biosPW
	ag.BIOSSettings = biosSettingsRunner(logger, boxPriv) // docs/bios-config.md: nil fora do Windows ou sem a caixa
	ag.WakeOnLAN = agent.WakeOnLANRunner(wol.Default())   // docs/wake-on-lan.md, Aula 22.2: em todo sistema
	// A sentinela (docs/monitoramento.md): desempenho a cada minuto e check-in antecipado por
	// mudança, inclusive na lista de software, nos três sistemas.
	sampler := perf.New()
	ag.Watch = &agent.Watch{Sample: sampler.Sample, State: hoststate.CollectWatch} // sem os serviços: o check-in os coleta (P3)
	ag.Watch.Software = collector.Software
	switch runtime.GOOS {
	case "linux":
		// P4: o dpkg-query ou o rpm -qa só roda quando o banco de pacotes mudou.
		ag.Watch.SoftwareStamp = inventory.PackageDBStamp
	case "darwin":
		// O system_profiler é caro: só roda quando um aplicativo do sistema ou um pacote mudou
		// (o Info.plist, o histórico, os recibos), e pelo menos a cada 6 h.
		ag.Watch.SoftwareStamp = inventory.MacAppsStamp
		ag.Watch.SoftwareAsync = true // a lista leva de segundos a minutos: fora do minuto da sentinela
	}
	// Perguntas ao parque: o catálogo fechado de leituras (internal/sensor), em todo sistema.
	sensors := sensor.For(collector.Software)
	ag.Query, posture.Startup = sensors.Answer, sensors.Suspicious
	// As perguntas por usuário (extensões dos navegadores, arquivo no perfil) só vão a quem as anuncia.
	client.Capabilities = append(client.Capabilities, protocol.CapabilityUserQueries)
	// As pastas compartilhadas: o Windows (registro), o Linux (Samba e NFS) e o Mac (sharing -l).
	client.Capabilities = append(client.Capabilities, protocol.CapabilityShareQueries, protocol.CapabilityAutostartQueries, protocol.CapabilityOnlyHereQueries)
	if sensors.Certs != nil { // os certificados digitais: só o Windows tem o repositório
		client.Capabilities = append(client.Capabilities, protocol.CapabilityCertQueries)
	}
	// O diagnóstico para o atendimento (docs/diagnostico.md): só leitura, em todo sistema.
	diagnoser := diag.New(cred.ServerURL, client.HTTP, route.ViaRelay)
	ag.Diagnose = diagnoser.Collect
	experience = diagnoser.Experience().Report // docs/lentidao.md: parte da mesma leitura, a cada 6 horas
	// "Meu computador" (docs/meu-computador.md): parte da mesma leitura, para a própria pessoa.
	mine := &mycomputer.Reader{OS: runtime.GOOS, Now: time.Now,
		Diagnose: diagnoser.Only(protocol.DiagBlockAccounts, protocol.DiagBlockCerts, protocol.DiagBlockServer, protocol.DiagBlockBattery).Collect,
		Disks:    func(ctx context.Context) []protocol.Disk { return hoststate.CollectWatch(ctx).Disks }}
	// A rede, para "Resolver um problema" (docs/resolver.md): lida na hora em que a pessoa pede.
	network := func(ctx context.Context) protocol.MyNetwork {
		d := diagnoser.Only(protocol.DiagBlockNetwork, protocol.DiagBlockServer).Collect(ctx)
		return protocol.MyNetwork{Network: d.Network, Server: d.Server}
	}
	client.Capabilities = append(client.Capabilities, protocol.CapabilityDiagnose)
	// As correções rápidas do atendimento (docs/correcoes-rapidas.md): um catálogo fechado.
	fixer := quickfix.New()
	ag.QuickFix = func(ctx context.Context, p jobs.QuickFixParams) (string, error) {
		detail, err := fixer.Fix(ctx, p)
		if q, ok := jobs.QuickFixByID(p.Fix); ok && q.Check != "" {
			posture.Refresh() // a segurança é lida de novo no próximo check-in, que vem logo
		}
		return detail, err
	}
	client.Capabilities = append(client.Capabilities, protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix)
	if runtime.GOOS == "darwin" {
		client.Capabilities = append(client.Capabilities, protocol.CapabilityMacFixes)
	}
	if runtime.GOOS == "linux" {
		client.Capabilities = append(client.Capabilities, protocol.CapabilityLinuxFixes)
	}
	if fixer.CanLock(runtime.GOOS) {
		client.Capabilities = append(client.Capabilities, protocol.CapabilityLockScreen)
	}
	// late: o que depende de um programa do computador, que no Linux pode chegar depois do agente (o zenity, o nftables, o sudo).
	late := func(name string, ready func() bool) {
		client.Late = append(client.Late, agent.LateCapability{Name: name, Ready: ready})
	}
	// Isolar da rede (docs/isolar.md): Windows, Mac, e Linux com o nftables. O prazo e as regras são
	// conferidos desde a partida, mesmo sem contato com o servidor.
	iso := newIsolator(opts.DataDir, client, route, logger)
	if iso != nil {
		ag.Isolate = iso.Do
		late(protocol.CapabilityIsolate, iso.Able)
	}
	// A senha do administrador local (docs/admin-local.md): no Windows, fora do controlador de domínio e
	// sem o LAPS da Microsoft, a da conta de fábrica; no Mac, a da conta de suporte que a TI escolheu.
	// A conta de fábrica ligada para um atendimento é desligada no prazo mesmo que a troca da senha já não se faça aqui: por isso, o
	// laço dele não depende do resto.
	var rotating func(int64) (bool, error)
	builtin := localadmin.NewSwitch(opts.DataDir, logger.Warn)
	if builtin != nil {
		builtin.Changed, rotating = posture.Refresh, builtin.Rotating
		safego.Loop(ctx, logger, "administrador local ligado", builtin.Run)
	}
	support = localadmin.NewWatch(opts.DataDir, logger.Warn)
	if run := newLocalAdmin(boxPriv, support, rotating); run != nil {
		if support != nil {
			support.Changed = ag.SupportChanged
			safego.Loop(ctx, logger, "conta de suporte", support.Run)
			client.Capabilities = append(client.Capabilities, protocol.CapabilitySupportWatch)
		}
		if builtin != nil {
			ag.LocalAdminOn = builtin.TurnOn
			client.Capabilities = append(client.Capabilities, protocol.CapabilityLocalAdminOn)
		}
		ag.LocalAdmin = func(ctx context.Context, id int64, p jobs.LocalAdminParams) (string, error) {
			detail, err := run(ctx, id, p)
			if err == nil && mac != nil {
				mac.Renewed(p.Account, p.New) // a atualização do macOS encomendada com ela segue com a senha nova
			}
			return detail, err
		}
		client.Capabilities = append(client.Capabilities, localadmin.Capability)
		if localadmin.Capability == protocol.CapabilityLocalAdminMac {
			client.Capabilities = append(client.Capabilities, protocol.CapabilityMacTakeOver)
		}
	}
	// O administrador por tempo limitado (docs/admin-temporario.md): o prazo é conferido desde a partida.
	if temps = tempadmin.New(opts.DataDir, logger.Warn); temps != nil {
		temps.Changed = func() {
			posture.Refresh()
			ag.TempAdminChanged()
		}
		ag.TempAdmin = temps.Do
		late(protocol.CapabilityTempAdmin, tempadmin.Able)
		safego.Loop(ctx, logger, "administrador temporário", temps.Run)
	}
	// A atualização da Apple que a TI encomenda (docs/macos.md): só no macOS, sem MDM.
	if mac != nil {
		mac.Changed = ag.MacUpdateChanged
		ag.MacUpdate = mac.Do
		client.Capabilities = append(client.Capabilities, protocol.CapabilityMacUpdate)
		if mac.Open != nil {
			client.Capabilities = append(client.Capabilities, protocol.CapabilityMacAlone)
		}
		safego.Loop(ctx, logger, "atualização do macOS", mac.Loop)
	}
	// O FileVault, também sem MDM: a chave de recuperação que ficou no disco é procurada desde a partida.
	if vault != nil && mac != nil {
		vault.Owners, vault.Send = mac.Owners, client.SendDiskKey
		vault.Changed = func() {
			posture.Refresh()
			ag.FileVaultChanged()
		}
		ag.FileVault = vault.Do
		client.Capabilities = append(client.Capabilities, protocol.CapabilityFileVault)
		safego.Loop(ctx, logger, "FileVault", vault.Loop)
	}
	// As iscas contra sequestro de arquivos (docs/isca.md): só com o servidor mandando.
	iscas.Homes, iscas.Log, iscas.Changed, iscas.Elsewhere = baitHomes, logger, ag.IsolationChanged, baitElsewhere
	if iso != nil {
		iscas.Isolate = iso.Bait
	}
	ag.BaitPolicy = iscas.SetPolicy
	ag.PenDrivePolicy = drives.SetPolicy
	drives.Log = logger
	safego.Loop(ctx, logger, "pen drives", drives.Run)
	client.Capabilities = append(client.Capabilities, protocol.CapabilityBait)
	// O recado da TI na tela (docs/mensagem.md).
	show, canShow := newMessage()
	ag.Message = show
	late(protocol.CapabilityMessage, canShow)
	if opts.UserApp { // a conversa com o técnico é uma página da Central (docs/conversa.md)
		client.Capabilities = append(client.Capabilities, protocol.CapabilityTalk)
	}
	// Limpeza de temporários (internal/cleanup): a lista fechada de cada sistema.
	ag.Cleanup = cleanup.New(opts.DataDir, platform.SilentRunner{Timeout: 3 * time.Hour}).Clean
	if cab != nil {
		ag.OfflineCatalog = func(ctx context.Context, adv protocol.OfflineCatalog) bool {
			before := cab.Path()
			if err := cab.Sync(ctx, adv); err != nil && ctx.Err() == nil {
				logger.Warn("catálogo offline", "error", err)
			}
			after := cab.Path()
			return after != "" && after != before
		}
	}
	if rc := newRepoConfig(); rc != nil {
		ag.RepoCache = func(ctx context.Context, adv *protocol.RepoCache) {
			res, err := rc.Sync(ctx, adv)
			switch {
			case err != nil && adv != nil:
				logger.Warn("cache de repositórios anunciado, mas não aplicado (a máquina busca direto na origem)",
					"url", adv.URL, "error", err, "result", res.Summary())
			case err != nil:
				logger.Warn("cache de repositórios: remoção da configuração falhou", "error", err)
			case res.Changed():
				logger.Info("cache de repositórios: configuração atualizada", "result", res.Summary())
			}
		}
	}
	if opts.Beat != nil { // docs/recuperacao.md
		guard := newRecoveryGuard(opts.DataDir, opts.ServiceArgs, logger)
		guard.Started()
		ag.Alive = opts.Beat.Next
		ag.CheckedIn = func(off bool) { opts.Beat.Good(); guard.CheckedIn(off) }
	}
	if opts.AutoUpdate {
		ag.Update = newUpdater(logger, client, opts, info.Version)
	}
	// Troca de endereço (Aula 9.2): o endereço novo vai para a credencial, e o antigo fica
	// guardado (o install com o endereço antigo continua reconhecendo a máquina).
	ag.SaveServerURL = func(u string) error {
		c, err := credential.Load(opts.DataDir)
		if err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimRight(c.ServerURL, "/"), u) {
			c.PreviousServerURL, c.ServerURL = c.ServerURL, u
		}
		return credential.Save(opts.DataDir, c)
	}
	ag.MachineID = cred.MachineID
	ag.JobKey, ag.JobKeyNext = jobPub, jobNext
	// Job update (Aula 8.4): só no Linux. 30 min por comando: uma atualização grande, com
	// download, passa fácil dos 30 s padrão.
	if inst := patch.NewInstaller(platform.ExecRunner{Timeout: installTimeout}); inst != nil {
		ag.Install = inst.Install
	}
	// Job thirdparty (Aula 14.4): no Windows, com o instalador do winget-pkgs guardado no
	// servidor; no macOS, pelo Installomator.
	// Remover programas (Inventário › Programas instalados): no Windows, o desinstalador do
	// programa; no Linux, o pacote do apt ou do rpm (patch.PackageRemover); no Mac, o aplicativo
	// da pasta Aplicativos (internal/macremove).
	if un := newUninstall(opts.DataDir); un != nil {
		ag.Uninstall = un
		client.Capabilities = append(client.Capabilities, protocol.CapabilityUninstall)
	}
	if add := newProgramAdder(); add != nil { // docs/linux.md: só o Linux
		ag.AddProgram = add
		client.Capabilities = append(client.Capabilities, protocol.CapabilityLinuxInstall)
	}
	if tp := newThirdParty(client, opts.DataDir, opts.AllowedSigners); tp != nil {
		ag.ThirdParty = tp
		// Tentar assim que fechar: o job adiado por programa aberto é vigiado.
		ag.ProgramOpen = programOpen
		switch runtime.GOOS {
		case "windows":
			// O job de terceiros com close (fechar o programa com aviso) só vem a quem anuncia.
			client.Capabilities = append(client.Capabilities, protocol.CapabilityCloseApps)
			// E o com replace (a regularização: remove a instalação de outro tipo antes).
			client.Capabilities = append(client.Capabilities, protocol.CapabilityRegularize)
			// E o com try_open (tentar instalar com o programa aberto antes de adiar).
			client.Capabilities = append(client.Capabilities, protocol.CapabilityTryOpen)
			// E o com user (instalar no perfil de quem pediu na Central).
			client.Capabilities = append(client.Capabilities, protocol.CapabilityUserInstall)
			// E o com close a pedido do usuário (o "Fechar e instalar" da Central).
			client.Capabilities = append(client.Capabilities, protocol.CapabilityCloseByUser)
		case "darwin":
			// No macOS, o job de terceiros é o Installomator; só vem a quem anuncia. E o com close, da campanha.
			client.Capabilities = append(client.Capabilities, protocol.CapabilityInstallomator, protocol.CapabilityCloseApps)
		}
	}
	client.Capabilities = append(client.Capabilities, protocol.CapabilityStandardization)
	// Atende+ Shield: a operação "shield" do canal local (a "Minha Proteção" da Central).
	client.Capabilities = append(client.Capabilities, protocol.CapabilityShield)
	// Job script (Aula 23.8): em todos os sistemas. O bundle é baixado e extraído na pasta
	// de dados do agente (só SYSTEM/root), e some ao fim do job.
	ag.Script = (&scriptexec.Executor{
		Download: client.Download,
		Dir:      filepath.Join(opts.DataDir, "bundles"),
	}).Execute
	ag.MicrosoftFallback = msFallback.Store
	ag.Route = route
	// Atalhos na área de trabalho de todos os usuários (programas de terceiros): só no Windows.
	if pm, err := shortcuts.PublicDesktop(opts.DataDir); err == nil {
		ag.DesktopShortcuts = func(_ context.Context, list protocol.DesktopShortcuts) {
			// O nome da Central é do atalho dela (syncUserApp): um da lista com o mesmo nome
			// trocaria um pelo outro a cada ciclo.
			central := strings.ToLower(loadAppName(opts.DataDir))
			list.Items = slices.DeleteFunc(slices.Clone(list.Items), func(s protocol.DesktopShortcut) bool {
				if opts.UserApp && strings.ToLower(s.Name) == central {
					logger.Warn("atalho na área de trabalho pública com o nome da Central: fica o da Central", "app", s.App, "nome", s.Name)
					return true
				}
				return false
			})
			res, err := pm.Apply(list)
			if err != nil {
				logger.Warn("atalhos na área de trabalho pública não aplicados", "error", err)
				return
			}
			for _, r := range res {
				switch r.State {
				case shortcuts.PublicCurrent, shortcuts.PublicNoProgram:
				case shortcuts.PublicError, shortcuts.PublicKept:
					logger.Warn("atalho na área de trabalho pública", "app", r.App, "nome", r.Name, "estado", r.State, "detalhe", r.Detail)
				default:
					logger.Info("atalho na área de trabalho pública", "app", r.App, "nome", r.Name, "estado", r.State)
				}
			}
		}
	}
	// Job windows_update (Aula 16.1): só no Windows, pelo WUA. Com o cache do servidor
	// (docs/cache-windows.md): a busca pelo catálogo offline e os arquivos do servidor.
	wc := &patch.WinCache{Fetch: agent.WinCacheFetcher{Client: client, Dir: filepath.Join(opts.DataDir, "wucache")}.Fetch}
	if cab != nil {
		wc.Catalog = cab.Path
	}
	if wu := patch.NewWinUpdaterWith(wc); wu != nil {
		ag.WinUpdate = wu
		client.Capabilities = append(client.Capabilities, protocol.CapabilityWinCache)
	}
	// Job reboot (Aula 8.6): o estado de reinício vem do mesmo scanner da busca.
	if restart := newRestart(platform.ExecRunner{}); restart != nil {
		ag.Restart = restart
		ag.AbortRestart = newAbortRestart(platform.ExecRunner{}) // Aula 17.6
		ag.RebootStatus = scanner.Reboot
	}
	// O reinício que para na tela da BIOS (docs/bios-config.md, seção 11).
	into, out := newRestartInto(ctx, platform.ExecRunner{})
	if into != nil {
		ag.RestartInto, ag.StayOut = into, out
		client.Capabilities = append(client.Capabilities, protocol.CapabilityRestartInto)
	}
	// A ordem de inicialização da placa (docs/bios-inicializacao.md): só em UEFI, no Windows e no Linux.
	if boot := newBootControl(logger); boot != nil {
		ag.BIOSBoot = boot.Order
		ag.RestartInto, ag.StayOut = boot.wrap(newRestartWhy(platform.ExecRunner{}), into, out)
		client.Capabilities = append(client.Capabilities, protocol.CapabilityBoot)
	}
	// No macOS, o reinício vai quando a TI pede (docs/macos.md): o sistema não diz se há um pendente.
	if mr := newMacRestart(logger); mr != nil {
		mr.Held = ag.Wake
		ag.RestartAsked, ag.RestartHeld, ag.AbortRestart, ag.RebootStatus = mr.Schedule, mr.TakeHeld, mr.Abort, scanner.Reboot
		client.Capabilities = append(client.Capabilities, protocol.CapabilityMacRestart)
	}
	// Não atrapalhar (docs/nao-atrapalhar.md): só no Windows, que diz quem usa o microfone e a câmera.
	if meeting.Supported {
		ag.InCall = meeting.InCall
		client.Capabilities = append(client.Capabilities, protocol.CapabilityQuiet)
	}
	// Terminal do administrador (docs/terminal.md): o job comando só vem a quem anuncia; com
	// -no-terminal, o agente não anuncia e recusa.
	if !opts.NoTerminal {
		ag.Command = cmdexec.New().Execute
		client.Capabilities = append(client.Capabilities, protocol.CapabilityTerminal)
		// Pelo Telegram, com a permissão de quem está na máquina: a pergunta na tela (Windows,
		// macOS; Linux com o zenity).
		ask, canAsk := newTerminalAsk()
		ag.TerminalAsk = func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
			defer ag.Asking(p.By, "rodar comandos neste computador")() // a Central chama a atenção para a pergunta (docs/conversa.md)
			return ask(ctx, p)
		}
		late(protocol.CapabilityTerminalAsk, canAsk)
		if !canAsk() {
			logger.Info("terminal pelo Telegram e tela remota indisponíveis por enquanto: a máquina não tem como perguntar na tela (no Linux, instale o zenity)")
		}
	} else {
		logger.Info("terminal do administrador desligado nesta máquina (-no-terminal)")
	}
	ag.NeighborsOn = func(_ context.Context, resp protocol.CheckinResponse) {
		neighbors.SetDetail(resp.NeighborDetail) // antes de ligar: a primeira atualização já sai com o detalhe
		neighbors.SetTTL(resp.NeighborTTL)
		neighbors.SetEnabled(ctx, resp.Neighbors)
		neighbors.SetWatch(ctx, resp.NeighborWatch)
	}
	neighbors.OnUp = ag.WakeNeighbors
	ag.NeighborsJob = neighbors.Sweep
	client.Capabilities = append(client.Capabilities, protocol.CapabilityNeighbors)
	if vizinhos.CanPing() {
		client.Capabilities = append(client.Capabilities, protocol.CapabilityNeighborPing)
	} else {
		neighbors.Ping = nil // sem o ping, os vizinhos seguem como antes
	}
	// Tela remota (docs/tela-remota.md): no Windows e no Linux, sempre com a pergunta a quem está na
	// máquina; com -no-tela, o agente não anuncia e recusa.
	if !opts.NoScreen {
		if run, can := newScreenRunner(ctx, logger, client); run != nil {
			ask := run.Ask
			run.Ask = func(ctx context.Context, p jobs.ScreenParams) (bool, error) {
				what := "ver a sua tela"
				if p.Mode == jobs.ScreenControl {
					what = "ver e usar a sua tela"
				}
				defer ag.Asking(p.By, what)()
				return ask(ctx, p)
			}
			ag.ScreenJob = run.Start
			late(protocol.CapabilityScreen, can)
			client.Capabilities = append(client.Capabilities, protocol.CapabilityScreenNoAsk)
		}
	} else {
		logger.Info("tela remota desligada nesta máquina (-no-tela)")
	}
	// Job desligar (Aula 22.3): a máquina que o patchd ligou para a campanha, sem ninguém.
	if shutdown := newShutdown(platform.ExecRunner{}); shutdown != nil {
		ag.Shutdown, ag.LoggedUsers = shutdown, hoststate.LoggedUsers
		client.Capabilities = append(client.Capabilities, protocol.CapabilityShutdown)
	}

	logger.Info("agente iniciado",
		"commit", info.Commit,
		"os", info.OS,
		"arch", info.Arch,
		"platform", platform.Name,
		"machine_id", cred.MachineID,
		"server", cred.ServerURL,
		"data_dir", opts.DataDir,
	)
	// Autoatendimento (Aula 17.3): o canal local do app do usuário, só no Windows. Como
	// serviço, o app do usuário (Aula 17.4) é posto (ou tirado) do logon de todos.
	// Aula 20.10: o nome da Central vem do painel, na loja; o agente o guarda.
	namer := &appNamer{dir: opts.DataDir, logger: logger}
	if opts.AutoUpdate && opts.UserApp {
		namer.apply = userAppRenamer(logger)
	}
	startSelfService(ctx, logger, ag, namer.Set, mine.Read, network, mac)
	syncUserApp(logger, central, opts.UserApp, loadAppName(opts.DataDir))
	if iso != nil {
		isolation = iso.Report
		safego.Loop(ctx, logger, "isolamento da rede", func(ctx context.Context) { iso.Watch(ctx, ag.IsolationChanged) })
	}
	safego.Loop(ctx, logger, "iscas", iscas.Run)
	if err := ag.Run(ctx); err != nil {
		logger.Error("laço de check-in parou com erro", "error", err)
		return exitRuntime
	}
	logger.Info("agente encerrado")
	return exitOK
}
