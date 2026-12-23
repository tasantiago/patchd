package meeting

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Supported: o Windows guarda o uso do microfone e da câmera por programa.
const Supported = true

// consentKey: onde o Windows (10 1903 em diante) anota, por conta, quem usou a câmera e o
// microfone. É a mesma fonte do ícone de microfone perto do relógio.
const consentKey = `\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`

const maxApps = 500 // subchaves lidas por conta

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procGetTickCount64 = kernel32.NewProc("GetTickCount64")
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procNotifyState    = shell32.NewProc("SHQueryUserNotificationState")
)

// InCall diz se alguém com a sessão aberta está com o microfone ou a câmera em uso. Na dúvida (a
// chave não abre), não há reunião.
func InCall() bool {
	now := time.Now()
	ms, _, _ := procGetTickCount64.Call()
	boot := now.Add(-time.Duration(ms) * time.Millisecond) // #nosec G115 -- milissegundos desde o início: cabem com folga
	names, err := registry.USERS.ReadSubKeyNames(-1)
	if err != nil {
		return false
	}
	for _, sid := range names {
		if !userSID(sid) {
			continue
		}
		for _, device := range []string{"microphone", "webcam"} {
			root := sid + consentKey + device
			if anyActive(root, boot, now) || anyActive(root+`\NonPackaged`, boot, now) {
				return true
			}
		}
	}
	return false
}

// Using: as chaves dos programas que estão com o microfone ("microphone") ou a câmera ("webcam") agora, na conta
// de quem chama. Fica no próprio computador: é a Central que mostra à pessoa.
func Using(device string) (apps []string) {
	now := time.Now()
	ms, _, _ := procGetTickCount64.Call()
	boot := now.Add(-time.Duration(ms) * time.Millisecond) // #nosec G115 -- idem
	root := strings.TrimPrefix(consentKey, `\`) + device
	for _, path := range []string{root, root + `\NonPackaged`} {
		names, _ := subkeysOf(registry.CURRENT_USER, path)
		for _, n := range names {
			if n != "NonPackaged" && usedIn(registry.CURRENT_USER, path+`\`+n, boot, now) {
				apps = append(apps, n)
			}
		}
	}
	return apps
}

func anyActive(path string, boot, now time.Time) bool {
	apps, err := subkeys(path)
	if err != nil {
		return false
	}
	for _, app := range apps {
		if used(path+`\`+app, boot, now) {
			return true
		}
	}
	return false
}

func used(path string, boot, now time.Time) bool { return usedIn(registry.USERS, path, boot, now) }

func usedIn(root registry.Key, path string, boot, now time.Time) bool {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	start, _, err := k.GetIntegerValue("LastUsedTimeStart")
	if err != nil {
		return false
	}
	stop, _, err := k.GetIntegerValue("LastUsedTimeStop")
	return err == nil && active(start, stop, boot, now)
}

func subkeys(path string) ([]string, error) { return subkeysOf(registry.USERS, path) }

func subkeysOf(root registry.Key, path string) ([]string, error) {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(maxApps)
	if len(names) > 0 {
		return names, nil // o erro aqui é só o fim da lista
	}
	return nil, err
}

// Presenting diz se a sessão de quem chama está com uma apresentação em tela cheia. Só vale dentro
// da sessão da pessoa (a Central), não no serviço.
func Presenting() bool {
	var state uint32
	r, _, _ := procNotifyState.Call(uintptr(unsafe.Pointer(&state)))
	return r == 0 && presenting(state)
}
