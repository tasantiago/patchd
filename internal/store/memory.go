package store

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// Memory guarda tudo na memória do processo. Serve para desenvolvimento e para os
// testes da API; em produção, o armazenamento é o PostgreSQL (Aula 4.2).
type Memory struct {
	tgLinks           map[string]*memTelegram    // vínculos do Telegram (telegram.go)
	tgWatches         map[int64]TelegramJobWatch // jobs pedidos pelo robô esperando o resultado (telegram_watch.go)
	tgPosts           map[[2]int64]TelegramPost  // mensagens do canal com botão (telegram_posts.go)
	diagnostics       []MachineDiagnosis         // diagnósticos do atendimento (diagnostics.go)
	posture           memPosture                 // a segurança dos dispositivos (posture.go)
	soft              memSoftPolicy              // programas não autorizados (softpolicy.go)
	printers          memPrinters                // as impressoras da Central (printers.go)
	people            []memPerson                // quem usou cada computador (machinepeople.go)
	guides            memGuides                  // os guias Como fazer (guides.go)
	help              memHelp                    // pedidos de ajuda (helpdesk.go)
	notes             []MachineNote              // anotações das máquinas (notes.go)
	noteSeq           int64
	userNotices       []UserNotice
	systems           memSystems // os sistemas conferidos (systems.go)
	missing           memMissing
	provision         memProvision
	factors           map[string]PanelFactor // o segundo fator de cada conta (panelfactors.go)
	localAdmin        []LocalAdminPassword   // a senha do administrador local (localadmin.go); ID = posição + 1
	exceptions        []MachineException     // exceptions.go; ID = posição + 1
	support           []SupportIncident      // quem mexeu na conta de suporte (support.go); ID = posição + 1
	antivirus         []AntivirusAlert       // computadores sem os serviços do antivírus (antivirus.go)
	antivirusID       int64
	diskKeys          []DiskKey  // as chaves do FileVault (diskkey.go); ID = posição + 1
	baits             []BaitHit  // as iscas mexidas (baits.go)
	recoveries        []Recovery // as vezes em que o agente parou (recoveries.go)
	talks             []*memTalk // as conversas com quem está no computador (talks.go)
	talkSeq, lineSeq  int64
	usb               []USBDevice // os pen drives vistos (usb.go)
	experience        map[string]MachineExperience
	onsets            map[string][]CrashOnset
	tempAdmins        []TempAdmin
	isolations        []Isolation                // computadores isolados da rede (isolations.go); ID = posição + 1
	tgReturns         []TelegramReturnWatch      // "avise quando ligar" (telegram_return.go)
	tgTerminals       []TelegramTerminal         // o terminal pelo Telegram (telegram_terminal.go)
	devLabels         map[string]DeviceLabel     // etiquetas dos endereços da rede (devicelabels.go)
	customApps        map[string]CustomApp       // programas incluídos pelo painel (custom_apps.go)
	tpSources         map[string]InstallerSource // a fonte do instalador de cada programa (tpsources.go)
	tryOpen           map[string]TryOpenSetting  // tentar com o programa aberto (tptryopen.go)
	tpVersions        map[string]thirdparty.Ref  // versões de referência de terceiros (catalog_thirdparty.go)
	standardPolicies  map[int64]StandardizationPolicy
	standardPolicySeq int64
	standardStates    map[string]StandardizationState
	standardLocks     map[string]bool
	merges            map[string]MachineMerge
	mu                sync.RWMutex
	machines          map[string]*memMachine
	tokens            []*memToken
	refused           []identity.RefusedEnrollment // quem não conseguiu se registrar (refusals.go)
	refusedSeq        int64
	coverage          *CoverageList       // a lista contra a qual o parque é conferido (coverage.go)
	exempt            []CoverageExemption // quem não precisa do agente, por nome
	credentials       map[string]string   // hash da credencial (como texto) → ID da máquina
	keys              []memKeys           // chaves de identidade, na ordem de registro
	links             []protocol.IdentityLink
	now               func() time.Time

	jobs []*memJob // fila de jobs (Aula 8.1)
	// jobHook: o aviso de job novo (o gatilho do canal no PostgreSQL); chamado fora da trava.
	jobHook func(machineID string)
	// questions: as perguntas ao parque (ID = posição + 1).
	questions []Question
	// questionItems: os itens das perguntas em lista, pela pergunta.
	questionItems map[int64][]QuestionItem
	jobSeq        int64

	campaigns       []campaign.Campaign       // campanhas (Aula 8.5)
	campaignRepeats map[int64]campaign.Repeat // pela primeira execução
	campaignSeq     int64
	// campaignResend: os pedidos de reenvio das campanhas (RequestResend).
	campaignResend map[int64][]string
	// terminalData: o terminal do administrador (docs/terminal.md).
	terminalData *memTerminal
	// campaignWakes: o ligar e desligar das campanhas (Aula 22.3).
	campaignWakes []campaign.WakeRecord

	approvals map[string]PatchApproval // aprovação de patches (Aula 13.1), por ApprovalKey

	packages    map[string]ThirdPartyPackage  // instaladores de terceiros guardados (Aula 14.2)
	tpApprovals map[string]ThirdPartyApproval // aprovação dos instaladores, por TPApprovalKey (Aula 14.5)

	panelUsers    map[string]panel.User    // usuários locais do painel, pelo nome
	panelSessions map[string]panel.Session // sessões do painel, pelo hash do segredo (como texto)

	audit       []AuditEvent // trilha de auditoria (Aula 15.13), na ordem de gravação
	auditSeq    int64
	security    []SecurityEvent // docs/siem.md
	securitySeq int64
	siem        *SIEMState

	offers     map[string]SelfServiceOffer // autoatendimento (Aula 17.1), por programa
	ssRequests []SelfServiceRequest        // pedidos que esperam a TI (Aula 18.3), ID = posição + 1
	ssSuggest  []SelfServiceSuggestion     // sugestões de programa do autoatendimento, ID = posição + 1

	notified map[string]time.Time // avisos por e-mail mandados (Aula 18.6), pela chave

	assets map[string]PanelAsset // arquivos do painel (Aula 19.1): o logotipo

	settings map[string]Setting // parâmetros mudados pela tela (Aula 19.2)

	biosPasswords []BIOSPassword                // guarda da senha da BIOS (Aula 21.4), ID = posição + 1
	biosFleet     map[string]BIOSFleetPassword  // a senha padrão de cada fabricante (docs/bios-senha.md, seção 10)
	biosMinimums  map[string]BIOSMinimum        // docs/bios-versoes.md
	biosHolds     map[[2]string]biosauto.Hold   // docs/bios-rotacao.md: por tipo e escopo
	biosChanges   []BIOSChange                  // docs/bios-mudancas.md
	macSupport    map[string]MacSupportPassword // a de hoje da conta de suporte dos Macs (macsupport.go)
	perfData      *memPerf                      // desempenho e alertas (docs/monitoramento.md)
	wakeRequests  []WakeRequest                 // pedidos de ligar pela rede (Aula 22.2), ID = posição + 1

	floorLocations map[FloorKey]string
	locations      []AssetLocation // localização do patrimônio (Aula 23.6)
	// Prédios com ID estável, janelas por prédio e alvos das campanhas por localização (buildings.go).
	buildings       []Building
	buildingSeq     int64
	buildingWindows map[int64]BuildingWindow
	campaignTargets map[int64][]campaign.Target
	assetImports    []AssetImport
	assetSeq        int64

	bundles   []ScriptBundle // bundles de script (Aula 23.8)
	bundleSeq int64

	discCredential DiscoveryCredential
	discInstalls   map[string]DiscoveryInstall
	discRanges     []DiscoveryRange // descoberta de rede (Aula 23.7)
	discHosts      []DiscoveryHost
	discRuns       []DiscoveryRun
	discSeq        int64
}

type memMachine struct {
	capabilities       []string // o que o agente anunciou no último check-in
	checkinRelay       *bool    // o último check-in chegou pelo relé (docs/rele.md)
	inventory          *protocol.InventoryReport
	inventoryChangedAt time.Time
	scan               *protocol.PatchScanReport
	sourceOK           map[string]time.Time // Aula 16.2: a última busca em que cada fonte respondeu
	scanReceivedAt     time.Time
	firstSeenAt        time.Time
	lastSeenAt         time.Time
	agentVersion       string
	retiredAt          time.Time // zero: na frota
	retiredReason      string
	retiredBy          string
	checkinTLS         *bool                  // Aula 9.2; nil até o primeiro check-in
	state              *protocol.MachineState // Aula 12.1; só o último
	stateAt            time.Time
	checkinAddr        string
	tokenID            int64 // o token com que ela se registrou
}

type memKeys struct {
	id   string
	keys identity.Keys
}

type memToken struct {
	identity.EnrollmentToken
	hash   []byte
	copies [][]byte // CopyEnrollmentToken
}

// NewMemory cria um armazenamento vazio.
func NewMemory() *Memory {
	return &Memory{
		machines:    map[string]*memMachine{},
		credentials: map[string]string{},
		now:         func() time.Time { return time.Now().UTC() },
	}
}

// machine devolve o registro da máquina, criando-o se preciso. Chamar com o lock de escrita.
func (m *Memory) machine(id string) *memMachine {
	mm := m.machines[id]
	if mm == nil {
		mm = &memMachine{firstSeenAt: m.now()}
		m.machines[id] = mm
	}
	return mm
}

// SaveInventory grava o relatório se o hash for diferente do último da máquina.
// Devolve true se gravou, false se nada mudou. Nos dois casos, a máquina foi vista agora.
func (m *Memory) SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	mm := m.machine(id)
	now := m.now()
	mm.lastSeenAt = now
	if mm.inventory != nil && mm.inventory.Hash == rep.Hash {
		return false, nil
	}
	mm.inventory = &rep
	mm.inventoryChangedAt = now
	return true, nil
}

// LatestInventory devolve o último inventário guardado da máquina.
func (m *Memory) LatestInventory(ctx context.Context, id string) (protocol.InventoryReport, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mm := m.machines[id]
	if mm == nil || mm.inventory == nil {
		return protocol.InventoryReport{}, false, nil
	}
	return *mm.inventory, true, nil
}

// SaveScan grava a última busca de atualizações da máquina.
func (m *Memory) SaveScan(ctx context.Context, id string, rep protocol.PatchScanReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.machine(id)
	now := m.now()
	mm.lastSeenAt = now
	mm.scan = &rep
	mm.scanReceivedAt = now
	for _, s := range rep.Scans {
		if s.Missing != nil {
			if mm.sourceOK == nil {
				mm.sourceOK = map[string]time.Time{}
			}
			mm.sourceOK[s.Source] = rep.ScannedAt.UTC()
		}
	}
	return nil
}

// LatestScan devolve a última busca guardada da máquina.
func (m *Memory) LatestScan(ctx context.Context, id string) (protocol.PatchScanReport, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mm := m.machines[id]
	if mm == nil || mm.scan == nil {
		return protocol.PatchScanReport{}, false, nil
	}
	return *mm.scan, true, nil
}

// Machines resume as máquinas da frota (sem as aposentadas), em ordem de ID.
func (m *Memory) Machines(ctx context.Context) ([]protocol.MachineSummary, error) {
	list := m.summaries(false)
	out := make([]protocol.MachineSummary, len(list))
	for i, r := range list {
		out[i] = r.MachineSummary
	}
	return out, nil
}

// summaries monta o resumo das máquinas ativas ou das aposentadas.
func (m *Memory) summaries(retired bool) []RetiredMachine {
	m.mu.RLock()
	defer m.mu.RUnlock()

	list := make([]RetiredMachine, 0, len(m.machines))
	for id, mm := range m.machines {
		if mm.retiredAt.IsZero() == retired {
			continue
		}
		s := protocol.MachineSummary{ID: id, LastSeenAt: mm.lastSeenAt, AgentVersion: mm.agentVersion}
		if mm.checkinTLS != nil {
			v := *mm.checkinTLS
			s.CheckinTLS = &v
		}
		if mm.inventory != nil {
			s.Hostname = mm.inventory.OS.Hostname
			s.OSName = mm.inventory.OS.Name
			s.OSVersion = mm.inventory.OS.Version
			s.InventoryHash = mm.inventory.Hash
			t := mm.inventoryChangedAt
			s.InventoryChangedAt = &t
		}
		if mm.scan != nil {
			t := mm.scanReceivedAt
			s.ScanReceivedAt = &t
			if mm.scan.Reboot != nil {
				s.RebootPending = mm.scan.Reboot.Pending
			}
		}
		list = append(list, RetiredMachine{MachineSummary: s, RetiredAt: mm.retiredAt, Reason: mm.retiredReason, RetiredBy: mm.retiredBy})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

// CheckIn registra o contato periódico e diz se o inventário atual tem o hash informado.
func (m *Memory) CheckIn(ctx context.Context, id, agentVersion, inventoryHash string, viaTLS bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.machines[id]
	if mm == nil {
		return false, fmt.Errorf("máquina %s desconhecida", id)
	}
	mm.lastSeenAt = m.now()
	mm.agentVersion = agentVersion
	mm.checkinTLS = &viaTLS
	return mm.inventory != nil && mm.inventory.Hash == inventoryHash, nil
}

// CheckinTLS diz por qual canal chegou o último check-in (nil: nenhum ainda).
func (m *Memory) CheckinTLS(ctx context.Context, id string) (*bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if mm := m.machines[id]; mm != nil && mm.checkinTLS != nil {
		v := *mm.checkinTLS
		return &v, nil
	}
	return nil, nil
}

// CreateEnrollmentToken guarda um token novo (só o hash) e devolve o ID dele.
func (m *Memory) CreateEnrollmentToken(ctx context.Context, hash []byte, note string, expiresAt time.Time, maxUses int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &memToken{hash: hash, EnrollmentToken: identity.EnrollmentToken{
		ID: int64(len(m.tokens) + 1), Note: note, CreatedAt: m.now(), ExpiresAt: expiresAt.UTC(), MaxUses: maxUses,
	}}
	m.tokens = append(m.tokens, t)
	return t.ID, nil
}

// CopyEnrollmentToken, na memória.
func (m *Memory) CopyEnrollmentToken(_ context.Context, id int64, hash []byte, _ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		if t.ID == id && t.RevokedAt == nil {
			t.copies = append(t.copies, hash)
			return true, nil
		}
	}
	return false, nil
}

// EnrollmentTokens lista os tokens, do mais novo para o mais antigo.
func (m *Memory) EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]identity.EnrollmentToken, 0, len(m.tokens))
	for i := len(m.tokens) - 1; i >= 0; i-- {
		list = append(list, m.tokens[i].EnrollmentToken)
	}
	return list, nil
}

// RevokeEnrollmentToken revoga um token. Devolve false se o ID não existe.
func (m *Memory) RevokeEnrollmentToken(ctx context.Context, id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		if t.ID == id {
			if t.RevokedAt == nil {
				now := m.now()
				t.RevokedAt = &now
			}
			return true, nil
		}
	}
	return false, nil
}

// Enroll consome um uso do token, registra a máquina e cria os alertas de identidade.
func (m *Memory) Enroll(ctx context.Context, tokenHash []byte, nm identity.NewMachine) ([]protocol.IdentityLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var tok *memToken
	for _, t := range m.tokens {
		if bytes.Equal(t.hash, tokenHash) || slices.ContainsFunc(t.copies, func(h []byte) bool { return bytes.Equal(h, tokenHash) }) {
			tok = t
		}
	}
	if tok == nil {
		return nil, identity.UnknownToken()
	}
	if err := tok.Refuses(m.now()); err != nil {
		return nil, err
	}
	if _, exists := m.machines[nm.ID]; exists {
		return nil, fmt.Errorf("ID de máquina repetido: %s", nm.ID)
	}
	tok.Uses++
	now := m.now()
	tok.LastUseAt = &now
	m.machine(nm.ID).lastSeenAt = now
	m.machine(nm.ID).agentVersion, m.machine(nm.ID).tokenID = nm.AgentVersion, tok.ID
	m.credentials[string(nm.CredentialHash)] = nm.ID

	links := []protocol.IdentityLink{}
	for _, c := range m.keys {
		if rel, ok := identity.Relation(nm.Keys, c.keys); ok {
			l := protocol.IdentityLink{ID: int64(len(m.links) + 1), MachineID: nm.ID, RelatedMachineID: c.id, Relation: rel, CreatedAt: now}
			m.links = append(m.links, l)
			links = append(links, l)
		}
	}
	m.keys = append(m.keys, memKeys{id: nm.ID, keys: nm.Keys})
	m.enrolled(nm)
	return links, nil
}

// IdentityLinks lista os alertas de identidade, do mais antigo para o mais novo.
func (m *Memory) IdentityLinks(ctx context.Context) ([]protocol.IdentityLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]protocol.IdentityLink{}, m.links...), nil
}

// MachineByCredential devolve a máquina dona da credencial.
func (m *Memory) MachineByCredential(ctx context.Context, credentialHash []byte) (string, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.credentials[string(credentialHash)]
	if mm := m.machines[id]; ok && mm != nil && !mm.retiredAt.IsZero() {
		return "", false, nil // aposentada: a credencial não vale (Aula 7.5)
	}
	return id, ok, nil
}

// SetClock troca o relógio da memória (os testes: o último contato das máquinas).
func (m *Memory) SetClock(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}
