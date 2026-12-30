package protocol

import "slices"

// CapabilitySupportWatch (docs/admin-local.md): o agente do Linux confere se alguém mexeu na conta de suporte de que o patchd cuida, e sabe
// devolver o que ela perdeu na próxima troca de senha.
const CapabilitySupportWatch = "admin-local-guarda-v1"

// O que alguém fez com a conta de suporte por fora do patchd.
const (
	SupportPassword = "senha"     // a senha é outra
	SupportLocked   = "bloqueada" // bloqueada, vencida ou sem terminal: a senha certa não entra
	SupportGone     = "apagada"   // apagada, ou refeita com outro número
	SupportNoSudo   = "sudo"      // já não administra o computador
)

// SupportProblems: todos, na ordem em que aparecem.
var SupportProblems = []string{SupportGone, SupportPassword, SupportLocked, SupportNoSudo}

// SupportAccess, no estado de cada check-in: como está a conta de suporte desde a última troca feita pelo patchd. Nunca leva a senha, nem o
// resumo dela.
type SupportAccess struct {
	Account  string   `json:"account"`
	Problems []string `json:"problems,omitempty"` // vazio: como o patchd deixou
}

// normalize deixa só o que o servidor entende. Fora do formato, some.
func (s *SupportAccess) normalize() *SupportAccess {
	if s == nil || !ValidLinuxSupport(s.Account) {
		return nil
	}
	var known []string
	for _, p := range SupportProblems {
		if slices.Contains(s.Problems, p) {
			known = append(known, p)
		}
	}
	s.Problems = known
	return s
}
