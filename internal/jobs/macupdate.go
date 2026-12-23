package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
)

// TypeMacUpdate (docs/macos.md) pede ao Mac que cuide de uma atualização da Apple, sem MDM nem Apple
// Business. O job leva o rótulo que a busca do próprio Mac mostrou (softwareupdate --list), os prazos e,
// se for o caso, a conta que autoriza; o agente procura o rótulo de novo antes de usá-lo. Nenhum comando ou
// endereço vem do servidor.
//
// O job é a encomenda, e não a entrega: baixar, esperar a tomada, esperar ninguém estar usando ou esperar
// a pessoa autorizar leva de minutos a dias. O andamento vai no estado de cada check-in
// (protocol.MacUpdate), e quem diz que atualizou é a versão instalada.
const TypeMacUpdate = "macos_update"

// Limites.
const (
	MaxMacUpdates = 10
	// MaxMacDeadline: até quando a pessoa pode escolher a hora.
	MaxMacDeadline = 30 * 24 * time.Hour
)

// MacUpdate é um item da lista de atualizações da Apple.
type MacUpdate struct {
	Label   string `json:"label"`             // "macOS Tahoe 26.7.1-25G241", como a busca mostrou
	Version string `json:"version,omitempty"` // "26.7.1", para conferir
}

// MacUpdateParams são os parâmetros do job macos_update.
type MacUpdateParams struct {
	Updates []MacUpdate `json:"updates"`
	// Start: a janela de manutenção: antes dela, nem baixa. Ausente: começa já. O job vai antes, para o Mac
	// poder acordar sozinho na hora.
	Start *time.Time `json:"start,omitempty"`
	// AloneUntil: até quando o Mac pode instalar e reiniciar sozinho, só sem ninguém com a sessão aberta.
	// Ausente: ele nunca reinicia por conta própria.
	AloneUntil *time.Time `json:"alone_until,omitempty"`
	// Deadline: até quando a pessoa escolhe a hora. A Central lembra; nada é forçado depois dele.
	Deadline *time.Time `json:"deadline,omitempty"`
	MacAuthority
}

// MacAuthority é quem autoriza a atualização do sistema num Mac com Apple Silicon quando ele a faz sozinho (AloneUntil): a conta de
// suporte de que o patchd cuida (docs/admin-local.md). Só vai a quem anuncia protocol.CapabilityMacAlone.
type MacAuthority struct {
	Account  string `json:"account,omitempty"`
	Password string `json:"password,omitempty"` // fechada para a caixa daquele Mac, em base64
	BoxKey   string `json:"box_key,omitempty"`  // a impressão dessa caixa
}

func (a MacAuthority) validate(alone bool) error {
	if a == (MacAuthority{}) || alone && protocol.ValidMacSupport(a.Account) && sealedOK(a.Password) && boxKeyIDPattern.MatchString(a.BoxKey) {
		return nil
	}
	return errors.New("a conta que autoriza o macos_update sobra, falta ou é inválida")
}

// macLabel: o rótulo vira argumento do softwareupdate. Nunca começa com "-" (viraria opção), e só leva o
// que os rótulos da Apple usam.
var macLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+(),&'-]{0,199}$`)

// macVersion: "26.7.1", "18.6".
var macVersion = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,6}){0,4}$`)

// ParseMacUpdateParams lê e confere os parâmetros.
func ParseMacUpdateParams(raw json.RawMessage) (MacUpdateParams, error) {
	var p MacUpdateParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros do macos_update ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// Validate confere a lista. Os prazos são conferidos contra o relógio por quem usa.
func (p MacUpdateParams) Validate() error {
	if len(p.Updates) == 0 || len(p.Updates) > MaxMacUpdates {
		return fmt.Errorf("o macos_update leva de 1 a %d atualizações (veio %d)", MaxMacUpdates, len(p.Updates))
	}
	seen := map[string]bool{}
	for _, u := range p.Updates {
		switch {
		case !macLabel.MatchString(u.Label) || strings.TrimSpace(u.Label) != u.Label:
			return fmt.Errorf("rótulo de atualização inválido %q", u.Label)
		case u.Version != "" && !macVersion.MatchString(u.Version):
			return fmt.Errorf("versão inválida %q em %s", u.Version, u.Label)
		case seen[u.Label]:
			return fmt.Errorf("atualização repetida %q", u.Label)
		}
		seen[u.Label] = true
	}
	for _, t := range []*time.Time{p.Start, p.AloneUntil, p.Deadline} {
		if t != nil && t.IsZero() {
			return errors.New("prazo do macos_update vazio")
		}
	}
	if p.Start != nil && p.AloneUntil != nil && !p.AloneUntil.After(*p.Start) {
		return errors.New("a janela do macos_update termina antes de começar")
	}
	return p.validate(p.AloneUntil != nil)
}

// Labels devolve os rótulos, na ordem.
func (p MacUpdateParams) Labels() []string {
	out := make([]string, len(p.Updates))
	for i, u := range p.Updates {
		out[i] = u.Label
	}
	return out
}

// sourceSoftwareUpdate: a fonte da busca do Mac (a mesma constante do pacote patch, que importa este).
const sourceSoftwareUpdate = "softwareupdate"

// MacScan devolve o resultado da busca do Mac; ok falso: a busca não tem essa fonte (não é um Mac).
func MacScan(rep protocol.PatchScanReport) (protocol.ScanResult, bool) {
	i := slices.IndexFunc(rep.Scans, func(s protocol.ScanResult) bool { return s.Source == sourceSoftwareUpdate })
	if i < 0 {
		return protocol.ScanResult{}, false
	}
	return rep.Scans[i], true
}

// Por que uma atualização da lista não vai no job.
const (
	MacSkipUpgrade  = "troca de versão principal: o patchd só mostra"
	MacSkipApproval = "espera a aprovação em Patch"
	MacSkipLabel    = "rótulo fora do formato"
)

// MacUpdateFor diz se o item da busca pode ir num job, dadas as pendências aprovadas (approved) e as que
// ainda esperam (waiting) deste Mac. "" quando pode.
//
// A Apple só oferece a versão mais nova de cada linha, e ela traz as correções das anteriores. Então a
// 26.7.2 leva o que foi aprovado para a 26.7.1; mas, se a própria 26.7.2 corrige algo que ninguém aprovou
// ainda, espera. O que não é o sistema (Safari, ferramentas de linha de comando) não tem CVE no catálogo:
// quem decide é a pessoa que clica (direct).
func MacUpdateFor(u protocol.MissingUpdate, approved, waiting []protocol.PendingItem, direct bool) string {
	switch {
	case u.Classification == "upgrade":
		return MacSkipUpgrade
	case !macLabel.MatchString(u.ID):
		return MacSkipLabel
	case u.Package != "macOS":
		if direct {
			return ""
		}
		return MacSkipApproval
	}
	at := func(items []protocol.PendingItem, want int) bool {
		return slices.ContainsFunc(items, func(it protocol.PendingItem) bool {
			c, err := version.CompareDotted(it.FixedIn, u.FixedVersion)
			return err == nil && (c == 0 || want < 0 && c < 0)
		})
	}
	if at(approved, 0) || at(approved, -1) && !at(waiting, 0) {
		return ""
	}
	return MacSkipApproval
}

// MacUpdatesAll monta a lista do job com tudo o que a busca mostra e as aprovações deixam. skip: por que
// nenhuma foi, quando nenhuma foi.
func MacUpdatesAll(rep protocol.PatchScanReport, approved, waiting []protocol.PendingItem) (list []MacUpdate, skip string) {
	s, ok := MacScan(rep)
	switch {
	case !ok:
		return nil, "sem busca do macOS"
	case s.Missing == nil:
		return nil, "busca do macOS falhando"
	case len(s.Missing) == 0:
		return nil, "sem atualização da Apple na busca"
	}
	for _, u := range s.Missing {
		if why := MacUpdateFor(u, approved, waiting, false); why != "" {
			if skip == "" || why == MacSkipApproval {
				skip = why
			}
			continue
		}
		if len(list) < MaxMacUpdates {
			list = append(list, MacUpdate{Label: u.ID, Version: u.FixedVersion})
		}
	}
	if len(list) > 0 {
		skip = ""
	}
	return list, skip
}
