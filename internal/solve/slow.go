package solve

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/deskapps"
	"github.com/tasantiago/patchd/internal/diag"
)

const (
	memoryFull   = 90.0 // %
	memoryHigh   = 80.0
	cpuFull      = 85.0
	cpuOne       = 50.0      // um programa só, com isto, já se sente
	cpuExplains  = 25.0      // a parte de um programa que explica o processador cheio
	heavyMemory  = 300 << 20 // menos do que isto não vale fechar
	heavyShown   = 3
	restartAfter = 7 * 24 * time.Hour
)

// background: o que o sistema faz por conta própria, para quem só vê a lentidão. A pessoa não fecha nada disto.
var background = map[string]string{
	"msmpeng": antivirus, "mssense": antivirus, "ntrtscan": antivirus, "tmlisten": antivirus, "coreserviceshell": antivirus, "tmbmsrv": antivirus, "ekrn": antivirus, "avp": antivirus, "csfalconservice": antivirus, "clamd": antivirus, "wdavdaemon": antivirus,
	"tiworker": updating, "trustedinstaller": updating, "wuauclt": updating, "mousocoreworker": updating, "msiexec": "Um programa está sendo instalado", "unattended-upgr": updating, "packagekitd": updating, "dpkg": updating, "apt-get": updating, "dnf": updating, "softwareupdated": updating,
	"searchindexer": indexing, "searchprotocolhost": indexing, "searchfilterhost": indexing, "mds_stores": indexing, "mds": indexing, "mdworker_shared": indexing, "tracker-miner-fs-3": indexing, "localsearch-3": indexing,
	"compattelrunner": "O sistema está fazendo a manutenção dele", "ngen": "O sistema está fazendo a manutenção dele", "mscorsvw": "O sistema está fazendo a manutenção dele",
	"onedrive": "O OneDrive está sincronizando os seus arquivos", "kernel_task": "O Mac está se protegendo do calor", "patchd": "A TI está cuidando deste computador", "patchd-agent": "A TI está cuidando deste computador",
	"svchost": service, "system": service, "services": service, "kworker": service, "dwm": "A tela está dando trabalho ao sistema", "windowserver": "A tela está dando trabalho ao sistema",
}

const (
	antivirus = "O antivírus está conferindo os arquivos"
	updating  = "O sistema está instalando atualizações"
	indexing  = "O sistema está organizando a busca de arquivos"
	service   = "Um serviço do sistema está trabalhando"
)

// browsers: a própria Central pode estar aberta neles, e o que pesa são as abas.
var browsers = []string{"chrome", "msedge", "firefox", "brave", "opera", "safari", "google chrome", "microsoft edge", "chromium", "chromium-browser", "firefox-bin", "firefox-esr"}

func bare(exe string) string { return strings.TrimSuffix(strings.ToLower(exe), ".exe") }

func (j *judge) slow() (fine string, try []string) {
	j.hung()
	switch {
	case j.Load == nil || len(j.Programs) == 0:
		j.add(Unknown, "Não deu para ver o que está pesando agora", "")
	default:
		fine = "Nada está pesando neste computador agora"
		cpu, mem := j.processor(), j.memory()
		if !cpu && !mem {
			j.add(OK, fmt.Sprintf("Processador (%.0f%%) e memória (%.0f%%) com folga", j.Load.CPU, j.Load.Memory), "")
		}
	}
	if j.BootAt != nil && j.OS != "linux" {
		if up := j.Now.Sub(*j.BootAt); up >= restartAfter {
			do := "Reiniciar resolve boa parte da lentidão. Salve o trabalho antes."
			if j.OS == "windows" {
				do = "Reiniciar resolve boa parte da lentidão. Salve o trabalho e escolha Reiniciar: no Windows, Desligar só faz o sistema adormecer."
			}
			j.add(Warn, "Este computador está há "+span(up)+" sem reiniciar", do).Tab = TabReboot
		}
	}
	if j.Reboot {
		j.add(Warn, "O computador espera um reinício para terminar uma atualização", "Até lá, ele pode andar mais devagar.").Tab = TabReboot
	}
	j.takeMine("disco")
	return fine, []string{
		"É um programa só? Feche e abra de novo; se continua, confira Um programa fecha sozinho ou não abre.",
		"É só a internet, ou um sistema? Confira Um site ou sistema não abre.",
		"Feche as abas e os programas que não está usando, e reinicie o computador no fim do dia.",
		"Demora para ligar, ou acontece sempre na mesma hora? Diga isso no chamado: a TI vê o que mudou.",
	}
}

// hung: o que está aberto e parou de responder.
func (j *judge) hung() {
	for _, a := range j.Open {
		if !a.Hung {
			continue
		}
		name := AppName(a.Exe)
		if !deskapps.Closable(a.Exe) {
			j.add(Bad, name+" parou de responder", "Espere um minuto. Se não voltar, saia da sessão (Ctrl+Alt+Del) e entre de novo; o que está aberto nos outros programas se perde se não foi salvo.")
			continue
		}
		c := j.add(Bad, name+" parou de responder", "Espere um minuto: pode estar terminando algo pesado. Se não voltar, feche; o que não foi salvo nele se perde.")
		c.Act, c.Note = ActKill+":"+a.Exe, a.Exe
	}
}

// processor diz quem está com o processador. falso: não está cheio.
func (j *judge) processor() bool {
	top := slices.MaxFunc(j.Programs, func(a, b diag.Program) int { return cmp.Compare(a.CPU, b.CPU) })
	if j.Load.CPU < cpuFull && top.CPU < cpuOne {
		return false
	}
	if top.CPU < cpuExplains {
		j.add(Warn, fmt.Sprintf("O processador está no limite (%.0f%%), com muita coisa ao mesmo tempo", j.Load.CPU), "Feche os programas que não está usando.")
		return true
	}
	share := fmt.Sprintf("%.0f%% do processador", top.CPU)
	what := background[bare(top.Name)]
	if what == "" && !top.Mine {
		what = "Um serviço do sistema (" + AppName(top.Name) + ") está trabalhando"
	}
	if what != "" {
		j.add(Warn, what+", e usa "+share, "Costuma passar em alguns minutos. Se é notebook, deixe na tomada. Se acontece todo dia, abra um chamado.")
		return true
	}
	c := j.add(Bad, AppName(top.Name)+" está usando "+share, "Se está terminando algo que você pediu, espere. Se não, feche e abra de novo.")
	c.Act = j.closing(top.Name)
	return true
}

// memory diz quem está com a memória. falso: há folga.
func (j *judge) memory() bool {
	if j.Load.Memory < memoryHigh {
		return false
	}
	state, title := Warn, fmt.Sprintf("A memória está quase cheia (%.0f%%)", j.Load.Memory)
	if j.Load.Memory >= memoryFull {
		state, title = Bad, fmt.Sprintf("A memória está cheia (%.0f%%), e o computador passa a usar o disco no lugar dela", j.Load.Memory)
	}
	var names, notes []string
	act, tabs := "", false
	for _, p := range j.Programs { // o maior na frente
		if p.Memory < heavyMemory || len(names) == heavyShown {
			break
		}
		if !p.Mine || background[bare(p.Name)] != "" || j.OS == "windows" && !j.isOpen(p.Name) {
			continue
		}
		names = append(names, fmt.Sprintf("%s (%s)", AppName(p.Name), gigabytes(p.Memory)))
		notes = append(notes, AppName(p.Name)+" "+gigabytes(p.Memory))
		tabs = tabs || slices.Contains(browsers, bare(p.Name))
		act = cmp.Or(act, j.closing(p.Name))
	}
	do := "Feche os programas que não está usando."
	if tabs {
		do = "Feche as abas do navegador e os programas que não está usando."
	}
	if len(names) > 0 {
		do = "Quem mais usa: " + strings.Join(names, ", ") + ". " + do
	}
	c := j.add(state, title, do)
	c.Act, c.Note = act, strings.Join(notes, ", ")
	return true
}

func (j *judge) isOpen(exe string) bool {
	return slices.ContainsFunc(j.Open, func(a deskapps.App) bool { return strings.EqualFold(a.Exe, exe) })
}

// closing: o botão de fechar; vazio: o programa não é da pessoa, ou é o navegador, que pode ser esta tela.
func (j *judge) closing(exe string) string {
	if !j.isOpen(exe) || !deskapps.Closable(exe) || slices.Contains(browsers, bare(exe)) {
		return ""
	}
	return ActClose + ":" + exe
}

func gigabytes(n uint64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%.0f MB", math.Round(float64(n)/(1<<20)/10)*10)
	}
	return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(1<<30)), ".", ",", 1)
}
