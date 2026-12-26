package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
	"github.com/tasantiago/patchd/internal/window"
)

const campaignUsage = `uso: patchd-server campaign <comando> [opções]

comandos:
  create  cria a campanha por prédios e andares: -name "nome"
          -type rescan|update|thirdparty|windows_update|reboot|sistema_todas|terceiros_todos
          [-sources fonte,fonte] [-app programa -version versão] [-kb KB5127648,...] [-delay 15m]
          escopo: -all-buildings | -buildings ID,ID | -floor "ID=nome do andar" (repetível)
          [-unlocated] (inclui os sem localização identificada)
          piloto: [-pilot-building ID | -pilot-floor "ID=nome do andar"]
          [-observe 24h] [-ttl 24h | -window] [-resend N].
          Os IDs e os andares saem de "patchd-server building list". Com piloto, o servidor
          libera o piloto no próximo minuto e o resto do escopo, de uma vez, quando o piloto
          termina sem falha e a observação passa; com -window, cada máquina na janela do seu
          prédio.
  list    lista as campanhas, da mais nova para a mais antiga [-n 20]
  show    mostra a campanha e os jobs de cada etapa: -id N
  pause   pausa: -id N (os jobs já criados seguem; nenhuma etapa nova é liberada)
  resume  retoma uma pausada: -id N (as falhas da etapa atual ficam aceitas)
  cancel  cancela: -id N (os jobs ainda pendentes da campanha são cancelados)

sistema_todas: cada máquina recebe tudo o que está pendente nela e aprovado em Patch (Linux: um
update com os pacotes, até 100; Windows: um windows_update com os KBs que a fonte da política
mostra, até 20; macOS: uma encomenda (docs/macos.md). Com -window, o Mac com Intel, e o com Apple
Silicon em que a conta de suporte autoriza, instala e reinicia sozinho se ninguém estiver usando;
nos outros casos, a versão nova é baixada e a pessoa autoriza na hora que escolher).
terceiros_todos: cada programa com versão aprovada e instalador pronto vai para a versão aprovada
mais nova, um job por programa, só onde já está instalado em versão antiga.

update: -sources são pacotes fonte, como aparecem nas pendências do painel (bluez, curl).
Cada máquina da etapa recebe os binários instalados dessas fontes que estiverem pendentes
na avaliação do servidor; quem não tem nenhuma pendente fica sem job.

thirdparty (Aula 14.7): -app é a regra (libreoffice) e -version, a versão aprovada e
guardada (package list). Cada máquina da etapa passa pelo package plan com os instaladores
dessa versão: só quem está em ATUALIZAR recebe job; em dia, duplicado, bundle e os outros
ficam fora, com o motivo nas notas da campanha. A cada etapa liberada o servidor confere de
novo a aprovação e o arquivo no cache: revogada ou faltando, a campanha pausa.

windows_update (Aula 16.4): -kb são os KBs, como aparecem em "Corrigido em" (KB5127648).
Cada máquina da etapa recebe os que corrigem alguma CVE dela aprovada em Patch e que a busca
dela mostra pendentes na fonte da política (WSUS); fonte falhando, KB só no catálogo offline
ou fora da busca: fica sem job, com o motivo nas notas. O job não reinicia.

reboot (Aula 16.5): reinicia, com aviso de -delay a quem estiver conectado, só as máquinas
que a busca atual mostra com reinício pendente; as outras ficam fora, com o motivo. O agente
confere de novo na hora: se já não houver reinício pendente, o job vira dispensado (não pausa
a campanha). Use -window: sem janela, cada máquina reinicia assim que recebe o job.

Jobs adiados (Aula 14.9; agente v0.14.4 ou mais novo): programa aberto ou outro instalador
rodando não é falha. A campanha pede de novo à mesma máquina a cada 1 h, refazendo o plano
(se a máquina não precisa mais, o adiado vira "dispensado"), até 24 tentativas na etapa;
esgotadas, conta como falha e pausa.
`

// campaignStore é o que os comandos de campanha usam do banco.
type campaignStore interface {
	campaign.Store
	api.Store
	CreateCampaign(ctx context.Context, c campaign.Campaign) (int64, error)
	Campaign(ctx context.Context, id int64) (campaign.Campaign, bool, error)
	Campaigns(ctx context.Context, limit int) ([]campaign.Campaign, error)
	CancelJob(ctx context.Context, id int64, by string) (bool, error)
}

// newCampaignEngine monta o motor das campanhas com o PostgreSQL: as pendências vêm da
// mesma avaliação do painel, e a janela, da etapa da máquina. tp decide as campanhas de
// terceiros (nil: elas pausam, dizendo por quê).
func newCampaignEngine(pg *store.Postgres, key ed25519.PrivateKey, tp campaign.ThirdPartyPlanner, logger *slog.Logger) *campaign.Engine {
	cs := newComplianceService(pg, logger)
	loc := &fleetLocator{pg: pg, logger: logger}
	return &campaign.Engine{Store: pg, Key: key, Logger: logger, ThirdParty: tp,
		// Só o que está aprovado em Patch (Aula 13.2), conferido na hora em que cada etapa é
		// liberada: uma aprovação revogada no meio da campanha já não entra na etapa seguinte.
		Pending: func(ctx context.Context, id string) ([]protocol.PendingItem, bool, error) {
			return approvedPending(ctx, cs.Detail, pg.PatchApprovals, id)
		},
		Scan: pg.LatestScan, // Aula 16.4: a campanha do Windows usa a busca atual da máquina
		// docs/macos.md: a atualização do macOS, pelo próprio agente.
		MacUpdates: func(ctx context.Context, id string) ([]jobs.MacUpdate, string, error) {
			return api.MacUpdatesFor(ctx, pg, cs.Detail, id)
		},
		// A campanha de remoção acha no inventário atual a entrada a remover, e só a manda ao
		// agente que remove.
		Inventory: pg.LatestInventory,
		CanUninstall: func(ctx context.Context, id string) (bool, error) {
			caps, err := pg.MachineCapabilities(ctx, id)
			return slices.Contains(caps, protocol.CapabilityUninstall), err
		},
		// Campanha por localização: a janela ativa de cada prédio e onde as máquinas estão agora
		// (o mesmo resolvedor do painel), para não executar na que mudou de prédio ou de andar.
		BuildingWindows: func(ctx context.Context) (map[int64]window.Window, error) {
			return api.ActiveBuildingWindows(ctx, pg)
		},
		Locate: loc.locate}
}

// fleetLocator guarda por um minuto a localização do parque inteiro: o motor confere a cada
// lançamento e a cada rodada de novas tentativas, e o parque não muda de lugar nesse tempo.
type fleetLocator struct {
	pg     *store.Postgres
	logger *slog.Logger
	mu     sync.Mutex
	at     time.Time
	all    map[string]campaign.Location
}

func (f *fleetLocator) locate(ctx context.Context, ids []string) (map[string]campaign.Location, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.all == nil || time.Since(f.at) > time.Minute {
		all, err := api.LocateFleet(ctx, f.pg, f.logger, nil)
		if err != nil {
			return nil, err
		}
		f.all, f.at = all, time.Now()
	}
	out := make(map[string]campaign.Location, len(ids))
	for _, id := range ids {
		if l, ok := f.all[id]; ok {
			out[id] = l
		}
	}
	return out, nil
}

// campaignEvery: de quanto em quanto tempo o servidor avança as campanhas.
const campaignEvery = time.Minute

// campaignLocker roda o passo das campanhas sob a trava do banco (Aula 8.5b): dois
// servidores no mesmo banco (um esquecido no outro terminal, ou as duas instâncias da
// RF-37) não liberam a mesma etapa duas vezes.
type campaignLocker interface {
	WithAdvisoryLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error)
}

// campaignLoop avança as campanhas em andamento a cada minuto, até o encerramento.
// repeats cria antes, na mesma passada, as execuções das que repetem (docs/campanhas-que-repetem.md).
func campaignLoop(ctx context.Context, logger *slog.Logger, lock campaignLocker, e *campaign.Engine, repeats func(context.Context, time.Time) error) {
	t := time.NewTicker(campaignEvery)
	defer t.Stop()
	busy := false // avisa uma vez por troca, não a cada minuto
	for {
		ok, err := lock.WithAdvisoryLock(ctx, store.LockCampaigns, func(ctx context.Context) error {
			now := time.Now().UTC()
			// Uma repetição com problema não segura as campanhas em andamento.
			return errors.Join(repeats(ctx, now), e.Step(ctx, now))
		})
		switch {
		case err != nil && ctx.Err() == nil:
			logger.Error("campanhas", "error", err)
		case !ok && err == nil && !busy:
			logger.Warn("campanhas: outro servidor no mesmo banco está com a trava; este não libera etapas enquanto isso")
		}
		busy = !ok && err == nil
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func runCampaign(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, campaignUsage)
		return exitConfig
	}
	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: as campanhas exigem o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool, logger); err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	pg := store.NewPostgres(pool)
	tp, err := newCampaigner(pg, look, nil)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitConfig
	}
	return campaignCommand(ctx, pg, tp, args, time.Now().UTC(), stdout, stderr)
}

// newCampaigner monta o planejador das campanhas de terceiros (Aula 14.7): o manifesto
// das regras e a pasta dos instaladores, os mesmos do package plan e do painel.
func newCampaigner(st tpinstall.CampaignStore, look config.Lookup, rules *thirdparty.Live) (*tpinstall.Campaigner, error) {
	path, _ := look("PATCHD_THIRDPARTY_MANIFEST")
	m, err := thirdparty.Load(path)
	if err != nil {
		return nil, fmt.Errorf("manifesto dos programas de terceiros: %w", err)
	}
	dir, err := contentDir(look)
	if err != nil {
		return nil, err
	}
	c := &tpinstall.Campaigner{Store: st, Manifest: m, Rules: rules}
	if dir != "" {
		c.Dir = packagesDir(dir)
	}
	script, err := installomator.Pinned(look)
	if err != nil {
		return nil, err
	}
	c.Installomator = &script
	return c, nil
}

func campaignCommand(ctx context.Context, st campaignStore, tp campaign.ThirdPartyPlanner, args []string, now time.Time, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("campaign "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch args[0] {
	case "create":
		name := fs.String("name", "", "nome da campanha")
		typ := fs.String("type", "", "rescan, update, thirdparty, windows_update, reboot, sistema_todas (todas as atualizações do sistema aprovadas) ou terceiros_todos (todos os programas aprovados)")
		delay := fs.Duration("delay", 0, "reboot: aviso aos usuários antes do reinício (2m a 60m; padrão 15m)")
		sources := fs.String("sources", "", "update: pacotes fonte, separados por vírgula")
		kbList := fs.String("kb", "", "windows_update: KBs, separados por vírgula (KB5127648)")
		app := fs.String("app", "", "thirdparty: a regra do programa (libreoffice)")
		ver := fs.String("version", "", "thirdparty: a versão aprovada e guardada")
		all := fs.Bool("all-buildings", false, "todos os prédios identificados com equipamentos")
		buildings := fs.String("buildings", "", "prédios inteiros, pelos IDs de building list, separados por vírgula")
		var floors floorFlags
		fs.Var(&floors, "floor", "um andar: \"ID=nome do andar\" (repetível)")
		unlocated := fs.Bool("unlocated", false, "incluir os equipamentos sem localização identificada (sem janela de prédio)")
		pilotB := fs.Int64("pilot-building", 0, "prédio piloto (ID)")
		pilotF := fs.String("pilot-floor", "", "andar piloto: \"ID=nome do andar\"")
		observe := fs.Duration("observe", 24*time.Hour, "tempo de observação depois de o piloto terminar sem falha")
		ttl := fs.Duration("ttl", 24*time.Hour, "prazo dos jobs sem janela")
		win := fs.Bool("window", false, "jobs na próxima janela do prédio de cada máquina")
		resend := fs.Int("resend", 0, "reenvios automáticos, por máquina, do job que falhou ou expirou (0 a 5)")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
			return exitConfig
		}
		spec := api.ScopeSpec{AllBuildings: *all, Floors: floors, Unlocated: *unlocated, PilotBuilding: *pilotB}
		for _, x := range strings.Split(*buildings, ",") {
			if x = strings.TrimSpace(x); x == "" {
				continue
			}
			id, err := strconv.ParseInt(x, 10, 64)
			if err != nil || id <= 0 {
				fmt.Fprintf(stderr, "patchd-server: -buildings: %q não é um ID de prédio\n", x)
				return exitConfig
			}
			spec.Buildings = append(spec.Buildings, id)
		}
		if *pilotF != "" {
			ref, err := parseFloorRef(*pilotF)
			if err != nil {
				fmt.Fprintf(stderr, "patchd-server: -pilot-floor: %v\n", err)
				return exitConfig
			}
			if *pilotB != 0 {
				fmt.Fprintln(stderr, "patchd-server: escolha um piloto: -pilot-building ou -pilot-floor")
				return exitConfig
			}
			spec.PilotFloor = &ref
		}
		if !spec.AllBuildings && len(spec.Buildings) == 0 && len(spec.Floors) == 0 && !spec.Unlocated {
			fmt.Fprintln(stderr, "patchd-server: informe o escopo: -all-buildings, -buildings ID,ID ou -floor \"ID=nome do andar\"")
			return exitConfig
		}
		c := campaign.Campaign{Name: strings.TrimSpace(*name), Type: *typ, Observe: *observe, TTL: *ttl,
			UseWindow: *win, CreatedBy: "linha de comando", App: strings.TrimSpace(*app), Version: strings.TrimSpace(*ver), AutoResend: *resend}
		if c.Type == jobs.TypeThirdParty && c.Name == "" && c.App != "" {
			c.Name = c.App + " " + c.Version
		}
		if *sources != "" {
			for _, s := range strings.Split(*sources, ",") {
				c.Sources = append(c.Sources, strings.TrimSpace(s))
			}
		}
		if (c.Type == jobs.TypeWinUpdate) != (*kbList != "") || (c.Type == jobs.TypeWinUpdate && *sources != "") {
			fmt.Fprintln(stderr, "patchd-server: -kb vai com -type windows_update, e só com ele (sem -sources)")
			return exitConfig
		}
		for _, k := range strings.Split(*kbList, ",") {
			if k = strings.TrimSpace(k); k == "" {
				continue
			}
			kb, ok := jobs.NormalizeKB(k)
			if !ok {
				fmt.Fprintf(stderr, "patchd-server: -kb: %q fora do formato (KB5127648)\n", k)
				return exitConfig
			}
			if !slices.Contains(c.Sources, kb) {
				c.Sources = append(c.Sources, kb)
			}
		}
		if *delay != 0 && c.Type != jobs.TypeReboot {
			fmt.Fprintln(stderr, "patchd-server: -delay vai só com -type reboot")
			return exitConfig
		}
		if c.Type == jobs.TypeReboot {
			c.RebootDelay = *delay
			if c.RebootDelay == 0 {
				c.RebootDelay = 15 * time.Minute
			}
			if c.Name == "" {
				c.Name = "Reinício"
			}
		}
		if c.Type == jobs.TypeWinUpdate && c.Name == "" {
			c.Name = "Windows " + strings.Join(c.Sources, ", ")
		}
		// Os campos primeiro (o escopo ainda provisório), para o erro de digitação vir antes.
		c.Scope = &campaign.Scope{Unlocated: true, Stages: []campaign.Stage{{Label: "escopo"}}}
		if err := c.Validate(); err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitConfig
		}
		// O escopo pelo mesmo resolvedor e plano do painel (os prédios, andares e janelas de agora).
		sc, targets, err := api.PlanCampaign(ctx, st, nil, spec, c.UseWindow)
		if errors.Is(err, api.ErrScope) {
			fmt.Fprintf(stderr, "patchd-server: %s\n", strings.TrimPrefix(err.Error(), api.ErrScope.Error()+": "))
			return exitConfig
		}
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		c.Scope = &sc
		if err := c.Validate(); err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitConfig
		}
		// Terceiros: a versão tem de estar pronta já na criação (a mesma conferência de cada
		// etapa), para a campanha não nascer pausada.
		if c.Type == jobs.TypeThirdParty {
			reason := "o servidor está sem as regras de terceiros"
			if tp != nil {
				if reason, err = tp.Ready(ctx, c.App, c.Version); err != nil {
					fmt.Fprintf(stderr, "patchd-server: %v\n", err)
					return exitRuntime
				}
			}
			if reason != "" {
				fmt.Fprintf(stderr, "patchd-server: a campanha não foi criada: %s\n", reason)
				return exitRuntime
			}
		}
		id, err := st.CreateLocatedCampaign(ctx, c, targets)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		fmt.Fprintf(stderr, "campanha %d criada (%s, %d equipamento(s), etapas: %s; observação de %v). O servidor libera \"%s\" no próximo minuto;\n"+
			"acompanhe com: patchd-server campaign show -id %d\n", id, c.Type, len(targets), c.StagesText(false), c.Observe, c.StageLabel(0), id)
		if n, err := goingAlone(ctx, st, c); err != nil {
			fmt.Fprintf(stderr, "patchd-server: conferir a entrega automática: %v\n", err)
		} else if n > 0 {
			fmt.Fprintf(stderr, "atenção: %d atualização(ões) desta campanha estão com a entrega automática ligada: quem precisa recebe sem esperar a campanha nem o piloto;\n"+
				"para levar só por aqui, pare a entrega na página de cada uma, no painel (docs/entrega-automatica.md)\n", n)
		}
		fmt.Fprintln(stdout, id)
		return exitOK
	case "list":
		n := fs.Int("n", 20, "quantas mostrar")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 || *n < 1 {
			return exitConfig
		}
		list, err := st.Campaigns(ctx, *n)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNOME\tTIPO\tETAPAS\tESTADO\tDETALHE")
		for _, c := range list {
			typ := c.Type
			if c.Type == jobs.TypeThirdParty {
				typ += " (" + c.Target() + ")"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", c.ID, c.Name, typ, stagesText(c), c.State, orDash(c.Detail))
		}
		_ = tw.Flush()
		fmt.Fprintf(stdout, "%d campanha(s)\n", len(list))
		return exitOK
	case "show", "pause", "resume", "cancel":
		id := fs.Int64("id", 0, "ID da campanha")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 || *id <= 0 {
			fmt.Fprintln(stderr, "patchd-server: informe -id")
			return exitConfig
		}
		c, ok, err := st.Campaign(ctx, *id)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		if !ok {
			fmt.Fprintf(stderr, "patchd-server: campanha %d não existe\n", *id)
			return exitRuntime
		}
		if args[0] == "show" {
			return campaignShow(ctx, st, c, stdout, stderr)
		}
		return campaignChange(ctx, st, c, args[0], stderr)
	default:
		fmt.Fprintf(stderr, "patchd-server: comando desconhecido %q\n\n%s", args[0], campaignUsage)
		return exitConfig
	}
}

func campaignChange(ctx context.Context, st campaignStore, c campaign.Campaign, op string, stderr io.Writer) int {
	n, err := campaign.Change(ctx, st, c, op, "linha de comando")
	switch {
	case errors.Is(err, campaign.ErrState):
		fmt.Fprintf(stderr, "patchd-server: %s\n", strings.TrimPrefix(err.Error(), campaign.ErrState.Error()+": "))
		return exitRuntime
	case errors.Is(err, campaign.ErrChanged):
		fmt.Fprintln(stderr, "patchd-server: a campanha mudou de estado agora há pouco; confira com campaign show e tente de novo")
		return exitRuntime
	case err != nil:
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if op == campaign.OpCancel {
		fmt.Fprintf(stderr, "campanha %d cancelada; %d job(s) pendente(s) cancelado(s) (os já entregues seguem)\n", c.ID, n)
		return exitOK
	}
	st2, _, _ := st.Campaign(ctx, c.ID)
	fmt.Fprintf(stderr, "campanha %d: %s\n", c.ID, st2.State)
	return exitOK
}

func campaignShow(ctx context.Context, st campaignStore, c campaign.Campaign, stdout, stderr io.Writer) int {
	fmt.Fprintf(stdout, "campanha %d: %s\n", c.ID, c.Name)
	fmt.Fprintf(stdout, "tipo: %s", c.Type)
	switch {
	case c.Type == jobs.TypeThirdParty:
		fmt.Fprintf(stdout, " (programa: %s)", c.Target())
	case c.Type == jobs.TypeWinUpdate:
		fmt.Fprintf(stdout, " (KBs: %s)", strings.Join(c.Sources, ", "))
	case c.Type == jobs.TypeReboot:
		fmt.Fprintf(stdout, " (%s)", c.Target())
	case len(c.Sources) > 0:
		fmt.Fprintf(stdout, " (fontes: %s)", strings.Join(c.Sources, ", "))
	}
	when := fmt.Sprintf("prazo de %v", c.TTL)
	if c.UseWindow {
		when = "na janela do prédio de cada máquina"
	}
	if c.Daily != nil {
		when = "em horário fixo, " + c.Daily.String()
	}
	fmt.Fprintf(stdout, "\njobs: %s; observação: %v\nestado: %s\ndetalhe: %s\n", when, c.Observe, c.State, orDash(c.Detail))
	for _, n := range c.Notes {
		fmt.Fprintf(stdout, "liberação: %s\n", n)
	}
	if c.Located() {
		fmt.Fprintf(stdout, "etapas: %s\n", c.StagesText(true))
	} else {
		fmt.Fprintln(stdout, "campanha antiga: pelos grupos de implantação (removidos); só o histórico")
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ETAPA\tJOB\tMÁQUINA\tESTADO\tDETALHE")
	for idx := range c.StageCount() {
		ring := c.StageLabel(idx)
		list, err := st.CampaignJobs(ctx, c.ID, idx)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		mark := ""
		if idx == c.CurrentIdx && c.State != campaign.StateDone {
			mark = " (atual)"
		}
		switch {
		case idx > c.LaunchedIdx:
			fmt.Fprintf(tw, "%s%s\t-\t-\tainda não liberado\t-\n", ring, mark)
		case len(list) == 0:
			fmt.Fprintf(tw, "%s%s\t-\t-\tnenhuma máquina com o que fazer\t-\n", ring, mark)
		}
		for _, j := range list {
			fmt.Fprintf(tw, "%s%s\t%d\t%s\t%s\t%s\n", ring, mark, j.ID, short(j.MachineID), j.State, orDash(j.Detail))
		}
	}
	_ = tw.Flush()
	return exitOK
}

// floorFlags: -floor repetível ("ID=nome do andar").
type floorFlags []api.FloorRef

func (f *floorFlags) String() string { return fmt.Sprint(len(*f)) }

func (f *floorFlags) Set(v string) error {
	ref, err := parseFloorRef(v)
	if err != nil {
		return err
	}
	*f = append(*f, ref)
	return nil
}

func parseFloorRef(v string) (api.FloorRef, error) {
	a, name, ok := strings.Cut(v, "=")
	id, err := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	name = strings.TrimSpace(name)
	if !ok || err != nil || id <= 0 || name == "" || utf8.RuneCountInString(name) > 300 { // como o banco (length conta caracteres)
		return api.FloorRef{}, fmt.Errorf("andar %q: use \"ID do prédio=nome do andar\" (ex.: 12=1º andar)", v)
	}
	return api.FloorRef{BuildingID: id, Floor: name}, nil
}

// stagesText marca a etapa atual entre colchetes ("-" sem etapas).
func stagesText(c campaign.Campaign) string {
	if c.StageCount() == 0 {
		return "-"
	}
	return c.StagesText(true)
}

// goingAlone: quantas atualizações da campanha estão aprovadas com a entrega automática ligada.
func goingAlone(ctx context.Context, st campaignStore, c campaign.Campaign) (int, error) {
	patches, err := st.PatchApprovals(ctx)
	if err != nil {
		return 0, err
	}
	apps, err := st.ThirdPartyApprovals(ctx)
	return len(delivery.Ahead(c, patches, apps).Names), err
}

// approvedPending: as pendências da máquina que têm a correção aprovada.
func approvedPending(ctx context.Context,
	detail func(context.Context, string) (protocol.ComplianceDetail, bool, error),
	approvals func(context.Context) ([]store.PatchApproval, error), id string) ([]protocol.PendingItem, bool, error) {
	d, found, err := detail(ctx, id)
	if err != nil || !found {
		return nil, found, err
	}
	ap, err := approvals(ctx)
	if err != nil {
		return nil, false, err
	}
	return store.ApprovedOnly(d.Items, ap), true, nil
}
