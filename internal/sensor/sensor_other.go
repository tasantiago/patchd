//go:build !windows

package sensor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/protocol"
)

// For monta os sensores do Linux e do macOS (sem registro; serviço pelo systemd no Linux e pelo
// launchd no Mac).
func For(software func(ctx context.Context) ([]protocol.Software, error)) Sensors {
	s := Sensors{Software: software, Profiles: profiles, OS: runtime.GOOS, Roots: roots, Remote: myspace.RemoteOnly, Local: localDisk, Mount: otherDevice}
	if runtime.GOOS == "darwin" {
		s.UnixShares = darwinShares
		s.Autostart = macAutostart(execMacRun, "/Library", profiles)
		s.Processes = macProcesses(execMacRun)
		s.Service = launchdService(execMacRun)
	}
	if runtime.GOOS == "linux" {
		s.Processes = procProcesses
		s.Autostart = readLinuxAutostart
		s.UnixShares = func() (UnixShareList, error) {
			running := func(name string) bool {
				if name == "nfsd" {
					return nfsdRunning(readConfFile)
				}
				list, err := procProcesses()
				return err == nil && slices.ContainsFunc(list, func(p Process) bool { return p.Name == name })
			}
			return linuxShares(readConfFile, filepath.Glob, running)
		}
		if path := systemctl(); path != "" {
			s.Service = func(ctx context.Context, name string) (string, string, bool, error) {
				return systemdService(ctx, path, name)
			}
		}
	}
	return s
}

// procProcesses lê o /proc: o nome do executável (pelo link exe, sem o corte de 15 do comm).
func procProcesses() ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, e := range entries {
		if e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		name := ""
		if exe, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe")); err == nil {
			name = filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
		} else if b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm")); err == nil { // #nosec G304 -- /proc/<pid>/comm
			name = strings.TrimSpace(string(b))
		}
		if name != "" {
			out = append(out, Process{Name: name})
		}
	}
	return out, nil
}

func systemctl() string {
	for _, p := range []string{"/usr/bin/systemctl", "/bin/systemctl"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func systemdService(ctx context.Context, path, name string) (state, start string, found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	unit := name
	if !strings.Contains(unit, ".") {
		unit += ".service"
	}
	out, err := exec.CommandContext(ctx, path, "show", "--property=LoadState,ActiveState,UnitFileState", "--", unit).Output() // #nosec G204 -- caminho fixo; nome conferido (jobs.QueryParams)
	if err != nil {
		return "", "", false, err
	}
	props := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			props[k] = v
		}
	}
	if props["LoadState"] == "not-found" {
		return "", "", false, nil
	}
	state = map[string]string{"active": "rodando", "inactive": "parado", "failed": "falhou", "activating": "iniciando",
		"deactivating": "parando"}[props["ActiveState"]]
	if state == "" {
		state = props["ActiveState"]
	}
	start = map[string]string{"enabled": "início automático", "disabled": "desativado", "static": "estático", "masked": "bloqueado"}[props["UnitFileState"]]
	return state, start, true, nil
}

// profiles lista as pastas dos usuários: no macOS, as de /Users; no Linux, as de /home, as
// contas de pessoa do /etc/passwd (UID a partir de 1000) e a do root.
func profiles() ([]Profile, error) {
	if runtime.GOOS == "darwin" {
		return homesIn("/Users", "Shared", "Guest"), nil
	}
	out := linuxHomes("/home", ownerOf)
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.Home] = true
	}
	add := func(user, home string) {
		home = filepath.Clean(home)
		if !seen[home] && filepath.IsAbs(home) && home != "/" {
			seen[home] = true
			out = append(out, Profile{User: user, Home: home})
		}
	}
	if f, err := os.Open("/etc/passwd"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			// nome:senha:UID:GID:descrição:pasta:shell
			f := strings.Split(sc.Text(), ":")
			if len(f) < 7 {
				continue
			}
			if uid, err := strconv.Atoi(f[2]); err == nil && uid >= 1000 && uid < 65534 {
				add(f[0], f[5])
			}
		}
		_ = f.Close()
	}
	add("root", "/root")
	return out, nil
}

// linuxHomes: as pastas do /home. A de um domínio (/home/EXEMPLO, a do Winbind) é do root, e as das pessoas ficam dentro dela.
func linuxHomes(dir string, owner func(path string) int) []Profile {
	var out []Profile
	for _, p := range homesIn(dir, "lost+found") {
		var people []Profile
		if owner(p.Home) == 0 {
			for _, q := range homesIn(p.Home) {
				if owner(q.Home) >= 1000 {
					people = append(people, q)
				}
			}
		}
		if len(people) == 0 {
			people = []Profile{p}
		}
		out = append(out, people...)
	}
	return out
}

// ownerOf: o número do dono de uma pasta; -1 se não se sabe.
func ownerOf(path string) int {
	fi, err := os.Lstat(path)
	if err != nil {
		return -1
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

// homesIn: as pastas de dir (menos as de skip e as ocultas), cada uma um usuário.
func homesIn(dir string, skip ...string) []Profile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Profile
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !plain(e.Type()) || strings.HasPrefix(name, ".") || slices.Contains(skip, name) {
			continue
		}
		out = append(out, Profile{User: name, Home: filepath.Join(dir, name)})
	}
	return out
}

// darwinShares: o sharing -l (as pastas compartilhadas do Mac, SMB e AFP).
func darwinShares() (UnixShareList, error) {
	return macSharesWith(execMacRun)
}

// macSharesWith: o sharing -l e, com pasta compartilhada, se o Compartilhamento de Arquivos
// está ligado (o com.apple.smbd desativado no launchd é ele desligado: as pastas ficam na
// lista, mas nada é servido).
func macSharesWith(run macRun) (UnixShareList, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, code, err := run(ctx, "/usr/sbin/sharing", "-l")
	switch {
	case err != nil:
		return UnixShareList{}, err
	case code != 0 && (strings.TrimSpace(string(out)) == "" || strings.Contains(strings.ToLower(string(out)), "no share point")):
		return UnixShareList{}, nil // sem nenhum compartilhamento, o sharing sai com erro e não lista nada
	case code != 0:
		return UnixShareList{}, fmt.Errorf("o sharing -l saiu com %d", code)
	}
	list := UnixShareList{Shares: parseSharingList(string(out))}
	if len(list.Shares) > 0 {
		if dis, code, err := run(ctx, "/bin/launchctl", "print-disabled", "system"); err == nil && code == 0 {
			if off, _ := launchdDisabled(dis, "com.apple.smbd"); off {
				list.Stopped = append(list.Stopped, "Compartilhamento de Arquivos (desligado nos Ajustes)")
			}
		}
	}
	return list, nil
}

// readConfFile: o arquivo de configuração, até 1 MiB.
func readConfFile(p string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(p)) // #nosec G304 -- caminhos fixos da configuração do Samba e do NFS
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 1<<20))
}
