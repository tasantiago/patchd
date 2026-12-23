package protocol

import "time"

// CapabilityFileVault (docs/filevault.md): o agente do macOS liga o FileVault no próximo login da pessoa e entrega a chave de
// recuperação à guarda, já fechada. Os anteriores recusam o job filevault.
const CapabilityFileVault = "filevault-v1"

// DiskKeyPath recebe a chave de recuperação já fechada (DiskKey).
const DiskKeyPath = "/api/v1/agent/disk-key"

// O que o pedido do FileVault espera, no Mac.
const (
	// FileVaultLogin: a pessoa sair da conta e entrar de novo; o macOS pede para ligar.
	FileVaultLogin = "entrada"
	// FileVaultTerminal: alguém rodar "patchd-agent filevault" naquele Mac, com a senha de uma conta que abre o disco.
	FileVaultTerminal = "terminal"
)

// MacFileVault é o pedido do FileVault que o agente guarda, no estado do check-in (MacState.FileVault). Se o disco está cifrado,
// quem diz é a segurança do dispositivo (Posture.Volumes).
type MacFileVault struct {
	JobID   int64     `json:"job_id"`
	Waiting string    `json:"waiting,omitempty"` // FileVaultLogin ou FileVaultTerminal
	Since   time.Time `json:"since"`
	// Unsent: há chave que ainda não chegou à guarda. O agente insiste.
	Unsent  bool   `json:"unsent,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// normalize corta o que vem do agente.
func (m *MacFileVault) normalize() {
	if m == nil {
		return
	}
	if m.Waiting != FileVaultLogin && m.Waiting != FileVaultTerminal {
		m.Waiting = ""
	}
	m.Problem = diagLine(m.Problem, maxDiagText)
}

// DiskKey é a chave de recuperação a caminho da guarda (POST DiskKeyPath). O agente a fecha antes de guardá-la no próprio disco,
// e só a apaga depois de o servidor confirmar.
type DiskKey struct {
	JobID  int64     `json:"job_id"`
	KeyID  string    `json:"key_id"` // a impressão da chave da guarda que fechou
	Sealed string    `json:"sealed"` // em base64 (internal/diskkey)
	MadeAt time.Time `json:"made_at"`
}
