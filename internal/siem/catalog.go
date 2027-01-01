package siem

import (
	"strings"

	"github.com/tasantiago/patchd/internal/posture"
)

// As ações que não são de ninguém (store.SecurityEvent): o que o computador, a rede ou o próprio servidor contam.
const (
	MachineEnrolled = "maquina.registrar"
	EnrollRefused   = "registro.recusado"
	BadCredential   = "maquina.credencial_recusada" // #nosec G101 -- nome de uma ação, não uma credencial
	SameIdentity    = "maquina.identidade_repetida"
	OtherOrigin     = "painel.outra_origem"
	Bait            = "maquina.isca_mexida"
	Unisolated      = "maquina.isolamento_desfeito_nela"
	NotAllowed      = "maquina.programa_nao_autorizado"
	BIOSOpened      = "maquina.bios_aberta_por_fora"
	SupportTouched  = "maquina.conta_de_suporte_mexida"
	AgentStopped    = "maquina.agente_parado"
	MissingSeen     = "maquina.desaparecida_vista"
	ServerStarted   = "servidor.iniciar"
	Started         = "siem.iniciar"
	Tested          = "siem.testar"
	Alive           = "siem.vivo"
	postureWorse    = "maquina.protecao_caiu."
	postureBetter   = "maquina.protecao_voltou."
)

// PostureAction: a ação de uma conferência da segurança que mudou.
func PostureAction(check string, worse bool) string {
	if worse {
		return postureWorse + check
	}
	return postureBetter + check
}

// Labels: o nome de cada uma, para quem lê.
var Labels = map[string]string{ // #nosec G101 -- nomes de ações, não credenciais
	MachineEnrolled: "Computador registrado", EnrollRefused: "Registro de computador recusado",
	BadCredential: "Credencial de computador recusada", SameIdentity: "Computador com a identidade de outro (clone ou reinstalação)",
	OtherOrigin: "Formulário do painel vindo de outro site, recusado", Bait: "Isca mexida: possível sequestro de arquivos",
	Unisolated: "Isolamento desfeito no próprio computador, sem a TI pedir", NotAllowed: "Programa não autorizado apareceu",
	BIOSOpened:     "Proteção da BIOS tirada por fora do patchd",
	SupportTouched: "Conta de suporte da TI mexida por fora do patchd",
	AgentStopped:   "O agente foi parado, desativado ou apagado no computador",
	MissingSeen:    "Computador desaparecido deu sinal",
	ServerStarted:  "Servidor do patchd iniciado", Started: "Envio ao SIEM ligado", Tested: "Teste do envio ao SIEM", Alive: "O envio ao SIEM está vivo",
}

func label(action string) string {
	for _, p := range []struct{ prefix, text string }{{postureWorse, "Proteção caiu: "}, {postureBetter, "Proteção voltou: "}} {
		if id, ok := strings.CutPrefix(action, p.prefix); ok {
			if c, ok := posture.ByID(id); ok {
				id = c.Label
			}
			return p.text + id
		}
	}
	return Labels[action]
}

// kind é o que o SIEM precisa saber de uma ação além do nome.
type kind struct {
	severity int      // 0 a 10, a escala do CEF: 0 a 3 baixa, 4 a 6 média, 7 e 8 alta, 9 e 10 muito alta
	category string   // a do Elastic Common Schema (event.category)
	attack   []string // as técnicas do MITRE ATT&CK (20.2) que a ação pode ser
	failure  bool     // foi recusada, ou não deu certo
}

const (
	catAuth    = "authentication"
	catIAM     = "iam"
	catConfig  = "configuration"
	catHost    = "host"
	catMalware = "malware"
	catProcess = "process"
	catPackage = "package"
	catFile    = "file"
	catNetwork = "network"
)

// kinds: as ações, da mais exata para o prefixo (terminado em ponto). A que não está aqui é baixa: uma ação comum de quem administra.
var kinds = map[string]kind{
	"login.":                 {3, catAuth, nil, false},
	"login.ok":               {1, catAuth, []string{"T1078"}, false},
	"login.recusado":         {4, catAuth, []string{"T1110"}, true},
	"login.bloqueado":        {6, catAuth, []string{"T1110"}, true},
	"login.ataque":           {8, catAuth, []string{"T1110"}, true},
	"login.codigo_recusado":  {6, catAuth, []string{"T1078", "T1110"}, true},
	"login.codigo_bloqueado": {8, catAuth, []string{"T1078", "T1110"}, true},
	"login.codigo_reserva":   {5, catAuth, []string{"T1078"}, false},
	"conta.":                 {3, catAuth, nil, false},
	"sessao.":                {1, catAuth, nil, false},
	"acesso.negado":          {5, catIAM, []string{"T1078"}, true},
	OtherOrigin:              {6, catAuth, nil, true},

	"fator.":                 {5, catIAM, []string{"T1556.006"}, false},
	"fator.zerar":            {7, catIAM, []string{"T1556.006"}, false},
	"cli.user.":              {6, catIAM, []string{"T1098"}, false},
	"cli.user.create":        {6, catIAM, []string{"T1136"}, false},
	"cli.user.factor-reset":  {7, catIAM, []string{"T1556.006"}, false},
	"usuario.":               {6, catIAM, []string{"T1098"}, false},
	"usuario.criar":          {6, catIAM, []string{"T1136"}, false},
	"admin_tempo.":           {4, catIAM, []string{"T1098"}, false},
	"telegram.":              {3, catIAM, nil, false},
	"telegram.vincular":      {5, catIAM, []string{"T1098"}, false},
	"telegram.codigo_errado": {5, catAuth, []string{"T1110"}, true},
	"telegram.bloqueado":     {7, catAuth, []string{"T1110"}, true},

	"bios.senha.revelar":        {6, catIAM, []string{"T1555"}, false},
	"bios.senha.ficha":          {4, catIAM, []string{"T1555"}, false},
	"bios.copia.baixar":         {6, catIAM, []string{"T1555"}, false},
	"bios.auto.parar":           {5, catConfig, nil, false},
	"admin_local.revelar":       {6, catIAM, []string{"T1555"}, false},
	"admin_local.consertar":     {5, catIAM, nil, false},
	"admin_local.ligar":         {6, catIAM, []string{"T1098"}, false},
	"filevault.revelar":         {6, catIAM, []string{"T1555"}, false},
	"admin_local.senha_de_hoje": {5, catIAM, nil, false},

	"token.":                      {4, catIAM, nil, false},
	"cli.token.":                  {4, catIAM, nil, false},
	"registro.ataque":             {8, catHost, nil, true},
	MachineEnrolled:               {2, catHost, nil, false},
	EnrollRefused:                 {4, catHost, nil, true},
	BadCredential:                 {5, catAuth, []string{"T1078"}, true},
	SameIdentity:                  {5, catHost, []string{"T1036"}, false},
	"agente.":                     {3, catHost, nil, false},
	"cli.release.":                {6, catPackage, []string{"T1072"}, false},
	"cli.job.keygen":              {7, catConfig, nil, false},
	"cli.bios.rekey":              {7, catConfig, nil, false},
	"cli.bios.keygen":             {7, catConfig, nil, false},
	"cli.session.":                {5, catAuth, nil, false},
	"exportar.csv":                {3, catFile, []string{"T1213"}, false},
	"exportar.xlsx":               {3, catFile, []string{"T1213"}, false},
	"auditoria.":                  {4, catConfig, nil, false},
	"parametro.":                  {5, catConfig, nil, false},
	"cli.settings.":               {5, catConfig, nil, false},
	"script.":                     {5, catProcess, []string{"T1072", "T1059"}, false},
	"terminal.":                   {5, catProcess, []string{"T1072", "T1059"}, false},
	"terminal.negado":             {4, catProcess, nil, true},
	"tela.abrir_sem_pergunta":     {6, catProcess, []string{"T1219"}, false},
	"tela.sem_pergunta.autorizar": {7, catConfig, []string{"T1219", "T1685"}, false},
	"tela.sem_pergunta.encerrar":  {2, catConfig, nil, false},
	"bios.excecao.criar":          {5, catConfig, []string{"T1542"}, false},
	"tela.":                       {5, catProcess, []string{"T1219"}, false},
	"pergunta.criar":              {3, catHost, []string{"T1082"}, false},
	"descoberta.":                 {4, catNetwork, []string{"T1046"}, false},
	"vizinhos.":                   {4, catNetwork, []string{"T1046"}, false},
	"terceiros.":                  {3, catPackage, []string{"T1072"}, false},
	"terceiros.fonte":             {6, catPackage, []string{"T1195", "T1072"}, false},
	"terceiros.enviar":            {6, catPackage, []string{"T1072"}, false},
	"programa.":                   {3, catPackage, []string{"T1072"}, false},
	"patch.":                      {2, catPackage, nil, false},
	"entrega.":                    {1, catPackage, nil, false},
	"campanha.":                   {3, catPackage, []string{"T1072"}, false},
	"cli.":                        {4, catConfig, nil, false},
	"maquina.isolar":              {7, catHost, nil, false},
	"desaparecido.":               {7, catHost, nil, false},

	Bait:           {10, catMalware, []string{"T1486"}, false},
	BIOSOpened:     {7, catHost, []string{"T1542"}, false},
	SupportTouched: {7, catIAM, []string{"T1531", "T1098"}, false},
	Unisolated:     {9, catHost, []string{"T1685"}, false},
	NotAllowed:     {5, catPackage, []string{"T1204"}, false},
	AgentStopped:   {6, catHost, []string{"T1685"}, false},
	MissingSeen:    {7, catHost, nil, false},
	ServerStarted:  {3, catHost, nil, false},
	Started:        {3, catConfig, nil, false},
	Tested:         {0, catConfig, nil, false},
	Alive:          {0, catHost, nil, false},

	postureBetter:                       {1, catConfig, nil, false},
	postureWorse:                        {5, catConfig, nil, false},
	postureWorse + posture.Antivirus:    {7, catConfig, []string{"T1685"}, false},
	postureWorse + posture.Signatures:   {4, catConfig, []string{"T1685"}, false},
	postureWorse + posture.Firewall:     {6, catConfig, []string{"T1686"}, false},
	postureWorse + posture.Admins:       {7, catIAM, []string{"T1098"}, false},
	postureWorse + posture.Startup:      {8, catMalware, []string{"T1547"}, false},
	postureWorse + posture.Guesses:      {8, catAuth, []string{"T1110"}, true},
	postureWorse + posture.UAC:          {7, catConfig, []string{"T1548.002"}, false},
	postureWorse + posture.Memory:       {8, catConfig, []string{"T1003.001", "T1112"}, false},
	postureWorse + posture.Integrity:    {7, catConfig, []string{"T1553.006"}, false},
	postureWorse + posture.AccessCtl:    {6, catConfig, []string{"T1685"}, false},
	postureWorse + posture.RemoteLogin:  {6, catConfig, []string{"T1021"}, false},
	postureWorse + posture.Guest:        {6, catIAM, []string{"T1078.001"}, false},
	postureWorse + posture.NoPassword:   {7, catIAM, []string{"T1078.003"}, false},
	"auditoria.conferir.quebrada":       {10, catConfig, []string{"T1565.001"}, false},
	"parametro.alterar." + destination:  {8, catConfig, []string{"T1685"}, false},
	"parametro.restaurar.":              {5, catConfig, nil, false},
	"cli.settings.reset." + destination: {8, catConfig, []string{"T1685"}, false},
}

// destination: mudar para onde os eventos vão é a primeira coisa que faz quem não quer ser visto.
const destination = "destino"

// kindOf acha a ação exata ou o prefixo mais longo.
func kindOf(action string) kind {
	if k, ok := kinds[action]; ok {
		return k
	}
	for p := action; ; {
		i := strings.LastIndexByte(strings.TrimSuffix(p, "."), '.')
		if i < 0 {
			return kind{severity: 2, category: catConfig}
		}
		p = p[:i+1]
		if k, ok := kinds[p]; ok {
			return k
		}
	}
}
