package lostfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func here() place {
	p := place{trash: recycleBin, opened: recentLinks, remote: onNetwork, away: unplugged, same: strings.EqualFold,
		temp: []string{`\content.outlook\`, `\inetcache\`, `\temporary internet files\`, `\appdata\local\temp\`, `\olk\attachments\`}}
	add := func(label, path string) {
		if filepath.IsAbs(path) {
			p.folders = append(p.folders, folder{label, filepath.Clean(path)})
		}
	}
	for _, f := range []struct {
		label string
		id    *windows.KNOWNFOLDERID
	}{{"Área de Trabalho", windows.FOLDERID_Desktop}, {"Documentos", windows.FOLDERID_Documents}, {"Downloads", windows.FOLDERID_Downloads}, {"Imagens", windows.FOLDERID_Pictures}} {
		if path, err := windows.KnownFolderPath(f.id, windows.KF_FLAG_DONT_VERIFY); err == nil {
			add(f.label, path)
		}
	}
	for _, v := range []string{"OneDriveCommercial", "OneDrive"} {
		add("OneDrive", os.Getenv(v))
	}
	local, roaming := os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
	if filepath.IsAbs(local) && filepath.IsAbs(roaming) {
		p.drafts = []string{filepath.Join(local, `Microsoft\Office\UnsavedFiles\*`), filepath.Join(roaming, `Microsoft\Word\*.asd`), filepath.Join(roaming, `Microsoft\Word\*\*.asd`),
			filepath.Join(roaming, `Microsoft\Excel\*\*.xls*`), filepath.Join(roaming, `Microsoft\Excel\*.xls*`), filepath.Join(roaming, `Microsoft\PowerPoint\*.ppt*`), filepath.Join(roaming, `LibreOffice\4\user\backup\*`)}
	}
	return p
}

// onNetwork: o caminho está num servidor, ou numa letra ligada a um.
func onNetwork(path string) bool {
	if strings.HasPrefix(path, `\\`) {
		return true
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOTE
}

// unplugged: a letra do disco não existe agora, ou é de uma leitora sem o cartão.
func unplugged(path string, err error) bool {
	if errors.Is(err, windows.ERROR_NOT_READY) {
		return true
	}
	root, e := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	return e == nil && windows.GetDriveType(root) == windows.DRIVE_NO_ROOT_DIR
}

// untracked: o Windows não está guardando o que a pessoa abre, por escolha dela (Personalização › Iniciar) ou da TI. O que
// ele já tinha guardado pode continuar na pasta.
func untracked() bool {
	const explorer = `Software\Microsoft\Windows\CurrentVersion\`
	for _, x := range []struct {
		root       registry.Key
		path, name string
		want       uint64
	}{
		{registry.CURRENT_USER, explorer + `Explorer\Advanced`, "Start_TrackDocs", 0},
		{registry.CURRENT_USER, explorer + `Policies\Explorer`, "NoRecentDocsHistory", 1},
		{registry.LOCAL_MACHINE, explorer + `Policies\Explorer`, "NoRecentDocsHistory", 1},
	} {
		k, err := registry.OpenKey(x.root, x.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetIntegerValue(x.name)
		_ = k.Close()
		if err == nil && v == x.want {
			return true
		}
	}
	return false
}

// recentLinks lê os atalhos que o Windows e o Office guardam do que a pessoa abriu e salvou. Se nenhum dos dois está
// guardando, isso é um erro, e não "nada foi aberto".
func recentLinks(ctx context.Context) (out []File, err error) {
	base := os.Getenv("APPDATA")
	if !filepath.IsAbs(base) {
		return nil, errors.New("sem a pasta do perfil")
	}
	stopped, kept := untracked(), false
	for i, dir := range []string{`Microsoft\Windows\Recent`, `Microsoft\Office\Recent`} {
		l, e := os.ReadDir(filepath.Join(base, dir)) // #nosec G304 G703 -- a pasta da própria pessoa, com a conta dela
		if e != nil {
			if i == 0 {
				err = e
			}
			continue
		}
		for _, d := range l[:min(len(l), maxListed)] {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if !strings.EqualFold(filepath.Ext(d.Name()), ".lnk") || !d.Type().IsRegular() {
				continue
			}
			fi, e := d.Info()
			if e != nil || fi.Size() > 1<<20 {
				continue
			}
			b, e := os.ReadFile(filepath.Join(base, dir, d.Name())) // #nosec G304 G703 -- idem
			if e != nil {
				continue
			}
			if k, ok := parseLink(b); ok && !k.Dir {
				folder, name := split(k.Target)
				out = append(out, File{Kind: Opened, Name: name, Folder: folder, Path: k.Target, At: fi.ModTime()})
				kept = kept || i == 1 || !stopped
			}
		}
	}
	if err == nil && !kept {
		err = errors.New("o Windows não está guardando os últimos arquivos abertos")
	}
	return out, err
}

// recycleBin lê a Lixeira da pessoa em cada disco deste computador.
func recycleBin(ctx context.Context) (out []File, err error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	read := false
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		if r, e := windows.UTF16PtrFromString(root); e != nil || !slices.Contains([]uint32{windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE}, windows.GetDriveType(r)) {
			continue
		}
		dir := filepath.Join(root, "$Recycle.Bin", user.User.Sid.String())
		l, e := os.ReadDir(dir)
		if e != nil { // o disco em que nada foi apagado não tem a pasta
			read = read || errors.Is(e, os.ErrNotExist)
			continue
		}
		read = true
		for _, d := range l[:min(len(l), maxListed)] {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			rest, isInfo := strings.CutPrefix(d.Name(), "$I")
			if !isInfo {
				continue
			}
			b, e := os.ReadFile(filepath.Join(dir, d.Name())) // #nosec G304 -- a Lixeira da própria pessoa
			if e != nil {
				continue
			}
			path, at, ok := parseRecycled(b)
			if _, e := os.Lstat(filepath.Join(dir, "$R"+rest)); !ok || e != nil { // já esvaziado
				continue
			}
			folder, name := split(path)
			out = append(out, File{Kind: Trash, Name: name, Folder: folder, At: at})
		}
	}
	if !read {
		return nil, errors.New("a Lixeira não pôde ser lida")
	}
	return out, nil
}

var (
	shell32                = windows.NewLazySystemDLL("shell32.dll")
	procILCreateFromPath   = shell32.NewProc("ILCreateFromPathW")
	procILFree             = shell32.NewProc("ILFree")
	procOpenFolderAndItems = shell32.NewProc("SHOpenFolderAndSelectItems")
)

// Show abre a pasta com o arquivo marcado.
func Show(_ context.Context, path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil || errors.Is(err, windows.Errno(1)) {
		defer windows.CoUninitialize()
	}
	pidl, _, _ := procILCreateFromPath.Call(uintptr(unsafe.Pointer(name)))
	if pidl == 0 {
		return os.ErrNotExist
	}
	defer func() { _, _, _ = procILFree.Call(pidl) }()
	if hr, _, _ := procOpenFolderAndItems.Call(pidl, 0, 0, 0); int32(uint32(hr)) < 0 { // #nosec G115 -- um HRESULT
		return windows.Errno(uint32(hr)) // #nosec G115 -- idem
	}
	return nil
}

// ShowTrash abre a Lixeira.
func ShowTrash(context.Context) error {
	verb, _ := windows.UTF16PtrFromString("open")
	what, _ := windows.UTF16PtrFromString("shell:RecycleBinFolder")
	return windows.ShellExecute(0, verb, what, nil, nil, windows.SW_SHOWNORMAL)
}
