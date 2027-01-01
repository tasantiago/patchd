package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/notify"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/repocache"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// Parâmetros pela tela (Aula 19.2). A lista do que a tela muda fica aqui, com a mesma
// conferência da partida. A tela vence; o .env é o valor inicial e o "restaurar o padrão".
// Fica sempre no ambiente: banco, portas, TLS, chaves e segredos, pastas, a URL pública e os
// endereços do AD e do RHBK.

// settingsRefresh: a cada quanto o servidor relê a tabela (outro servidor no mesmo banco).
const settingsRefresh = 30 * time.Second

// checkinChoices: as opções do intervalo de check-in dos agentes, em minutos ("0": o de cada
// agente, -checkin-interval, 1 h por padrão).
var checkinChoices = []settings.Option{
	{Value: "0", Label: "o de cada agente (-checkin-interval; 1 hora por padrão)"},
	{Value: "5", Label: "a cada 5 minutos"}, {Value: "10", Label: "a cada 10 minutos"}, {Value: "15", Label: "a cada 15 minutos"},
	{Value: "30", Label: "a cada 30 minutos"}, {Value: "60", Label: "de hora em hora"}, {Value: "120", Label: "a cada 2 horas"},
	{Value: "240", Label: "a cada 4 horas"},
}

// catalogChoices: as opções do intervalo do catálogo na tela.
var catalogChoices = []settings.Option{
	{Value: "0", Label: "desligada (só patchd-server catalog sync)"},
	{Value: "1h", Label: "de hora em hora"}, {Value: "2h", Label: "a cada 2 horas"}, {Value: "3h", Label: "a cada 3 horas"},
	{Value: "6h", Label: "a cada 6 horas"}, {Value: "12h", Label: "a cada 12 horas"}, {Value: "24h", Label: "uma vez por dia"},
}

var siemChoices = []settings.Option{{Value: siem.CEF, Label: "CEF"}, {Value: siem.JSON, Label: "JSON (Elastic Common Schema)"}}

func showDays(v string) string {
	if v == "0" {
		return "0 (guardar sempre)"
	}
	return v + " dias"
}

// settingDefs monta a lista. look é o ambiente (o diretório do cache decide se a URL dele
// pode ser mudada).
func settingDefs(look config.Lookup) []settings.Def {
	days := func(key string, min int, zeroOK bool) func(string) (string, error) {
		return func(v string) (string, error) {
			n, err := parseDays(key, v, min, zeroOK)
			if err != nil {
				return "", errors.New(strings.TrimPrefix(err.Error(), key+": "))
			}
			return strconv.Itoa(n), nil
		}
	}
	return []settings.Def{
		{Key: "PATCHD_PANEL_TITLE", Group: "Aparência", Label: "Nome do painel", Default: "patchd",
			Help: "No topo do painel, na tela de login e na Central de software. De 1 a 40 caracteres.", Effect: "na hora",
			Check: func(v string) (string, error) {
				t, ok := panelTitle(v)
				if !ok {
					return "", fmt.Errorf("use de 1 a 40 caracteres (recebido %d)", len([]rune(t)))
				}
				return t, nil
			}},
		{Key: api.DarkKey, Group: "Aparência", Label: "Modo escuro", Kind: settings.Select, Options: darkChoices, Default: "0",
			Help:   "Ligado: o painel e a Central ficam escuros para quem usa o Windows, o Mac ou o Linux no modo escuro; para os outros, nada muda. Cada pessoa escolhe no próprio sistema. docs/interface-painel.md.",
			Effect: "no painel, na próxima página; na Central, na próxima vez que abrir (agentes desta versão em diante)", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (sempre claro) ou 1 (segue o sistema de cada pessoa)")
				}
				return v, nil
			}, Show: showChoice(darkChoices)},
		// Aula 20.10: o nome da Central de software, que o agente grava na cópia dela (o título
		// dos avisos do Windows vem da descrição do executável).
		{Key: "PATCHD_APP_NAME", Group: "Aparência", Label: "Nome da Central de software", Default: protocol.DefaultAppName,
			Help:   "No título dos avisos do Windows, no ícone perto do relógio, no topo da Central e no atalho dela na área de trabalho. De 1 a 40 caracteres que valham num nome de arquivo do Windows.",
			Effect: "nas máquinas, na próxima vez que a Central consultar o agente (o título dos avisos, depois do próximo logon do usuário)",
			Check: func(v string) (string, error) {
				t, _ := panelTitle(v)
				if err := protocol.CheckAppName(t); err != nil {
					return "", err
				}
				// O nome também é o do atalho da Central na área de trabalho (Windows): um nome
				// que não vale como nome de arquivo deixava o atalho com o nome padrão, sem aviso.
				if !protocol.ValidDesktopName(t) {
					return "", errors.New(`o nome também vira o atalho da Central na área de trabalho: sem < > : " / \ | ? * e sem ponto no fim`)
				}
				return t, nil
			}},
		{Key: api.PlaceAcronymsKey, Group: "Aparência", Label: "Siglas nos nomes de lugar", Kind: settings.Text,
			Help:   "Os nomes de prédio e sala do patrimônio aparecem formatados (\"FÓRUM CENTRAL\" vira \"Fórum Central\"). As siglas desta lista ficam em maiúsculas, além dos algarismos romanos e de TI. Separe por vírgula, ex.: STIC, NUPEMEC. Letras e números, até 12 cada, no máximo 100.",
			Effect: "na hora (nos rankings do Shield, na próxima avaliação)", Check: func(v string) (string, error) {
				list, err := texto.ParsePlaceAcronyms(v)
				if err != nil {
					return "", err
				}
				return strings.Join(list, ", "), nil
			}},
		{Key: "PATCHD_TIMEZONE", Group: "Aparência", Label: "Fuso horário",
			Help:   "Fuso IANA sugerido nas janelas de manutenção e usado nas datas da lista de Equipamentos, ex.: America/Porto_Velho. Vazio: UTC.",
			Effect: "na hora", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v == "" {
					return "", nil
				}
				if _, err := time.LoadLocation(v); err != nil || !strings.Contains(v, "/") && v != "UTC" {
					return "", fmt.Errorf("fuso desconhecido %q (use o nome IANA, ex.: America/Porto_Velho)", v)
				}
				return v, nil
			}},
		{Key: "PATCHD_RETENTION_HISTORY_DAYS", Group: "Retenção", Label: "Inventários e buscas", Kind: settings.Number, Unit: "dias",
			Default: strconv.Itoa(defaultHistoryDays), Help: "Os anteriores ao atual de cada máquina (o atual fica sempre). De 30 a 3650.",
			Effect: "na próxima passada da retenção (em até 1 hora)", Check: days("PATCHD_RETENTION_HISTORY_DAYS", 30, false), Show: showDays},
		{Key: "PATCHD_RETENTION_JOBS_DAYS", Group: "Retenção", Label: "Jobs, campanhas e pedidos de ajuda encerrados", Kind: settings.Number, Unit: "dias",
			Default: strconv.Itoa(defaultJobsDays), Help: "0 guarda sempre; senão, de 90 a 3650.",
			Effect: "na próxima passada da retenção (em até 1 hora)", Check: days("PATCHD_RETENTION_JOBS_DAYS", 90, true), Show: showDays},
		{Key: "PATCHD_RETENTION_AUDIT_DAYS", Group: "Retenção", Label: "Trilha de auditoria", Kind: settings.Number, Unit: "dias",
			Default: strconv.Itoa(defaultAuditDays), Help: "0 guarda sempre; senão, de 365 a 3650. Encurtar apaga eventos antigos de vez.",
			Effect: "na próxima passada da retenção (em até 1 hora)", Check: days("PATCHD_RETENTION_AUDIT_DAYS", 365, true), Show: showDays},
		// docs/monitoramento.md: os limites dos alertas de desempenho, para a frota toda.
		{Key: "PATCHD_MONITOR_CPU_PCT", Group: "Monitoramento", Label: "CPU acima de", Kind: settings.Number, Unit: "%",
			Default: "90", Help: "Abre o alerta quando a CPU passa disso pelos minutos seguidos abaixo. De 10 a 100.",
			Effect: "no próximo check-in de cada máquina", Check: pctCheck(10, 100)},
		{Key: "PATCHD_MONITOR_MEM_PCT", Group: "Monitoramento", Label: "Memória acima de", Kind: settings.Number, Unit: "%",
			Default: "90", Help: "Abre o alerta quando a memória em uso passa disso pelos minutos seguidos. De 10 a 100.",
			Effect: "no próximo check-in de cada máquina", Check: pctCheck(10, 100)},
		{Key: "PATCHD_MONITOR_DISK_FREE_PCT", Group: "Monitoramento", Label: "Disco livre abaixo de", Kind: settings.Number, Unit: "%",
			Default: "10", Help: "Abre o alerta quando um volume fica com menos que isso livre pelos minutos seguidos. De 1 a 50.",
			Effect: "no próximo check-in de cada máquina", Check: pctCheck(1, 50)},
		{Key: "PATCHD_MONITOR_MINUTES", Group: "Monitoramento", Label: "Minutos seguidos", Kind: settings.Number, Unit: "min",
			Default: "10", Help: fmt.Sprintf("Quantas medidas seguidas além do limite abrem o alerta (e dentro do limite o fecham). De %d a %d.",
				protocol.MinPolicyMins, protocol.MaxPolicyMins),
			Effect: "no próximo check-in de cada máquina", Check: func(v string) (string, error) {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil || n < protocol.MinPolicyMins || n > protocol.MaxPolicyMins {
					return "", fmt.Errorf("use um número de %d a %d", protocol.MinPolicyMins, protocol.MaxPolicyMins)
				}
				return strconv.Itoa(n), nil
			}},
		{Key: "PATCHD_CHECKIN_MINUTES", Group: "Agentes", Label: "Intervalo de check-in", Kind: settings.Select, Options: checkinChoices,
			Default: "0", Help: "De quanto em quanto tempo cada agente fala com o servidor: é quanto um job (ligar, reiniciar, atualizar) pode esperar. Mais curto, mais carga no servidor (veja Configuração › Saúde). A busca de atualizações continua diária.",
			Effect: "a partir do próximo check-in de cada máquina (a espera em curso termina no intervalo antigo)", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				for _, o := range checkinChoices {
					if o.Value == v {
						return v, nil
					}
				}
				return "", errors.New("escolha uma das opções da lista")
			},
			Show: func(v string) string {
				for _, o := range checkinChoices {
					if o.Value == v {
						return o.Label
					}
				}
				return v
			}},
		{Key: api.ChannelKey, Group: "Agentes", Label: "Canal em tempo real", Kind: settings.Select, Options: channelChoices,
			Default: "1", Help: "Ligado: cada agente novo mantém uma espera aberta com o servidor, na mesma porta do check-in (só de saída, nada de porta nova), e o servidor o chama assim que há um job: os jobs e as perguntas ao parque saem em segundos, não no próximo check-in. Desligado: só o check-in.",
			Effect: "na hora para as esperas novas; os agentes param ou voltam a esperar no próximo check-in", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 1 (ligado) ou 0 (desligado)")
				}
				return v, nil
			}, Show: showChoice(channelChoices)},
		{Key: api.RecoveryKey, Group: "Agentes", Label: "Recuperação automática do agente", Kind: settings.Select, Options: recoveryChoices,
			Default: "1", Help: "Ligada: um segundo componente em cada computador (o serviço \"patchd recovery\" no Windows, um temporizador no Linux e no Mac) confere se o agente está funcionando e o põe de volta quando alguém o para, desativa ou apaga, ou quando uma versão nova não fica de pé. Desligada: ele sai dos computadores no próximo contato de cada um, e o agente que parar fica parado. Só agentes desta versão em diante. docs/recuperacao.md.",
			Effect: "no próximo contato de cada computador", Check: func(v string) (string, error) {
				if v = strings.TrimSpace(v); v != "0" && v != "1" {
					return "", errors.New("use 1 (ligada) ou 0 (desligada)")
				}
				return v, nil
			}, Show: showChoice(recoveryChoices)},
		{Key: api.RelayKey, Group: "Agentes", Label: "Relé para fora da rede",
			Help:   "host:porta do relé na nuvem (docs/rele.md), ex.: 203.0.113.10:8443. O agente que não alcança este servidor direto (notebook fora da rede) passa a falar pelo relé, e volta sozinho quando alcança de novo; o TLS continua conferindo o nome deste servidor. Vazio: sem relé.",
			Effect: "no próximo check-in de cada máquina (ela aprende o relé enquanto ainda está dentro da rede)", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v == "" {
					return "", nil
				}
				if err := protocol.CheckRelayAddr(v); err != nil {
					return "", err
				}
				return v, nil
			}, Show: func(v string) string {
				if v == "" {
					return "(vazio: sem relé)"
				}
				return v
			}},
		{Key: api.DeliveryKey, Group: "Atualizações", Label: "Entregar o que foi aprovado: estações", Kind: settings.Select, Options: deliveryChoices,
			Default: delivery.ModeContact, Help: "O que é aprovado em Patch (o sistema e os programas) vai sozinho para cada computador que precisa, sem ninguém pedir em cada um. No próximo contato: assim que o computador falar com o servidor (veja Intervalo de check-in). Na janela: na próxima manutenção do prédio dele. Nada reinicia por causa disso, a não ser o Mac na janela, se ninguém estiver usando. Ao aprovar, dá para desmarcar \"Entregar já\" e levar por campanha, com piloto. As aprovações de antes desta versão só vão se alguém ligar a entrega delas em Patch. docs/entrega-automatica.md.",
			Effect: "no próximo contato de cada computador", Check: deliveryMode, Show: showChoice(deliveryChoices)},
		{Key: api.DeliveryServersKey, Group: "Atualizações", Label: "Entregar o que foi aprovado: servidores", Kind: settings.Select, Options: deliveryChoices,
			Default: delivery.ModeWindow, Help: "O mesmo, para os servidores: o Windows Server e o Linux sem área de trabalho. Atualizar um servidor reinicia serviços na hora, então o padrão é a janela de manutenção do prédio; sem janela ativa, a atualização deles espera alguém pedir.",
			Effect: "no próximo contato de cada servidor", Check: deliveryMode, Show: showChoice(deliveryChoices)},
		{Key: api.MicrosoftFallbackKey, Group: "Agentes", Label: "Fonte reserva do Windows", Kind: settings.Select, Options: microsoftChoices,
			Default: "0", Help: "Ligada: quando a fonte da política (WSUS) falha, o agente busca também direto no Microsoft Update, e a campanha com a opção marcada instala de lá o que a política não oferece. Só sai o que foi aprovado no patchd; muda só de onde o arquivo vem. Máquinas com a GPO que bloqueia a internet do Windows Update ficam de fora.",
			Effect: "a partir do próximo check-in de cada máquina (a busca seguinte já usa a reserva)", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligada) ou 1 (ligada)")
				}
				return v, nil
			}, Show: showChoice(microsoftChoices)},
		{Key: api.RegularizeKey, Group: "Agentes", Label: "Regularizar instalações de terceiros", Kind: settings.Select, Options: regularizeChoices,
			Default: "0", Help: "Ligada: quando um programa de terceiros está instalado de um jeito que o instalador aprovado não atualiza (pelo exe, e o aprovado é MSI; ou por um bundle), a atualização troca a instalação: o agente baixa e confere o aprovado, remove a instalação antiga em silêncio e instala. Vale para todos os programas com regra de instalação, na Central de software, nas campanhas, na página da máquina e na padronização (que age sozinha: ligue depois do piloto), e só quando o aprovado é mais novo que o instalado (nunca rebaixa). Precisa de agentes desta versão em diante. Comece por uma campanha com prédio piloto.",
			Effect: "na hora: a próxima loja, campanha, padronização ou job já regulariza", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligada) ou 1 (ligada)")
				}
				return v, nil
			}, Show: showChoice(regularizeChoices)},
		{Key: api.WinCacheKey, Group: "Agentes", Label: "Cache do Windows Update no servidor", Kind: settings.Select, Options: winCacheChoices,
			Default: api.WinCacheOff, Help: "Ligado: as atualizações do Windows aprovadas no patchd vêm do servidor, não do WSUS nem de cada máquina direto da Microsoft. O servidor baixa cada pacote da Microsoft uma vez e o entrega às máquinas da rede interna; o agente procura a atualização pelo catálogo offline que o servidor já distribui. Precisa de PATCHD_CONTENT_DIR (os pacotes ficam lá) e de agentes desta versão em diante; os outros seguem como antes.",
			Effect: "na hora: o próximo job do Windows (painel ou campanha) já sai pelo cache", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != api.WinCacheOff && v != api.WinCacheAll {
					return "", errors.New("use 0 (desligado) ou todos")
				}
				return v, nil
			}, Show: showChoice(winCacheChoices)},
		{Key: api.SelfServiceWindowsKey, Group: "Agentes", Label: "Atualizações do sistema na Central de software", Kind: settings.Select,
			Options: selfServiceWindowsChoices, Default: "ligado",
			Help:   "Ligado: na Central, em Atualizações, o usuário instala na hora as atualizações do Windows, ou os pacotes do Linux, que a TI já aprovou em Patch e que a busca do computador dele mostra pendentes (o mesmo job do botão da aba Pendências da máquina). O computador não reinicia sozinho; servidores ficam de fora.",
			Effect: "na próxima vez que a Central consultar o agente", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "ligado" && v != "desligado" {
					return "", errors.New("use ligado ou desligado")
				}
				return v, nil
			}, Show: showChoice(selfServiceWindowsChoices)},
		{Key: api.MacDaysKey, Group: "Agentes", Label: "Atualização do macOS: prazo para a pessoa escolher a hora", Kind: settings.Select,
			Options: macDaysChoices, Default: "7",
			Help:   "O agente baixa a versão nova do macOS; quem usa o Mac escolhe quando instalar, porque o Mac reinicia e, no Apple Silicon, a Apple exige a senha de uma conta dele. A Central lembra a pessoa, mais vezes perto do fim. Depois do prazo nada é forçado: o Mac aparece como atrasado, para o suporte procurar a pessoa. Vale para as campanhas e já vem escolhido no botão da página do Mac.",
			Effect: "na próxima encomenda", Check: func(v string) (string, error) {
				n, err := api.MacDays(v)
				return strconv.Itoa(n), err
			}, Show: showChoice(macDaysChoices)},
		{Key: api.WinCacheFetchKey, Group: "Agentes", Label: "Horário para baixar da Microsoft (cache do Windows Update)", Kind: settings.Text,
			Default: "", Help: "Vazio: o servidor baixa cada pacote da Microsoft na hora em que a primeira máquina pede. Com um horário (HH:MM-HH:MM, no fuso do painel; pode passar da meia-noite, como 22:00-06:00), o servidor só baixa da Microsoft dentro dele: o pacote pedido fora do horário fica na fila, o job da máquina fica adiado e a campanha tenta de novo depois que o horário abrir. A entrega às máquinas do que já está no cache não muda: vale a qualquer hora. O download em curso quando o horário fecha vai até o fim.",
			Effect: "na hora: o próximo pacote que faltar já segue o horário; esvaziar o campo baixa a fila em até 1 minuto", Check: func(v string) (string, error) {
				w, err := api.ParseFetchHours(v, time.UTC)
				if err != nil {
					return "", err
				}
				return api.FetchHoursText(w), nil
			}, Show: func(v string) string {
				if v == "" {
					return "a qualquer hora"
				}
				return v
			}},
		{Key: api.DownloadMaxKey, Group: "Agentes", Label: "Downloads ao mesmo tempo", Kind: settings.Number, Unit: "downloads",
			Default: strconv.Itoa(api.DefaultDownloadMax), Help: "Quantos arquivos o servidor entrega às máquinas ao mesmo tempo: atualizações do cache do Windows, versões do agente, instaladores de terceiros e o catálogo offline. A máquina que passaria do número recebe \"ocupado\" antes de baixar qualquer coisa e tenta de novo depois: o job fica adiado, não falha. Protege o painel e o banco quando muitas máquinas baixam arquivos grandes de uma vez. Os pedidos do autoatendimento passam sempre (o usuário está esperando) e não ocupam vaga. Com 2 núcleos e o banco na mesma máquina, comece em 40; suba se a rede e o disco aguentam. 0: sem limite. De 5 a 1000.",
			Effect: "na hora: vale para os próximos downloads (os em andamento vão até o fim)", Check: func(v string) (string, error) {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil || (n != 0 && (n < 5 || n > 1000)) {
					return "", errors.New("use 0 (sem limite) ou de 5 a 1000")
				}
				return strconv.Itoa(n), nil
			}, Show: func(v string) string {
				if v == "0" {
					return "sem limite"
				}
				return v + " ao mesmo tempo"
			}},
		{Key: api.WinCacheDaysKey, Group: "Agentes", Label: "Limpeza do cache do Windows Update", Kind: settings.Number, Unit: "dias",
			Default: strconv.Itoa(defaultWinCacheDays), Help: "O pacote que nenhuma máquina pediu nesse prazo sai do disco do servidor. De 7 a 365.",
			Effect: "na próxima limpeza (de hora em hora)", Check: func(v string) (string, error) {
				n, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil || n < 7 || n > 365 {
					return "", errors.New("de 7 a 365 dias")
				}
				return strconv.Itoa(n), nil
			}, Show: func(v string) string { return v + " dias" }},
		{Key: api.TerminalKey, Group: "Agentes", Label: "Terminal do administrador", Kind: settings.Select, Options: terminalChoices,
			Default: "0", Help: "Ligado: o admin ganha a aba Terminal na página de cada máquina, para rodar um comando por vez com a conta do agente (SYSTEM ou root). Cada sessão pede o motivo, e tudo fica registrado por 365 dias: quem, quando, o texto do comando, o código de saída e a saída. Só agentes desta versão em diante, e não os instalados com -no-terminal.",
			Effect: "na hora: a aba aparece (ou some) para os administradores", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligado) ou 1 (ligado)")
				}
				return v, nil
			}, Show: showChoice(terminalChoices)},
		{Key: api.NeighborsKey, Group: "Agentes", Label: "Vizinhos na rede", Kind: settings.Select, Options: neighborsChoices,
			Default: "0", Help: "Ligado: cada agente manda as máquinas que vê em volta, na mesma rede (a tabela ARP dele, sondada nas portas 445, 3389, 5986 e 22, sem varrer a rede), e Parque › Descoberta de rede mostra as que ainda não têm o agente, com os comandos de instalação. Inclui as redes que o servidor não alcança. A varredura da rede de uma máquina é por pedido do admin, e fica na auditoria. Só agentes desta versão em diante. docs/vizinhos.md.",
			Effect: "no próximo check-in de cada máquina (a primeira lista vem em seguida)", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligado) ou 1 (ligado)")
				}
				return v, nil
			}, Show: showChoice(neighborsChoices)},
		{Key: api.NeighborWatchKey, Group: "Agentes", Label: "Vigia da rede: quem está ligado", Kind: settings.Select, Options: watchChoices,
			Default: "5", Help: "Com Vizinhos na rede ligado, dois agentes de cada rede pingam os endereços em volta deles, um por vez. O TTL da resposta diz se é o Windows (128), o Linux ou o Mac (64), ou só a placa de rede de um computador desligado (255). Um computador ligado e sem o agente avisa no canal do Telegram na hora, para instalar antes que desliguem. A equipe de rede vai ver esses pings: avise-a antes. Só agentes desta versão em diante. docs/vizinhos.md.",
			Effect: "no próximo check-in dos agentes escolhidos", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(watchChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0 (desligado), 5, 10, 15 ou 30 minutos")
				}
				return v, nil
			}, Show: showChoice(watchChoices)},
		{Key: api.ScreenKey, Group: "Acesso remoto", Label: "Tela remota do patchd", Kind: settings.Select, Options: screenChoices,
			Default: "0", Help: "Ligada: o admin ganha, na página de cada computador com Windows ou Linux, o cartão Tela remota, para ver (ou ver e controlar) a tela pelo próprio painel, sem instalar nada. Sempre com o aceite de quem está na máquina (a pergunta mostra quem pede e o motivo; sem ninguém logado, não abre), com motivo obrigatório, até 60 minutos e tudo na auditoria (o texto digitado, não). Só agentes desta versão em diante, e não os instalados com -no-tela. docs/tela-remota.md.",
			Effect: "na hora: o cartão aparece (ou some) para os administradores; uma sessão aberta continua até o fim", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligada) ou 1 (ligada)")
				}
				return v, nil
			}, Show: showChoice(screenChoices)},
		{Key: "PATCHD_CATALOG_INTERVAL", Group: "Catálogo", Label: "Sincronização automática", Kind: settings.Select, Options: catalogChoices,
			Default: "6h", Help: "De quanto em quanto tempo o servidor busca as fontes do catálogo (Microsoft, Ubuntu, Fedora, Apple, KEV, terceiros).",
			Effect: "na hora: a próxima sincronização é recalculada", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if _, err := parseCatalogInterval(v); err != nil {
					return "", errors.New("use 0 (desligada) ou uma duração entre 15m e 168h, ex.: 6h")
				}
				return v, nil
			},
			Show: func(v string) string {
				for _, o := range catalogChoices {
					if o.Value == v {
						return o.Label
					}
				}
				return v
			}},
		// Aula 19.3: as notificações por e-mail. A senha continua em arquivo; o conjunto é
		// conferido (notifyCheck) antes de gravar.
		{Key: "PATCHD_SMTP_ADDR", Group: "Notificações", Label: "Servidor SMTP",
			Help:   "host:porta do SMTP da instituição, ex.: smtp.exemplo:587. Vazio: notificações desligadas.",
			Effect: notifyEffect, Check: checkSMTPAddr, Show: func(v string) string {
				if v == "" {
					return "(vazio: desligadas)"
				}
				return v
			}},
		{Key: "PATCHD_SMTP_TLS", Group: "Notificações", Label: "Segurança da conexão", Kind: settings.Select, Default: notify.TLSStart,
			Options: smtpTLSChoices, Help: "STARTTLS (porta 587) é o padrão e é exigido; TLS direto para a porta 465; sem TLS só para relay interno, e sem usuário.",
			Effect: notifyEffect, Check: func(v string) (string, error) {
				v = strings.ToLower(strings.TrimSpace(v))
				if v != notify.TLSStart && v != notify.TLSWrap && v != notify.TLSNone {
					return "", errors.New("use starttls, tls ou none")
				}
				return v, nil
			}, Show: showChoice(smtpTLSChoices)},
		{Key: "PATCHD_SMTP_USER", Group: "Notificações", Label: "Usuário do SMTP",
			Help:   "Se o SMTP exigir login. A senha não vem para a tela: fica no arquivo PATCHD_SMTP_PASSWORD_FILE (o segredo smtp_password do compose).",
			Effect: notifyEffect, Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if len(v) > 200 || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' }) {
					return "", errors.New("usuário inválido (sem espaços, até 200 caracteres)")
				}
				return v, nil
			}},
		{Key: "PATCHD_SMTP_FROM", Group: "Notificações", Label: "Remetente",
			Help: "Quem aparece como remetente, ex.: patchd <patchd@exemplo>.", Effect: notifyEffect,
			Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v == "" {
					return "", nil
				}
				if _, err := mail.ParseAddress(v); err != nil {
					return "", errors.New("endereço inválido; use nome <endereço> ou só o endereço")
				}
				return v, nil
			}},
		{Key: "PATCHD_NOTIFY_TO", Group: "Notificações", Label: "Destinatários",
			Help: "A lista da equipe, separada por vírgula (de preferência uma lista de distribuição).", Effect: notifyEffect,
			Check: func(v string) (string, error) {
				var out []string
				for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' }) {
					if t = strings.TrimSpace(t); t == "" {
						continue
					}
					if _, err := mail.ParseAddress(t); err != nil {
						return "", fmt.Errorf("%q não é um endereço válido", t)
					}
					out = append(out, t)
				}
				if len(out) > 50 {
					return "", errors.New("no máximo 50 destinatários: use uma lista de distribuição")
				}
				return strings.Join(out, ", "), nil
			}},
		{Key: "PATCHD_NOTIFY_EVENTS", Group: "Notificações", Label: "Avisos", Kind: settings.Multi, Options: notifyKindChoices,
			Default: strings.Join(alerts.DefaultKinds, ","), Help: "O que gera e-mail automático (a cada 5 minutos, sem repetir o mesmo aviso). \"Ações sensíveis\" avisa, pela auditoria, a Tela remota pedida, a senha da BIOS revelada, o terminal aberto, usuários, tokens e chaves criados, parâmetros alterados e a trilha quebrada (fora do padrão: marque para receber).",
			Effect: notifyEffect, Check: func(v string) (string, error) {
				if strings.TrimSpace(v) == "" {
					return "", errors.New("marque ao menos um aviso (para desligar tudo, apague o servidor SMTP)")
				}
				k, err := alerts.ParseKinds(v)
				if err != nil {
					return "", errors.New(strings.TrimPrefix(err.Error(), "PATCHD_NOTIFY_EVENTS: "))
				}
				return strings.Join(k, ","), nil
			}, Show: func(v string) string {
				var l []string
				for _, k := range strings.Split(v, ",") {
					l = append(l, showChoice(notifyKindChoices)(k))
				}
				return strings.Join(l, ", ")
			}},
		// Aula 19.4: os grupos de acesso. O grupo admin do .env (PATCHD_LDAP_ADMIN_GROUP,
		// PATCHD_OIDC_ADMIN_ROLE) é o garantido: não aparece como campo e é sempre admin.
		// O Telegram (docs/telegram.md): o canal dos avisos e quais vão para ele. O token do robô
		// não vem para a tela: fica no PATCHD_TELEGRAM_TOKEN_FILE (ou no .env).
		// A segurança dos dispositivos (docs/seguranca-dispositivos.md).
		{Key: api.MyComputerKey, Group: "Atendimento", Label: "Meu computador, na Central", Kind: settings.Select, Options: myComputerChoices,
			Default: api.MyComputerDefault, Help: "A Central ganha a aba Meu computador, que diz à pessoa, sem termos técnicos, o que está para atrapalhar o trabalho dela: a senha que vence, o certificado digital, o disco quase cheio, o relógio errado, a bateria gasta. Com os avisos, o ícone perto do relógio também avisa do que precisa de ação, no máximo uma vez por dia em cada assunto, e só nos dias que importam. O agente lê e mostra só à própria pessoa: nada vem para o servidor. Só agentes desta versão em diante. docs/meu-computador.md.",
			Effect: "na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(myComputerChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0 (desligado), ligado ou avisos")
				}
				return v, nil
			}, Show: showChoice(myComputerChoices)},
		{Key: api.QuietKey, Group: "Atendimento", Label: "Não atrapalhar reunião nem apresentação", Kind: settings.Select, Options: quietChoices,
			Default: "0", Help: "Ligado: a instalação, a atualização do Windows e o reinício de uma campanha não começam enquanto a pessoa está numa reunião (microfone ou câmera em uso) ou com uma apresentação em tela cheia. O job volta adiado e vai de novo quando ela termina. A espera tem limite de 4 horas: nenhum computador fica para trás por causa disso. O servidor sabe só que o computador estava em reunião ou apresentação, nunca o programa. O que a própria pessoa pede na Central, e o que é pedido para uma máquina só, não espera. Só o Windows, com agentes desta versão em diante. docs/nao-atrapalhar.md.",
			Effect: "nos próximos jobs de campanha", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligado) ou 1 (ligado)")
				}
				return v, nil
			}, Show: showChoice(quietChoices)},
		{Key: api.HelpKey, Group: "Atendimento", Label: "Pedir ajuda pela Central", Kind: settings.Select, Options: helpChoices,
			Default: api.HelpOff, Help: "Ligado: a Central ganha a aba Ajuda; quem usa o computador diz o que está acontecendo, e o pedido chega em Pedidos de ajuda (e no canal do Telegram) com a máquina, a pessoa e o lugar. Com o diagnóstico automático, o agente já lê o estado do computador na hora (só leitura). Ligue quando houver quem atenda. Só agentes desta versão em diante. docs/pedir-ajuda.md.",
			Effect: "na hora: a aba aparece (ou some) na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(helpChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0 (desligado), 1 (ligado) ou sem-diagnostico")
				}
				return v, nil
			}, Show: showChoice(helpChoices)},
		{Key: api.ITSMNameKey, Group: "Atendimento", Label: "Sistema de chamados da instituição: nome", Kind: settings.Text,
			Help:   "Como as pessoas o conhecem (até 40 letras). Aparece no botão da Central. Vazio: \"sistema de chamados\".",
			Effect: "na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				v = strings.Join(strings.Fields(v), " ")
				return v, protocol.CheckSuggestionText(v, 0, api.MaxITSMName, false)
			}},
		{Key: api.ITSMURLKey, Group: "Atendimento", Label: "Sistema de chamados da instituição: endereço", Kind: settings.Text,
			Help:   "Com o Pedir ajuda desligado e este endereço preenchido, a Central ganha \"Abrir chamado\": um botão que abre o sistema de vocês, com os dados do computador para copiar. O patchd não recebe nem guarda o chamado. Se o formulário aceitar campos no endereço, use {computador}, {patrimonio}, {usuario} e {resumo} (o que a Central já conferiu, para a descrição): https://chamados.exemplo.local/novo?equipamento={computador}&descricao={resumo}. Vazio: a Central não mostra nada. docs/itsm.md.",
			Effect: "na próxima vez que a Central abrir", Check: api.ParseITSMURL},
		{Key: api.SupportPhoneKey, Group: "Atendimento", Label: "Telefone do atendimento", Kind: settings.Text,
			Help:   "O número ou o ramal, com o horário se quiser: ramal 1234, das 8h às 18h (até 80 letras). A Central só o mostra quando o jeito é ligar: o computador está sem rede, e o sistema de chamados pode não abrir, ou não há sistema de chamados configurado. Com ele ao alcance, nada muda. Vazio: a Central diz só para falar com a equipe de TI. docs/itsm.md.",
			Effect: "na próxima vez que a Central abrir", Check: api.ParseSupportPhone},
		{Key: api.HelpFixesKey, Group: "Atendimento", Label: "Correções que a pessoa pode pedir", Kind: settings.Multi, Options: selfFixChoices(),
			Help:   "A aba Resolver um problema, da Central, confere o computador e, quando a causa é uma destas, oferece o botão Resolver agora: o agente faz na hora e confere de novo. Vale com o Pedir ajuda ligado ou desligado. São as do catálogo do atendimento que não mexem na segurança. Até 4 por hora em cada computador. Destravar a impressão apaga o que estava na fila, de quem quer que seja. Nenhuma marcada: a Central só diz o que achou. docs/resolver.md.",
			Effect: "na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				l, err := helpdesk.ParseSelfFixes(v)
				ids := make([]string, len(l))
				for i, f := range l {
					ids[i] = f.ID
				}
				return strings.Join(ids, ","), err
			}, Show: func(v string) string {
				l, _ := helpdesk.ParseSelfFixes(v)
				names := make([]string, len(l))
				for i, f := range l {
					q, _ := jobs.QuickFixByID(f.ID)
					names[i] = q.Label
				}
				return strings.Join(names, ", ")
			}},
		{Key: api.HelpPhotoKey, Group: "Atendimento", Label: "Foto da tela no pedido de ajuda", Kind: settings.Select, Options: helpPhotoChoices,
			Default: "1", Help: "Ligada: num pedido aberto, a pessoa pode mandar até 3 fotos da tela dela. No Windows, a Central fotografa depois de 8 segundos; em qualquer sistema, dá para escolher um arquivo de imagem. A pessoa sempre vê a foto antes de mandar. Só quem atende (e o admin) abre, a primeira abertura de cada um fica na auditoria, e a foto é apagada 30 dias depois de o pedido encerrar. Não vai para o Telegram. docs/pedir-ajuda.md.",
			Effect: "na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "0" && v != "1" {
					return "", errors.New("use 0 (desligada) ou 1 (ligada)")
				}
				return v, nil
			}, Show: showChoice(helpPhotoChoices)},
		{Key: api.HelpNoteKey, Group: "Atendimento", Label: "Aviso na aba Ajuda", Kind: settings.Text,
			Help:   "Um texto curto que a aba Ajuda mostra sempre: o horário de atendimento, o ramal para urgência. Até 300 caracteres. Vazio: nada.",
			Effect: "na próxima vez que a Central abrir", Check: func(v string) (string, error) {
				v = protocol.CleanText(v)
				return v, protocol.CheckSuggestionText(v, 0, 300, true)
			}},
		{Key: api.PostureAdminsKey, Group: "Segurança dos dispositivos", Label: "Administradores esperados", Kind: settings.Text,
			Help:   `Quem pode estar no grupo local de administradores, separado por vírgula: grupos e contas (EXEMPLO\Suporte, administrador), com * no começo ou no fim. Quem não estiver aqui aparece como atenção, e o aviso sai quando um novo aparece. Vazio: toda conta de pessoa aparece.`,
			Effect: "na hora", Check: func(v string) (string, error) {
				l, err := posture.ParseAdmins(v)
				return strings.Join(l, ", "), err
			}},
		{Key: api.BaitKey, Group: "Segurança dos dispositivos", Label: "Iscas contra sequestro de arquivos", Kind: settings.Select, Options: baitChoices,
			Default: api.BaitOff, Help: "Ligadas: o agente põe uma pasta de iscas (0-patchd-nao-apagar, escondida no Windows) na pasta de cada usuário e a confere a cada 10 segundos. Um programa que cifra tudo o que encontra mexe nelas também, e o canal avisa com som em cerca de um minuto, com o que mudou e quem mais gravava no disco. Com isolar, o próprio agente tira o computador da rede por 24 horas, sem esperar ninguém: comece com avisar e só passe para isolar depois de algumas semanas sem alarme falso. Desligar tira as iscas. Só agentes desta versão em diante. docs/isca.md.",
			Effect: "no próximo contato de cada computador", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(baitChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0 (desligadas), avisar ou isolar")
				}
				return v, nil
			}, Show: showChoice(baitChoices)},
		{Key: api.PenDrivesKey, Group: "Segurança dos dispositivos", Label: "Anotar os pen drives", Kind: settings.Select, Options: penDriveChoices,
			Default: "0", Help: "Ligado: o agente anota o modelo e o número de série dos pen drives e discos USB ligados em cada computador, e quando. Nunca os arquivos. Serve para saber por onde passou um pen drive com vírus: Proteção › Pen drives. É informação sobre o que as pessoas usam: avise antes de ligar. Desligar para a anotação na hora e guarda o que já havia até o fim do prazo de retenção. Só agentes desta versão em diante. docs/pen-drives.md.",
			Effect: "no próximo contato de cada computador", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(penDriveChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0 (não anotar) ou 1 (anotar)")
				}
				return v, nil
			}, Show: showChoice(penDriveChoices)},
		{Key: api.LocalAdminKey, Group: "Segurança dos dispositivos", Label: "Trocar a senha do administrador local", Kind: settings.Select, Options: localAdminChoices,
			Default: "0", Help: "Uma senha sorteada para o administrador de fábrica de cada Windows, diferente em cada computador, guardada cifrada e revelada com motivo na aba Segurança. Com um prazo escolhido, o servidor troca a de TODOS os Windows com o agente desta versão em diante (e a dos Macs e dos computadores com Linux, se houver conta de suporte escolhida abaixo), até 300 por hora: a senha de hoje deixa de valer. Antes, confira se algum serviço, tarefa ou script usa essa conta, e comece por alguns computadores com o botão Trocar. Precisa da chave de guarda da BIOS (PATCHD_BIOS_ESCROW_KEY_FILE). Controladores de domínio e computadores com o LAPS da Microsoft ficam de fora. docs/admin-local.md.",
			Effect: "em até 10 minutos", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(localAdminChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use 0, 7, 30 ou 60")
				}
				return v, nil
			}, Show: showChoice(localAdminChoices)},
		{Key: api.LocalAdminMacKey, Group: "Segurança dos dispositivos", Label: "Conta de suporte dos Macs", Kind: settings.Text,
			Help:   "O Mac não tem um administrador de fábrica como o do Windows. Escreva aqui o nome curto da conta que a equipe usa neles (ex.: suporte), e a senha dela passa a ser sorteada, uma para cada Mac, guardada e revelada como a do Windows, com o mesmo prazo acima. O Mac que não tem a conta ganha uma, administradora, quando a troca é pedida ou chega a hora. Não use a conta de uma pessoa: a senha dela mudaria. Vazio: os Macs ficam de fora. docs/admin-local.md.",
			Effect: "em até 10 minutos", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "" && !protocol.ValidMacSupport(v) {
					return "", errors.New("use o nome curto, de 2 a 31 letras minúsculas, números, hífen ou sublinhado, começando por letra; não pode ser uma conta do sistema")
				}
				return v, nil
			}},
		{Key: api.LocalAdminLinuxKey, Group: "Segurança dos dispositivos", Label: "Conta de suporte dos computadores com Linux", Kind: settings.Text,
			Help:   "A conta que a equipe usa para entrar nos computadores com Linux e fazer o que pede administrador (ex.: suporte). A senha dela passa a ser sorteada, uma para cada computador, guardada e revelada como a do Windows, com o mesmo prazo acima. Onde a conta não existe, ela é criada, administradora, quando a troca é pedida ou chega a hora. Também pode ser root: em muitas distribuições, a instalação pede uma senha para ele, e ela acaba sendo a mesma em todos; no Ubuntu, em que ele nasce sem senha, passa a ter uma. Não use a conta de uma pessoa: a senha dela mudaria. Vazio: os computadores com Linux ficam de fora. docs/admin-local.md.",
			Effect: "em até 10 minutos", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v != "" && !protocol.ValidLinuxSupport(v) {
					return "", errors.New("use root, ou um nome de 2 a 31 letras minúsculas, números, hífen ou sublinhado, começando por letra; não pode ser outra conta do sistema")
				}
				return v, nil
			}},
		{Key: api.SupportGuardKey, Group: "Segurança dos dispositivos", Label: "Se mexerem na conta de suporte dos Linux", Kind: settings.Select, Options: supportGuardChoices,
			Default: api.SupportFix, Help: "Quem administra o próprio computador consegue mudar a senha da conta de suporte acima, bloquear a conta ou tirar o sudo dela, e a equipe fica sem acesso. O agente confere a cada minuto. Consertando, o servidor põe uma senha nova e devolve o acesso, sem mexer na conta nem no sudo da pessoa; se acontecer mais de 3 vezes em 7 dias no mesmo computador, ele para e só avisa. Nos dois casos, o aviso vai junto com o de computadores menos protegidos. Vale para quem teve a senha trocada pelo agente desta versão em diante. docs/admin-local.md.",
			Effect: "no próximo contato", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(supportGuardChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use consertar ou avisar")
				}
				return v, nil
			}, Show: showChoice(supportGuardChoices)},
		{Key: api.FileVaultKey, Group: "Segurança dos dispositivos", Label: "Cifrar o disco dos Macs", Kind: settings.Select, Options: fileVaultChoices,
			Default: api.FileVaultByHand, Help: "O FileVault cifra o disco do Mac, e a chave que o abre fica guardada aqui, cifrada: sem Apple Business e sem MDM. Pedindo a todos, cada Mac sem cifra recebe o pedido. Se a conta de suporte acima abre o disco dele, o FileVault é ligado na hora; senão, o macOS pergunta à pessoa quando ela entrar de novo na conta. No Mac que já estava cifrado e tem a conta de suporte, uma chave nova é feita e guardada, e a que a pessoa tenha anotado deixa de valer. Não use junto de outro MDM que guarde essa chave: um trocaria a do outro. Precisa da chave de guarda (PATCHD_BIOS_ESCROW_KEY_FILE). docs/filevault.md.",
			Effect: "em até 10 minutos", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(fileVaultChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use pedido, sozinho ou exigir")
				}
				return v, nil
			}, Show: showChoice(fileVaultChoices)},
		{Key: api.PostureStartupKey, Group: "Segurança dos dispositivos", Label: "Inícios esperados", Kind: settings.Text,
			Help:   `Os itens que iniciam sozinhos, parecem suspeitos e são da instituição (um script de logon, uma tarefa do inventário), separados por vírgula: o nome do item ou o que ele roda, com * no começo ou no fim (ex.: Inventario EXEMPLO, *logon.exemplo.local*). Os outros aparecem como atenção em Início suspeito, e o aviso sai quando um novo aparece.`,
			Effect: "na hora", Check: func(v string) (string, error) {
				l, err := posture.ParseStartup(v)
				return strings.Join(l, ", "), err
			}},
		{Key: api.PostureOffKey, Group: "Segurança dos dispositivos", Label: "Conferências que não contam", Kind: settings.Multi, Options: postureChoices,
			Help:   "As marcadas somem da página, da aba da máquina, do CSV e dos avisos.",
			Effect: "na hora", Check: func(v string) (string, error) {
				l, err := posture.ParseOff(v)
				return strings.Join(l, ","), err
			}, Show: func(v string) string {
				l := strings.Split(v, ",")
				for i, k := range l {
					l[i] = showChoice(postureChoices)(k)
				}
				return strings.Join(l, ", ")
			}},
		{Key: api.BIOSRotateKey, Group: "Senha da BIOS e padrão", Label: "Trocar a senha da BIOS por prazo", Kind: settings.Select, Options: biosRotateChoices,
			Default: "0", Help: "Só onde a senha que vale já está na guarda: o servidor sorteia outra e a grava, com a de hoje tirada da guarda. Um computador de cada modelo vai antes; os outros esperam a resposta dele. Uma falha para o modelo, três param tudo, e o aviso vai para o canal: senha errada repetida trava a placa, então só uma pessoa manda continuar. Quem está com ficha de provisionamento aberta fica de fora. Precisa da chave de guarda (PATCHD_BIOS_ESCROW_KEY_FILE). Antes de ligar, troque à mão uma de cada modelo e entre na BIOS com ela. docs/bios-rotacao.md.",
			Effect: "em até 10 minutos", Check: checkChoice(biosRotateChoices, "use 0, 90, 180 ou 365"), Show: showChoice(biosRotateChoices)},
		{Key: api.BIOSRotateSeenKey, Group: "Senha da BIOS e padrão", Label: "Trocar a senha da BIOS que alguém viu", Kind: settings.Select, Options: biosSeenChoices,
			Default: "0", Help: "Quem revela a senha para um atendimento continua sabendo dela depois. Com um prazo escolhido, ela é trocada sozinha, com os mesmos cuidados do parâmetro acima. docs/bios-rotacao.md.",
			Effect: "em até 10 minutos", Check: checkChoice(biosSeenChoices, "use 0, 8, 24 ou 72"), Show: showChoice(biosSeenChoices)},
		{Key: api.BIOSRotateNewKey, Group: "Senha da BIOS e padrão", Label: "Definir a senha em quem está sem nenhuma", Kind: settings.Select, Options: biosNewChoices,
			Default: "0", Help: "Ligado: o computador novo, ou o que perdeu a senha, ganha uma sorteada, guardada cifrada. Em parte dos Dell e Lenovo a primeira senha só entra pela tela da BIOS: nesses, a primeira tentativa falha, o modelo para e o aviso diz. docs/bios-rotacao.md.",
			Effect: "em até 10 minutos", Check: checkChoice(biosNewChoices, "use 0 (não) ou 1 (definir)"), Show: showChoice(biosNewChoices)},
		{Key: api.BIOSStdAutoKey, Group: "Senha da BIOS e padrão", Label: "Manter o padrão da BIOS sozinho", Kind: settings.Multi, Options: biosStdChoices(),
			Help:   "O computador que sai do que estiver marcado volta sozinho, com os mesmos cuidados da troca da senha: um de cada modelo antes, limite por dia, e a parada quando começa a falhar. Em vários modelos o valor novo só vale depois do reinício, que o patchd não força. Quem sai do padrão três vezes em 30 dias deixa de ser corrigido, e a página diz. docs/bios-rotacao.md.",
			Effect: "em até 10 minutos", Check: func(v string) (string, error) {
				var out []string
				for _, k := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
					if !slices.Contains(biosstd.Goals, k) {
						return "", errors.New("use " + strings.Join(biosstd.Goals, ", "))
					}
					if !slices.Contains(out, k) {
						out = append(out, k)
					}
				}
				return strings.Join(out, ","), nil
			}, Show: func(v string) string {
				if v == "" {
					return "nada"
				}
				l := strings.Split(v, ",")
				for i, k := range l {
					l[i] = showChoice(biosStdChoices())(k)
				}
				return strings.Join(l, ", ")
			}},
		{Key: api.BIOSAutoLimitKey, Group: "Senha da BIOS e padrão", Label: "Quantos computadores por dia, no máximo", Kind: settings.Select, Options: biosLimitChoices,
			Default: "50", Help: "O limite do que o patchd muda sozinho na BIOS em 24 horas. Para trocar as senhas de 3.500 computadores em 180 dias bastam 20 por dia. docs/bios-rotacao.md.",
			Effect: "em até 10 minutos", Check: checkChoice(biosLimitChoices, "use 10, 25, 50, 100 ou 200"), Show: showChoice(biosLimitChoices)},
		{Key: "PATCHD_TELEGRAM_CHAT", Group: "Telegram", Label: "Canal dos avisos",
			Help:   "O canal (ou grupo) da equipe, privado: o ID numérico, ex.: -1001234567890. Um canal com @nome é público, e qualquer pessoa lê os avisos. O robô tem de ser administrador do canal. Vazio: só o robô de aprovação, sem avisos no canal.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				if strings.TrimSpace(v) == "" {
					return "", nil
				}
				return telegram.ChatTarget(v)
			}, Show: func(v string) string {
				if v == "" {
					return "(vazio: sem avisos no canal)"
				}
				return v
			}},
		{Key: "PATCHD_TELEGRAM_EVENTS", Group: "Telegram", Label: "Avisos no canal", Kind: settings.Multi, Options: notifyKindChoices,
			Default: strings.Join(alerts.TelegramDefaultKinds, ","), Help: "O que vai para o canal (a cada 5 minutos, sem repetir o mesmo aviso), com os mesmos detalhes do e-mail. As aprovações novas (correções graves, versões de terceiros e, com \"pedidos\" marcado, os pedidos do autoatendimento) vão com o botão Aprovar sempre que o canal estiver ligado, e a mensagem delas passa a dizer quem decidiu; o resumo das pendências sai no horário de \"Resumo das pendências\".",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				if strings.TrimSpace(v) == "" {
					return "", errors.New("marque ao menos um aviso (para não mandar nada, apague o canal)")
				}
				k, err := alerts.ParseKinds(v)
				if err != nil {
					return "", errors.New(strings.TrimPrefix(err.Error(), "PATCHD_NOTIFY_EVENTS: "))
				}
				return strings.Join(k, ","), nil
			}, Show: func(v string) string {
				var l []string
				for _, k := range strings.Split(v, ",") {
					l = append(l, showChoice(notifyKindChoices)(k))
				}
				return strings.Join(l, ", ")
			}},
		{Key: api.TelegramSupportKey, Group: "Telegram", Label: "Robô para o atendimento (N1)", Kind: settings.Select, Options: telegramN1Choices,
			Default: "0", Help: "Ligado: quem tem o perfil atendimento vincula o próprio Telegram (menu da conta › Meu Telegram) e, na conversa privada, atende os pedidos de ajuda, faz diagnóstico, correções rápidas, recados e anotações, com os limites do painel. Aprovar, instalar, rodar script, reiniciar, terminal, avisos e correções de segurança continuam só do administrador. docs/perfis.md.",
			Effect: "na hora", Check: func(v string) (string, error) {
				if v = strings.TrimSpace(v); v != "0" && v != "1" {
					return "", errors.New("use 0 (só o administrador) ou 1 (também o atendimento)")
				}
				return v, nil
			}, Show: showChoice(telegramN1Choices)},
		{Key: api.ProvisionSupportKey, Group: "Provisionamento", Label: "Quem autoriza formatar um computador", Kind: settings.Select, Options: provisionN1Choices,
			Default: "0", Help: "Em Provisionamento, a ficha do computador precisa de uma autorização, com prazo, antes de o técnico formatar. Ligado: quem tem o perfil atendimento também autoriza. docs/provisionamento.md.",
			Effect: "na hora", Check: func(v string) (string, error) {
				if v = strings.TrimSpace(v); v != "0" && v != "1" {
					return "", errors.New("use 0 (só o administrador) ou 1 (também o atendimento)")
				}
				return v, nil
			}, Show: showChoice(provisionN1Choices)},
		{Key: api.TelegramDigestKey, Group: "Telegram", Label: "Resumo das pendências", Kind: settings.Text,
			Default: api.TelegramDigestDefault, Help: "Os horários (HH:MM, no fuso do painel, separados por vírgula; ex.: 08:00,14:00) em que o canal recebe o resumo de tudo que espera aprovação (correções de qualquer gravidade, terceiros e pedidos), com os botões. Sem nada esperando, não sai. \"desligado\": sem resumo.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				mins, err := api.ParseTelegramDigest(v)
				if err != nil {
					return "", err
				}
				return api.FormatTelegramDigest(mins), nil
			}},
		{Key: api.TelegramMyDayKey, Group: "Telegram", Label: "Meu dia, no privado de quem atende", Kind: settings.Text,
			Default: api.TelegramMyDayDefault, Help: "Os horários (HH:MM, no fuso do painel, separados por vírgula), em dias úteis, em que cada pessoa que atende recebe no privado os pedidos que estão com ela: os retornos combinados, quem respondeu e espera, e o resto. Quem não tem pedido não recebe nada. A qualquer hora, /meus mostra o mesmo. \"desligado\": não sai.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				mins, err := api.ParseTelegramDigest(v)
				if err != nil {
					return "", err
				}
				return api.FormatTelegramDigest(mins), nil
			}},
		{Key: api.TelegramWeeklyKey, Group: "Telegram", Label: "Relatório da semana", Kind: settings.Text,
			Default: api.TelegramWeeklyDefault, Help: "O dia e a hora (no fuso do painel) em que o canal recebe o que aconteceu em 7 dias: atendimento, segurança, operação e como o parque está. Ex.: seg 08:00. \"desligado\": sem relatório.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				w, err := api.ParseTelegramWeekly(v)
				return w.String(), err
			}},
		{Key: api.TelegramOutageKey, Group: "Telegram", Label: "Queda em massa: quando avisar", Kind: settings.Text,
			Default: api.TelegramOutageDefault, Help: "Quando a maior parte dos computadores de um prédio (ou de uma rede) perde o canal em tempo real quase junta, o canal avisa que parece rede ou energia, e avisa de novo quando volta. A faixa vale em dias úteis (ex.: 07:00-17:30); \"sempre\": a qualquer hora; \"desligado\": nunca, e o painel também não mostra. Fora da faixa, só o painel mostra. Precisa do canal em tempo real ligado.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				r, err := api.ParseTelegramHours(v, true, false)
				return r.String(), err
			}},
		{Key: api.TelegramQuietKey, Group: "Telegram", Label: "Horário de silêncio do canal", Kind: settings.Text,
			Default: "desligado", Help: "Nesse horário (no fuso do painel), as mensagens chegam ao canal sem som: nada se perde e ninguém acorda. Ex.: 22:00-07:00 ou 22:00-07:00, fim de semana. A queda em massa toca sempre.",
			Effect: telegramEffect, Check: func(v string) (string, error) {
				r, err := api.ParseTelegramHours(v, false, true)
				return r.String(), err
			}},
		{Key: siem.AddrKey, Group: "SIEM", Label: "Endereço do SIEM", Kind: settings.Text,
			Help:   "Para onde vão a trilha de auditoria e os eventos de segurança dos computadores, por syslog: tls://siem.exemplo.local:6514 (cifrado, o recomendado), tcp://servidor:514 ou udp://servidor:514. O certificado do SIEM tem de ser de uma CA pública ou da CA interna do patchd. Vazio: nada é mandado. Vai do momento em que é ligado em diante, e o teste fica em Configuração › Histórico de alterações. docs/siem.md.",
			Effect: "em segundos", Check: func(v string) (string, error) {
				c, err := siem.ParseAddr(v)
				if err != nil || !c.On() {
					return "", err
				}
				return c.String(), nil
			}},
		{Key: siem.FormatKey, Group: "SIEM", Label: "Formato dos eventos", Kind: settings.Select, Options: siemChoices, Default: siem.CEF,
			Help:   "O CEF é lido pelo Trend Vision One, QRadar, ArcSight e Sentinel. O JSON leva os campos do Elastic Common Schema: Elastic, Wazuh, Splunk e Graylog.",
			Effect: "em segundos", Check: func(v string) (string, error) {
				if v = strings.TrimSpace(v); v != siem.CEF && v != siem.JSON {
					return "", errors.New("use cef ou json")
				}
				return v, nil
			}, Show: showChoice(siemChoices)},
		{Key: api.SecondFactorKey, Group: "Acesso", Label: "Segundo fator no login", Kind: settings.Select, Options: factorChoices,
			Default: api.FactorOptional, Help: "Além da senha, o código de 6 dígitos de um aplicativo autenticador do celular. Opcional: cada pessoa cadastra em Segundo fator, no menu do nome dela. Exigido: quem ainda não tem cadastra no próximo login, ali mesmo. Cadastre o seu antes de exigir. Vale para a conta local e a do AD; no login pelo RHBK, o segundo fator é o de lá. Precisa da chave mestra das integrações (PATCHD_INTEGRATIONS_KEY_FILE); sem ela, não é exigido de ninguém. docs/segundo-fator.md.",
			Effect: "no próximo login; quem já está dentro continua", Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if !slices.ContainsFunc(factorChoices, func(o settings.Option) bool { return o.Value == v }) {
					return "", errors.New("use opcional, admin ou todos")
				}
				return v, nil
			}, Show: showChoice(factorChoices)},
		{Key: "PATCHD_LDAP_ADMIN_GROUPS", Group: "Acesso", Label: "Grupos admin do AD, além do garantido",
			Help:   adGuaranteed(look) + " Outros grupos com o perfil admin: o sAMAccountName, separados por vírgula. Tirar um grupo encerra as sessões abertas pelo AD (a sua continua).",
			Effect: "no próximo login", Check: checkGroups, Show: showList("(nenhum além do garantido)"), Locked: adOff(look), Sessions: panel.SourceAD},
		{Key: "PATCHD_LDAP_SUPPORT_GROUPS", Group: "Acesso", Label: "Grupos de atendimento (N1) do AD",
			Help:   "Perfil atendimento: vê tudo o que a leitura vê e atende (pedidos de ajuda, diagnóstico, correções rápidas, recado na tela, anotações, buscar atualizações e reconhecer alertas), sem aprovar, instalar, configurar nem abrir terminal. O sAMAccountName, separados por vírgula. docs/perfis.md. Tirar um grupo encerra as sessões abertas pelo AD (a sua continua).",
			Effect: "no próximo login", Check: checkGroups, Show: showList("(nenhum)"), Locked: adOff(look), Sessions: panel.SourceAD},
		{Key: "PATCHD_LDAP_READ_GROUP", Group: "Acesso", Label: "Grupos de leitura do AD",
			Help:   "Perfil leitura: veem tudo, não mudam nada. O sAMAccountName, separados por vírgula. Vazio: só os admins entram pelo AD. Tirar um grupo encerra as sessões abertas pelo AD (a sua continua).",
			Effect: "no próximo login", Check: checkGroups, Show: showList("(nenhum: só admins entram pelo AD)"), Locked: adOff(look), Sessions: panel.SourceAD},
		{Key: adServiceUser, Group: "Acesso", Label: "Conta de leitura do AD",
			Help:   "Para o servidor saber quem foi desativado: enquanto a conta da pessoa estiver desativada no AD, o robô do Telegram não a atende e a sessão dela no painel acaba; reativada, volta sozinha. Uma conta comum do domínio, só para isto, sem grupo de administrador: o sAMAccountName. A senha vai só no arquivo deploy/secrets/ldap_service_password, no servidor. Vazio: desligado. docs/contas-desativadas.md.",
			Effect: "em até 5 minutos", Check: func(v string) (string, error) {
				v = panel.NormalizeUsername(v)
				if v != "" && !panel.ValidUsername(v) {
					return "", errors.New("use só o nome da conta (sAMAccountName), sem o domínio")
				}
				return v, nil
			}, Show: func(v string) string {
				if v == "" {
					return "(vazio: desligado)"
				}
				return v
			}, Locked: adOff(look)},
		{Key: "PATCHD_OIDC_ADMIN_ROLES", Group: "Acesso", Label: "Papéis admin do RHBK, além do garantido",
			Help:   oidcGuaranteed(look) + " Outros grupos ou papéis (como vêm no claim) com o perfil admin, separados por vírgula. Tirar um encerra as sessões abertas pelo RHBK (a sua continua).",
			Effect: "no próximo login", Check: checkRoles, Show: showList("(nenhum além do garantido)"), Locked: oidcOff(look), Sessions: panel.SourceOIDC},
		{Key: "PATCHD_OIDC_SUPPORT_ROLES", Group: "Acesso", Label: "Papéis de atendimento (N1) do RHBK",
			Help:   "Grupos ou papéis (como vêm no claim) com o perfil atendimento, separados por vírgula: vê tudo e atende, sem aprovar, instalar nem configurar. docs/perfis.md. Tirar um encerra as sessões abertas pelo RHBK (a sua continua).",
			Effect: "no próximo login", Check: checkRoles, Show: showList("(nenhum)"), Locked: oidcOff(look), Sessions: panel.SourceOIDC},
		{Key: "PATCHD_OIDC_READ_ROLE", Group: "Acesso", Label: "Papéis de leitura do RHBK", Default: "patchd-leitura",
			Help:   "Grupos ou papéis (como vêm no claim) com o perfil leitura, separados por vírgula. Vazio: só os admins entram pelo RHBK.",
			Effect: "no próximo login", Check: checkRoles, Show: showList("(nenhum: só admins entram pelo RHBK)"), Locked: oidcOff(look), Sessions: panel.SourceOIDC},
		{Key: "PATCHD_REPO_CACHE_URL", Group: "Cache de repositórios", Label: "URL anunciada aos agentes Linux",
			Help:   "Como as máquinas alcançam o cache, ex.: http://patchd.exemplo:8080. Vazio: o cache funciona, mas não é anunciado no check-in.",
			Effect: "no próximo check-in de cada máquina",
			Check: func(v string) (string, error) {
				v = strings.TrimSpace(v)
				if v == "" {
					return "", nil
				}
				ann := serverConfig{RepoCacheURL: v, RepoCacheHosts: config.String(look, "PATCHD_REPO_CACHE_HOSTS", repocache.DefaultHosts)}.RepoCacheAnnouncement()
				if err := ann.Validate(); err != nil {
					return "", err
				}
				return v, nil
			},
			Locked: func() string {
				if d, _ := look("PATCHD_REPO_CACHE_DIR"); strings.TrimSpace(d) == "" {
					return "o cache está desligado (sem PATCHD_REPO_CACHE_DIR no .env)"
				}
				return ""
			}},
	}
}

// notifyEffect: quando a mudança nas notificações vale.
const notifyEffect = "na hora: o próximo e-mail já sai com a configuração nova"

const telegramEffect = "na hora: o próximo aviso no canal já sai com a configuração nova"

var winCacheChoices = []settings.Option{{Value: api.WinCacheOff, Label: "desligado: como antes (WSUS ou Microsoft)"},
	{Value: api.WinCacheAll, Label: "todas as máquinas"}}

// defaultWinCacheDays: a limpeza padrão do cache do Windows (dois ciclos mensais e folga).
const defaultWinCacheDays = 60

var neighborsChoices = []settings.Option{{Value: "0", Label: "desligado"}, {Value: "1", Label: "ligado: os agentes mandam as máquinas em volta"}}

var watchChoices = []settings.Option{{Value: "0", Label: "desligado"}, {Value: "5", Label: "a cada 5 minutos"}, {Value: "10", Label: "a cada 10 minutos"},
	{Value: "15", Label: "a cada 15 minutos"}, {Value: "30", Label: "a cada 30 minutos"}}

var screenChoices = []settings.Option{{Value: "0", Label: "desligada"}, {Value: "1", Label: "ligada: ver a tela das máquinas Windows, com o aceite de quem está nela"}}

var provisionN1Choices = []settings.Option{{Value: "0", Label: "só o administrador"}, {Value: "1", Label: "também o atendimento (N1)"}}

var telegramN1Choices = []settings.Option{{Value: "0", Label: "só o administrador"}, {Value: "1", Label: "também o atendimento (N1)"}}

// selfFixChoices: as correções que podem ser liberadas para quem usa o computador.
func selfFixChoices() []settings.Option {
	var out []settings.Option
	for _, f := range helpdesk.SelfFixes {
		q, _ := jobs.QuickFixByID(f.ID)
		out = append(out, settings.Option{Value: f.ID, Label: q.Label})
	}
	return out
}

var myComputerChoices = []settings.Option{{Value: "0", Label: "desligado"}, {Value: protocol.MyComputerOn, Label: "ligado, sem avisos no ícone"},
	{Value: protocol.MyComputerBalloon, Label: "ligado, e o ícone avisa do que precisa de ação"}}

var darkChoices = []settings.Option{{Value: "0", Label: "sempre claro"}, {Value: "1", Label: "segue o sistema de cada pessoa"}}

var supportGuardChoices = []settings.Option{{Value: api.SupportFix, Label: "consertar e avisar"}, {Value: api.SupportTell, Label: "só avisar"}}

var localAdminChoices = []settings.Option{{Value: "0", Label: "só a pedido, na página do computador"}, {Value: "7", Label: "a cada 7 dias"},
	{Value: "30", Label: "a cada 30 dias"}, {Value: "60", Label: "a cada 60 dias"}}

var (
	biosRotateChoices = []settings.Option{{Value: "0", Label: "só a pedido"}, {Value: "90", Label: "a cada 90 dias"}, {Value: "180", Label: "a cada 180 dias"}, {Value: "365", Label: "uma vez por ano"}}
	biosSeenChoices   = []settings.Option{{Value: "0", Label: "só a pedido"}, {Value: "8", Label: "8 horas depois"}, {Value: "24", Label: "um dia depois"}, {Value: "72", Label: "três dias depois"}}
	biosNewChoices    = []settings.Option{{Value: "0", Label: "não"}, {Value: "1", Label: "sim, sorteada e guardada"}}
	biosLimitChoices  = []settings.Option{{Value: "10", Label: "10"}, {Value: "25", Label: "25"}, {Value: "50", Label: "50"}, {Value: "100", Label: "100"}, {Value: "200", Label: "200"}}
)

// biosStdChoices: os objetivos do padrão da BIOS.
func biosStdChoices() (out []settings.Option) {
	for _, g := range biosstd.Goals {
		out = append(out, settings.Option{Value: g, Label: biosstd.GoalLabel[g]})
	}
	return out
}

// checkChoice aceita só o que está na lista.
func checkChoice(l []settings.Option, msg string) func(string) (string, error) {
	return func(v string) (string, error) {
		v = strings.TrimSpace(v)
		if !slices.ContainsFunc(l, func(o settings.Option) bool { return o.Value == v }) {
			return "", errors.New(msg)
		}
		return v, nil
	}
}

var fileVaultChoices = []settings.Option{{Value: api.FileVaultByHand, Label: "só a pedido, na página do Mac"},
	{Value: api.FileVaultAsk, Label: "pedir a todo Mac sem cifra; a pessoa pode deixar para depois"},
	{Value: api.FileVaultRequire, Label: "pedir a todo Mac sem cifra; depois de 3 recusas, o macOS exige"}}

var factorChoices = []settings.Option{{Value: api.FactorOptional, Label: "opcional: cadastra quem quiser"},
	{Value: api.FactorAdmins, Label: "exigido dos administradores"}, {Value: api.FactorAll, Label: "exigido de todos"}}

var baitChoices = []settings.Option{{Value: api.BaitOff, Label: "desligadas"}, {Value: api.BaitWarn, Label: "ligadas: avisar"},
	{Value: api.BaitIsolate, Label: "ligadas: avisar e isolar o computador da rede na hora"}}

var recoveryChoices = []settings.Option{{Value: "1", Label: "ligada"}, {Value: "0", Label: "desligada"}}

var penDriveChoices = []settings.Option{{Value: "0", Label: "não anotar"}, {Value: "1", Label: "anotar"}}

var deliveryChoices = []settings.Option{{Value: delivery.ModeContact, Label: "no próximo contato do computador"},
	{Value: delivery.ModeWindow, Label: "na janela de manutenção do prédio"}, {Value: delivery.ModeManual, Label: "só quando alguém pede"}}

func deliveryMode(v string) (string, error) {
	v = strings.TrimSpace(v)
	if !slices.ContainsFunc(deliveryChoices, func(o settings.Option) bool { return o.Value == v }) {
		return "", errors.New("use contato, janela ou manual")
	}
	return v, nil
}

var quietChoices = []settings.Option{{Value: "0", Label: "desligado"}, {Value: "1", Label: "ligado, com limite de 4 horas"}}

var helpPhotoChoices = []settings.Option{{Value: "0", Label: "desligada"}, {Value: "1", Label: "ligada, com a pessoa conferindo antes"}}

var helpChoices = []settings.Option{{Value: api.HelpOff, Label: "desligado"}, {Value: api.HelpOn, Label: "ligado, com o diagnóstico automático do computador"},
	{Value: api.HelpNoDiag, Label: "ligado, sem o diagnóstico"}}

var terminalChoices = []settings.Option{{Value: "0", Label: "desligado"}, {Value: "1", Label: "ligado: comandos pelo painel, com motivo e registro"}}

var macDaysChoices = []settings.Option{{Value: "3", Label: "3 dias"}, {Value: "7", Label: "7 dias"}, {Value: "14", Label: "14 dias"}, {Value: "30", Label: "30 dias"}}

var selfServiceWindowsChoices = []settings.Option{{Value: "ligado", Label: "ligado: o usuário instala as aprovadas pela TI"}, {Value: "desligado", Label: "desligado: só a TI instala"}}

var channelChoices = []settings.Option{{Value: "1", Label: "ligado: jobs em segundos"}, {Value: "0", Label: "desligado: só o check-in"}}

var regularizeChoices = []settings.Option{{Value: "0", Label: "desligada"}, {Value: "1", Label: "ligada: trocar a instalação pelo instalador aprovado"}}

var microsoftChoices = []settings.Option{{Value: "0", Label: "desligada"}, {Value: "1", Label: "ligada: Microsoft Update quando a fonte da política falhar"}}

var smtpTLSChoices = []settings.Option{
	{Value: notify.TLSStart, Label: "STARTTLS (porta 587)"}, {Value: notify.TLSWrap, Label: "TLS direto (porta 465)"},
	{Value: notify.TLSNone, Label: "sem TLS (relay interno, sem usuário)"},
}

var postureChoices = func() []settings.Option {
	var out []settings.Option
	for _, c := range posture.Checks {
		out = append(out, settings.Option{Value: c.ID, Label: c.Label})
	}
	return out
}()

var notifyKindChoices = []settings.Option{
	{Value: alerts.KindRequests, Label: "pedidos esperando a TI"}, {Value: alerts.KindApprovals, Label: "quem aprovou, recusou ou revogou o quê"},
	{Value: alerts.KindSuggestions, Label: "sugestões de programa novas"},
	{Value: alerts.KindCampaigns, Label: "campanhas pausadas e entregas automáticas paradas"},
	{Value: alerts.KindSources, Label: "fontes de busca falhando"},
	{Value: alerts.KindEnroll, Label: "computadores que não conseguem se registrar, token que vai vencer, e a Central que sumiu de vários (antivírus)"}, {Value: alerts.KindSecurity, Label: "ações sensíveis (auditoria)"},
	{Value: alerts.KindPerf, Label: "alertas de desempenho (CPU, memória, disco)"},
	{Value: alerts.KindHelp, Label: "pedidos de ajuda pela Central (com o botão, no canal)"},
	{Value: alerts.KindSystems, Label: "sistemas da instituição que caíram ou voltaram"},
	{Value: alerts.KindProvision, Label: "provisionamento: computador que espera autorização, voltou formatado ou foi entregue"},
	{Value: alerts.KindArrivals, Label: "computador sem o agente ligado na rede, para instalar na hora (precisa do Vigia da rede)"},
	{Value: alerts.KindPrograms, Label: "programas não autorizados que apareceram"},
	{Value: alerts.KindDevices, Label: "computadores sem antivírus ou menos protegidos (firewall, administrador novo)"},
}

func showChoice(opts []settings.Option) func(string) string {
	return func(v string) string {
		for _, o := range opts {
			if o.Value == v {
				return o.Label
			}
		}
		return v
	}
}

// checkSMTPAddr: host:porta (vazio desliga).
func checkSMTPAddr(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	host, port, err := net.SplitHostPort(v)
	n, perr := strconv.Atoi(port)
	if err != nil || host == "" || perr != nil || n < 1 || n > 65535 || strings.ContainsAny(host, " /") {
		return "", errors.New("use host:porta, ex.: smtp.exemplo:587")
	}
	return v, nil
}

// notifyCheck (Aula 19.3): com alguma das variáveis das notificações mudando, o conjunto tem de
// montar um Mailer (o mesmo que a partida monta). Assim não dá para gravar um SMTP com
// usuário e sem o arquivo da senha, ou TLS desligado com senha.
func notifyCheck(look settings.Lookup, changed []string) error {
	if !slices.ContainsFunc(changed, func(k string) bool {
		return strings.HasPrefix(k, "PATCHD_SMTP_") || strings.HasPrefix(k, "PATCHD_NOTIFY_")
	}) {
		return nil
	}
	if _, err := newMailer(look); err != nil {
		return fmt.Errorf("as notificações não fecham: %w", err)
	}
	_, err := notifyKinds(look)
	return err
}

// Grupos de acesso (Aula 19.4).

// maxGroups: o máximo de grupos (ou papéis) em cada lista da tela.
const maxGroups = 20

// groupList: a lista (separada por vírgula). Um DN (só faz sentido vindo do .env, como era até
// a 19.3) vale inteiro, como uma entrada só: DN tem vírgula.
func groupList(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if strings.Contains(v, "=") {
		return []string{v}
	}
	var out []string
	for _, g := range strings.Split(v, ",") {
		if g = strings.TrimSpace(g); g != "" && !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, g) }) {
			out = append(out, g)
		}
	}
	return out
}

// samForbidden: o que o AD não aceita num sAMAccountName (e a vírgula, que separa a lista).
const samForbidden = "\"/[]:;|=+*?<>@,"

// checkGroups: sAMAccountName separados por vírgula ("DOMINIO\nome" vira "nome": o painel
// procura pelo sAMAccountName). Um DN sozinho também vale (era o formato do .env).
func checkGroups(v string) (string, error) {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "=") {
		if !strings.Contains(strings.ToUpper(v), "DC=") || strings.ContainsAny(v, "\r\n") {
			return "", errors.New("um DN tem de ser completo (CN=...,DC=...); para vários grupos, use o sAMAccountName")
		}
		return v, nil
	}
	var out []string
	for _, g := range groupList(v) {
		if i := strings.LastIndexByte(g, '\\'); i >= 0 {
			g = strings.TrimSpace(g[i+1:])
		}
		if g == "" || len(g) > 256 || strings.ContainsAny(g, samForbidden) || strings.ContainsFunc(g, func(r rune) bool { return r < ' ' }) {
			return "", fmt.Errorf("%q não é um nome de grupo válido (use o sAMAccountName)", g)
		}
		if !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, g) }) {
			out = append(out, g)
		}
	}
	if len(out) > maxGroups {
		return "", fmt.Errorf("no máximo %d grupos", maxGroups)
	}
	return strings.Join(out, ", "), nil
}

// checkRoles: os valores do claim do RHBK, separados por vírgula.
func checkRoles(v string) (string, error) {
	list := groupList(strings.ReplaceAll(v, "=", "")) // papel não tem "="; tirar evita o caso DN
	if strings.Contains(v, "=") {
		return "", errors.New("papel com \"=\": use o valor como vem no claim")
	}
	for i, r := range list {
		r = strings.TrimPrefix(r, "/") // o RHBK manda o grupo com a barra; o patchd compara sem
		list[i] = r
		if r == "" || len(r) > 200 || strings.ContainsFunc(r, func(c rune) bool { return c < ' ' }) {
			return "", fmt.Errorf("%q não é um papel válido", r)
		}
	}
	if len(list) > maxGroups {
		return "", fmt.Errorf("no máximo %d papéis", maxGroups)
	}
	return strings.Join(list, ", "), nil
}

func showList(empty string) func(string) string {
	return func(v string) string {
		if v == "" {
			return empty
		}
		return v
	}
}

func adOff(look config.Lookup) func() string {
	return func() string {
		if config.String(look, "PATCHD_LDAP_HOST", "") == "" {
			return "o login pelo AD está desligado (sem PATCHD_LDAP_HOST no .env)"
		}
		return ""
	}
}

func oidcOff(look config.Lookup) func() string {
	return func() string {
		if config.String(look, "PATCHD_OIDC_ISSUER", "") == "" {
			return "o login pelo RHBK está desligado (sem PATCHD_OIDC_ISSUER no .env)"
		}
		return ""
	}
}

func adGuaranteed(look config.Lookup) string {
	if g := config.String(look, "PATCHD_LDAP_ADMIN_GROUP", ""); g != "" {
		return "O grupo garantido, " + g + " (PATCHD_LDAP_ADMIN_GROUP, no .env), é sempre admin e não sai pela tela."
	}
	return "Sem grupo garantido no .env (PATCHD_LDAP_ADMIN_GROUP): defina um para nunca ficar sem admin pelo AD."
}

func oidcGuaranteed(look config.Lookup) string {
	return "O papel garantido, " + config.String(look, "PATCHD_OIDC_ADMIN_ROLE", "patchd-admin") +
		" (PATCHD_OIDC_ADMIN_ROLE, no .env), é sempre admin e não sai pela tela."
}

// adGroups: os grupos de cada perfil que valem agora; o garantido primeiro.
func adGroups(look config.Lookup, value func(string) string) func() (admin, read []string) {
	return func() (admin, read []string) {
		if g := config.String(look, "PATCHD_LDAP_ADMIN_GROUP", ""); g != "" {
			admin = append(admin, g)
		}
		for _, g := range groupList(value("PATCHD_LDAP_ADMIN_GROUPS")) {
			if !slices.ContainsFunc(admin, func(x string) bool { return strings.EqualFold(x, g) }) {
				admin = append(admin, g)
			}
		}
		for _, g := range groupList(value("PATCHD_LDAP_READ_GROUP")) {
			if !slices.ContainsFunc(admin, func(x string) bool { return strings.EqualFold(x, g) }) {
				read = append(read, g)
			}
		}
		return admin, read
	}
}

// oidcRoles: os papéis de cada perfil que valem agora; o garantido primeiro.
func oidcRoles(look config.Lookup, value func(string) string) func() (admin, read []string) {
	return func() (admin, read []string) {
		admin = []string{config.String(look, "PATCHD_OIDC_ADMIN_ROLE", "patchd-admin")}
		for _, r := range groupList(value("PATCHD_OIDC_ADMIN_ROLES")) {
			if !slices.Contains(admin, r) {
				admin = append(admin, r)
			}
		}
		for _, r := range groupList(value("PATCHD_OIDC_READ_ROLE")) {
			if !slices.Contains(admin, r) {
				read = append(read, r)
			}
		}
		return admin, read
	}
}

// must e second: as duas listas, para contar no log.
func must(a, _ []string) []string   { return a }
func second(_, b []string) []string { return b }

// accessCheck (Aula 19.4): um grupo não pode estar nas duas listas (admin vence, e a tela
// ficaria enganosa), e o AD não pode ficar sem grupo nenhum.
func accessCheck(look settings.Lookup, changed []string) error {
	if !slices.ContainsFunc(changed, func(k string) bool {
		return strings.HasPrefix(k, "PATCHD_LDAP_") || strings.HasPrefix(k, "PATCHD_OIDC_")
	}) {
		return nil
	}
	val := func(k string) string { v, _ := look(k); return v }
	var problems []error
	both := func(high, low []string, names, what string) {
		for _, r := range low {
			if slices.ContainsFunc(high, func(a string) bool { return strings.EqualFold(a, r) }) {
				problems = append(problems, fmt.Errorf("%s %q está nas duas listas (%s): deixe em uma só", what, r, names))
			}
		}
	}
	if adOff(look)() == "" {
		admin, _ := adGroups(look, val)()
		read := groupList(val("PATCHD_LDAP_READ_GROUP"))
		support := groupList(val("PATCHD_LDAP_SUPPORT_GROUPS"))
		both(admin, read, "admin e leitura", "o grupo")
		both(admin, support, "admin e atendimento", "o grupo")
		both(support, read, "atendimento e leitura", "o grupo")
		if len(admin) == 0 && len(read) == 0 && len(support) == 0 {
			problems = append(problems, errors.New("o login pelo AD ficaria sem grupo nenhum"))
		}
	}
	if oidcOff(look)() == "" {
		admin, _ := oidcRoles(look, val)()
		support, read := groupList(val("PATCHD_OIDC_SUPPORT_ROLES")), groupList(val("PATCHD_OIDC_READ_ROLE"))
		both(admin, read, "admin e leitura", "o papel")
		both(admin, support, "admin e atendimento", "o papel")
		both(support, read, "atendimento e leitura", "o papel")
	}
	return errors.Join(problems...)
}

// newSettings monta o serviço e lê a tabela.
func newSettings(ctx context.Context, look config.Lookup, st settings.Store, logger *slog.Logger) (*settings.Service, error) {
	s := settings.New(settingDefs(look), look, st, logger)
	s.CheckAll = func(look settings.Lookup, changed []string) error {
		return errors.Join(notifyCheck(look, changed), accessCheck(look, changed))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s, s.Refresh(ctx)
}

// liveRetention: a retenção que vale agora (a tela por cima do .env). Um valor que não passa
// fica de fora na releitura, então o erro aqui é só de defesa: vale a última boa.
func liveRetention(s *settings.Service, last store.Retention) func() store.Retention {
	return func() store.Retention {
		r, err := retentionConfig(s.Lookup)
		if err != nil {
			return last
		}
		last = r
		return r
	}
}

// liveCatalogInterval: o intervalo do catálogo que vale agora.
func liveCatalogInterval(s *settings.Service) func() time.Duration {
	return func() time.Duration {
		d, err := parseCatalogInterval(s.Value("PATCHD_CATALOG_INTERVAL"))
		if err != nil {
			return 0
		}
		return d
	}
}

// liveRepoCache: o anúncio do cache que vale agora (nil: sem anúncio).
func liveRepoCache(s *settings.Service, hosts string) func() *protocol.RepoCache {
	return func() *protocol.RepoCache {
		u := s.Value("PATCHD_REPO_CACHE_URL")
		if u == "" {
			return nil
		}
		ann := serverConfig{RepoCacheURL: u, RepoCacheHosts: hosts}.RepoCacheAnnouncement()
		return &ann
	}
}

// countScreen: quantos parâmetros valem pela tela.
func countScreen(s *settings.Service) int {
	n := 0
	for _, g := range s.Groups() {
		for _, f := range g.Fields {
			if f.Source == settings.FromScreen {
				n++
			}
		}
	}
	return n
}

// liveSystem: o catálogo e a retenção da aba Sistema, como valem agora.
func liveSystem(s *settings.Service, database bool, retention func() store.Retention) func() (string, string) {
	interval := liveCatalogInterval(s)
	return func() (string, string) {
		catalog := "sem banco: sem catálogo"
		if database {
			if d := interval(); d == 0 {
				catalog = "sincronização automática desligada (patchd-server catalog sync)"
			} else {
				catalog = "sincronizado a cada " + d.String()
			}
		}
		return catalog, describeRetention(retention())
	}
}

// screenFromDB: o ambiente com os parâmetros da tela por cima, para os comandos de terminal
// (notify). Sem banco, ou sem conseguir ler, o ambiente puro. done fecha a conexão.
func screenFromDB(look config.Lookup) (config.Lookup, func()) {
	cfg, err := loadServerConfig(nil, look, io.Discard)
	if err != nil || cfg.DatabaseURL == "" {
		return look, func() {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 5*time.Second)
	if err != nil {
		return look, func() {}
	}
	return screenLookup(ctx, look, store.NewPostgres(pool)), pool.Close
}

// screenLookup: para os comandos de terminal que dependem de parâmetros da tela (retention),
// o mesmo valor que o servidor usa. Sem banco, o ambiente.
func screenLookup(ctx context.Context, look config.Lookup, st settings.Store) config.Lookup {
	s := settings.New(settingDefs(look), look, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Refresh(ctx); err != nil {
		return look
	}
	return s.Lookup
}

const settingsUsage = `uso: patchd-server settings <comando>

Parâmetros que o admin muda em Configuração › Parâmetros (Aula 19.2). A tela vence; o .env é
o valor inicial e o "restaurar o padrão".

comandos:
  list              mostra cada parâmetro: o valor que vale, de onde vem e o do .env
  get PARAMETRO     só o valor que vale, numa linha (para scripts: o deploy/agente.sh lê o
                    nome da Central assim)
  reset PARAMETRO   apaga o valor da tela; o .env (ou o padrão) volta a valer
  reset -all        restaura todos
`

func runSettings(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "list" && args[0] != "reset" && args[0] != "get") || (args[0] == "list" && len(args) != 1) ||
		(args[0] != "list" && len(args) != 2) {
		fmt.Fprint(stderr, settingsUsage)
		return exitConfig
	}
	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: os parâmetros da tela exigem o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))); err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	return settingsCommand(ctx, store.NewPostgres(pool), look, args, stdout, stderr)
}

func settingsCommand(ctx context.Context, st settings.Store, look config.Lookup, args []string, stdout, stderr io.Writer) int {
	s := settings.New(settingDefs(look), look, st, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err := s.Refresh(ctx); err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if args[0] == "list" {
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "PARÂMETRO\tVALE\tDE ONDE\tSEM A TELA")
		for _, g := range s.Groups() {
			for _, f := range g.Fields {
				src := string(f.Source)
				if f.Source == settings.FromScreen {
					src = fmt.Sprintf("tela (%s, %s)", f.UpdatedBy, f.UpdatedAt.UTC().Format("02/01/2006 15:04")+" UTC")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s (%s)\n", f.Key, f.ShowValue, src, f.ShowEnv, f.EnvSource)
			}
		}
		_ = tw.Flush()
		return exitOK
	}
	if args[0] == "get" {
		for _, g := range s.Groups() {
			for _, f := range g.Fields {
				if f.Key == args[1] {
					fmt.Fprintln(stdout, f.Value) // o valor normalizado; a tela não tem segredos (eles ficam em arquivos)
					return exitOK
				}
			}
		}
		fmt.Fprintf(stderr, "patchd-server: %s não é um parâmetro da tela\n", args[1])
		return exitConfig
	}
	keys := []string{args[1]}
	if args[1] == "-all" || args[1] == "--all" {
		keys = keys[:0]
		for _, d := range s.Defs() {
			keys = append(keys, d.Key)
		}
	}
	n := 0
	for _, k := range keys {
		c, ok, err := s.Reset(ctx, k, operator(look))
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			if errors.Is(err, settings.ErrUnknown) {
				return exitConfig
			}
			return exitRuntime
		}
		if ok {
			fmt.Fprintln(stdout, "restaurado:", c)
			n++
		}
	}
	if n == 0 {
		fmt.Fprintln(stdout, "nada a restaurar: o valor da tela não existia")
	}
	fmt.Fprintln(stdout, "o servidor percebe em até 30 segundos")
	return exitOK
}

// pctCheck: um número inteiro de min a max (os limites de desempenho).
func pctCheck(min, max int) func(string) (string, error) {
	return func(v string) (string, error) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < min || n > max {
			return "", fmt.Errorf("use um número de %d a %d", min, max)
		}
		return strconv.Itoa(n), nil
	}
}
