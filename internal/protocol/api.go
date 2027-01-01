package protocol

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SubmitResponse é a resposta do servidor ao receber um relatório.
type SubmitResponse struct {
	Status     string    `json:"status"`         // stored (gravado) ou unchanged (hash igual ao último)
	Hash       string    `json:"hash,omitempty"` // hash do relatório recebido
	ServerTime time.Time `json:"server_time"`    // relógio do servidor, para o agente medir o desvio do seu
}

// ErrorResponse é o corpo de toda resposta de erro da API.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail: Code é estável (para programas); Message é para pessoas, em português.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// MachineSummary resume uma máquina conhecida pelo servidor.
type MachineSummary struct {
	ID                 string     `json:"id"`
	Hostname           string     `json:"hostname,omitempty"`
	OSName             string     `json:"os_name,omitempty"`
	OSVersion          string     `json:"os_version,omitempty"`
	AgentVersion       string     `json:"agent_version,omitempty"`        // do último check-in (ou do registro)
	LastSeenAt         time.Time  `json:"last_seen_at"`                   // último relatório recebido, de qualquer tipo
	InventoryHash      string     `json:"inventory_hash,omitempty"`       // hash do inventário guardado
	InventoryChangedAt *time.Time `json:"inventory_changed_at,omitempty"` // quando o inventário mudou pela última vez
	ScanReceivedAt     *time.Time `json:"scan_received_at,omitempty"`     // última busca de atualizações recebida
	RebootPending      *bool      `json:"reboot_pending,omitempty"`       // da última busca; null = não sabe
	CheckinTLS         *bool      `json:"checkin_tls,omitempty"`          // canal do último check-in (Aula 9.2); null = nenhum ainda
}

// CheckinRequest é o contato periódico do agente: barato, sem o inventário. O servidor
// atualiza o último contato e diz se já tem o inventário com esse hash.
type CheckinRequest struct {
	AgentVersion  string    `json:"agent_version"`
	InventoryHash string    `json:"inventory_hash"` // hash do inventário que o agente acabou de coletar
	SentAt        time.Time `json:"sent_at"`        // relógio do agente, para o desvio
	// Capabilities: o que este agente sabe fazer além do básico (Aula 8.1). O servidor só
	// entrega jobs a quem anuncia CapabilityJobs: um agente antigo os ignoraria em silêncio.
	Capabilities []string `json:"capabilities,omitempty"`
	// State: rede e discos agora (Aula 12.1). Ausente nos agentes anteriores; o servidor
	// anterior ignora o campo (o decodificador do check-in aceita campos desconhecidos).
	State *MachineState `json:"state,omitempty"`
	// Perf: as amostras de desempenho desde o último check-in aceito (docs/monitoramento.md).
	Perf []PerfSample `json:"perf,omitempty"`
	// Reason: por que o check-in veio antes da hora ("usuario", "rede", "software",
	// "desempenho", "autoatendimento"); vazio: o de hora em hora. Só para o log.
	Reason string `json:"reason,omitempty"`
	// Unblocked ("tentar assim que fechar"): jobs adiados por programa aberto cujo programa o
	// agente viu fechar, ou por reunião que ele viu acabar. A campanha pede de novo na hora. No máximo MaxUnblocked.
	Unblocked []int64 `json:"unblocked,omitempty"`
}

// MaxUnblocked: quantos jobs liberados um check-in leva.
const MaxUnblocked = 50

// CapabilityCloseApps: o agente entende o "fechar o programa com aviso" do job de terceiros
// (o campo close). Os anteriores recusam o job com o campo: o servidor só o manda a quem anuncia.
const CapabilityCloseApps = "fechar-programa-v1"

// CapabilityRegularize: o agente remove a instalação de outro tipo antes de instalar a
// aprovada (o campo replace do job de terceiros). Os anteriores recusam o campo.
const CapabilityRegularize = "regularizar-v1"

// CapabilityTryOpen: o agente entende o "tentar com o programa aberto" do job de terceiros (o
// campo try_open). Os anteriores recusam o campo: o servidor só o manda a quem anuncia.
const CapabilityTryOpen = "tentar-aberto-v1"

// CapabilityQuiet (docs/nao-atrapalhar.md): o agente espera a reunião ou a apresentação acabar
// (o campo quiet dos jobs de campanha). Os anteriores recusam o campo.
const CapabilityQuiet = "nao-atrapalhar-v1"

// CapabilityUserInstall: o agente instala no perfil do usuário (o campo user do job de
// terceiros: o programa por usuário pedido na Central). Os anteriores recusam o campo.
const CapabilityUserInstall = "instalar-usuario-v1"

// CapabilityCloseByUser: o agente fecha o programa a pedido do próprio usuário (o "Fechar e
// instalar" da Central: o campo close com user). Os anteriores recusam o campo.
const CapabilityCloseByUser = "fechar-pelo-usuario-v1"

// CapabilityUninstall: o agente remove programas em silêncio (o job desinstalar, de Inventário ›
// Programas instalados). O servidor só o manda a quem anuncia.
const CapabilityUninstall = "desinstalar-v1"

// CapabilityLinuxInstall: o agente do Linux instala um programa dos repositórios que o computador
// já tem (o job instalar, docs/linux.md).
const CapabilityLinuxInstall = "instalar-linux-v1"

// CapabilityShutdown (Aula 22.3): o agente entende o job desligar (sem ninguém conectado). O
// servidor só o manda a quem anuncia.
const CapabilityShutdown = "desligar-v1"

// CapabilityTerminal (docs/terminal.md): o agente aceita o job comando (o terminal do
// administrador). Instalado com -no-terminal, não anuncia e recusa.
const CapabilityTerminal = "terminal-v1"

// CapabilityTerminalAsk (docs/terminal.md, "Pelo Telegram, com a permissão do usuário"): o
// agente mostra na tela de quem está logado o pedido do suporte para rodar comandos (job
// terminal-pergunta) e só roda o comando que traz uma permissão dada ali e ainda valendo.
// Só o agente do Windows com o terminal ligado anuncia.
const CapabilityTerminalAsk = "terminal-pergunta-v1"

// CapabilityMessage (docs/mensagem.md): o agente mostra na tela o recado da TI (job mensagem).
// No Linux, só com o zenity.
const CapabilityMessage = "mensagem-v1"

// CapabilityWinCache (docs/cache-windows.md): o agente instala as atualizações do Windows
// com os arquivos do cache do servidor (o campo cache do job windows_update).
const CapabilityWinCache = "wucache-v1"

// WinCachePath: o cache das atualizações do Windows no servidor. POST com os endereços que o
// Windows Update da máquina deu; GET WinCachePath+"/<chave>" baixa o arquivo pronto.
const WinCachePath = "/api/v1/agent/wucache"

// WinCacheRequest: os arquivos de uma atualização.
type WinCacheRequest struct {
	URLs []string `json:"urls"`
}

// WinCacheFile: o estado de um arquivo no cache do servidor.
type WinCacheFile struct {
	URL    string `json:"url"`
	Key    string `json:"key,omitempty"`
	State  string `json:"state"` // pronto, baixando, falhou, recusado (wucache.State*)
	Size   int64  `json:"size,omitempty"`
	Done   int64  `json:"done,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// WinCacheResponse: a resposta, na ordem pedida.
type WinCacheResponse struct {
	Files []WinCacheFile `json:"files"`
}

// CapabilityUserQueries: o agente responde as perguntas ao parque que olham cada usuário da
// máquina (extensões dos navegadores, arquivo no perfil) e devolve a lista em JobResult.Items.
// Os anteriores recusariam o sensor; o servidor não manda a pergunta a eles.
const CapabilityUserQueries = "perguntas-usuario-v1"

// CapabilityShareQueries: o agente responde a pergunta das pastas compartilhadas (Windows).
const CapabilityShareQueries = "perguntas-compartilhamentos-v1"

// CapabilityAutostartQueries: o agente responde a pergunta do que inicia sozinho.
const CapabilityAutostartQueries = "perguntas-inicializacao-v1"

// CapabilityCertQueries: o agente (Windows) responde a pergunta dos certificados digitais.
const CapabilityCertQueries = "perguntas-certificados-v1"

// CapabilityOnlyHereQueries: o agente responde o que só existe neste computador (docs/antes-de-formatar.md).
const CapabilityOnlyHereQueries = "perguntas-so-aqui-v1"

// CapabilityInstallomator: o agente do macOS instala e atualiza programas de terceiros pelo
// Installomator (o job thirdparty com o instalador "installomator"). Os anteriores recusam o
// job thirdparty no macOS; o servidor não o manda a eles.
const CapabilityInstallomator = "installomator-v1"

// MaxCapabilities: quantas capacidades o servidor guarda de um agente. O do Windows anuncia
// 17 (dezembro de 2026); o limite tem folga para as próximas.
const MaxCapabilities = 64

// CapabilityJobs: o agente recebe, confere e executa jobs assinados (Aula 8.1).
const CapabilityJobs = "jobs-v1"

// RelayInfo: o endereço do relé (host:porta). O agente que não alcança o servidor direto
// (fora da rede) conecta nele; o TLS continua conferindo o nome do servidor.
type RelayInfo struct {
	Addr string `json:"addr"`
}

// CheckRelayAddr confere o endereço do relé: host (IP ou nome) e porta, sem esquema nem caminho.
func CheckRelayAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("use host:porta (ex.: 203.0.113.10:8443): %w", err)
	}
	n, err := strconv.Atoi(port)
	switch {
	case err != nil || n < 1 || n > 65535:
		return errors.New("porta de 1 a 65535")
	case host == "" || len(host) > 253:
		return errors.New("falta o host")
	case strings.ContainsAny(host, "/@?#% ") || strings.IndexFunc(host, unicode.IsControl) >= 0:
		return errors.New("só o host e a porta, sem https:// nem caminho")
	}
	return nil
}

// ChannelPath: o canal em tempo real (long-poll). O agente faz POST e o servidor segura a
// resposta até ~45 s, ou responde antes com Wake quando há algo para a máquina.
const ChannelPath = "/api/v1/agent/canal"

// ChannelResponse é a resposta do canal.
type ChannelResponse struct {
	// Enabled: false, o canal está desligado no servidor; o agente para até o check-in dizer
	// que voltou (CheckinResponse.Channel).
	Enabled bool `json:"enabled"`
	// Wake: há algo para a máquina; o agente faz o check-in agora.
	Wake   bool   `json:"wake"`
	Reason string `json:"reason,omitempty"`
}

// CheckinResponse diz ao agente se ele precisa enviar o inventário e, quando há uma
// versão do agente publicada diferente da dele, qual é (Aula 5.4). Quando o servidor
// distribui o catálogo offline do Windows, diz qual é o atual (Aula 6.6).
type CheckinResponse struct {
	InventoryKnown bool `json:"inventory_known"` // true: o servidor já tem esse inventário; não reenviar
	// Relay (docs/rele.md): o relé para fora da rede. Ausente (servidor antigo): o agente
	// mantém o que tinha; presente com Addr vazio: o relé foi tirado.
	Relay *RelayInfo `json:"relay,omitempty"`
	// Channel: o servidor tem o canal em tempo real ligado; o agente mantém a espera aberta
	// (ChannelPath). Ausente (servidor antigo, ou desligado): só o check-in.
	Channel        bool            `json:"channel,omitempty"`
	ServerTime     time.Time       `json:"server_time"`
	AgentUpdate    *AgentUpdate    `json:"agent_update,omitempty"`
	OfflineCatalog *OfflineCatalog `json:"offline_catalog,omitempty"`
	// RepoCache: o cache de repositórios que o agente Linux deve configurar (Aula 6.6);
	// ausente, o agente remove a configuração que tiver gravado.
	RepoCache *RepoCache `json:"repo_cache,omitempty"`
	// Jobs: os jobs pendentes desta máquina, assinados (Aula 8.1). Agentes antigos ignoram.
	Jobs []SignedJob `json:"jobs,omitempty"`
	// Monitor: os limites de desempenho da frota (docs/monitoramento.md). Ausente: os padrões.
	Monitor *MonitorPolicy `json:"monitor,omitempty"`
	// CheckinMinutes: o intervalo de check-in definido no servidor (Configuração ›
	// Parâmetros › Agentes), de MinCheckinMinutes a MaxCheckinMinutes. Ausente (0): vale o do
	// próprio agente (-checkin-interval). Agente anterior: ignora o campo.
	CheckinMinutes int `json:"checkin_minutes,omitempty"`
	// WinUpdateMicrosoft: a fonte reserva do Windows está ligada no servidor (Configuração ›
	// Parâmetros): quando a busca na fonte da política falhar, o agente busca também direto na
	// Microsoft. Agente anterior: ignora o campo.
	WinUpdateMicrosoft bool `json:"winupdate_microsoft,omitempty"`
	// DesktopShortcuts (desktop.go): os atalhos na área de trabalho de todos os usuários que
	// o agente do Windows mantém. Agente anterior: ignora o campo.
	DesktopShortcuts *DesktopShortcuts `json:"desktop_shortcuts,omitempty"`
	// (O campo remote_access, o servidor RustDesk, saiu com o RustDesk. Ausente, o agente
	// anterior fecha a janela da senha temporária, se houver, e para de mexer no RustDesk.)
	// Neighbors (docs/vizinhos.md): o servidor quer os vizinhos que o agente vê (a tabela ARP,
	// sondada em poucas portas). false/ausente: desligado; o agente não manda.
	Neighbors bool `json:"neighbors,omitempty"`
	// NeighborDetail (docs/vizinhos.md): com Neighbors, o servidor entende o detalhe dos vizinhos
	// (NeighborDetailPorts e Neighbor.Detail). Ausente (servidor anterior): o agente sonda só
	// as portas de NeighborPorts e não manda o detalhe, que o servidor anterior descartaria.
	NeighborDetail bool `json:"neighbor_detail,omitempty"`
	// NeighborTTL (docs/vizinhos.md): com Neighbors, o servidor entende o Neighbor.Ping e a fonte NeighborWatch.
	NeighborTTL bool `json:"neighbor_ttl,omitempty"`
	// NeighborWatch: este agente vigia a rede dele, de tempos em tempos, e avisa quando alguém liga. Só vai a quem anuncia
	// CapabilityNeighborPing, e a poucos por rede. Ausente: não vigia.
	NeighborWatch *NeighborWatchOrder `json:"neighbor_watch,omitempty"`
	// Bait (docs/isca.md): as iscas contra sequestro de arquivos. Só vai a quem anuncia
	// CapabilityBait. Ausente: desligado.
	Bait *BaitPolicy `json:"bait,omitempty"`
	// PenDrives (docs/pen-drives.md): o agente anota os discos USB ligados. Ausente: não anota; o agente
	// anterior ignora o campo.
	PenDrives bool `json:"pen_drives,omitempty"`
	// NoRecovery (docs/recuperacao.md): quem vigia o agente sai do computador, por decisão do servidor. Ausente: fica. O agente anterior ignora o campo.
	NoRecovery bool `json:"no_recovery,omitempty"`
	// Talk (docs/conversa.md): um técnico quer conversar com quem está no computador. Só vai a quem anuncia CapabilityTalk. Ausente: não há conversa.
	Talk *TalkCall `json:"talk,omitempty"`
}

// Limites do intervalo de check-in definido no servidor.
const (
	MinCheckinMinutes = 5
	MaxCheckinMinutes = 24 * 60
)

// ValidCheckinMinutes diz se o intervalo mandado pelo servidor vale.
func ValidCheckinMinutes(n int) bool { return n >= MinCheckinMinutes && n <= MaxCheckinMinutes }

// RepoCache diz onde as máquinas Linux alcançam o cache de repositórios do servidor.
type RepoCache struct {
	URL      string   `json:"url"`       // ex.: http://patchd.exemplo:8080 (sem caminho)
	AptHosts []string `json:"apt_hosts"` // origens do apt que passam pelo cache (proxy por host)
}

// PackagesPath é o caminho do download dos instaladores de terceiros (Aula 14.4): o nome
// do arquivo é o SHA-256 com a extensão (.msi ou .exe), como no cache do servidor.
const PackagesPath = "/api/v1/agent/content/pacotes/"

// BundlesPath é o caminho do download dos bundles de script (Aula 23.8): o nome do arquivo
// é o SHA-256 do ZIP mais ".zip", o mesmo que vai no job assinado.
const BundlesPath = "/api/v1/agent/content/bundles/"

// OfflineCatalogPath é o caminho do download do catálogo offline; o SHA-256 vem no fim.
const OfflineCatalogPath = "/api/v1/agent/content/wsusscn2/"

// OfflineCatalog é o wsusscn2.cab que o servidor distribui. O agente do Windows baixa de
// OfflineCatalogPath + SHA256, confere o tamanho, o SHA-256 e a assinatura da Microsoft,
// e só então passa a usá-lo na busca offline. Os outros agentes ignoram.
type OfflineCatalog struct {
	SHA256      string    `json:"sha256"`
	Size        int64     `json:"size"`
	PublishedAt time.Time `json:"published_at"` // publicação pela Microsoft (Last-Modified)
}

// AgentUpdate é a oferta de atualização. É só uma sugestão: o agente baixa o manifesto,
// confere a assinatura com a chave embutida nele e recusa qualquer versão que não seja
// mais nova que a sua.
type AgentUpdate struct {
	Version string `json:"version"`
}

// ComplianceStatus é o estado de compliance de uma máquina (RF-23, Aula 7.4).
type ComplianceStatus struct {
	MachineID string `json:"machine_id"`
	Hostname  string `json:"hostname,omitempty"`
	OS        string `json:"os,omitempty"` // nome e versão, como o inventário informa
	// State: em_dia, faltando, reboot_pendente, sem_dado_recente ou desconhecido.
	State       string    `json:"state"`
	Reasons     []string  `json:"reasons"`
	Pending     int       `json:"pending"`                // com correção pendente
	PendingUnit string    `json:"pending_unit,omitempty"` // pacotes (Linux) ou CVEs (Windows, macOS)
	Exploited   int       `json:"exploited"`              // dos pendentes, com exploração conhecida ou inferida
	Catalog     string    `json:"catalog,omitempty"`      // contra o que foi avaliada (ecossistema, produto, major)
	LastSeenAt  time.Time `json:"last_seen_at"`
	// InventoryCollectedAt: quando o inventário avaliado foi coletado na máquina.
	InventoryCollectedAt *time.Time `json:"inventory_collected_at,omitempty"`
	// CatalogWarnings: fontes do catálogo atrasadas; a avaliação pode estar perdendo correções.
	CatalogWarnings []string  `json:"catalog_warnings,omitempty"`
	EvaluatedAt     time.Time `json:"evaluated_at"`
}

// ComplianceFleet é o estado da frota inteira.
type ComplianceFleet struct {
	EvaluatedAt time.Time          `json:"evaluated_at"`
	Counts      map[string]int     `json:"counts"` // por estado, com os cinco sempre presentes
	Machines    []ComplianceStatus `json:"machines"`
	// Evaluating: máquinas ainda sem avaliação (o servidor está calculando); Refreshing: com
	// a avaliação anterior, enquanto a de agora é feita em segundo plano.
	Evaluating int `json:"evaluating,omitempty"`
	Refreshing int `json:"refreshing,omitempty"`
}

// PendingItem é uma pendência da máquina: um pacote fonte (Linux) ou uma CVE (Windows,
// macOS) abaixo da correção (Aula 7.6).
type PendingItem struct {
	ID        string `json:"id"`                 // nome do pacote fonte ou CVE
	Severity  string `json:"severity,omitempty"` // como a fonte informa
	Exploited bool   `json:"exploited"`          // KEV, MSRC ou exploração inferida
	Installed string `json:"installed,omitempty"`
	FixedIn   string `json:"fixed_in,omitempty"` // versão, build ou KB que corrige
	Note      string `json:"note,omitempty"`     // avisos (USN, FEDORA-...) ou título da CVE
	// Packages: os pacotes binários instalados dessa fonte (Linux), que o job update
	// atualiza (Aula 8.4). Vazio no Windows e no macOS.
	Packages []string `json:"packages,omitempty"`
}

// ComplianceDetail é o estado de uma máquina com as pendências (Aula 7.6).
type ComplianceDetail struct {
	ComplianceStatus
	AgentVersion string        `json:"agent_version,omitempty"`
	Target       string        `json:"target,omitempty"` // a atualização que resolve todas as pendências
	Items        []PendingItem `json:"items"`
	// ThirdParty: os programas de terceiros identificados (Windows e macOS, Aula 13.3).
	ThirdParty []ThirdPartyItem `json:"third_party,omitempty"`
}

// ThirdPartyItem é um programa de terceiros identificado pelo manifesto (Aula 6.5), com a
// situação em relação à versão de referência.
type ThirdPartyItem struct {
	AppID     string `json:"app_id"`              // regra do manifesto: google-chrome
	Program   string `json:"program"`             // rótulo da regra: Google Chrome
	Name      string `json:"name"`                // como está no inventário
	State     string `json:"state"`               // DESATUALIZADO, FORA DE SUPORTE, em dia...
	Installed string `json:"installed"`           // versão instalada
	Reference string `json:"reference,omitempty"` // versão de referência ou mínima
	Origin    string `json:"origin,omitempty"`    // de onde veio a referência, ou a nota da regra
	Scope     string `json:"scope,omitempty"`     // machine ou user
}

// MachineItems são as pendências de uma máquina, para a visão da frota por item (Aula
// 13.1: Patch › Pendentes).
type MachineItems struct {
	MachineID string        `json:"machine_id"`
	Hostname  string        `json:"hostname,omitempty"`
	OS        string        `json:"os,omitempty"`
	Catalog   string        `json:"catalog,omitempty"`
	Unit      string        `json:"unit,omitempty"` // pacotes (Linux) ou CVEs (Windows, macOS)
	Items     []PendingItem `json:"items"`
	// ThirdParty: os programas de terceiros identificados (Aula 13.3).
	ThirdParty []ThirdPartyItem `json:"third_party,omitempty"`
}

// RetiredMachine é uma máquina aposentada (Aula 7.5): fora da frota, quando, por quê e por quem.
type RetiredMachine struct {
	MachineSummary
	RetiredAt time.Time `json:"retired_at"`
	Reason    string    `json:"reason"`
	RetiredBy string    `json:"retired_by,omitempty"` // usuário do painel ou "linha de comando"
}

// SignedJob é um job assinado pelo servidor (Aula 8.1). Payload é o JSON do job, como
// texto: os bytes exatos que foram assinados.
type SignedJob struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"` // Ed25519, base64
}

// Resultados que o agente informa para um job.
const (
	JobResultOK       = "ok"        // executou; o servidor ainda confere pelo efeito (RF-08)
	JobResultFailed   = "falhou"    // tentou e não conseguiu
	JobResultRejected = "rejeitado" // não executou: assinatura, máquina, prazo, tipo
	// JobResultPostponed (Aula 14.9): não deu agora (programa aberto, outro instalador
	// rodando); o servidor guarda como "adiado", e a campanha pede de novo mais tarde.
	JobResultPostponed = "adiado"
)

// JobResult é o que o agente envia ao terminar (ou recusar) um job.
type JobResult struct {
	Status     string    `json:"status"`
	Detail     string    `json:"detail,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
	// Output e ExitCode: só do job comando (o terminal do administrador, docs/terminal.md): o
	// fim da saída (até 64 KiB) e o código de saída. O servidor os guarda no registro do terminal.
	Output   string `json:"output,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	// Items: só das perguntas ao parque em lista (as que olham cada usuário da máquina): um
	// item por achado. O servidor confere os limites (ClipAnswerItems) antes de guardar.
	Items []AnswerItem `json:"items,omitempty"`
	// Diagnosis: só do job diagnostico (docs/diagnostico.md): o retrato da máquina para o
	// atendimento. O servidor corta nos limites (Diagnosis.Clip) antes de guardar.
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
}

// AnswerItem é um achado de uma pergunta em lista: uma extensão de navegador num perfil, um
// arquivo na pasta de um usuário.
type AnswerItem struct {
	Key     string `json:"key,omitempty"` // o que junta o item no parque (o ID da extensão); vazio: o nome
	Name    string `json:"name"`          // o nome da extensão; a versão do arquivo ou "existe"
	Version string `json:"version,omitempty"`
	User    string `json:"user,omitempty"`   // o usuário da máquina (o nome da pasta do perfil)
	Source  string `json:"source,omitempty"` // o navegador
	Where   string `json:"where,omitempty"`  // o perfil do navegador; o caminho do arquivo
	Note    string `json:"note,omitempty"`   // desativada, fora da loja, acesso a todos os sites...
}

// Limites dos itens de uma resposta em lista.
const (
	MaxAnswerItems    = 2000
	maxAnswerKey      = 100
	maxAnswerName     = 150
	maxAnswerVersion  = 60
	maxAnswerUser     = 100
	maxAnswerSource   = 40
	maxAnswerWhere    = 300
	maxAnswerNote     = 300
	answerItemCleaner = "\x00"
)

// ClipAnswerItems aplica os limites: no máximo MaxAnswerItems itens, cada campo no seu
// tamanho, sem caracteres de controle. Diz se cortou a lista.
func ClipAnswerItems(items []AnswerItem) ([]AnswerItem, bool) {
	cut := len(items) > MaxAnswerItems
	if cut {
		items = items[:MaxAnswerItems]
	}
	out := make([]AnswerItem, 0, len(items))
	for _, raw := range items {
		it := AnswerItem{Key: clipField(raw.Key, maxAnswerKey), Name: clipField(raw.Name, maxAnswerName),
			Version: clipField(raw.Version, maxAnswerVersion), User: clipField(raw.User, maxAnswerUser),
			Source: clipField(raw.Source, maxAnswerSource), Where: clipField(raw.Where, maxAnswerWhere),
			Note: clipField(raw.Note, maxAnswerNote)}
		if it.Name == "" {
			it.Name = it.Key
		}
		// A chave que falta sai do nome, cortada no limite da chave (100), não no do nome (150):
		// o banco recusa a chave maior, e a gravação dos itens é uma só (a resposta inteira da
		// máquina se perdia por um item sem chave com nome longo).
		if it.Key == "" {
			it.Key = clipField(raw.Name, maxAnswerKey)
		}
		if it.Key == "" {
			continue
		}
		out = append(out, it)
	}
	return out, cut
}

// clipField: sem caracteres de controle nem UTF-8 inválido, sem espaço nas pontas, até n runas.
func clipField(s string, n int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// JobResultPath é o caminho do resultado: JobResultPath + ID do job + "/result".
const JobResultPath = "/api/v1/agent/jobs/"
