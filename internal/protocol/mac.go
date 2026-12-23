package protocol

import (
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/tasantiago/patchd/internal/texto"
)

// CapabilityMacUpdate (docs/macos.md): o agente do macOS cuida da atualização da Apple que o job
// macos_update pede, e conta o andamento no estado (MachineState.Mac). Os anteriores recusam o job.
const CapabilityMacUpdate = "macos-atualizar-v1"

// CapabilityMacAlone (docs/macos.md): num Mac com Apple Silicon, o agente autoriza a atualização do sistema com a conta de suporte
// de que o patchd cuida (jobs.MacAuthority), quando a TI deixa e ninguém está usando. Os anteriores recusam o job que a traz.
const CapabilityMacAlone = "macos-atualizar-sozinho-v1"

// CapabilityMacRestart (docs/macos.md): o agente do macOS reinicia quando a TI pede, mesmo sem reinício pendente (o macOS
// não diz se há um). Os anteriores recusam o job.
const CapabilityMacRestart = "macos-reiniciar-v1"

// CapabilityMacFixes (docs/correcoes-rapidas.md): o agente do macOS conhece as correções que só o Mac tem
// (jobs.MacFixes). Os anteriores recusam o job.
const CapabilityMacFixes = "correcao-macos-v1"

// MacState é o que só existe num Mac, no estado de cada check-in.
type MacState struct {
	// AppleSilicon: nele, a atualização do sistema precisa da autorização de um dono do volume. null: não
	// deu para saber.
	AppleSilicon *bool `json:"apple_silicon,omitempty"`
	// Owners: as contas deste Mac que podem autorizar (as que têm o token seguro). null: não deu para ler;
	// []: nenhuma.
	Owners []string `json:"owners"`
	// Auto: as preferências de atualização automática do próprio macOS. null: não lidas.
	Auto *MacAuto `json:"auto,omitempty"`
	// Update: a atualização que a TI encomendou. null: nenhuma.
	Update *MacUpdate `json:"update,omitempty"`
	// FileVault: o pedido do FileVault que ainda espera alguém, ou uma chave que ainda não chegou à guarda
	// (docs/filevault.md). null: nada.
	FileVault *MacFileVault `json:"filevault,omitempty"`
	// FullDisk: o agente tem o Acesso Total ao Disco, que o macOS só dá com a mão de alguém. null: não deu para saber.
	FullDisk *bool `json:"full_disk,omitempty"`
	// MDM: o servidor de MDM em que este Mac está registrado; "" nenhum. null: não deu para ler.
	MDM *string `json:"mdm,omitempty"`
	// ActivationLock: o Bloqueio de Ativação está ligado: só a Conta Apple de quem o ligou libera o Mac depois de apagado. null: o
	// modelo não tem, ou não deu para ler.
	ActivationLock *bool `json:"activation_lock,omitempty"`
}

// MacAuto são as preferências de Ajustes › Geral › Atualização de Software › Automática. null: o Mac usa o
// valor de fábrica, que não está gravado.
type MacAuto struct {
	Check    *bool `json:"check,omitempty"`    // procurar sozinho
	Download *bool `json:"download,omitempty"` // baixar sozinho
	Install  *bool `json:"install,omitempty"`  // instalar as atualizações do macOS
	Security *bool `json:"security,omitempty"` // respostas de segurança e arquivos do sistema
}

// Fases da atualização encomendada.
const (
	MacWaiting     = "esperando"  // espera a hora ou a condição; Blockers diz qual
	MacDownloading = "baixando"   // Percent diz quanto
	MacInstalling  = "instalando" // o Mac reinicia em seguida, se for o sistema
	MacPerson      = "pessoa"     // é a vez de quem usa o Mac: escolher a hora e autorizar na janela do macOS
	MacInstalled   = "instalada"  // a versão instalada já é a pedida
	MacFailed      = "falhou"     // depois das tentativas; Detail diz o que o macOS respondeu
)

// O que segura a atualização, ou falta para ela.
const (
	MacBlockTime    = "horario"  // a janela ainda não abriu
	MacBlockBattery = "bateria"  // fora da tomada
	MacBlockSpace   = "espaco"   // falta espaço no disco
	MacBlockHotspot = "celular"  // a internet vem do celular da pessoa
	MacBlockInUse   = "em-uso"   // alguém com a sessão aberta
	MacBlockNoOwner = "sem-dono" // nenhuma conta deste Mac pode autorizar (Apple Silicon)
	MacBlockAccount = "conta"    // há quem possa autorizar, e não é quem está usando o Mac
)

// MacUpdate é o andamento da atualização encomendada.
type MacUpdate struct {
	JobID    int64     `json:"job_id"`
	Title    string    `json:"title"`
	Version  string    `json:"version,omitempty"`
	Restart  bool      `json:"restart,omitempty"` // é o sistema: o Mac reinicia. Falso: a pessoa nem percebe
	Phase    string    `json:"phase"`
	Since    time.Time `json:"since"` // quando entrou nesta fase
	Percent  int       `json:"percent,omitempty"`
	Blockers []string  `json:"blockers,omitempty"`
	Detail   string    `json:"detail,omitempty"` // o que o macOS respondeu da última vez
	// Downloaded: a versão nova já está no disco: autorizada, a instalação começa na hora.
	Downloaded bool       `json:"downloaded,omitempty"`
	Deadline   *time.Time `json:"deadline,omitempty"`
	Size       int64      `json:"size,omitempty"`     // bytes do download
	Free       int64      `json:"free,omitempty"`     // bytes livres no disco do sistema
	Need       int64      `json:"need,omitempty"`     // bytes livres que a instalação pede
	Reminded   int        `json:"reminded,omitempty"` // quantas vezes a Central lembrou
}

// MyMac é a atualização do macOS para quem usa o Mac: a Central pergunta ao agente, sem o servidor.
type MyMac struct {
	Update       MacUpdate `json:"update"`
	AppleSilicon *bool     `json:"apple_silicon,omitempty"`
	// CanAuthorize: a conta de quem perguntou autoriza a atualização. null: não precisa, ou não deu para saber.
	CanAuthorize *bool    `json:"can_authorize,omitempty"`
	Owners       []string `json:"owners,omitempty"`     // quem pode, quando ela não pode
	OnBattery    *bool    `json:"on_battery,omitempty"` // null: Mac de mesa
	// Start: quando a janela de manutenção abre, se a encomenda espera por ela.
	Start *time.Time `json:"start,omitempty"`
	// Remind: está na hora de lembrar esta pessoa (só na pergunta que o ícone faz).
	Remind bool `json:"remind,omitempty"`
}

// Limites do que o servidor guarda.
const (
	maxMacOwners   = 50
	maxMacBlockers = 10
	maxMacText     = 500
)

// normalize corta o que passa dos limites e tira as quebras de linha: o estado vem da máquina.
func (m *MacState) normalize() {
	if m == nil {
		return
	}
	m.Owners = clipTexts(m.Owners, maxMacOwners, 100)
	m.FileVault.normalize()
	if m.MDM != nil {
		m.MDM = new(texto.Clip(oneLine(*m.MDM), 200))
	}
	u := m.Update
	if u == nil {
		return
	}
	u.Title, u.Version, u.Phase = texto.Clip(oneLine(u.Title), 200), texto.Clip(oneLine(u.Version), 40), texto.Clip(oneLine(u.Phase), 20)
	u.Detail = strings.TrimSpace(texto.Clip(strings.Join(strings.Fields(u.Detail), " "), maxMacText))
	u.Blockers = clipTexts(u.Blockers, maxMacBlockers, 20)
	u.Percent = min(max(u.Percent, 0), 100)
	u.Size, u.Free, u.Need = max(u.Size, 0), max(u.Free, 0), max(u.Need, 0)
}

// clipTexts corta a lista em n itens de até size bytes. nil continua nil (não lido).
func clipTexts(list []string, n, size int) []string {
	if len(list) > n {
		list = list[:n]
	}
	for i := range list {
		list[i] = texto.Clip(oneLine(list[i]), size)
	}
	return list
}

// MacBundle: o nome do arquivo de um programa do Mac ("/Applications/zoom.us.app" → "zoom.us"). O nome que o macOS mostra pode ser
// outro, e mudar com o idioma do Mac; o do arquivo, não. Vazio quando não é um programa, ou mora dentro de outro.
func (s Software) MacBundle() string {
	dir, file := path.Split(s.Source)
	name, ok := strings.CutSuffix(file, ".app")
	if !ok || !strings.HasPrefix(dir, "/") || strings.Contains(dir, ".app/") {
		return ""
	}
	return name
}

// MacApp: path é o caminho de um programa inteiro da pasta Aplicativos, direto nela ou na pasta do fabricante
// ("/Applications/X.app", "/Applications/Fabricante/X.app"). Não valem os do macOS (/System), os da pasta de uma pessoa nem
// um programa que mora dentro de outro.
func MacApp(path string) bool {
	rest, ok := strings.CutPrefix(path, "/Applications/")
	parts := strings.Split(rest, "/")
	if !ok || len(path) > 500 || len(parts) > 2 || strings.ContainsFunc(path, unicode.IsControl) {
		return false
	}
	for i, p := range parts {
		if p == "" || p[0] == '.' || strings.HasSuffix(p, ".app") != (i == len(parts)-1) {
			return false
		}
	}
	return true
}
