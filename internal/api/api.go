// Package api implementa a API REST do patchd-server.
//
// Rotas do agente (Aula 4.3): o registro (/api/v1/enroll) exige um token de enrollment;
// os envios (/api/v1/agent/...) exigem a credencial da máquina, e a máquina é a dona da
// credencial, nunca um ID vindo da URL.
//
// Painel (Aula 7.2): /painel/entrar abre uma sessão (cookie patchd_sessao) e as rotas de
// leitura (/api/v1/machines..., /api/v1/identity-links) exigem a sessão. Sem TLS (Aula
// 9.1), a senha e o cookie trafegam em texto claro: a porta fica restrita a 127.0.0.1.
package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/bioslegacy"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/canal"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/descoberta"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/installomator"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/oidc"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/perfeval"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/srvhealth"
	"github.com/tasantiago/patchd/internal/standardization"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/tela"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/window"
	"github.com/tasantiago/patchd/internal/wucache"
)

// Store é o armazenamento de que a API precisa. Definido aqui, onde é usado: qualquer
// tipo com estes métodos serve (a memória, o PostgreSQL, um fake de teste).
type Store interface {
	StandardizationPolicies(context.Context) ([]store.StandardizationPolicy, error)
	// Os programas de terceiros incluídos pelo painel (customapps.go).
	CustomApps(ctx context.Context) ([]store.CustomApp, error)
	SaveCustomApp(ctx context.Context, a store.CustomApp) error
	DeleteCustomApp(ctx context.Context, id string) (bool, error)
	// A fonte do instalador de cada programa (tpsource.go).
	InstallerSources(ctx context.Context) ([]store.InstallerSource, error)
	SaveInstallerSource(ctx context.Context, s store.InstallerSource) error
	DeleteInstallerSource(ctx context.Context, app string) (bool, error)
	SaveStandardizationPolicy(context.Context, store.StandardizationPolicy) (int64, error)
	DeleteStandardizationPolicy(context.Context, int64, int64) error
	JoinStandardization(ctx context.Context, machine string, policies []int64, by string) ([]string, error)
	WithStandardizationLock(context.Context, string, func(context.Context) error) (bool, error)
	StandardizationJobs(context.Context, string, time.Time) (map[string]store.JobRow, int, error)
	SaveStandardizationState(context.Context, store.StandardizationState) error
	StandardizationStates(ctx context.Context, machineID string) ([]store.StandardizationState, error)
	ReportStandardization(context.Context, string, string, protocol.StandardizationResult, time.Time) error
	MergeMachines(context.Context, string, string, string, store.AuditEvent) error
	MachineMergeMembers(context.Context, string) ([]store.MachineMerge, error)
	MachineReportHistory(context.Context, string, string, int64) ([]store.MachineReportRecord, error)
	MachineReportByID(context.Context, string, string, int64) (json.RawMessage, error)
	SaveInventory(ctx context.Context, machineID string, rep protocol.InventoryReport) (stored bool, err error)
	LatestInventory(ctx context.Context, machineID string) (protocol.InventoryReport, bool, error)
	// MachinePlatform: o sistema do inventário atual, sem ler o relatório (a padronização).
	MachinePlatform(ctx context.Context, machineID string) (string, bool, error)
	SaveScan(ctx context.Context, machineID string, rep protocol.PatchScanReport) error
	LatestScan(ctx context.Context, machineID string) (protocol.PatchScanReport, bool, error)
	LatestScans(ctx context.Context, ids []string) (map[string]protocol.PatchScanReport, error)
	MacCount(ctx context.Context) (int, error)
	LinuxCount(ctx context.Context) (int, error)
	// Autoatendimento (Aula 17.1).
	SelfServiceOffers(ctx context.Context) ([]store.SelfServiceOffer, error)
	SetSelfServiceOffer(ctx context.Context, o store.SelfServiceOffer) error
	DeleteSelfServiceOffer(ctx context.Context, app string) (bool, error)
	// Pedidos que esperam a TI (Aula 18.3).
	CreateSelfServiceRequest(ctx context.Context, q store.SelfServiceRequest) (int64, error)
	SelfServiceRequests(ctx context.Context, f store.RequestFilter) ([]store.SelfServiceRequest, error)
	SelfServiceRequestByID(ctx context.Context, id int64) (store.SelfServiceRequest, bool, error)
	DecideSelfServiceRequest(ctx context.Context, id int64, state, by, note string, jobID int64, at time.Time) error
	ExpireSelfServiceRequests(ctx context.Context, before, now time.Time) (int64, error)
	// Sugestões de programa (docs/operacao.md, "Sugestões de programa").
	CreateSelfServiceSuggestion(ctx context.Context, s store.SelfServiceSuggestion) (int64, error)
	SelfServiceSuggestions(ctx context.Context, f store.SuggestionFilter) ([]store.SelfServiceSuggestion, error)
	SelfServiceSuggestionByID(ctx context.Context, id int64) (store.SelfServiceSuggestion, bool, error)
	AnswerSelfServiceSuggestion(ctx context.Context, id int64, state, by, note string, at time.Time) error
	// Guarda da senha da BIOS (Aula 21.4).
	CreateBIOSPassword(ctx context.Context, b store.BIOSPassword) (store.BIOSPassword, bool, error)
	BIOSPasswords(ctx context.Context, machineID string) ([]store.BIOSPassword, error)
	BIOSPasswordByID(ctx context.Context, id int64) (store.BIOSPassword, bool, error)
	MarkBIOSRevealed(ctx context.Context, id int64, by string, at time.Time) error
	AttachBIOSJob(ctx context.Context, id, jobID int64, at time.Time) (bool, error)                            // Aula 21.5
	SettleBIOSPassword(ctx context.Context, id, jobID int64, state, result string, at time.Time) (bool, error) // Aula 21.5
	ResolveBIOSPassword(ctx context.Context, id int64, newValid bool, result string, at time.Time) (bool, error)
	// Desempenho e alertas (docs/monitoramento.md).
	SavePerf(ctx context.Context, machineID string, samples []protocol.PerfSample, policy protocol.MonitorPolicy, now time.Time) ([]perfeval.Change, error)
	// Ligar pela rede (docs/wake-on-lan.md, Aula 22.2).
	WakeRelayHosts(ctx context.Context, exclude string, since time.Time) ([]store.WakeHost, error)
	CreateWakeRequest(ctx context.Context, r store.WakeRequest) (int64, error)
	WakeRequests(ctx context.Context, machineID string, limit int) ([]store.WakeRequest, error)
	MarkWakeSent(ctx context.Context, jobID int64, relay string, at time.Time) (bool, error)
	MarkWakeAnswered(ctx context.Context, machineID string, at time.Time) error
	PerfSamples(ctx context.Context, machineID string, since time.Time) ([]protocol.PerfSample, error)
	PerfHourly(ctx context.Context, machineID string, since time.Time) ([]store.PerfHour, error)
	PerfAlerts(ctx context.Context, f store.PerfAlertFilter) ([]store.PerfAlert, error)
	AckPerfAlert(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	AckPerfAlerts(ctx context.Context, ids []int64, by, note string, at time.Time) (int, error)   // em lote
	ClosePerfAlerts(ctx context.Context, ids []int64, by, note string, at time.Time) (int, error) // fechar à mão, em lote
	PerfAlertCounts(ctx context.Context) (open, unacked int, err error)
	// Dashboards ao vivo (live.go, Fase 8).
	LiveFleet(ctx context.Context, now time.Time, window time.Duration) (store.LiveFleet, error)
	LivePerfSeries(ctx context.Context, since time.Time) ([]store.LivePerfPoint, error)
	LivePerfLatest(ctx context.Context, since time.Time) ([]store.LiveLatest, error)
	LiveJobsPerHour(ctx context.Context, since time.Time) ([]store.LiveJobsHour, error)
	LiveJobsFinished(ctx context.Context, since time.Time, limit int) ([]store.JobRow, error)
	// A senha padrão de cada fabricante (docs/bios-senha.md, seção 10).
	BIOSFleet(ctx context.Context) ([]store.BIOSFleetRow, error)                                              // a senha da BIOS em lote (docs/bios-senha.md, seção 12)
	BIOSFleetSettings(ctx context.Context, pattern, strip string) (map[string]store.BIOSFleetSettings, error) // o padrão da BIOS
	BIOSSettingNames(ctx context.Context) (map[string]int, error)                                             // docs/bios-config.md, seção 13
	BootFleet(ctx context.Context, capability string) (map[string]store.BootFleetRow, error)                  // docs/bios-inicializacao.md
	BIOSFleetPasswords(ctx context.Context) ([]store.BIOSFleetPassword, error)
	SetBIOSFleetPassword(ctx context.Context, b store.BIOSFleetPassword) error
	DeleteBIOSFleetPassword(ctx context.Context, vendor string) (bool, error)
	// KeyStats: as chaves de jobs e de release aceitas pela frota (Aula 20.7).
	KeyStats(ctx context.Context, since time.Time) (store.KeyStats, error)
	// SourceFailures: as fontes que falharam na busca atual (Aula 16.2); machineID vazio = todas.
	SourceFailures(ctx context.Context, machineID string) ([]store.SourceFailure, error)
	Machines(ctx context.Context) ([]protocol.MachineSummary, error)
	// Enroll consome um uso do token e registra a máquina; token inválido devolve
	// um erro que satisfaz errors.Is(err, identity.ErrEnrollmentRejected).
	// Também cria os alertas de identidade contra as máquinas já conhecidas e os devolve.
	Enroll(ctx context.Context, tokenHash []byte, m identity.NewMachine) ([]protocol.IdentityLink, error)
	MachineByCredential(ctx context.Context, credentialHash []byte) (machineID string, found bool, err error)
	IdentityLinks(ctx context.Context) ([]protocol.IdentityLink, error)
	// CheckIn registra o contato periódico (e o canal: TLS ou não, Aula 9.2) e diz se o
	// inventário atual tem o hash informado.
	CheckIn(ctx context.Context, machineID, agentVersion, inventoryHash string, viaTLS bool) (inventoryKnown bool, err error)
	// CheckInAll: o check-in inteiro (contato, canal, relé, capacidades, estado, endereço e a
	// resposta ao "ligar pela rede") numa ida ao banco.
	CheckInAll(ctx context.Context, machineID string, c store.Checkin) (inventoryKnown bool, err error)
	// Perguntas ao parque (jobs.TypeQuery).
	CreateQuestion(ctx context.Context, q store.Question) (int64, error)
	SetQuestionMachines(ctx context.Context, id int64, n int) error
	Questions(ctx context.Context, limit int) ([]store.Question, error)
	Question(ctx context.Context, id int64) (store.Question, bool, error)
	QuestionJobs(ctx context.Context, id int64) ([]store.QuestionJob, error)
	LastAnswer(ctx context.Context, machineID, sensor string) (store.Question, store.QuestionJob, bool, error)
	// Perguntas em lista (as que olham cada usuário da máquina): os itens de cada resposta.
	MachinesWithCapability(ctx context.Context, capability string) ([]string, error)
	EnrolledAt(ctx context.Context, ids []string) (map[string]time.Time, error)
	siem.Store
	RecordSecurity(ctx context.Context, e store.SecurityEvent) error
	// A segurança dos dispositivos (docs/seguranca-dispositivos.md).
	Posture(ctx context.Context, machineID string) (store.MachinePosture, bool, error)
	Postures(ctx context.Context) ([]store.MachinePosture, error)
	SavePosture(ctx context.Context, m store.MachinePosture, events []store.PostureEvent) error
	TouchPosture(ctx context.Context, machineID string, at time.Time) error
	PostureEvents(ctx context.Context, f store.PostureEventFilter) ([]store.PostureEvent, error)
	// O diagnóstico do atendimento (docs/diagnostico.md).
	SaveDiagnosis(ctx context.Context, d store.MachineDiagnosis) error
	Diagnostics(ctx context.Context, machineID string) ([]store.MachineDiagnosis, error)
	SaveQuestionItems(ctx context.Context, jobID int64, machineID string, items []protocol.AnswerItem) error
	QuestionItemGroups(ctx context.Context, id int64, q store.QuestionItemQuery) ([]store.QuestionItemGroup, int, error)
	QuestionItemTotals(ctx context.Context, id int64) (store.QuestionItemTotals, error)
	QuestionItems(ctx context.Context, id int64, key string, limit int) ([]store.QuestionItem, int, error)
	EachQuestionItem(ctx context.Context, id int64, fn func(store.QuestionItem) error) error
	SetCheckinRelay(ctx context.Context, id string, relay bool) error // docs/rele.md
	CheckinRelay(ctx context.Context, id string) (*bool, error)
	MachinesOnRelay(ctx context.Context) ([]string, error)
	SetMachineCapabilities(ctx context.Context, id string, caps []string) error                      // fechar o programa com aviso
	MarkJobsUnblocked(ctx context.Context, machineID string, ids []int64, at time.Time) (int, error) // tentar assim que fechar
	// CheckinTLS diz por qual canal chegou o último check-in (nil: nenhum desde a Aula 9.2).
	CheckinTLS(ctx context.Context, machineID string) (*bool, error)
	// Rede e discos do último check-in, e o endereço de onde ele veio (Aula 12.1).
	SaveHostState(ctx context.Context, machineID string, state *protocol.MachineState, addr string) error
	HostState(ctx context.Context, machineID string) (store.HostState, bool, error)
	// Lista de Equipamentos (Aula 12.2).
	InventoryList(ctx context.Context) ([]store.InventoryRow, error)
	// Os serviços do antivírus (antivirusalerts.go).
	ServiceReadings(ctx context.Context) ([]store.ServiceReading, error)
	SoftwareNamed(ctx context.Context, machines, pieces []string) (map[string]string, error)
	SaveAntivirusCheck(ctx context.Context, found []store.AntivirusFinding, fixed, out []string, now time.Time, confirm time.Duration) (opened, closed int, err error)
	AntivirusAlerts(ctx context.Context, f store.AntivirusFilter) ([]store.AntivirusAlert, error)
	AntivirusCounts(ctx context.Context) (open, unacked int, err error)
	AckAntivirusAlerts(ctx context.Context, ids []int64, by, note string, at time.Time) (int, error)
	// Programas instalados no parque (programs.go).
	FleetSoftware(ctx context.Context) ([]store.SoftwareRow, error)
	// MacPrograms: os programas da pasta Aplicativos dos Macs (incluir programa de Mac).
	MacPrograms(ctx context.Context) ([]store.MacProgramRow, error)
	SoftwareInstalls(ctx context.Context, osFamily string, names []string, publisher string) ([]store.SoftwareInstall, error)
	// "Avise quando ligar", do robô (telegram_ops.go).
	WatchReturn(ctx context.Context, w store.TelegramReturnWatch) (bool, error)
	ReturnWatches(ctx context.Context) ([]store.TelegramReturnWatch, error)
	UnwatchReturn(ctx context.Context, machineID string, telegramID int64) error
	// Anotações da máquina (timeline.go).
	AddMachineNote(ctx context.Context, n store.MachineNote) (int64, bool, error)
	MachineNotes(ctx context.Context, machineID string) ([]store.MachineNote, error)
	PinMachineNote(ctx context.Context, machineID string, id int64, pinned bool) (bool, error)
	RemoveMachineNote(ctx context.Context, machineID string, id int64, by string, at time.Time) (bool, error)
	// Provisionamento de computadores (docs/provisionamento.md).
	SaveProvisionImage(ctx context.Context, i provision.Image) (int64, bool, error)
	ProvisionRevisions(ctx context.Context, image int64) ([]provision.Revision, error)
	ProvisionImages(ctx context.Context) ([]provision.Image, error)
	CreateProvisionOrder(ctx context.Context, o provision.Order, detail string) (int64, error)
	UpdateProvisionOrder(ctx context.Context, o provision.Order, detail, by string) (bool, error)
	CancelProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	AuthorizeProvisionOrder(ctx context.Context, id int64, seen time.Time, by, detail string, disks []provision.Disk, at, expires time.Time) (bool, error)
	ArriveProvisionOrder(ctx context.Context, id int64, machineID, by, detail string, at time.Time) (bool, error)
	DeliverProvisionOrder(ctx context.Context, o provision.Order, d provision.Delivery) (bool, error)
	RevokeProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	ProvisionOrders(ctx context.Context, f store.ProvisionFilter) ([]provision.Order, error)
	CreateProvisionToken(ctx context.Context, order int64, hash []byte, note string, expires time.Time, uses int) (int64, error)
	RevokeProvisionTokens(ctx context.Context, order int64) error
	ProvisionOrderByToken(ctx context.Context, machineID string) (int64, error)
	StageProvisionOrder(ctx context.Context, hash []byte, s provision.Signal, at time.Time) (id int64, answer string, known bool, err error)
	ReleaseProvisionWipe(ctx context.Context, id int64, by string, at time.Time) (bool, error)
	ProvisionPlaybook(ctx context.Context) (provision.Playbook, error)
	// A instalação pela ISO (docs/provisionamento-iso.md).
	ProvisionSequences(ctx context.Context) ([]provision.Sequence, error)
	SaveProvisionSequence(ctx context.Context, s provision.Sequence) (int64, error)
	ProvisionShares(ctx context.Context) ([]provision.Share, error)
	SaveProvisionShare(ctx context.Context, s provision.Share) (int64, error)
	ChooseProvisionDisk(ctx context.Context, order int64, d provision.Disk, at time.Time) (bool, error)
	SaveProvisionPlaybook(ctx context.Context, b provision.Playbook) error
	TickProvisionSteps(ctx context.Context, id int64, on, off []string, by string, at time.Time) (string, error)
	SetProvisionPost(ctx context.Context, id int64, c provision.ChannelPost) error
	ProvisionEvents(ctx context.Context, order int64) ([]provision.Event, error)
	ProvisionAttempts(ctx context.Context) (map[int64]provision.Attempt, error)
	// Computadores roubados, perdidos ou não localizados (missing.go).
	OpenMissingCase(ctx context.Context, c store.MissingCase) (int64, bool, error)
	CloseMissingCase(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	MissingCases(ctx context.Context, f store.MissingFilter) ([]store.MissingCase, error)
	AddMissingSighting(ctx context.Context, machineID string, s store.MissingSighting) error
	MissingSightings(ctx context.Context, f store.SightingFilter) ([]store.MissingSighting, error)
	// Computadores isolados da rede (isolate.go).
	SaveIsolation(ctx context.Context, i store.Isolation) (int64, bool, error)
	ReportIsolation(ctx context.Context, machineID string, r *store.IsolationReport, at time.Time) error
	ReleaseIsolation(ctx context.Context, machineID, by string, at time.Time) (bool, error)
	EndIsolation(ctx context.Context, machineID string, jobID int64, how, detail string, unseen bool, at time.Time) (bool, error)
	Isolations(ctx context.Context, f store.IsolationFilter) ([]store.Isolation, error)
	// A senha do administrador local (localadmin.go).
	CreateLocalAdmin(ctx context.Context, l store.LocalAdminPassword) (int64, bool, error)
	AttachLocalAdminJob(ctx context.Context, id, jobID int64) (bool, error)
	SettleLocalAdmin(ctx context.Context, id, jobID int64, state, result string, at time.Time) (bool, error)
	LocalAdminPasswords(ctx context.Context, machineID string) ([]store.LocalAdminPassword, error)
	LocalAdminLatest(ctx context.Context) ([]store.LocalAdminPassword, error)
	MarkLocalAdminRevealed(ctx context.Context, id int64, by string, at, rotate time.Time) error
	AttachLocalAdminOn(ctx context.Context, id, jobID int64) error
	OpenSupportIncident(ctx context.Context, i store.SupportIncident) (bool, error)
	UpdateSupportIncident(ctx context.Context, i store.SupportIncident) error
	SupportIncidents(ctx context.Context, f store.SupportIncidentFilter) ([]store.SupportIncident, error)
	// As exceções por computador (docs/excecoes.md).
	GrantException(ctx context.Context, x store.MachineException) (int64, error)
	EndException(ctx context.Context, id int64, by, reason string, at time.Time) (bool, error)
	UseException(ctx context.Context, id int64, by string, at time.Time) error
	Exceptions(ctx context.Context, f store.ExceptionFilter) ([]store.MachineException, error)
	SupportUnwatched(ctx context.Context, account string) ([]string, error)
	LocalAdminRevealedDue(ctx context.Context, now, seen time.Time) ([]string, error)
	MacSupportPassword(ctx context.Context, account string) (store.MacSupportPassword, bool, error)
	SetMacSupportPassword(ctx context.Context, m store.MacSupportPassword) error
	DeleteMacSupportPassword(ctx context.Context, account string) (bool, error)
	// As chaves do FileVault dos Macs (docs/filevault.md).
	AddDiskKey(ctx context.Context, k store.DiskKey) (added bool, err error)
	DiskKeys(ctx context.Context, machineID string) ([]store.DiskKey, error)
	ActiveDiskKeys(ctx context.Context) ([]store.DiskKey, error)
	MarkDiskKeyChecked(ctx context.Context, machineID string, id int64, opens bool, at time.Time) error
	MarkDiskKeyRevealed(ctx context.Context, id int64, by string, at time.Time) error
	// O segundo fator do login do painel (secondfactor.go).
	PanelFactor(ctx context.Context, source, username string) (store.PanelFactor, bool, error)
	PanelFactors(ctx context.Context) ([]store.PanelFactor, error)
	SavePanelFactor(ctx context.Context, f store.PanelFactor) error
	SetPanelFactorCodes(ctx context.Context, source, username string, codes []string) (bool, error)
	UsePanelFactorStep(ctx context.Context, source, username string, step int64, at time.Time) (bool, error)
	UsePanelFactorCode(ctx context.Context, source, username, hash string, at time.Time) (int, bool, error)
	DeletePanelFactor(ctx context.Context, source, username string) (bool, error)
	// As iscas contra sequestro de arquivos (baits.go).
	SaveBaitHits(ctx context.Context, machineID string, hits []protocol.BaitHit, at time.Time) (int, error)
	BaitHits(ctx context.Context, f store.BaitFilter) ([]store.BaitHit, error)
	// Os pen drives vistos nos computadores (pendrives.go).
	SaveUSBDevices(ctx context.Context, machineID string, l []protocol.USBDevice) error
	USBDevices(ctx context.Context, f store.USBFilter) ([]store.USBDevice, error)
	CreateTempAdmin(ctx context.Context, t store.TempAdmin) (int64, error) // docs/admin-temporario.md
	TempAdmins(ctx context.Context, f store.TempAdminFilter) ([]store.TempAdmin, error)
	UpdateTempAdmin(ctx context.Context, t store.TempAdmin, was string) (bool, error)
	SaveExperience(ctx context.Context, m store.MachineExperience) error // docs/lentidao.md
	aftereffect.Store                                                    // as leituras das quedas, quando começaram e o que foi instalado
	// Pedidos de ajuda (helpdesk.go).
	CreateHelpTicket(ctx context.Context, t helpdesk.Ticket) (int64, error)
	HelpTicket(ctx context.Context, id int64) (helpdesk.Ticket, []helpdesk.Event, bool, error)
	HelpEvents(ctx context.Context, ids []int64) ([]helpdesk.Event, error)
	HelpCanned(ctx context.Context) ([]helpdesk.Canned, error)
	AddHelpCanned(ctx context.Context, c helpdesk.Canned, by string, at time.Time) (int64, error)
	DeleteHelpCanned(ctx context.Context, id int64) (bool, error)
	// Os avisos da TI na Central (notices.go).
	AddUserNotice(ctx context.Context, n store.UserNotice) (int64, error)
	ActiveUserNotices(ctx context.Context, now time.Time) ([]store.UserNotice, error)
	UserNotices(ctx context.Context, limit int) ([]store.UserNotice, error)
	EndUserNotice(ctx context.Context, id int64, by string, at time.Time) (bool, error)
	// Os sistemas da instituição que o servidor confere (systems.go).
	Systems(ctx context.Context) ([]store.System, error)
	SaveSystem(ctx context.Context, s store.System) (int64, error)
	SetSystemMaintenance(ctx context.Context, id int64, m *store.Maintenance, by string, at time.Time) error
	DeleteSystem(ctx context.Context, id int64) (bool, error)
	SaveSystemChecks(ctx context.Context, list []store.SystemCheck) error
	SystemOutages(ctx context.Context, since time.Time, limit int) ([]store.SystemOutage, error)
	HelpEventsOf(ctx context.Context, kinds []string, since time.Time, limit int) ([]helpdesk.Event, error)
	HelpTickets(ctx context.Context, f store.HelpFilter) ([]helpdesk.Ticket, error)
	SaveHelpTicket(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event) error
	Printers(ctx context.Context) ([]store.Printer, error)
	PrinterCount(ctx context.Context, goos string) (int, error)
	SavePrinters(ctx context.Context, list []store.Printer) error
	DeletePrinter(ctx context.Context, id int64) (bool, error)
	NoteMachinePeople(ctx context.Context, machineID string, people []store.PersonSeen, now time.Time) error
	People(ctx context.Context) ([]store.Person, error)
	MachinesOfAccount(ctx context.Context, account string) ([]store.MachinePerson, error)
	MachinesWithError(ctx context.Context, code string, since time.Time) (int, error)
	JobsEnded(ctx context.Context, states []string, from, to time.Time) ([]store.JobRow, error) // docs/resumo.md
	JobTallies(ctx context.Context, from, to time.Time) ([]store.JobTally, error)               // docs/relatorio-do-mes.md
	MachinesDone(ctx context.Context, types []string, from, to time.Time) (int, error)
	MachinesRestarting(ctx context.Context, since time.Time) ([]string, error)
	FleetMoves(ctx context.Context, from, to time.Time) (in, out int, first time.Time, err error)
	FleetHardware(ctx context.Context) (map[string]store.MachineHardware, error)
	// As versões da BIOS (docs/bios-versoes.md).
	BIOSMinimums(ctx context.Context) ([]store.BIOSMinimum, error)
	// O que mudou na BIOS (docs/bios-mudancas.md).
	AddBIOSChanges(ctx context.Context, machineID string, at time.Time, changes []bioschange.Change) error
	BIOSChanges(ctx context.Context, f store.BIOSChangeFilter) ([]store.BIOSChange, error)
	BIOSHolds(ctx context.Context, kind string) ([]biosauto.Hold, error)
	BIOSSettingsBy(ctx context.Context, by string, since time.Time) ([]store.JobRow, error)
	HoldBIOSAuto(ctx context.Context, kind string, s biosauto.Stop, at time.Time) (bool, error)
	ResumeBIOSAuto(ctx context.Context, kind, scope, by string, at time.Time) (bool, error)
	// A senha da BIOS que ficou no registro de antes (docs/bios-senha.md, seção 13).
	InheritBIOSPassword(ctx context.Context, b store.BIOSPassword) (store.BIOSPassword, bool, error)
	// A senha da BIOS que o técnico digita (docs/bios-senha.md, seção 15).
	ProvisionBIOS(ctx context.Context, order int64) (store.ProvisionBIOS, bool, error)
	CreateProvisionBIOS(ctx context.Context, b store.ProvisionBIOS, from int64) (store.ProvisionBIOS, bool, error)
	ReusableProvisionBIOS(ctx context.Context, order int64) (store.ProvisionBIOS, bool, error)
	OpenProvisionBIOS(ctx context.Context, machineID string) ([]store.ProvisionBIOS, error)
	AdoptProvisionBIOS(ctx context.Context, order int64, b store.BIOSPassword) (store.BIOSPassword, bool, error)
	CloseProvisionBIOS(ctx context.Context, order int64, at time.Time) error
	SetBIOSMinimum(ctx context.Context, m store.BIOSMinimum) error
	DeleteBIOSMinimum(ctx context.Context, model string) (bool, error)
	HealthReadings(ctx context.Context, since time.Time) ([]store.MachineHealth, error)
	PinnedNotes(ctx context.Context) ([]store.MachineNote, error)
	HelpGuides(ctx context.Context) ([]helpdesk.Guide, error)
	HelpGuideCount(ctx context.Context) (int, error)
	SaveHelpGuide(ctx context.Context, g helpdesk.Guide) (int64, error)
	DeleteHelpGuide(ctx context.Context, id int64) (bool, error)
	VoteHelpGuide(ctx context.Context, id int64, account string, helped bool, at time.Time) (bool, error)
	HelpGuideVotes(ctx context.Context, account string) (map[int64]bool, error)
	SaveHelpPhoto(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event, s helpdesk.Screenshot) error
	HelpPhotos(ctx context.Context, ticket int64) ([]helpdesk.Screenshot, error)
	HelpPhoto(ctx context.Context, ticket, id int64) (helpdesk.Screenshot, bool, error)
	// Programas não autorizados (softpolicy.go).
	SoftwareRules(ctx context.Context) ([]store.SoftwareRule, error)
	AddSoftwareRule(ctx context.Context, r store.SoftwareRule) (int64, error)
	DeleteSoftwareRule(ctx context.Context, id int64) (store.SoftwareRule, bool, error)
	SetSoftwareException(ctx context.Context, ruleID int64, machineID string, allow bool, by string, at time.Time) (bool, error)
	SaveSoftwareFindings(ctx context.Context, machineID string, list []store.SoftwareFinding, at time.Time) (int, error)
	SoftwareFindings(ctx context.Context, f store.SoftwareFindingFilter) ([]store.SoftwareFinding, error)
	// Programas duplicados (duplicates.go): a triagem das entradas e os pedidos em aberto.
	SoftwareDuplicates(ctx context.Context, osFamily string) ([]store.SoftwareEntry, error)
	OpenJobPayloads(ctx context.Context, typ string) (map[string][]string, error)
	// Aprovação de patches (Aula 13.1).
	PatchApprovals(ctx context.Context) ([]store.PatchApproval, error)
	ApprovePatch(ctx context.Context, a store.PatchApproval) (bool, error)
	ApprovePatches(ctx context.Context, list []store.PatchApproval) ([]store.PatchApproval, error)
	RevokePatch(ctx context.Context, item, fixedIn string) (bool, error)
	// A entrega automática do que foi aprovado (delivery.go).
	delivery.Store
	FleetDeliveryJobs(ctx context.Context, typ, mark string, since time.Time, limit int) ([]store.DeliveryJob, error)
	SetPatchDelivery(ctx context.Context, list []store.PatchApproval, since *time.Time, again bool) (int, error)
	SetThirdPartyDelivery(ctx context.Context, app, version string, since *time.Time, again bool) (bool, error)
	CancelDeliveryJobs(ctx context.Context, types []string, app string, now time.Time) (int, error)
	// Instaladores de terceiros guardados e a aprovação deles (Aulas 14.2 e 14.5).
	ThirdPartyPackages(ctx context.Context) ([]store.ThirdPartyPackage, error)
	ThirdPartyApprovals(ctx context.Context) ([]store.ThirdPartyApproval, error)
	ApproveThirdParty(ctx context.Context, a store.ThirdPartyApproval) (bool, error)
	RevokeThirdParty(ctx context.Context, app, version string) (bool, error)
	// Aula 23.3: excluir uma versão guardada pelo painel.
	DeleteThirdPartyVersion(ctx context.Context, app, version string) ([]store.ThirdPartyPackage, error)
	// Instaladores próprios (tpupload): o instalador enviado e a versão de referência dele.
	SaveThirdPartyPackage(ctx context.Context, p store.ThirdPartyPackage) (bool, error)
	SaveThirdPartyVersion(ctx context.Context, app, osID, version, source string) error
	// As versões de referência (o aviso de versão nova para baixar, tpbatch.go).
	ThirdPartyVersions(ctx context.Context) ([]thirdparty.Ref, error)
	// Tentar com o programa aberto, por programa (migração 0081, tptryopen.go).
	TryOpenSettings(ctx context.Context) (map[string]bool, error)
	// O nome de exibição das contas conectadas nas máquinas (usernames.go).
	UserDisplayNames(ctx context.Context) (map[string]string, error)
	SaveTryOpen(ctx context.Context, s store.TryOpenSetting) error
	// Aula 23.6: a localização do patrimônio.
	ReplaceAssetLocations(ctx context.Context, list []store.AssetLocation, imp store.AssetImport) error
	AssetLocations(ctx context.Context) ([]store.AssetLocation, error)
	AssetImports(ctx context.Context, limit int) ([]store.AssetImport, error)
	// Bundles de script (Aula 23.8).
	AddScriptBundle(ctx context.Context, b store.ScriptBundle) (int64, error)
	ScriptBundles(ctx context.Context) ([]store.ScriptBundle, error)
	ScriptBundle(ctx context.Context, id int64) (store.ScriptBundle, bool, error)
	DeleteScriptBundle(ctx context.Context, id int64) (store.ScriptBundle, bool, error)
	SetScriptExecution(ctx context.Context, id int64, entry string, args []string, timeout int) (bool, error)
	SetScriptOnCall(ctx context.Context, id int64, on bool) (bool, error)
	// Descoberta de rede (Aula 23.7): faixas, hosts vivos e histórico de varreduras.
	AddDiscoveryRange(ctx context.Context, spec, note, by string) (int64, error)
	SetDiscoveryRangeEnabled(ctx context.Context, id int64, enabled bool) (bool, error)
	DeleteDiscoveryRange(ctx context.Context, id int64) (bool, error)
	DiscoveryRanges(ctx context.Context) ([]store.DiscoveryRange, error)
	ReplaceDiscoveryHosts(ctx context.Context, hosts []store.DiscoveryHost, run store.DiscoveryRun) (int64, error)
	DiscoveryHosts(ctx context.Context) ([]store.DiscoveryHost, error)
	DiscoveryRuns(ctx context.Context, limit int) ([]store.DiscoveryRun, error)
	DiscoveryCredential(context.Context) (store.DiscoveryCredential, error)
	SetDiscoveryCredential(context.Context, store.DiscoveryCredential) error
	DiscoveryInstalls(context.Context) ([]store.DiscoveryInstall, error)
	SaveDiscoveryInstall(context.Context, store.DiscoveryInstall) error
	ClaimDiscoveryInstall(context.Context, store.DiscoveryInstall) (bool, error)
	// Usuários e sessões do painel.
	PanelStore
	// Máquinas aposentadas (Aula 7.5): o painel lista, aposenta e restaura (Aula 7.6).
	RetiredMachines(ctx context.Context) ([]protocol.RetiredMachine, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	// A exclusão definitiva da aposentada (machine_delete.go do store).
	DeleteRetiredMachine(ctx context.Context, id string) error
	RestoreMachine(ctx context.Context, id string) (bool, error)
	// Fila de jobs (Aula 8.1).
	JobStore
	// Prédios com ID estável, janelas por prédio e campanhas por localização (deployment.go).
	Buildings(ctx context.Context) ([]store.Building, error)
	BuildingWindows(ctx context.Context) (map[int64]store.BuildingWindow, error)
	SetBuildingWindows(ctx context.Context, ids []int64, w window.Window, by string) error
	SetBuildingWindowsEnabled(ctx context.Context, ids []int64, enabled bool, by string) (int, error)
	DeleteBuildingWindows(ctx context.Context, ids []int64) (int, error)
	CreateLocatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target) (int64, error)
	CampaignTargets(ctx context.Context, id int64, idx int) ([]campaign.Target, error)
	// Campanhas, para a tela (Aula 8.5) e para criar e controlar pelo painel (Aula 11.2).
	Campaigns(ctx context.Context, limit int) ([]campaign.Campaign, error)
	CreateCampaign(ctx context.Context, c campaign.Campaign) (int64, error)
	Campaign(ctx context.Context, id int64) (campaign.Campaign, bool, error)
	SaveCampaign(ctx context.Context, c campaign.Campaign, from string) (bool, error)
	RequestResend(ctx context.Context, id int64, reasons []string, detail, from string) (bool, error)
	ArchiveCampaigns(ctx context.Context, ids []int64, archive bool, at time.Time) (int, error)
	DeleteCampaign(ctx context.Context, id int64) (bool, error)
	// As que repetem (docs/campanhas-que-repetem.md).
	CampaignRepeats(ctx context.Context) ([]campaign.Repeat, error)
	CampaignRepeat(ctx context.Context, origin int64) (campaign.Repeat, bool, error)
	SetCampaignRepeat(ctx context.Context, r campaign.Repeat) error
	StopCampaignRepeat(ctx context.Context, origin int64) (bool, error)
	SkipCampaignRepeat(ctx context.Context, origin int64, due, next, at time.Time, note string) (bool, error)
	CreateRepeatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target, due, next time.Time) (int64, bool, error)
	LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error)
	CampaignRuns(ctx context.Context, origin int64, limit int) ([]campaign.Run, error)
	CampaignWakes(ctx context.Context, id int64, idx int) ([]campaign.WakeRecord, error)
	// O terminal do administrador (docs/terminal.md).
	MachineCapabilities(ctx context.Context, id string) ([]string, error)
	OpenTerminalSession(ctx context.Context, s store.TerminalSession) (int64, error)
	ActiveTerminalSession(ctx context.Context, machineID, username string, now time.Time) (store.TerminalSession, bool, error)
	SetTerminalSessionExpiry(ctx context.Context, id int64, expires time.Time) error
	CreateTerminalCommand(ctx context.Context, c store.TerminalCommand) (int64, error)
	FinishTerminalCommand(ctx context.Context, jobID int64, exit *int, output string, truncated bool, note string, at time.Time) (bool, error)
	TerminalCommands(ctx context.Context, f store.TerminalFilter) ([]store.TerminalCommand, error)
	CampaignJobs(ctx context.Context, id int64, idx int) ([]campaign.JobState, error)
	// Tokens de registro pelo painel (Aula 15.2): os mesmos do patchd-server token.
	CreateEnrollmentToken(ctx context.Context, hash []byte, note string, expiresAt time.Time, maxUses int) (int64, error)
	EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error)
	CopyEnrollmentToken(ctx context.Context, id int64, hash []byte, by string) (bool, error)
	RevokeEnrollmentToken(ctx context.Context, id int64) (bool, error)
	RenewEnrollmentToken(ctx context.Context, id int64, expiresAt time.Time, more int) (bool, error)
	// Quem tentou se registrar e não pôde (refusals.go, migração 0142).
	NoteRefusedEnrollment(ctx context.Context, r identity.RefusedEnrollment) error
	RefusedEnrollments(ctx context.Context) ([]identity.RefusedEnrollment, error)
	ClearRefusedEnrollments(ctx context.Context) (int64, error)
	// A lista contra a qual o parque é conferido (coverage.go, migração 0144).
	SaveCoverageList(ctx context.Context, l store.CoverageList) error
	CoverageList(ctx context.Context) (store.CoverageList, bool, error)
	DeleteCoverageList(ctx context.Context) (bool, error)
	SaveCoverageExemption(ctx context.Context, e store.CoverageExemption) (bool, error)
	CoverageExemptions(ctx context.Context) ([]store.CoverageExemption, error)
	DeleteCoverageExemption(ctx context.Context, name string) (bool, error)
	// Os computadores de que o arquivo da Central sumiu (docs/antivirus.md).
	CentralsGone(ctx context.Context) ([]store.CentralGone, error)
	// As vezes em que o agente parou, e como voltou (docs/recuperacao.md, migração 0173).
	SaveRecoveries(ctx context.Context, machineID string, l []protocol.RecoveryIncident, now time.Time) error
	Recoveries(ctx context.Context, f store.RecoveryFilter) ([]store.Recovery, error)
	// A conversa com quem está no computador (docs/conversa.md, migração 0174).
	OpenTalk(ctx context.Context, t store.Talk, text string) (id int64, ok bool, err error)
	Talks(ctx context.Context, f store.TalkFilter) ([]store.Talk, error)
	Talk(ctx context.Context, id int64) (store.Talk, []protocol.TalkLine, bool, error)
	SayTalk(ctx context.Context, id int64, l protocol.TalkLine) (bool, error)
	MeetTalk(ctx context.Context, id int64, machineID, account, name string, shown, busy bool, now time.Time) (bool, error)
	NoticeTalk(ctx context.Context, id int64, now time.Time) error
	NudgeTalk(ctx context.Context, id int64, now time.Time) (bool, error)
	CloseTalk(ctx context.Context, id int64, by, outcome string, now time.Time) (bool, error)
	CloseIdleTalks(ctx context.Context, now time.Time) error
	TalkAccessed(ctx context.Context, id int64, now time.Time) error
	CountTalks(ctx context.Context, since time.Time) (store.TalkCounts, error)
	// O vínculo dos admins com o Telegram (telegram_panel.go, migração 0099).
	TelegramLinks(ctx context.Context) ([]store.TelegramLink, error)
	TelegramLinkByID(ctx context.Context, id int64) (store.TelegramLink, bool, error)
	SetTelegramTOTP(ctx context.Context, source, username string, sealed []byte, step int64, now time.Time) error
	SetTelegramRole(ctx context.Context, source, username, role string) error
	SetTelegramBlocked(ctx context.Context, source, username, reason string, at time.Time) (bool, error)
	NewTelegramCode(ctx context.Context, source, username, codeHash string, expires, now time.Time) error
	ConsumeTelegramCode(ctx context.Context, codeHash string, id int64, name string, now time.Time) (store.TelegramLink, error)
	TelegramAuthFailed(ctx context.Context, id int64, maxFailures int, lockUntil, now time.Time) (bool, error)
	SaveTelegramPost(ctx context.Context, t store.TelegramPost) error
	TelegramPosts(ctx context.Context) ([]store.TelegramPost, error)
	DeleteTelegramPost(ctx context.Context, chatID, messageID int64) error
	TelegramTOTPOK(ctx context.Context, id, step int64, now time.Time) (bool, error)
	DeleteTelegramLink(ctx context.Context, source, username string) (bool, error)
	// Os jobs pedidos pelo robô esperando o resultado (telegram_results.go, migração 0102).
	WatchTelegramJob(ctx context.Context, w store.TelegramJobWatch) error
	TelegramJobWatches(ctx context.Context, limit int) ([]store.TelegramJobWatch, error)
	DeleteTelegramJobWatch(ctx context.Context, jobID int64) error
	// O terminal pelo Telegram, com a permissão do usuário (telegram_terminal.go, migração 0103).
	CreateTelegramTerminal(ctx context.Context, t store.TelegramTerminal) error
	TelegramTerminalByJob(ctx context.Context, jobID int64) (store.TelegramTerminal, bool, error)
	DecideTelegramTerminal(ctx context.Context, jobID int64, state, answer string, sessionID int64, at time.Time) error
	ActiveTelegramTerminal(ctx context.Context, telegramID int64, now time.Time) (store.TelegramTerminal, bool, error)
	EndTelegramTerminal(ctx context.Context, jobID int64, at time.Time) (bool, error)
	// As chaves dos avisos já mandados (alerts.Store): o robô marca as aprovações que pôs no canal.
	NotificationsSent(ctx context.Context, keys []string) (map[string]bool, error)
	MarkNotificationsSent(ctx context.Context, keys []string, at time.Time) error
	// Usuários locais pelo painel (Aula 15.3): os mesmos do patchd-server user.
	CreatePanelUser(ctx context.Context, u panel.User) error
	PanelUsers(ctx context.Context) ([]panel.User, error)
	SetPanelPassword(ctx context.Context, name, hash string) (bool, error)
	DeletePanelUser(ctx context.Context, name string) (bool, error)
	// Sessões abertas e contagem dos jobs no banco (Aula 15.4).
	PanelSessions(ctx context.Context) ([]store.PanelSessionRow, error)
	// Trilha de auditoria (Aula 15.13).
	RecordAudit(ctx context.Context, e store.AuditEvent) error
	VerifyAuditChain(ctx context.Context) (store.AuditChain, error)              // migração 0097: a corrente da trilha
	NeighborReports(ctx context.Context) (map[string][]protocol.Neighbor, error) // os vizinhos (docs/vizinhos.md)
	// A etiqueta manual dos endereços da rede (devclass.go, migração 0100).
	DeviceLabels(ctx context.Context) (map[string]store.DeviceLabel, error)
	SetDeviceLabel(ctx context.Context, l store.DeviceLabel) error
	DeleteDeviceLabel(ctx context.Context, key string) (bool, error)
	AuditEvents(ctx context.Context, f store.AuditFilter) ([]store.AuditEvent, error)
	DeleteUserSessions(ctx context.Context, username string) (int64, error)
	EndOtherSessions(ctx context.Context, source, username string, keep []byte) (int64, error)
	JobCounts(ctx context.Context, since time.Time) ([]store.JobCount, error)
	JobsFinishedSince(ctx context.Context, states []string, since time.Time) (int, error)
	// Logotipo do painel (Aula 19.1).
	PanelAsset(ctx context.Context, name string) (store.PanelAsset, bool, error)
	SetPanelAsset(ctx context.Context, a store.PanelAsset) error
	DeletePanelAsset(ctx context.Context, name string) (bool, error)
}

// maxClockSkew é a diferença de relógio a partir da qual o servidor registra um aviso.
const maxClockSkew = 5 * time.Minute

// machineIDPattern vale para as rotas de leitura: aceita os UUIDs emitidos no enrollment
// e os IDs antigos da Aula 4.1, que continuam no banco.
var machineIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// hashPattern: o formato do hash do protocolo ("sha256:" + 64 dígitos hexadecimais).
var hashPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type api struct {
	apple            *ab.Service
	postureRows      postureCache       // docs/seguranca-dispositivos.md
	visionOne        *visionone.Service // a integração com o Trend Vision One (visionone.go); nil: sem ela
	tg               TelegramBot        // o robô do Telegram (telegram_panel.go); nil: sem ele
	tgServe          func(run func(context.Context) error)
	tgKey            []byte // a chave mestra das integrações: sela o segredo do autenticador
	tgKeyProblem     string
	tgOnce           sync.Once
	tgs              *tgState
	bg               context.Context // WithBackground: as tarefas que rodam sozinhas
	discoveryKey     []byte
	windowsInstaller descoberta.WindowsInstaller
	store            Store
	logger           *slog.Logger
	now              func() time.Time
	desktop          desktopCache // os atalhos na área de trabalho do check-in (desktop.go)

	releases      release.Dir // vazia: sem atualização automática
	serverVersion string

	contentDir string // vazio: o servidor não distribui o catálogo offline
	// A padronização (internal/standardization): as políticas em cache e, por máquina, a hora
	// da última avaliação (o check-in pula a máquina avaliada há pouco).
	stdPolicies *standardization.PolicyCache
	stdMu       sync.Mutex
	stdRecent   map[string]time.Time
	// installomator: a versão do script dos Macs; nil: o painel não pede instalação no Mac.
	installomator *installomator.Script
	macInclude    macIncluder   // incluir programas de Mac pelo painel (macinclude.go)
	content       ContentSource // a versão atual de cada arquivo distribuído

	repoCache *protocol.RepoCache // nil: o check-in não anuncia o cache de repositórios

	directory    Directory                            // nil: só usuários locais
	compliance   ComplianceSource                     // nil: sem estado de compliance (armazenamento em memória)
	custom       *customApps                          // programas incluídos pelo painel (customapps.go); nil: desligado
	chocoSearch  ChocoDescriber                       // a busca "Do Chocolatey" do Incluir programa; nil: sem ela
	egFind       EvergreenFinder                      // a busca "Do Evergreen" do Incluir programa (a lista); nil: sem ela
	egDescribe   EvergreenDescriber                   // e o aplicativo escolhido
	tpManifest   *thirdparty.Live                     // regras de terceiros, para conferir o job thirdparty (Aula 14.4)
	tpFetch      PackageFetcher                       // Aula 23.3: baixar pelo painel; nil: só pela linha de comando
	fetches      tpFetchBoard                         // Aula 23.3: o download em andamento e o último de cada programa
	assets       assetCache                           // Aula 23.6: o patrimônio, pelo tombo
	invList      listCache                            // a lista do Inventário por alguns segundos (listcache.go)
	effect       aftereffect.Service                  // o que começou depois de uma atualização, por alguns minutos (aftereffect.go)
	covCache     coverageCache                        // o parque conferido, por alguns minutos (coverage.go)
	discovery    *scanState                           // Aula 23.7: a varredura em andamento
	netDial      descoberta.Dial                      // Aula 23.7: a sondagem TCP; nil: o dialer padrão
	netLookup    func(context.Context, string) string // Aula 23.7: reverse-DNS; nil: o DNS do sistema
	jobKey       ed25519.PrivateKey                   // nil: o painel mostra os jobs, mas não cria (Aula 8.2)
	escrow       *escrowKey                           // guarda da senha da BIOS (Aula 21.4); nil: desligada
	publicURL    string                               // URL HTTPS anunciada aos agentes (Aula 9.2); vazio: sem botão de troca
	timezone     string                               // fuso sugerido nas janelas dos prédios
	brand        string                               // nome no topo do painel (Aula 11.3)
	oidc         *oidc.Provider                       // login pelo RHBK (Aula 9.4); nil: desligado
	oidcLogins   oidcPending                          // logins pelo RHBK em andamento (state → nonce e PKCE)
	metrics      *Metrics                             // contadores da Aula 10.2; nil: desligados
	health       *srvhealth.Monitor                   // a aba Saúde (docs/saude-servidor.md); nil: desligada
	limiter      loginLimiter                         // falhas de login por usuário+IP e por IP
	channel      *canal.Hub                           // canal em tempo real (internal/canal); nil: só o check-in
	screen       *tela.Hub                            // a Tela remota (screen.go): as sessões, na memória
	live         liveCache                            // a leitura da página Ao vivo, guardada por alguns segundos (live.go)
	winCache     *wucache.Cache                       // o cache das atualizações do Windows (docs/cache-windows.md); nil: desligado
	items        itemsCache                           // a lista de pendências do parque, por um minuto (itemscache.go)
	programs     keptRead[[]fleetProgram]             // os programas instalados no parque, por alguns minutos (programs.go)
	factorKey    [32]byte                             // sorteada na partida: o login em duas etapas sem a chave mestra (secondfactor.go)
	ring         func()                               // adianta os avisos (baits.go); nil: sem avisos
	provisioning provisionCache                       // as fichas que esperam um computador voltar (provisionarrive.go)
	isos         isoDesk                              // os computadores ligados na ISO (provisioniso.go)
	missing      missingCache                         // as máquinas com caso de desaparecimento aberto (missing.go)
	places       placeCache                           // o prédio de cada máquina (notices.go)
	tower        tower                                // a queda em massa (outages.go)
	systems      systemsWatch                         // os sistemas da instituição estão no ar? (systems.go)
	softFleetAt  atomic.Int64                         // quando o parque foi conferido com a lista de não autorizados (softpolicy.go)
	softMissed   atomic.Bool                          // um inventário ficou sem essa conferência (o banco falhou): refazer a do parque
	repeats      repeats                              // o clique duplo nos formulários do painel (repeat.go)
	peopleSeen   peopleSeen                           // quem já contou hoje em cada computador (machinepeople.go)
	photoSeen    sync.Map                             // quem já abriu cada foto de pedido (helpdesk_photo.go): a auditoria registra a primeira vez
	helpNew      sync.Mutex                           // um pedido de ajuda novo por vez (helpdesk.go)
	dups         dupLists                             // os programas duplicados, por alguns minutos (duplicates.go)
	delivery     *delivery.Service                    // a entrega automática do que foi aprovado (delivery.go); nil: desligada
	signers      signerCache                          // quem assinou cada instalador guardado (tpsigner.go)
	creds        credCache                            // a credencial de cada máquina, por um minuto (credcache.go)
	gate         *agentGate                           // a fila dos agentes (agentgate.go); nil: sem fila
	downloads    downloadTracker                      // os downloads em andamento, para a aba Saúde (downloads.go)
	agentLimits  agentLimiter                         // requisições por máquina (Aula 20.5)
	hashSlots    chan struct{}                        // conferências de senha simultâneas
	siemSeen     siemSeen                             // os eventos que já foram há pouco
	enrolling    chan struct{}                        // registros de computador simultâneos
	system       *SystemInfo                          // Configuração › Sistema (Aula 15.2); nil: só o que a API sabe
	agentCA      []byte                               // PATCHD_AGENT_CA_FILE: a CA oferecida na aba Agente (Aula 15.2)
	netWatch     netWatch                             // quem está ligado, e sem o agente (netwatch.go)
	accounts     accountsState                        // quem foi desativado no AD (accounts.go)
	adInfo       *ADInfo                              // Configuração › Acesso: as variáveis do AD e o teste (Aula 15.3)
	notifier     *notifierState                       // e-mail para a equipe (Aula 18.5); nil: desligado
	chrome       chromeCache                          // contadores do menu e logotipo (Aula 19.1)
	shield       shieldState                          // Atende+ Shield (shield.go)
	acronymsMu   sync.Mutex                           // as siglas dos nomes de lugar (params.go)
	acronyms     string
	acronymsSet  bool
	params       Settings                   // parâmetros pela tela (Aula 19.2); nil: só o .env
	repoCacheFn  func() *protocol.RepoCache // anúncio do cache calculado a cada check-in (Aula 19.2)
}

// New monta o handler da API, já com ID de requisição, log de acesso e recuperação de pânico.
func New(st Store, logger *slog.Logger, opts ...Option) http.Handler {
	a := &api{store: st, logger: logger, now: func() time.Time { return time.Now().UTC() }, brand: "patchd",
		hashSlots: make(chan struct{}, loginConcurrent), enrolling: make(chan struct{}, enrollSlots), discovery: &scanState{},
		stdPolicies: &standardization.PolicyCache{TTL: stdPolicyTTL}, stdRecent: map[string]time.Time{}, effect: aftereffect.Service{Store: st}}
	_, _ = rand.Read(a.factorKey[:]) // nunca falha (crypto/rand, Go 1.24+)
	for _, o := range opts {
		o(a)
	}
	if a.apple != nil && a.compliance != nil {
		a.compliance = appleCompliance{base: a.compliance, service: a.apple, now: a.now}
	}
	if a.bg != nil {
		safego.Loop(a.bg, a.logger, "Shield", a.shieldLoop)                           // Atende+ Shield: sai na hora sem PostgreSQL
		safego.Loop(a.bg, a.logger, "antivírus", a.antivirusLoop)                     // docs/antivirus-servicos.md
		safego.Loop(a.bg, a.logger, "queda em massa", a.outageLoop)                   // para o painel e o canal
		safego.Loop(a.bg, a.logger, "senha do administrador local", a.localAdminLoop) // as vencidas e as reveladas
		safego.Loop(a.bg, a.logger, "senha da BIOS", a.biosAutoLoop)                  // docs/bios-rotacao.md
		safego.Loop(a.bg, a.logger, "FileVault", a.fileVaultLoop)                     // docs/filevault.md
		safego.Loop(a.bg, a.logger, "sistemas no ar", a.systemsLoop)                  // docs/sistemas.md
		safego.Loop(a.bg, a.logger, "envio ao SIEM", a.siemLoop)                      // docs/siem.md
		safego.Loop(a.bg, a.logger, "contas do AD", a.accountsLoop)                   // docs/contas-desativadas.md
		a.netWatch.wake = make(chan struct{}, 1)
		safego.Loop(a.bg, a.logger, "vigia da rede", a.netWatchLoop) // docs/vizinhos.md
	}
	if a.tg != nil && a.tgServe != nil {
		a.tgServe(a.runTelegramBot) // o robô do Telegram (telegram_bot.go), depois de todas as opções
	}
	// A Tela remota (docs/tela-remota.md): as sessões vivem na memória deste processo.
	a.screen = tela.New()
	a.screen.Now = func() time.Time { return a.now() }
	a.screen.OnEnd = a.screenEnded
	if a.bg != nil {
		safego.Loop(a.bg, a.logger, "Tela remota", a.screen.Run)
	}
	if a.winCache != nil && a.params != nil {
		// O horário para baixar da Microsoft (o parâmetro WinCacheFetchKey), lido a cada pedido.
		a.winCache.Schedule = a.fetchSchedule
	}

	mux := http.NewServeMux()
	mux.Handle("POST /painel/maquinas/{id}/admin-tempo", a.sameOrigin(a.adminAction(a.tempAdminGiveAction)))                 // docs/admin-temporario.md
	mux.Handle("POST /painel/maquinas/{id}/admin-tempo/{n}/tirar", a.sameOrigin(a.adminAction(a.tempAdminStopAction)))       // idem
	mux.Handle("GET /painel/comparar", a.panelPage(a.comparePage))                                                           // docs/comparar.md
	mux.Handle("GET /painel/lentidao", a.panelPage(a.slowPage))                                                              // docs/lentidao.md
	mux.Handle("GET /painel/seguranca", a.panelPage(a.posturePage))                                                          // docs/seguranca-dispositivos.md
	mux.Handle("GET /painel/macs", a.panelPage(a.macsPage))                                                                  // docs/macos.md
	mux.Handle("GET /painel/macs.csv", a.panelPage(a.macsCSV))                                                               // idem
	mux.Handle("POST /painel/macs/atualizar", a.sameOrigin(a.adminAction(a.macsOrder)))                                      // idem
	mux.Handle("GET /painel/macs/programas", a.panelPage(a.macProgramsPage))                                                 // idem
	mux.Handle("POST /painel/macs/programas/{acao}", a.sameOrigin(a.adminAction(a.macProgramsAction)))                       // idem
	mux.Handle("GET /painel/macs/programas/incluir", a.adminAction(a.macIncludePage))                                        // idem
	mux.Handle("POST /painel/macs/programas/incluir", a.sameOrigin(a.adminAction(a.macIncludeAction)))                       // idem
	mux.Handle("POST /painel/macs/programas/tirar", a.sameOrigin(a.adminAction(a.macExcludeAction)))                         // idem
	mux.Handle("GET /painel/linux", a.panelPage(a.linuxPage))                                                                // docs/linux.md
	mux.Handle("GET /painel/linux.csv", a.panelPage(a.linuxCSV))                                                             // idem
	mux.Handle("GET /painel/linux/programas", a.supportAction(a.linuxProgramsPage))                                          // docs/linux.md
	mux.Handle("POST /painel/linux/conta-de-suporte", a.sameOrigin(a.adminAction(a.linuxSupportAction)))                     // docs/admin-local.md
	mux.Handle("POST /painel/linux/programas/incluir", a.sameOrigin(a.adminAction(a.linuxIncludeAction)))                    // idem
	mux.Handle("POST /painel/linux/programas/tirar", a.sameOrigin(a.adminAction(a.linuxExcludeAction)))                      // idem
	mux.Handle("POST /painel/macs/conta-de-suporte/{acao}", a.sameOrigin(a.adminAction(a.macSupportAction)))                 // docs/admin-local.md
	mux.Handle("GET /painel/desaparecidos", a.panelPage(a.missingListPage))                                                  // docs/desaparecidos.md
	mux.Handle("GET /painel/desaparecidos/{id}", a.panelPage(a.missingPage))                                                 // idem
	mux.Handle("POST /painel/maquinas/{id}/desaparecido", a.sameOrigin(a.supportAction(a.missingOpenAction)))                // idem
	mux.Handle("POST /painel/desaparecidos/{id}/encerrar", a.sameOrigin(a.supportAction(a.missingCloseAction)))              // idem
	mux.Handle("GET /painel/provisionamento", a.panelPage(a.provisionListPage))                                              // docs/provisionamento.md
	mux.Handle("GET /painel/provisionamento/nova", a.supportAction(a.provisionNewPage))                                      // idem
	mux.Handle("POST /painel/provisionamento", a.sameOrigin(a.supportAction(a.provisionCreateAction)))                       // idem
	mux.Handle("GET /painel/provisionamento/{id}", a.panelPage(a.provisionPage))                                             // idem
	mux.Handle("GET /painel/provisionamento/{id}/alterar", a.supportAction(a.provisionEditPage))                             // idem
	mux.Handle("POST /painel/provisionamento/{id}", a.sameOrigin(a.supportAction(a.provisionUpdateAction)))                  // idem
	mux.Handle("POST /painel/provisionamento/{id}/cancelar", a.sameOrigin(a.supportAction(a.provisionCancelAction)))         // idem
	mux.Handle("POST /painel/provisionamento/{id}/autorizar", a.sameOrigin(a.supportAction(a.provisionAuthorizeAction)))     // idem
	mux.Handle("POST /painel/provisionamento/{id}/desautorizar", a.sameOrigin(a.supportAction(a.provisionRevokeAction)))     // idem
	mux.Handle("POST /painel/provisionamento/{id}/liberar", a.sameOrigin(a.supportAction(a.provisionReleaseAction)))         // idem: apagar sem perguntar, mais uma vez
	mux.Handle("POST /painel/provisionamento/{id}/pronto", a.sameOrigin(a.supportAction(a.provisionLinkAction)))             // idem
	mux.Handle("GET /painel/provisionamento/lote", a.supportAction(a.provisionBatchPage))                                    // idem
	mux.Handle("POST /painel/provisionamento/lote", a.sameOrigin(a.supportAction(a.provisionBatchAction)))                   // idem
	mux.Handle("GET /painel/provisionamento/autorizar", a.adminAction(a.provisionAuthPage))                                  // idem
	mux.Handle("POST /painel/provisionamento/autorizar", a.sameOrigin(a.adminAction(a.provisionAuthAction)))                 // idem
	mux.Handle("GET /painel/provisionamento/roteiro", a.panelPage(a.provisionPlaybookPage))                                  // idem
	mux.Handle("POST /painel/provisionamento/roteiro", a.sameOrigin(a.adminAction(a.provisionPlaybookAction)))               // idem
	mux.Handle("POST /painel/provisionamento/{id}/roteiro", a.sameOrigin(a.supportAction(a.provisionStepsAction)))           // idem
	mux.Handle("GET /painel/provisionamento/bancada", a.panelPage(a.provisionBenchPage))                                     // idem
	mux.Handle("GET /painel/provisionamento/{id}/simular", a.supportAction(a.provisionPreviewPage))                          // idem: o que o pen drive vai fazer, sem gerar nada
	mux.Handle("GET /painel/provisionamento/pendrive", a.supportAction(a.provisionPackPage))                                 // idem
	mux.Handle("POST /painel/provisionamento/pendrive", a.sameOrigin(a.supportAction(a.provisionPackAction)))                // idem
	mux.Handle("GET /painel/provisionamento/etiquetas", a.panelPage(a.provisionLabelsPage))                                  // idem
	mux.Handle("GET /painel/provisionamento/historico", a.panelPage(a.provisionHistoryPage))                                 // idem
	mux.Handle("GET /painel/provisionamento/resultados", a.panelPage(a.provisionResultsPage))                                // idem: que imagem deu certo em que modelo
	mux.Handle("GET /painel/provisionamento/resultados.csv", a.panelPage(a.provisionResultsCSV))                             // idem
	mux.Handle("GET /painel/provisionamento/historico.csv", a.panelPage(a.provisionHistoryCSV))                              // idem
	mux.Handle("GET /painel/provisionamento/{id}/entrega", a.panelPage(a.provisionReportPage))                               // idem
	mux.Handle("POST /painel/provisionamento/{id}/entregar", a.sameOrigin(a.supportAction(a.provisionDeliverAction)))        // idem
	mux.Handle("POST /painel/provisionamento/{id}/bios-senha", a.sameOrigin(a.supportAction(a.provisionBIOSPasswordAction))) // docs/bios-senha.md, seção 15
	mux.Handle("POST /painel/provisionamento/{id}/bios", a.sameOrigin(a.adminAction(a.provisionBIOSAction)))                 // docs/provisionamento.md, "A BIOS"
	mux.Handle("GET /painel/provisionamento/iso", a.panelPage(a.isoPage))                                                    // docs/provisionamento-iso.md
	mux.Handle("POST /painel/provisionamento/iso", a.sameOrigin(a.supportAction(a.isoCodeAction)))                           // idem
	mux.Handle("GET /painel/provisionamento/iso/pc/{sessao}", a.supportAction(a.isoPCPage))                                  // idem
	mux.Handle("POST /painel/provisionamento/iso/pc/{sessao}/ficha", a.sameOrigin(a.supportAction(a.isoOrderAction)))        // idem
	mux.Handle("POST /painel/provisionamento/iso/pc/{sessao}/instalar", a.sameOrigin(a.supportAction(a.isoRunAction)))       // idem: apaga o disco
	mux.Handle("GET /painel/provisionamento/iso/ajustes", a.adminAction(a.isoSetupPage))                                     // idem
	mux.Handle("GET /painel/provisionamento/iso/arquivos.zip", a.adminAction(a.isoKit))                                      // idem
	mux.Handle("POST /painel/provisionamento/iso/sequencias", a.sameOrigin(a.adminAction(a.isoSequenceAction)))              // idem
	mux.Handle("POST /painel/provisionamento/iso/pastas", a.sameOrigin(a.adminAction(a.isoShareAction)))                     // idem
	mux.Handle("POST /painel/provisionamento/{id}/pendrive", a.sameOrigin(a.supportAction(a.provisionMediaAction)))          // idem
	mux.Handle("GET /painel/imagens", a.panelPage(a.imagesPage))                                                             // idem
	mux.Handle("GET /painel/imagens/{id}", a.adminAction(a.imagePage))                                                       // idem
	mux.Handle("POST /painel/imagens/{id}/voltar", a.sameOrigin(a.adminAction(a.imageBackAction)))                           // idem: a uma revisão anterior
	mux.Handle("POST /painel/imagens", a.sameOrigin(a.adminAction(a.imageSaveAction)))                                       // idem
	mux.Handle("GET /painel/seguranca/pen-drives", a.supportAction(a.penDrivesPage))                                         // docs/pen-drives.md
	mux.Handle("GET /painel/seguranca.csv", a.panelPage(a.postureCSV))
	mux.Handle("GET /painel/visionone", a.panelPage(a.visionOnePage)) // Trend Vision One (docs/visionone.md)
	mux.Handle("GET /painel/visionone/equipamentos.csv", a.panelPage(a.visionOneDevicesCSV))
	mux.Handle("POST /painel/visionone/config", a.sameOrigin(a.adminAction(a.visionOneConfigAction)))            // Trend Vision One
	mux.Handle("POST /painel/visionone/token/apagar", a.sameOrigin(a.adminAction(a.visionOneTokenDeleteAction))) // Trend Vision One
	mux.Handle("POST /painel/visionone/testar", a.sameOrigin(a.adminAction(a.visionOneTestAction)))              // Trend Vision One
	mux.Handle("POST /painel/visionone/sincronizar", a.sameOrigin(a.adminAction(a.visionOneSyncAction)))         // Trend Vision One
	mux.Handle("GET /painel/apple", a.panelPage(a.applePage))
	mux.Handle("GET /painel/apple.csv", a.panelPage(a.appleCSV))
	mux.Handle("GET /painel/apple/campanhas/{id}/relatorio.csv", a.panelPage(a.appleCampaignCSV))
	mux.Handle("POST /painel/apple/acoes/{op}", a.sameOrigin(a.appleAction(a.appleDoAction)))
	mux.Handle("GET /api/v1/apple-business", a.sessionAuth(a.appleJSON))
	mux.Handle("POST /api/v1/apple-business/{op}", a.sameOrigin(a.appleAction(a.appleDoAction)))
	mux.Handle("POST /api/v1/integrations/apple-business/webhook", a.appleWebhookAuth(a.appleWebhook))
	// Agente.
	mux.HandleFunc("POST /api/v1/enroll", a.enroll)
	mux.HandleFunc("POST /api/v1/provision/boot/start", a.provisionISOStart) // o computador ligado na ISO pede um código (docs/provisionamento-iso.md)
	mux.HandleFunc("POST /api/v1/provision/boot/next", a.provisionISONext)   // idem, com a chave dele
	mux.HandleFunc("GET /api/v1/provision/boot/file/{nome}", a.provisionISOFile)
	mux.HandleFunc("POST /api/v1/provision/stage", a.provisionStage) // o pen drive de uma ficha, com o token dela (docs/provisionamento.md)
	mux.Handle("POST /api/v1/agent/checkin", a.machineAuth(a.checkin))
	mux.Handle("POST "+protocol.ChannelPath, a.machineAuthCached(a.channelWait))           // canal em tempo real (credencial em cache, credcache.go)
	mux.Handle("POST "+protocol.TalkPath, a.machineAuthCached(a.talkAgent))                // a conversa com a pessoa (docs/conversa.md)
	mux.Handle("POST "+protocol.ScreenPath+"{sessao}", a.machineAuthCached(a.screenAgent)) // Tela remota (docs/tela-remota.md): quadros e entradas
	mux.Handle("POST /api/v1/agent/standardization", a.machineAuth(a.standardizationUser))
	mux.Handle("POST /api/v1/agent/standardization/report", a.machineAuth(a.standardizationReport))
	mux.Handle("POST /api/v1/agent/inventory", a.machineAuth(a.submitInventory))
	mux.Handle("POST /api/v1/agent/scan", a.machineAuth(a.submitScan))
	mux.Handle("GET /api/v1/agent/releases/{version}/{file}", a.machineAuthDownload(a.releaseFile))
	mux.Handle("GET "+protocol.OfflineCatalogPath+"{sha256}", a.machineAuthDownload(a.offlineCatalogFile))
	mux.Handle("GET "+protocol.PackagesPath+"{file}", a.machineAuthDownload(a.packageFile))
	mux.Handle("GET "+protocol.BundlesPath+"{file}", a.machineAuthDownload(a.bundleFile)) // Aula 23.8
	mux.Handle("POST "+protocol.JobResultPath+"{id}/result", a.machineAuth(a.jobResult))
	mux.Handle("POST "+protocol.RecoveryPath, a.machineAuth(a.submitRecovery))               // docs/recuperacao.md
	mux.Handle("POST "+protocol.DiskKeyPath, a.machineAuth(a.submitDiskKey))                 // docs/filevault.md
	mux.Handle("POST "+protocol.WinCachePath, a.machineAuth(a.winCacheEnsure))               // docs/cache-windows.md
	mux.Handle("GET "+protocol.WinCachePath+"/{key}", a.machineAuthDownload(a.winCacheFile)) // idem
	// Autoatendimento (Aula 17.2).
	mux.Handle("POST "+protocol.SelfServiceCatalogPath, a.machineAuth(a.selfServiceCatalog))
	mux.Handle("POST "+protocol.SelfServiceRequestPath, a.machineAuth(a.selfServiceRequest))
	mux.Handle("POST "+protocol.SelfServiceSuggestPath, a.machineAuth(a.selfServiceSuggest))
	mux.Handle("POST "+protocol.SelfServiceHelpPath, a.machineAuth(a.selfServiceHelp))
	mux.Handle("POST "+protocol.SelfServicePrintersPath, a.machineAuth(a.selfServicePrinters))
	mux.Handle("POST "+protocol.SelfServiceGuidesPath, a.machineAuth(a.selfServiceGuides))
	mux.Handle("POST "+protocol.SelfServiceGuideVotePath, a.machineAuth(a.selfServiceGuideVote))
	mux.Handle("POST "+protocol.SelfServiceChangesPath, a.machineAuth(a.selfServiceChanges)) // docs/meu-computador.md
	mux.Handle("POST "+protocol.SelfServiceHelpPhotoPath, a.machineAuth(a.selfServiceHelpPhoto))
	mux.Handle("POST "+protocol.SelfServiceHelpFixPath, a.machineAuth(a.selfServiceHelpFix))
	mux.Handle("POST "+protocol.SelfServiceHelpClosePath, a.machineAuth(a.selfServiceHelpClose))
	mux.Handle("POST "+protocol.SelfServiceHelpReplyPath, a.machineAuth(a.selfServiceHelpReply))
	mux.Handle("POST "+protocol.SelfServiceNoticesPath, a.machineAuth(a.selfServiceNotices))
	mux.Handle("GET "+protocol.SelfServiceLogoPath, a.machineAuthDownload(a.selfServiceLogo)) // Aula 19.1b
	mux.Handle("POST "+protocol.ShieldPath, a.machineAuth(a.shieldAgent))                     // Atende+ Shield (docs/shield.md)
	// Painel (Aula 7.2).
	mux.HandleFunc("GET /painel/favicon.svg", favicon)
	mux.HandleFunc("GET /painel/estilo.css", styleFile) // Aula 20.4: sem sessão, a tela de login também usa
	mux.HandleFunc("GET /painel/escuro.css", a.darkFile)
	mux.HandleFunc("GET /painel/logo", a.logoFile) // Aula 19.1: sem sessão, a tela de login também mostra
	mux.HandleFunc("GET /painel/entrar", a.loginForm)
	mux.Handle("POST /painel/entrar", a.sameOrigin(a.login))
	mux.Handle("POST /painel/sair", a.sameOrigin(a.logout))
	mux.HandleFunc("GET /painel/oidc/entrar", a.oidcStart)
	mux.HandleFunc("GET /painel/oidc/retorno", a.oidcReturn)
	mux.Handle("GET /painel/{$}", a.panelPage(a.homePage))
	mux.Handle("GET /painel/parque", a.panelPage(a.fleetPage))
	mux.Handle("GET /painel/ajuda", a.panelPage(a.helpPage))
	mux.Handle("GET /painel/erros", a.panelPage(a.codesPage)) // docs/codigos.md
	// "Frota" virou "Parque": o endereço antigo leva ao novo (favoritos e links salvos).
	mux.Handle("GET /painel/frota", a.panelPage(movedTo("/painel/parque")))
	mux.Handle("GET /painel/frota.csv", a.panelPage(movedTo("/painel/parque.csv")))
	mux.Handle("GET /painel/padronizacao", a.adminAction(a.standardizationPage))
	mux.Handle("POST /painel/padronizacao", a.sameOrigin(a.adminAction(a.saveStandardization)))
	mux.Handle("POST /painel/padronizacao/{id}/excluir", a.sameOrigin(a.adminAction(a.deleteStandardization)))
	mux.Handle("GET /painel/maquinas/{id}", a.panelPage(a.machinePage))
	mux.Handle("GET /painel/inventario", a.panelPage(a.equipmentPage))
	mux.Handle("GET /painel/buscar", a.panelPage(a.quickSearch))                                      // a busca rápida do topo
	mux.Handle("POST /painel/inventario/aposentar", a.sameOrigin(a.adminAction(a.equipRetireAction))) // aposentar as encontradas que estão offline
	mux.Handle("POST /painel/aposentadas/excluir", a.sameOrigin(a.adminAction(a.deleteRetiredAction)))
	mux.Handle("GET /painel/inventario.csv", a.panelPage(a.equipmentCSV))
	mux.Handle("GET /painel/maquinas/{id}/resumo", a.supportAction(a.summaryPage)) // docs/itsm.md
	mux.Handle("GET /painel/pessoas", a.supportAction(a.peoplePage))               // docs/quem-ligou.md
	mux.Handle("GET /painel/pessoas/ver", a.supportAction(a.personPage))           // idem
	mux.Handle("GET /painel/etiquetas", a.panelPage(a.labelsPage))                 // docs/etiquetas.md
	mux.Handle("GET /painel/visita", a.supportAction(a.visitPage))                 // docs/visita.md
	mux.Handle("GET /painel/resumo", a.panelPage(a.fleetReportPage))               // docs/resumo.md
	mux.Handle("GET /painel/resumo/{lista}/{formato}", a.panelPage(a.fleetReportFile))
	mux.Handle("GET /painel/mes", a.panelPage(a.monthPage))         // docs/relatorio-do-mes.md
	mux.Handle("GET /painel/renovacao", a.panelPage(a.renewalPage)) // docs/renovacao.md
	mux.Handle("GET /painel/renovacao.csv", a.panelPage(a.renewalCSV))
	mux.Handle("GET /painel/inventario/programas", a.panelPage(a.programsPage)) // os programas instalados, por sistema
	mux.Handle("GET /painel/inventario/programa", a.panelPage(a.programPage))   // um programa: versões e máquinas
	mux.Handle("POST /painel/maquinas/{id}/recado", a.sameOrigin(a.supportAction(a.messageAction)))
	mux.Handle("POST /painel/maquinas/{id}/anotacoes", a.sameOrigin(a.supportAction(a.noteAction)))
	mux.Handle("GET /painel/atendimento", a.panelPage(a.helpQueuePage))
	mux.Handle("GET /painel/atendimento/novo", a.supportAction(a.phonePage))                  // docs/pedir-ajuda.md
	mux.Handle("POST /painel/atendimento/novo", a.sameOrigin(a.supportAction(a.phoneAction))) // idem
	mux.Handle("GET /painel/atendimento/lote", a.supportAction(a.batchPage))                  // idem
	mux.Handle("POST /painel/atendimento/lote", a.sameOrigin(a.supportAction(a.batchAction))) // idem
	mux.Handle("GET /painel/atendimento/numeros", a.panelPage(a.helpNumbersPage))
	mux.Handle("GET /painel/atendimento/numeros.csv", a.panelPage(a.helpNumbersCSV))
	mux.Handle("GET /painel/atendimento/impressoras", a.panelPage(a.printersPage))
	mux.Handle("POST /painel/atendimento/impressoras/incluir", a.sameOrigin(a.adminAction(a.printersAddAction)))
	mux.Handle("POST /painel/atendimento/impressoras/{id}/apagar", a.sameOrigin(a.adminAction(a.printerDeleteAction)))
	mux.Handle("GET /painel/atendimento/guias", a.panelPage(a.guidesListPage))
	mux.Handle("POST /painel/atendimento/guias/gravar", a.sameOrigin(a.adminAction(a.guideSaveAction)))
	mux.Handle("POST /painel/atendimento/guias/{id}/apagar", a.sameOrigin(a.adminAction(a.guideDeleteAction)))
	mux.Handle("GET /painel/atendimento/respostas", a.panelPage(a.helpCannedPage))
	mux.Handle("POST /painel/atendimento/respostas/incluir", a.sameOrigin(a.adminAction(a.helpCannedAddAction)))
	mux.Handle("POST /painel/atendimento/respostas/{id}/apagar", a.sameOrigin(a.adminAction(a.helpCannedDeleteAction)))
	mux.Handle("GET /painel/avisos", a.panelPage(a.noticesPage)) // docs/avisos.md
	mux.Handle("POST /painel/avisos/publicar", a.sameOrigin(a.adminAction(a.noticePublishAction)))
	mux.Handle("POST /painel/avisos/{id}/encerrar", a.sameOrigin(a.adminAction(a.noticeEndAction)))
	mux.Handle("GET /painel/sistemas", a.panelPage(a.systemsPage)) // docs/sistemas.md
	mux.Handle("POST /painel/sistemas/gravar", a.sameOrigin(a.adminAction(a.systemSaveAction)))
	mux.Handle("POST /painel/sistemas/{id}/apagar", a.sameOrigin(a.adminAction(a.systemDeleteAction)))
	mux.Handle("POST /painel/sistemas/{id}/manutencao", a.sameOrigin(a.adminAction(a.systemMaintenanceAction)))
	mux.Handle("GET /painel/atendimento/{id}", a.panelPage(a.helpTicketPage))
	mux.Handle("GET /painel/atendimento/{id}/foto/{foto}", a.supportAction(a.helpPhotoFile))
	mux.Handle("POST /painel/atendimento/{id}/passar", a.sameOrigin(a.supportAction(a.handoverAction)))
	mux.Handle("POST /painel/atendimento/{id}/retorno", a.sameOrigin(a.supportAction(a.callbackAction)))
	mux.Handle("POST /painel/atendimento/{id}/acao", a.sameOrigin(a.supportAction(a.helpAction)))
	mux.Handle("GET /painel/inventario/nao-autorizados", a.panelPage(a.softPolicyPage))
	mux.Handle("GET /painel/inventario/nao-autorizados.csv", a.panelPage(a.softPolicyCSV))
	mux.Handle("POST /painel/inventario/nao-autorizados/incluir", a.sameOrigin(a.adminAction(a.softPolicyAddAction)))
	mux.Handle("POST /painel/inventario/nao-autorizados/{id}/tirar", a.sameOrigin(a.adminAction(a.softPolicyDeleteAction)))
	mux.Handle("POST /painel/inventario/nao-autorizados/{id}/autorizar", a.sameOrigin(a.adminAction(a.softPolicyAllowAction)))
	mux.Handle("POST /painel/inventario/nao-autorizados/{id}/remover", a.sameOrigin(a.adminAction(a.softPolicyRemoveAction)))
	mux.Handle("GET /painel/inventario/duplicados", a.panelPage(a.dupsPage))
	mux.Handle("GET /painel/inventario/sem-agente", a.panelPage(a.coveragePage)) // docs/cobertura.md
	mux.Handle("GET /painel/inventario/sem-agente.csv", a.panelPage(a.coverageCSV))
	mux.Handle("POST /painel/inventario/sem-agente/lista", a.sameOrigin(a.adminAction(a.coverageListAction)))
	mux.Handle("POST /painel/inventario/sem-agente/lista/apagar", a.sameOrigin(a.adminAction(a.coverageClearAction)))
	mux.Handle("POST /painel/inventario/sem-agente/dispensar", a.sameOrigin(a.adminAction(a.coverageExemptAction)))
	mux.Handle("POST /painel/inventario/sem-agente/contar", a.sameOrigin(a.adminAction(a.coverageCountAction)))
	mux.Handle("GET /painel/inventario/acesso-remoto", a.panelPage(a.remoteFleetPage)) // a supervisão da Tela remota (docs/tela-remota.md)   // o mesmo programa mais de uma vez na máquina
	mux.Handle("GET /painel/inventario/duplicado", a.panelPage(a.dupPage))
	mux.Handle("POST /painel/inventario/duplicado/remover", a.sameOrigin(a.adminAction(a.dupRemoveAction)))
	mux.Handle("GET /painel/inventario/programas.csv", a.panelPage(a.programsCSV))
	mux.Handle("GET /painel/inventario/programa.csv", a.panelPage(a.programCSV))
	mux.Handle("GET /painel/patch", a.panelPage(a.patchPage))
	mux.Handle("GET /painel/patch/item", a.panelPage(a.patchItemPage))
	mux.Handle("GET /painel/patch/programa", a.panelPage(a.thirdPartyProgramPage))
	mux.Handle("GET /painel/patch/terceiros/incluir", a.adminAction(a.customPage))
	mux.Handle("POST /painel/patch/terceiros/incluir", a.sameOrigin(a.adminAction(a.staleAfter(a.customSaveAction))))
	mux.Handle("POST /painel/patch/terceiros/incluidos/excluir", a.sameOrigin(a.adminAction(a.staleAfter(a.customDeleteAction))))
	mux.Handle("POST /painel/patch/terceiros/aprovar", a.sameOrigin(a.adminAction(a.staleAfter(a.approveThirdPartyAction))))
	mux.Handle("POST /painel/patch/terceiros/aprovar-lote", a.sameOrigin(a.adminAction(a.staleAfter(a.tpBatchAction))))
	mux.Handle("POST /painel/patch/terceiros/revogar", a.sameOrigin(a.adminAction(a.staleAfter(a.revokeThirdPartyAction))))
	mux.Handle("POST /painel/patch/terceiros/assinante", a.sameOrigin(a.adminAction(a.adoptSignerAction)))
	mux.Handle("POST /painel/patch/terceiros/baixar", a.sameOrigin(a.adminAction(a.staleAfter(a.fetchThirdPartyAction))))
	mux.Handle("POST /painel/patch/terceiros/fonte", a.sameOrigin(a.adminAction(a.staleAfter(a.sourceAction))))
	mux.Handle("POST /painel/patch/terceiros/tentar-aberto", a.sameOrigin(a.adminAction(a.tryOpenAction)))
	mux.Handle("POST /painel/patch/terceiros/excluir", a.sameOrigin(a.adminAction(a.staleAfter(a.deleteThirdPartyAction))))
	mux.Handle("POST /painel/patch/terceiros/enviar", a.sameOrigin(a.adminAction(a.staleAfter(a.uploadInstallerAction)))) // instalador próprio (multipart)
	mux.Handle("POST /painel/patch/aprovar", a.sameOrigin(a.adminAction(a.approvePatchAction)))
	mux.Handle("POST /painel/patch/revogar", a.sameOrigin(a.adminAction(a.revokePatchAction)))
	mux.Handle("POST /painel/patch/aprovar-lote", a.sameOrigin(a.adminAction(a.approveBatchAction)))
	mux.Handle("POST /painel/patch/correcao", a.sameOrigin(a.adminAction(a.approveFixAction)))
	mux.Handle("POST /painel/patch/entrega", a.sameOrigin(a.adminAction(a.patchDeliveryAction)))        // docs/entrega-automatica.md
	mux.Handle("POST /painel/patch/terceiros/entrega", a.sameOrigin(a.adminAction(a.tpDeliveryAction))) // idem
	mux.Handle("GET /painel/aposentadas", a.panelPage(a.retiredPage))
	mux.Handle("GET /painel/parque.csv", a.panelPage(a.fleetCSV))
	mux.Handle("GET /painel/maquinas/{id}/pendencias.csv", a.panelPage(a.itemsCSV))
	mux.Handle("POST /painel/maquinas/{id}/aposentar", a.sameOrigin(a.adminAction(a.retireAction)))
	mux.Handle("POST /painel/maquinas/{id}/terminal/abrir", a.sameOrigin(a.adminAction(a.terminalOpenAction)))
	mux.Handle("POST /painel/maquinas/{id}/terminal/comando", a.sameOrigin(a.adminAction(a.terminalCommandAction)))
	mux.Handle("POST /painel/maquinas/{id}/terminal/fechar", a.sameOrigin(a.adminAction(a.terminalCloseAction)))
	mux.Handle("GET /painel/maquinas/{id}/formatar", a.supportAction(a.formatPage)) // docs/antes-de-formatar.md
	mux.Handle("POST /painel/maquinas/{id}/formatar", a.sameOrigin(a.supportAction(a.formatAction)))
	mux.Handle("POST /painel/maquinas/{id}/diagnostico", a.sameOrigin(a.supportAction(a.diagnosisAction)))                       // docs/diagnostico.md
	mux.Handle("POST /painel/maquinas/{id}/isolar", a.sameOrigin(a.adminAction(a.isolateAction)))                                // docs/isolar.md
	mux.Handle("POST /painel/maquinas/{id}/isolar/voltar", a.sameOrigin(a.adminAction(a.releaseAction)))                         // idem
	mux.Handle("POST /painel/maquinas/{id}/admin-local/trocar", a.sameOrigin(a.adminAction(a.localAdminRotateAction)))           // docs/admin-local.md
	mux.Handle("POST /painel/maquinas/{id}/admin-local/{guarda}/revelar", a.sameOrigin(a.adminAction(a.localAdminRevealAction))) // idem
	mux.Handle("POST /painel/maquinas/{id}/filevault/{acao}", a.sameOrigin(a.adminAction(a.fileVaultAction)))                    // docs/filevault.md
	mux.Handle("POST /painel/maquinas/{id}/filevault/{chave}/revelar", a.sameOrigin(a.adminAction(a.diskKeyRevealAction)))       // idem
	mux.Handle("POST /painel/maquinas/{id}/corrigir", a.sameOrigin(a.supportAction(a.quickFixAction)))                           // docs/correcoes-rapidas.md
	mux.Handle("GET /painel/terminal", a.adminAction(a.terminalHistoryPage))
	// A conversa com quem está no computador (docs/conversa.md).
	mux.Handle("POST /painel/maquinas/{id}/conversa", a.sameOrigin(a.supportAction(a.talkOpenAction)))
	mux.Handle("GET /painel/conversas/{id}", a.supportAction(a.talkPage))
	mux.Handle("GET /painel/conversas/{id}/mensagens", a.supportAction(a.talkLinesPage))
	mux.Handle("POST /painel/conversas/{id}/dizer", a.sameOrigin(a.supportAction(a.talkSayAction)))
	mux.Handle("POST /painel/conversas/{id}/chamar", a.sameOrigin(a.supportAction(a.talkNudgeAction)))
	mux.Handle("POST /painel/conversas/{id}/encerrar", a.sameOrigin(a.supportAction(a.talkEndAction)))
	// Tela remota (docs/tela-remota.md).
	mux.Handle("POST /painel/maquinas/{id}/tela", a.sameOrigin(a.adminAction(a.screenOpenAction)))
	mux.Handle("GET /painel/tela/{sessao}", a.adminAction(a.screenPage))
	mux.Handle("GET /painel/tela/{sessao}/video", a.adminAction(a.screenVideo))
	mux.Handle("POST /painel/tela/{sessao}/clique", a.sameOrigin(a.adminAction(a.screenClickAction)))
	mux.Handle("POST /painel/tela/{sessao}/tecla", a.sameOrigin(a.adminAction(a.screenKeyAction)))
	mux.Handle("POST /painel/tela/{sessao}/texto", a.sameOrigin(a.adminAction(a.screenTextAction)))
	mux.Handle("POST /painel/tela/{sessao}/rolar", a.sameOrigin(a.adminAction(a.screenScrollAction)))
	mux.Handle("GET /painel/tela/{sessao}/senha", a.adminAction(a.screenAdminPage)) // docs/tela-remota.md
	mux.Handle("GET /painel/tela/{sessao}/senha/conta", a.adminAction(a.screenAdminOnPage))
	mux.Handle("POST /painel/tela/{sessao}/senha/exibir", a.sameOrigin(a.adminAction(a.screenAdminShowAction)))
	mux.Handle("POST /painel/tela/{sessao}/senha/digitar", a.sameOrigin(a.adminAction(a.screenAdminTypeAction)))
	mux.Handle("POST /painel/tela/{sessao}/senha/trocar", a.sameOrigin(a.adminAction(a.screenAdminRotateAction)))
	mux.Handle("POST /painel/tela/{sessao}/encerrar", a.sameOrigin(a.adminAction(a.screenEndAction)))
	mux.Handle("POST /painel/inventario/acesso-remoto/tela/{sessao}/encerrar", a.sameOrigin(a.adminAction(a.screenSuperviseEndAction)))
	mux.Handle("POST /painel/maquinas/{id}/restaurar", a.sameOrigin(a.adminAction(a.restoreAction)))
	mux.Handle("GET /painel/maquinas/{id}/mesclar", a.adminAction(a.mergePage))
	mux.Handle("POST /painel/maquinas/{id}/mesclar", a.sameOrigin(a.adminAction(a.mergeAction)))
	mux.Handle("GET /painel/maquinas/{id}/historico", a.adminAction(a.mergedHistoryPage))
	mux.Handle("GET /painel/maquinas/{id}/historico/{kind}/{report}", a.adminAction(a.mergedHistoryReport))
	mux.Handle("GET /painel/jobs", a.panelPage(a.jobsPage))
	mux.Handle("GET /painel/perguntas", a.adminAction(a.questionsPage))                                                      // perguntas ao parque: só admin (lê registro e arquivos)
	mux.Handle("POST /painel/perguntas", a.sameOrigin(a.adminAction(a.askAction)))                                           // perguntas ao parque
	mux.Handle("GET /painel/perguntas/{id}", a.adminAction(a.questionPage))                                                  // perguntas ao parque
	mux.Handle("GET /painel/perguntas/{id}/csv", a.adminAction(a.questionCSV))                                               // perguntas ao parque
	mux.Handle("GET /painel/perguntas/{id}/item", a.adminAction(a.questionItemPage))                                         // perguntas por usuário: quem tem o item
	mux.Handle("GET /painel/shield", a.panelPage(a.shieldPage))                                                              // Atende+ Shield (docs/shield.md)
	mux.Handle("GET /painel/shield/equipamentos.csv", a.panelPage(a.shieldMachinesCSV))                                      // Atende+ Shield
	mux.Handle("GET /painel/shield/pessoas.csv", a.panelPage(a.shieldPlayersCSV))                                            // Atende+ Shield
	mux.Handle("POST /painel/shield/politica", a.sameOrigin(a.adminAction(a.shieldPolicyAction)))                            // Atende+ Shield
	mux.Handle("POST /painel/shield/missoes", a.sameOrigin(a.adminAction(a.shieldMissionAction)))                            // Atende+ Shield
	mux.Handle("POST /painel/shield/missoes/{id}/estado", a.sameOrigin(a.adminAction(a.shieldMissionStateAction)))           // Atende+ Shield
	mux.Handle("POST /painel/shield/excecoes", a.sameOrigin(a.adminAction(a.shieldExceptionAction)))                         // Atende+ Shield
	mux.Handle("POST /painel/shield/excecoes/{id}/revogar", a.sameOrigin(a.adminAction(a.shieldRevokeAction)))               // Atende+ Shield
	mux.Handle("POST /painel/shield/andares", a.sameOrigin(a.adminAction(a.shieldFloorsAction)))                             // Atende+ Shield: nomes das faixas como andares
	mux.Handle("POST /painel/shield/pessoas/{id}/ajuste", a.sameOrigin(a.adminAction(a.shieldAdjustAction)))                 // Atende+ Shield: a compensação do admin, auditada
	mux.Handle("POST /painel/shield/zerar", a.sameOrigin(a.adminAction(a.shieldResetAction)))                                // Atende+ Shield: zera o XP de todos, auditado
	mux.Handle("POST /painel/shield/competicoes", a.sameOrigin(a.adminAction(a.shieldCompetitionAction)))                    // Atende+ Shield: grupos de competição
	mux.Handle("POST /painel/shield/competicoes/{id}/excluir", a.sameOrigin(a.adminAction(a.shieldCompetitionDeleteAction))) // Atende+ Shield
	mux.Handle("GET /painel/ao-vivo", a.panelPage(a.livePage))                                                               // live.go: dashboards ao vivo
	mux.Handle("GET /painel/alertas", a.panelPage(a.alertsPage))                                                             // docs/monitoramento.md
	mux.Handle("GET /painel/alertas/antivirus", a.panelPage(a.antivirusPage))
	mux.Handle("POST /painel/alertas/antivirus/reconhecer", a.sameOrigin(a.supportAction(a.staleAfter(a.ackAntivirusAction))))
	mux.Handle("POST /painel/alertas/lote", a.sameOrigin(a.adminAction(a.staleAfter(a.alertBatchAction))))                                 // fechar ou reconhecer em lote
	mux.Handle("POST /painel/alertas/{id}/reconhecer", a.sameOrigin(a.supportAction(a.staleAfter(a.ackAlertAction))))                      // docs/monitoramento.md
	mux.Handle("GET /painel/autoatendimento", a.panelPage(a.selfServiceReportPage))                                                        // Aula 17.7
	mux.Handle("POST /painel/autoatendimento/pedidos/{id}/aprovar", a.sameOrigin(a.adminAction(a.staleAfter(a.approveSelfServiceAction)))) // Aula 18.3
	mux.Handle("POST /painel/autoatendimento/pedidos/{id}/recusar", a.sameOrigin(a.adminAction(a.staleAfter(a.refuseSelfServiceAction))))
	mux.Handle("POST /painel/autoatendimento/sugestoes/{id}/responder", a.sameOrigin(a.adminAction(a.staleAfter(a.answerSuggestionAction))))
	mux.Handle("GET /painel/campanhas", a.panelPage(a.campaignsPage))
	mux.Handle("POST /painel/campanhas/nova", a.sameOrigin(a.adminAction(a.newCampaignAction)))
	mux.Handle("POST /painel/campanhas/arquivar-encerradas", a.sameOrigin(a.adminAction(a.archiveFinishedAction)))
	mux.Handle("GET /painel/campanhas/{id}", a.panelPage(a.campaignPage))
	mux.Handle("GET /painel/campanhas/{id}/resultado.csv", a.panelPage(a.campaignCSV))
	mux.Handle("POST /painel/campanhas/{id}/{op}", a.sameOrigin(a.adminAction(a.staleAfter(a.campaignChangeAction))))
	mux.Handle("GET /painel/implantacao", a.panelPage(a.deploymentPage))
	mux.Handle("POST /painel/implantacao/predios/janela", a.sameOrigin(a.adminAction(a.buildingWindowAction)))
	mux.Handle("GET /painel/implantacao/janelas", a.panelPage(a.windowBatchPage))
	mux.Handle("POST /painel/implantacao/janelas", a.sameOrigin(a.adminAction(a.windowBatchAction)))
	mux.Handle("GET /painel/grupos-implantacao", a.panelPage(movedTo("/painel/implantacao"))) // os endereços antigos (eram os grupos de implantação)
	mux.Handle("GET /painel/aneis", a.panelPage(movedTo("/painel/implantacao")))
	mux.Handle("POST /painel/maquinas/{id}/buscar", a.sameOrigin(a.supportAction(a.rescanAction)))
	mux.Handle("POST /painel/maquinas/{id}/ligar", a.sameOrigin(a.supportAction(a.wakeOnLANAction))) // docs/wake-on-lan.md, Aula 22.2
	mux.Handle("POST /painel/jobs/{id}/cancelar", a.sameOrigin(a.adminAction(a.cancelJobAction)))
	mux.Handle("POST /painel/maquinas/{id}/atualizar", a.sameOrigin(a.adminAction(a.updateAction)))
	mux.Handle("POST /painel/maquinas/{id}/reiniciar", a.sameOrigin(a.adminAction(a.rebootAction)))
	mux.Handle("POST /painel/maquinas/{id}/windows/instalar", a.sameOrigin(a.adminAction(a.winUpdateAction))) // Aula 16.3
	mux.Handle("POST /painel/maquinas/{id}/macos/atualizar", a.sameOrigin(a.adminAction(a.macOrderAction)))   // docs/macos.md
	mux.Handle("POST /painel/maquinas/{id}/https", a.sameOrigin(a.adminAction(a.serverURLAction)))
	mux.Handle("POST /painel/maquinas/{id}/terceiros/atualizar", a.sameOrigin(a.adminAction(a.thirdPartyUpdateAction)))
	mux.Handle("POST /painel/maquinas/{id}/software/remover", a.sameOrigin(a.adminAction(a.removeSoftwareAction)))    // remover um programa (job desinstalar)
	mux.Handle("POST /painel/maquinas/{id}/software/instalar", a.sameOrigin(a.supportAction(a.linuxInstallAction)))   // docs/linux.md: o da lista da TI; outro pacote, só o administrador
	mux.Handle("POST /painel/maquinas/{id}/bios/preparar", a.sameOrigin(a.adminAction(a.prepareBIOSAction)))          // Aula 21.4
	mux.Handle("POST /painel/maquinas/{id}/bios/{guarda}/revelar", a.sameOrigin(a.adminAction(a.revealBIOSAction)))   // Aula 21.4
	mux.Handle("POST /painel/maquinas/{id}/bios/{guarda}/gravar", a.sameOrigin(a.adminAction(a.writeBIOSAction)))     // Aula 21.5
	mux.Handle("POST /painel/maquinas/{id}/bios/{guarda}/resolver", a.sameOrigin(a.adminAction(a.resolveBIOSAction))) // Aula 21.5
	mux.Handle("GET /painel/bios/versoes", a.panelPage(a.biosVersionPage))                                            // docs/bios-versoes.md
	mux.Handle("GET /painel/bios/mudancas", a.panelPage(a.biosChangesPage))                                           // docs/bios-mudancas.md
	mux.Handle("GET /painel/bios/certificados", a.panelPage(a.biosCertsPage))                                         // docs/bios-certificados.md
	mux.Handle("GET /painel/bios/certificados.csv", a.panelPage(a.biosCertsPage))
	mux.Handle("GET /painel/bios/versoes.csv", a.panelPage(a.biosVersionCSV))
	mux.Handle("POST /painel/bios/versoes/minima", a.sameOrigin(a.adminAction(a.biosMinimumAction)))
	mux.Handle("GET /painel/servidores", a.panelPage(a.serversPage)) // docs/excecoes.md
	mux.Handle("GET /painel/excecoes", a.adminAction(a.exceptionsPage))
	mux.Handle("POST /painel/excecoes", a.sameOrigin(a.adminAction(a.exceptionGrantAction)))
	mux.Handle("POST /painel/excecoes/{id}/encerrar", a.sameOrigin(a.adminAction(a.exceptionEndAction)))
	mux.Handle("GET /painel/bios", a.panelPage(a.biosHubPage))                 // docs/bios.md
	mux.Handle("GET /painel/bios/inicializacao", a.panelPage(a.bootFleetPage)) // docs/bios-inicializacao.md
	mux.Handle("POST /painel/bios/inicializacao", a.sameOrigin(a.adminAction(a.bootFleetAction)))
	mux.Handle("GET /painel/bios/parametros", a.adminAction(a.biosParamPage)) // docs/bios-config.md, seção 13
	mux.Handle("POST /painel/bios/parametros", a.sameOrigin(a.adminAction(a.biosParamAction)))
	mux.Handle("GET /painel/bios/padrao", a.adminAction(a.biosStdPage))                  // docs/bios-config.md, seção 9
	mux.Handle("POST /painel/bios/padrao", a.sameOrigin(a.adminAction(a.biosStdAction))) // idem
	mux.Handle("POST /painel/bios/padrao/continuar", a.sameOrigin(a.adminAction(a.biosStdResumeAction)))
	mux.Handle("GET /painel/bios/rotacao", a.adminAction(a.biosRotatePage)) // docs/bios-rotacao.md
	mux.Handle("POST /painel/bios/copia", a.sameOrigin(a.adminAction(a.biosCopyDownload)))
	mux.Handle("GET /painel/bios/rotacao.csv", a.adminAction(a.biosAgesCSV))
	mux.Handle("POST /painel/bios/rotacao/continuar", a.sameOrigin(a.adminAction(a.biosResumeAction)))
	mux.Handle("GET /painel/bios/lote", a.adminAction(a.biosLotePage))                                   // docs/bios-senha.md, seção 12
	mux.Handle("POST /painel/bios/lote", a.sameOrigin(a.adminAction(a.biosLoteAction)))                  // idem
	mux.Handle("POST /painel/maquinas/{id}/bios/parar", a.sameOrigin(a.adminAction(a.rebootIntoAction))) // docs/bios-config.md, seção 11
	mux.Handle("POST /painel/maquinas/{id}/bios/ordem", a.sameOrigin(a.adminAction(a.bootOrderAction)))  // docs/bios-inicializacao.md
	mux.Handle("GET /painel/maquinas/{id}/bios/iguais", a.adminAction(a.biosEqualPage))                  // docs/bios-config.md, seção 12
	mux.Handle("POST /painel/maquinas/{id}/bios/iguais", a.sameOrigin(a.adminAction(a.biosEqualAction)))
	mux.Handle("POST /painel/maquinas/{id}/bios/herdar", a.sameOrigin(a.adminAction(a.inheritBIOSAction)))       // docs/bios-senha.md, seção 13
	mux.Handle("POST /painel/maquinas/{id}/bios/configurar", a.sameOrigin(a.adminAction(a.configureBIOSAction))) // docs/bios-config.md
	// Configuração (Aula 15.2): só admin, inclusive para ver.
	mux.Handle("GET /painel/configuracao", a.adminAction(a.settingsPage))
	mux.Handle("GET /painel/configuracao/auditoria.csv", a.adminAction(a.auditCSV))
	mux.Handle("POST /painel/configuracao/auditoria/conferir", a.sameOrigin(a.adminAction(a.auditVerifyAction)))
	mux.Handle("POST /painel/configuracao/auditoria/siem", a.sameOrigin(a.adminAction(a.siemTestAction)))
	mux.Handle("GET /painel/configuracao/agente/arquivo/{name}", a.adminAction(a.agentFile))
	mux.Handle("GET /painel/configuracao/agente/ca.crt", a.adminAction(a.agentCAFile))
	mux.Handle("POST /painel/configuracao/agente/token", a.sameOrigin(a.adminAction(a.createTokenAction)))
	mux.Handle("GET /painel/configuracao/agente/token/{id}", a.adminAction(a.tokenPage)) // tokenpage.go
	mux.Handle("POST /painel/configuracao/agente/windows", a.sameOrigin(a.adminAction(a.winInstallerAction)))
	mux.Handle("POST /painel/configuracao/agente/mac", a.sameOrigin(a.adminAction(a.macInstallerAction)))
	mux.Handle("POST /painel/configuracao/agente/linux", a.sameOrigin(a.adminAction(a.linuxInstallerAction)))
	mux.Handle("POST /painel/configuracao/agente/token/{id}/revogar", a.sameOrigin(a.adminAction(a.revokeTokenAction)))
	mux.Handle("POST /painel/configuracao/agente/token/{id}/renovar", a.sameOrigin(a.adminAction(a.renewTokenAction)))
	mux.Handle("POST /painel/configuracao/agente/recusados/limpar", a.sameOrigin(a.adminAction(a.clearRefusedAction)))
	mux.Handle("POST /painel/configuracao/parametros", a.sameOrigin(a.adminAction(a.paramsAction)))                // Aula 19.2
	mux.Handle("POST /painel/configuracao/parametros/restaurar", a.sameOrigin(a.adminAction(a.paramsResetAction))) // Aula 19.2
	mux.Handle("POST /painel/configuracao/aparencia/logo", a.sameOrigin(a.adminAction(a.logoAction)))              // Aula 19.1
	mux.Handle("POST /painel/configuracao/localizacoes", a.sameOrigin(a.adminAction(a.floorLocationsAction)))
	mux.Handle("POST /painel/configuracao/patrimonio", a.sameOrigin(a.adminAction(a.importAssetsAction))) // Aula 23.6
	// Execução de scripts remotos (Aula 23.8).
	mux.Handle("GET /painel/scripts", a.adminAction(a.scriptsPage))
	mux.Handle("POST /painel/scripts", a.sameOrigin(a.adminAction(a.uploadBundleAction)))
	mux.Handle("POST /painel/scripts/{id}/executar", a.sameOrigin(a.adminAction(a.runScriptAction)))
	mux.Handle("POST /painel/scripts/{id}/configurar", a.sameOrigin(a.adminAction(a.saveScriptExecutionAction)))
	mux.Handle("POST /painel/scripts/{id}/plantao", a.sameOrigin(a.adminAction(a.onCallScriptAction)))
	mux.Handle("POST /painel/scripts/{id}/excluir", a.sameOrigin(a.adminAction(a.deleteBundleAction)))
	// Descoberta de rede (Aula 23.7).
	mux.Handle("GET /painel/descoberta", a.adminAction(a.discoveryPage))
	mux.Handle("GET /painel/descoberta.csv", a.adminAction(a.discoveryCSV))
	mux.Handle("POST /painel/descoberta/faixas", a.sameOrigin(a.adminAction(a.addRangeAction)))
	mux.Handle("POST /painel/descoberta/faixas/{id}/{op}", a.sameOrigin(a.adminAction(a.rangeOpAction)))
	mux.Handle("POST /painel/descoberta/varrer", a.sameOrigin(a.adminAction(a.scanAction)))
	mux.Handle("POST /painel/descoberta/vizinhos/varrer", a.sameOrigin(a.adminAction(a.neighborsSweepAction))) // docs/vizinhos.md
	mux.Handle("POST /painel/descoberta/etiqueta", a.sameOrigin(a.adminAction(a.deviceLabelAction)))           // idem: o que é cada endereço
	mux.Handle("POST /painel/configuracao/descoberta", a.sameOrigin(a.adminAction(a.discoveryCredentialAction)))
	mux.Handle("POST /painel/configuracao/bios/senha-padrao", a.sameOrigin(a.adminAction(a.setFleetPasswordAction)))            // docs/bios-senha.md, seção 10
	mux.Handle("POST /painel/configuracao/bios/senha-padrao/remover", a.sameOrigin(a.adminAction(a.deleteFleetPasswordAction))) // docs/bios-senha.md, seção 10
	mux.Handle("POST /painel/configuracao/notificacoes/teste", a.sameOrigin(a.adminAction(a.notifyTestAction)))
	mux.Handle("POST /painel/entrar/codigo", a.sameOrigin(a.secondStep))                                                   // docs/segundo-fator.md
	mux.Handle("GET /painel/autenticador", a.panelPage(a.factorPage))                                                      // idem
	mux.Handle("POST /painel/autenticador/novo", a.sameOrigin(a.ownAction(a.factorNewAction)))                             // idem
	mux.Handle("POST /painel/autenticador/confirmar", a.sameOrigin(a.ownAction(a.factorConfirmAction)))                    // idem
	mux.Handle("POST /painel/autenticador/reserva", a.sameOrigin(a.ownAction(a.factorCodesAction)))                        // idem
	mux.Handle("POST /painel/autenticador/remover", a.sameOrigin(a.ownAction(a.factorRemoveAction)))                       // idem
	mux.Handle("POST /painel/autenticador/zerar", a.sameOrigin(a.adminAction(a.factorResetAction)))                        // idem
	mux.Handle("GET /painel/telegram", a.panelPage(a.myTelegramPage))                                                      // o vínculo de quem não vê a Configuração
	mux.Handle("POST /painel/telegram/autenticador/novo", a.sameOrigin(a.supportAction(a.telegramTOTPNewAction)))          // docs/telegram.md
	mux.Handle("POST /painel/telegram/autenticador", a.sameOrigin(a.supportAction(a.telegramTOTPAction)))                  // idem
	mux.Handle("POST /painel/telegram/codigo", a.sameOrigin(a.supportAction(a.telegramCodeAction)))                        // idem
	mux.Handle("POST /painel/configuracao/telegram/canal-teste", a.sameOrigin(a.adminAction(a.telegramChannelTestAction))) // idem
	mux.Handle("POST /painel/telegram/desvincular", a.sameOrigin(a.supportAction(a.telegramUnlinkAction)))                 // idem
	mux.Handle("POST /painel/configuracao/autoatendimento", a.sameOrigin(a.adminAction(a.selfServiceOfferAction)))         // Aula 17.1
	mux.Handle("POST /painel/configuracao/acesso/testar-ad", a.sameOrigin(a.adminAction(a.testADAction)))
	mux.Handle("POST /painel/configuracao/acesso/conferir-contas", a.sameOrigin(a.adminAction(a.checkAccountsAction)))
	mux.Handle("POST /painel/configuracao/acesso/testar-oidc", a.sameOrigin(a.adminAction(a.testOIDCAction)))
	mux.Handle("POST /painel/configuracao/acesso/usuarios", a.sameOrigin(a.adminAction(a.createLocalUserAction)))
	mux.Handle("POST /painel/configuracao/acesso/usuarios/{name}/senha", a.sameOrigin(a.adminAction(a.resetLocalPasswordAction)))
	mux.Handle("POST /painel/configuracao/acesso/usuarios/{name}/remover", a.sameOrigin(a.adminAction(a.deleteLocalUserAction)))
	mux.Handle("POST /painel/configuracao/acesso/sessoes/{id}/encerrar", a.sameOrigin(a.adminAction(a.endSessionAction)))
	mux.Handle("POST /painel/configuracao/acesso/sessoes/usuario", a.sameOrigin(a.adminAction(a.endUserSessionsAction)))
	// Leitura: exigem a sessão do painel.
	mux.Handle("GET /api/v1/machines/{id}/inventory", a.sessionAuth(a.getInventory))
	mux.Handle("GET /api/v1/machines/{id}/scan", a.sessionAuth(a.getScan))
	mux.Handle("GET /api/v1/machines", a.sessionAuth(a.listMachines))
	mux.Handle("GET /api/v1/identity-links", a.sessionAuth(a.listIdentityLinks))
	mux.Handle("GET /api/v1/provision/platforms", a.sessionAuth(a.provisionPlatformsJSON)) // docs/openapi-provisionamento.json
	mux.Handle("GET /api/v1/provision/orders", a.sessionAuth(a.provisionOrdersJSON))
	mux.Handle("GET /api/v1/provision/orders/{id}", a.sessionAuth(a.provisionOrderJSON))
	mux.Handle("GET /api/v1/provision/orders/{id}/preview", a.sessionAuth(a.provisionPreviewJSON))
	mux.Handle("GET /api/v1/machines/{id}/compliance", a.sessionAuth(a.machineCompliance))
	mux.Handle("GET /api/v1/compliance", a.sessionAuth(a.fleetCompliance))

	// Ordem: o ID existe antes do log; o log enxerga o 500 produzido pela recuperação.
	return withRequestID(withAccessLog(logger, a.observe, withRecover(logger, SecurityHeaders(a.withErrorPages(withGzip(mux))))))
}

// machineID lê e valida o {id} da URL nas rotas de leitura. Em caso de erro, já respondeu.
func (a *api) machineID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid_machine_id", "ID de máquina inválido")
		return "", false
	}
	return id, true
}

// submitInventory recebe o inventário da máquina autenticada.
func (a *api) submitInventory(w http.ResponseWriter, r *http.Request, id string) {
	var rep protocol.InventoryReport
	if !decodeJSON(w, r, &rep) {
		return
	}
	if rep.SchemaVersion != protocol.InventorySchemaVersion {
		writeError(w, http.StatusUnprocessableEntity, "unsupported_schema",
			"schema_version do inventário não suportado (este servidor aceita a versão 1)")
		return
	}
	if !hashPattern.MatchString(rep.Hash) {
		writeError(w, http.StatusUnprocessableEntity, "invalid_hash", "hash ausente ou fora do formato sha256:<64 hex>")
		return
	}
	if rep.OS.Family == "" {
		writeError(w, http.StatusUnprocessableEntity, "missing_os", "o relatório não identifica o sistema operacional")
		return
	}
	// Aula 21.1: o firmware só entra com os valores conhecidos; fora disso, fica de fora (o
	// resto do inventário segue) e o motivo vai para os erros do relatório.
	if hw := rep.Hardware; hw != nil && hw.Firmware != nil {
		if err := hw.Firmware.Check(); err != nil {
			a.logger.Warn("inventário: firmware descartado", "machine_id", id, "error", err)
			hw.Firmware = nil
			rep.Errors = append(rep.Errors, "firmware: descartado pelo servidor: "+err.Error())
		}
	}
	// Aula 22.1: o mesmo para o bloco de ligar pela rede.
	if hw := rep.Hardware; hw != nil && hw.Wake != nil {
		if err := hw.Wake.Check(); err != nil {
			a.logger.Warn("inventário: ligar pela rede descartado", "machine_id", id, "error", err)
			hw.Wake = nil
			rep.Errors = append(rep.Errors, "ligar pela rede: descartado pelo servidor: "+err.Error())
		}
	}

	// O marcador do .bat de senha da BIOS (docs/bios-senha.md, seção 11): o agente anterior à
	// correção manda a senha em uso como a versão de um programa. Ela não entra no banco.
	if n := bioslegacy.Redact(rep.Software); n > 0 {
		a.logger.Warn("inventário: senha da BIOS do marcador descartada (atualize o agente desta máquina)", "machine_id", id,
			"entradas", n, "agent_version", rep.AgentVersion)
	}

	var before protocol.InventoryReport
	if rep.Hardware != nil && rep.Hardware.Firmware != nil {
		var err error
		if before, _, err = a.store.LatestInventory(r.Context(), id); err != nil {
			a.internalError(w, r, "ler o inventário anterior", err)
			return
		}
	}
	stored, err := a.store.SaveInventory(r.Context(), id, rep)
	if err != nil {
		a.internalError(w, r, "gravar inventário", err)
		return
	}
	serial := ""
	if rep.Hardware != nil {
		serial = rep.Hardware.SerialNumber
	}
	a.noteArrival(r.Context(), id, serial, rep.OS.Hostname)
	a.noteOrderBIOS(r.Context(), id, rep)
	a.checkClock(r, id, rep.CollectedAt)
	if stored {
		a.checkSoftwarePolicy(r.Context(), id, rep)
		a.noteBIOSChanges(r.Context(), id, before, rep)
	}

	status, code := "unchanged", http.StatusOK
	if stored {
		status, code = "stored", http.StatusCreated
	}
	writeJSON(w, code, protocol.SubmitResponse{Status: status, Hash: rep.Hash, ServerTime: a.now()})
}

// submitScan recebe a busca de atualizações da máquina autenticada.
func (a *api) submitScan(w http.ResponseWriter, r *http.Request, id string) {
	var rep protocol.PatchScanReport
	if !decodeJSON(w, r, &rep) {
		return
	}
	if rep.SchemaVersion != protocol.PatchSchemaVersion {
		writeError(w, http.StatusUnprocessableEntity, "unsupported_schema",
			"schema_version da busca não suportado (este servidor aceita a versão 2)")
		return
	}
	if err := a.store.SaveScan(r.Context(), id, rep); err != nil {
		a.internalError(w, r, "gravar busca", err)
		return
	}
	a.checkClock(r, id, rep.ScannedAt)
	writeJSON(w, http.StatusCreated, protocol.SubmitResponse{Status: "stored", ServerTime: a.now()})
}

func (a *api) getInventory(w http.ResponseWriter, r *http.Request) {
	id, ok := a.machineID(w, r)
	if !ok {
		return
	}
	rep, found, err := a.store.LatestInventory(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler inventário", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "nenhum inventário recebido desta máquina")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (a *api) getScan(w http.ResponseWriter, r *http.Request) {
	id, ok := a.machineID(w, r)
	if !ok {
		return
	}
	rep, found, err := a.store.LatestScan(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler busca", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "nenhuma busca recebida desta máquina")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (a *api) listMachines(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Machines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar máquinas", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *api) listIdentityLinks(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.IdentityLinks(r.Context())
	if err != nil {
		a.internalError(w, r, "listar alertas de identidade", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// checkClock registra quando o horário da coleta diverge do relógio do servidor
// (decisão da Aula 0.1: o servidor calcula o desvio).
func (a *api) checkClock(r *http.Request, id string, collectedAt time.Time) {
	if collectedAt.IsZero() {
		return
	}
	skew := a.now().Sub(collectedAt)
	if skew > maxClockSkew || skew < -maxClockSkew {
		a.logger.Warn("relógio do agente divergente do servidor",
			"machine_id", id, "skew_seconds", int64(skew.Seconds()), "request_id", RequestID(r.Context()))
	}
}

// internalError registra a causa e responde 500 sem expor detalhes internos ao cliente.
func (a *api) internalError(w http.ResponseWriter, r *http.Request, op string, err error) {
	if isPanel(r) && machineGone(err) { // não é falha: a página estava aberta desde antes de o computador sair do parque
		http.Error(w, "este computador foi aposentado ou não existe mais no patchd: nada foi pedido", http.StatusConflict)
		return
	}
	a.logger.Error("falha interna", "op", op, "error", err, "request_id", RequestID(r.Context()))
	if isPanel(r) {
		panelError(w, RequestID(r.Context()))
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "erro interno do servidor")
}

// movedTo redireciona para o endereço novo, com a mesma consulta (?estado=...). A página nova
// confere a sessão como sempre.
func movedTo(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		to := path
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		// #nosec G710 -- path is a fixed route supplied by the server; input only follows the query delimiter
		http.Redirect(w, r, to, http.StatusMovedPermanently)
	}
}

// WithBackground liga as tarefas do painel que rodam sozinhas (o recálculo do Shield) até o
// ctx acabar.
func WithBackground(ctx context.Context) Option {
	return func(a *api) { a.bg = ctx }
}

// stopping fecha quando o servidor vai encerrar: quem segura um pedido à espera de novidade solta, e o encerramento não espera os 10 s dele. nil: sem prazo.
func (a *api) stopping() <-chan struct{} {
	if a.bg == nil {
		return nil
	}
	return a.bg.Done()
}
