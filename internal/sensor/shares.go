package sensor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A pergunta das pastas compartilhadas (jobs.SensorShares, Windows). Os compartilhamentos
// que alguém criou ficam no registro, em LanmanServer\Shares: um valor por compartilhamento
// (texto múltiplo: Path=, Type=, Remark=...) e, em Shares\Security, o descritor de segurança
// com as permissões do compartilhamento. Os administrativos (C$, ADMIN$, IPC$) o Windows cria
// sozinho e não ficam ali; o print$ e as impressoras ficam, e saem da lista.
//
// O descritor é lido aqui, em Go, byte a byte (nada de ponteiro para memória do registro), e
// as contas viram nome só quando o SID é conhecido: traduzir um SID do domínio consultaria o
// controlador, e o agente não sai da máquina para responder.

// Share é um compartilhamento como está no registro.
type Share struct {
	Name     string
	Fields   []string // o valor em texto múltiplo: "Path=C:\Dados", "Type=0", "Remark=..."
	Security []byte   // o descritor de segurança (vazio: sem permissão própria gravada)
}

// ShareList é o que o sistema informa: os compartilhamentos e se o serviço Servidor
// (LanmanServer) está rodando (sem ele, nada fica acessível pela rede).
type ShareList struct {
	Shares        []Share
	ServerRunning bool
}

// Os tipos do compartilhamento (o campo Type=, como no NetShareEnum).
const (
	shareTypeDisk    = 0
	shareTypeIPC     = 3 // a conversa entre programas: não é pasta
	shareTypeMask    = 0xff
	shareTypeSpecial = 0x80000000
)

// Direitos do compartilhamento (a máscara de acesso nas permissões).
const (
	shareFull   = 0x1f01ff // controle total
	accessWrite = 0x2      // FILE_WRITE_DATA
	accessAdd   = 0x4      // FILE_APPEND_DATA (criar pasta)
	accessDel   = 0x10000  // DELETE
	genericAll  = 0x10000000
	genericW    = 0x40000000
)

// wellKnownSIDs: as contas que se reconhecem pelo SID, sem perguntar a ninguém. broad: a
// conta alcança (quase) todo mundo da rede.
var wellKnownSIDs = map[string]struct {
	name  string
	broad bool
}{
	"S-1-1-0":      {"Todos", true},
	"S-1-5-7":      {"Anônimo", true},
	"S-1-5-2":      {"Rede", true},
	"S-1-5-4":      {"Interativo", false},
	"S-1-5-11":     {"Usuários autenticados", true},
	"S-1-5-18":     {"SYSTEM", false},
	"S-1-5-32-544": {"Administradores", false},
	"S-1-5-32-545": {"Usuários", true},
	"S-1-5-32-546": {"Convidados", true},
	"S-1-5-32-547": {"Usuários avançados", false},
	"S-1-5-32-551": {"Operadores de backup", false},
}

// domainRIDs: as contas do domínio (ou da máquina) que se reconhecem pelo fim do SID.
var domainRIDs = map[string]struct {
	name  string
	broad bool
}{
	"500": {"Administrador", false},
	"501": {"Convidado", true},
	"512": {"Admins. do domínio", false},
	"513": {"Usuários do domínio", true},
	"514": {"Convidados do domínio", true},
	"515": {"Computadores do domínio", false},
}

// accountName: o nome da conta do SID, e se ela alcança todo mundo.
func accountName(sid string) (string, bool) {
	if w, ok := wellKnownSIDs[sid]; ok {
		return w.name, w.broad
	}
	if strings.HasPrefix(sid, "S-1-5-21-") {
		if i := strings.LastIndexByte(sid, '-'); i > 0 {
			if d, ok := domainRIDs[sid[i+1:]]; ok {
				return d.name, d.broad
			}
		}
	}
	return sid, false
}

// shareACE: uma permissão do compartilhamento.
type shareACE struct {
	SID   string
	Allow bool
	Mask  uint32
}

// errShareSD: descritor de segurança ilegível.
var errShareSD = errors.New("descritor de segurança ilegível")

// parseShareSD lê o descritor de segurança autorrelativo (o formato do registro) e devolve as
// permissões do DACL. nullDACL: o DACL está presente e vazio de verdade (sem lista nenhuma),
// o que o Windows trata como acesso total para todos.
func parseShareSD(b []byte) (aces []shareACE, nullDACL bool, err error) {
	if len(b) < 20 || b[0] != 1 {
		return nil, false, errShareSD
	}
	control := binary.LittleEndian.Uint16(b[2:4])
	const daclPresent, selfRelative = 0x0004, 0x8000
	if control&selfRelative == 0 {
		return nil, false, errShareSD
	}
	if control&daclPresent == 0 {
		return nil, true, nil
	}
	off := int(binary.LittleEndian.Uint32(b[16:20]))
	if off == 0 {
		return nil, true, nil
	}
	if off < 20 || off+8 > len(b) {
		return nil, false, errShareSD
	}
	aclSize := int(binary.LittleEndian.Uint16(b[off+2 : off+4]))
	count := int(binary.LittleEndian.Uint16(b[off+4 : off+6]))
	end := off + aclSize
	if aclSize < 8 || end > len(b) || count > 1000 {
		return nil, false, errShareSD
	}
	p := off + 8
	for range count {
		if p+8 > end {
			return nil, false, errShareSD
		}
		typ := b[p]
		size := int(binary.LittleEndian.Uint16(b[p+2 : p+4]))
		if size < 8 || p+size > end {
			return nil, false, errShareSD
		}
		if typ == 0 || typ == 1 { // ACCESS_ALLOWED / ACCESS_DENIED; os outros tipos ficam de fora
			sid, err := parseSID(b[p+8 : p+size])
			if err != nil {
				return nil, false, err
			}
			aces = append(aces, shareACE{SID: sid, Allow: typ == 0, Mask: binary.LittleEndian.Uint32(b[p+4 : p+8])})
		}
		p += size
	}
	return aces, false, nil
}

// parseSID lê um SID binário ("S-1-5-21-...").
func parseSID(b []byte) (string, error) {
	if len(b) < 8 || b[0] != 1 {
		return "", errShareSD
	}
	n := int(b[1])
	if n > 15 || len(b) < 8+4*n {
		return "", errShareSD
	}
	var auth uint64
	for _, x := range b[2:8] {
		auth = auth<<8 | uint64(x)
	}
	s := "S-1-" + strconv.FormatUint(auth, 10)
	for i := range n {
		s += "-" + strconv.FormatUint(uint64(binary.LittleEndian.Uint32(b[8+4*i:12+4*i])), 10)
	}
	return s, nil
}

// rightLabel: o direito do compartilhamento em palavras, e se ele permite alterar.
func rightLabel(mask uint32) (string, bool) {
	switch {
	case mask&shareFull == shareFull || mask&genericAll != 0:
		return "total", true
	case mask&(accessWrite|accessAdd|accessDel|genericW) != 0:
		return "alteração", true
	}
	return "leitura", false
}

// shareField: o valor de "Nome=" no texto múltiplo do compartilhamento.
func shareField(fields []string, name string) string {
	for _, f := range fields {
		if k, v, ok := strings.Cut(f, "="); ok && strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// shareAccess: as permissões em texto ("Todos: leitura; Administradores: total") e quão aberto
// o compartilhamento está para todo mundo: "" (não), "leitura" ou "alteração".
func shareAccess(sd []byte) (text, open string) {
	if len(sd) == 0 {
		// Sem permissão gravada, vale a padrão do serviço Servidor (no Windows atual, Todos com
		// leitura): conta como aberto para leitura.
		return "sem permissão própria gravada (vale a padrão do Windows, normalmente Todos: leitura)", "leitura"
	}
	aces, null, err := parseShareSD(sd)
	switch {
	case err != nil:
		return "permissões ilegíveis", ""
	case null:
		return "sem lista de permissões (todos com acesso total)", "alteração"
	case len(aces) == 0:
		return "ninguém tem acesso", ""
	}
	parts := make([]string, 0, len(aces))
	denied := map[string]bool{}
	for _, a := range aces {
		if !a.Allow {
			denied[a.SID] = true
		}
	}
	for _, a := range aces {
		name, broad := accountName(a.SID)
		right, change := rightLabel(a.Mask)
		if !a.Allow {
			parts = append(parts, name+": negado ("+right+")")
			continue
		}
		parts = append(parts, name+": "+right)
		if broad && !denied[a.SID] {
			switch {
			case change:
				open = "alteração"
			case open == "":
				open = "leitura"
			}
		}
	}
	return strings.Join(parts, "; "), open
}

func (s Sensors) shares(_ context.Context, filter string) jobs.QueryAnswer {
	if s.Shares == nil && s.UnixShares != nil {
		return s.unixShares(filter)
	}
	if s.Shares == nil {
		return jobs.QueryAnswer{Value: NotApplicable}
	}
	list, err := s.Shares()
	if err != nil {
		return jobs.QueryAnswer{Value: "erro ao ler os compartilhamentos", Extra: err.Error()}
	}
	needle := strings.ToLower(filter)
	var items []protocol.AnswerItem
	printers, openChange, openRead := 0, 0, 0
	for _, sh := range list.Shares {
		typ, _ := strconv.ParseUint(shareField(sh.Fields, "Type"), 10, 32)
		if typ&shareTypeSpecial != 0 || typ&shareTypeMask == shareTypeIPC || strings.EqualFold(sh.Name, "print$") {
			continue
		}
		if typ&shareTypeMask != shareTypeDisk {
			printers++
			continue
		}
		path := shareField(sh.Fields, "Path")
		if needle != "" && !strings.Contains(strings.ToLower(sh.Name), needle) && !strings.Contains(strings.ToLower(path), needle) {
			continue
		}
		access, open := shareAccess(sh.Security)
		note := access
		switch open {
		case "alteração":
			openChange++
			note = "aberto a todos com alteração · " + access
		case "leitura":
			openRead++
			note = "aberto a todos para leitura · " + access
		}
		kind := "visível"
		if strings.HasSuffix(sh.Name, "$") {
			kind = "oculto ($)"
		}
		if remark := shareField(sh.Fields, "Remark"); remark != "" {
			note += " · descrição: " + remark
		}
		items = append(items, protocol.AnswerItem{Key: strings.ToLower(sh.Name), Name: sh.Name, Source: kind, Where: path, Note: note})
	}
	slices.SortFunc(items, func(a, b protocol.AnswerItem) int { return strings.Compare(a.Key, b.Key) })
	extra := fmt.Sprintf("%d pasta(s) compartilhada(s)", len(items))
	if openChange+openRead > 0 {
		extra += fmt.Sprintf("; abertas a todos: %d com alteração, %d só leitura", openChange, openRead)
	}
	if printers > 0 {
		extra += fmt.Sprintf("; %d impressora(s) compartilhada(s) fora da lista", printers)
	}
	if len(items) > 0 && !list.ServerRunning {
		extra += "; o serviço Servidor (LanmanServer) está parado: nada fica acessível pela rede agora"
	}
	value := "com pastas compartilhadas"
	switch {
	case len(items) == 0 && needle != "":
		value = "não encontrado"
	case len(items) == 0:
		value = "nenhuma pasta compartilhada"
	case openChange > 0:
		value = "com pasta aberta a todos com alteração"
	case needle != "":
		value = "encontrado"
	}
	return jobs.QueryAnswer{Value: value, Extra: extra, Items: items}
}
