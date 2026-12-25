package sensor

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// windowsSystem: o que o Windows e os fabricantes põem na raiz do disco. O que não está aqui, alguém criou.
var windowsSystem = []string{"windows", "windows.old", "program files", "program files (x86)", "programdata", "users", "documents and settings", "recovery", "system volume information", "perflogs",
	"msocache", "config.msi", "intel", "amd", "nvidia", "drivers", "swsetup", "system.sav", "dell", "hp", "esd", "onedrivetemp", "boot", "efi", "found.000"}

// roots: a raiz de cada disco fixo.
func roots() []Root {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	system := strings.ToUpper(os.Getenv("SystemDrive"))
	out := []Root{{Path: filepath.Join(os.Getenv("PUBLIC")), Skip: []string{"libraries", "accountpictures"}}}
	if out[0].Path == "" {
		out = nil
	}
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		drive := string(rune('A'+i)) + ":"
		if !localDisk(drive + `\`) {
			continue
		}
		r := Root{Path: drive + `\`, Skip: windowsSystem}
		if drive != system {
			r.Note = "outro disco ou partição: formatar o do sistema não o apaga"
		}
		out = append(out, r)
	}
	return out
}

// localDisk: a pasta está num disco fixo deste computador (a unidade de rede e o pen drive não estão).
func localDisk(path string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_FIXED
}
