package platform

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// As contas que qualquer pessoa da máquina tem no token: um arquivo que uma delas escreve é um arquivo
// que qualquer usuário troca.
var everyoneSIDs = map[string]string{
	"S-1-1-0":      "Todos",
	"S-1-5-4":      "usuários interativos",
	"S-1-5-11":     "usuários autenticados",
	"S-1-5-32-545": "Usuários",
	"S-1-5-32-546": "Convidados",
}

const (
	inheritOnlyACE = 0x08
	accessAllowed  = 0x00
	deleteChild    = 0x40
	// moveMask: apagar ou renomear, mudar a lista de permissões ou o dono. Numa pasta de cima, basta
	// isso para pôr outra no lugar.
	moveMask = windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL
	// replaceMask: e escrever no arquivo, ou pôr outro ao lado dele (uma DLL que o programa carrega).
	replaceMask = moveMask | windows.FILE_WRITE_DATA | windows.GENERIC_WRITE
)

// WritableByUsers diz quem, entre os grupos de que todo usuário faz parte, pode trocar o arquivo ou
// escrever na pasta dele, ou trocar uma das pastas de cima ("" é ninguém). O agente é SYSTEM: executar um arquivo assim daria a máquina a
// qualquer um.
func WritableByUsers(path string) (string, error) {
	mask := windows.ACCESS_MASK(replaceMask)
	for p, up := filepath.Clean(path), 0; ; up++ {
		who, err := writers(p, mask)
		if err != nil {
			return "", fmt.Errorf("ler as permissões de %s: %w", p, err)
		}
		if who != "" {
			return who + " em " + p, nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", nil
		}
		p, mask = parent, moveMask|deleteChild
		if up == 0 {
			mask |= replaceMask // a pasta do arquivo
		}
	}
}

func writers(path string, mask windows.ACCESS_MASK) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return "", err
	}
	if dacl == nil { // sem lista: todos com controle total
		return "Todos", nil
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return "", err
		}
		if ace.Header.AceType != accessAllowed || ace.Header.AceFlags&inheritOnlyACE != 0 || ace.Mask&mask == 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if name := everyoneSIDs[sid]; name != "" {
			return name, nil
		}
		if strings.HasPrefix(sid, "S-1-5-21-") && strings.HasSuffix(sid, "-513") {
			return "Usuários do domínio", nil
		}
	}
	return "", nil
}
