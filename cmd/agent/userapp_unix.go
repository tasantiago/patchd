//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

func userAppRenamer(*slog.Logger) func(string) (bool, error) { return nil }

// removeCentralLink: o atalho da Central na área de trabalho é só do Windows.
func removeCentralLink() error { return nil }

func managedAppPath() string { return "" }

// centralGuard: só no Windows a Central é um arquivo à parte.
func centralGuard() *appGuard { return nil }

// syncUserApp põe (ou tira) a Central no início da sessão e, no Linux, no menu de aplicativos.
func syncUserApp(logger *slog.Logger, _ *appGuard, enabled bool, name string) {
	if os.Geteuid() != 0 {
		return
	}
	files, err := userAppFiles(enabled, name)
	if err != nil {
		logger.Warn("Central: configurar o início da sessão", "error", err)
	}
	err = writeSystemFiles(files)
	if errors.Is(err, syscall.EROFS) { // o serviço do Linux só lê o /usr e o /etc: escreve por fora das proteções
		var self string
		if self, err = os.Executable(); err == nil {
			_, err = platform.OutsideRunner{Timeout: time.Minute}.Run(context.Background(), self, "central-sistema", strconv.FormatBool(enabled), name)
		}
	}
	if err != nil {
		logger.Warn("Central: gravar no sistema", "error", err)
	}
}

// runCentralFiles é o outro lado do syncUserApp: "patchd-agent central-sistema true Central". Só o serviço o chama.
func runCentralFiles(args []string, stderr io.Writer) int {
	if len(args) != 2 || (args[0] != "true" && args[0] != "false") {
		fmt.Fprintln(stderr, "patchd-agent central-sistema: uso interno do serviço")
		return exitConfig
	}
	files, err := userAppFiles(args[0] == "true", args[1])
	if err = errors.Join(err, writeSystemFiles(files)); err != nil {
		fmt.Fprintln(stderr, err)
		return exitRuntime
	}
	return exitOK
}

// sysFile é um arquivo do sistema que o agente mantém; data nil: ele não deve existir.
type sysFile struct {
	path string
	data []byte
}

func userAppFiles(enabled bool, name string) ([]sysFile, error) {
	files := []sysFile{{path: userAutostartPath()}}
	if runtime.GOOS == "linux" {
		files = append(files, sysFile{path: linuxMenuPath}, sysFile{path: linuxIconPath})
	}
	if !enabled {
		return files, nil
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return nil, err
	}
	if files[0].data, err = unixAutostart(exe, runtime.GOOS); err != nil {
		return nil, err
	}
	if len(files) > 1 { // a Central no menu de aplicativos: abre a página (ou pede à Central aberta que abra)
		menu, err := linuxMenuEntry(exe, name)
		if err != nil {
			return files[:1], err // o início da sessão não depende do nome
		}
		files[1].data, files[2].data = menu, []byte(centralIconSVG)
	}
	return files, nil
}

// writeSystemFiles deixa cada arquivo como se pede; o que já está assim não é tocado.
func writeSystemFiles(files []sysFile) error {
	var errs []error
	for _, f := range files {
		if f.data == nil {
			if _, err := os.Lstat(f.path); err == nil { // o que não existe não se remove: no sistema só de leitura, daria erro
				errs = append(errs, removeIfExists(f.path))
			}
			continue
		}
		if cur, err := os.ReadFile(f.path); err == nil && bytes.Equal(cur, f.data) { // #nosec G304 -- caminhos fixos do sistema
			continue
		}
		errs = append(errs, writeRootFile(f.path, f.data, 0o644))
	}
	return errors.Join(errs...)
}

// O item da Central no menu de aplicativos do Linux (GNOME, KDE, XFCE...) e o ícone dele.
const (
	linuxMenuPath = "/usr/share/applications/patchd-central.desktop"
	linuxIconPath = "/usr/share/icons/hicolor/scalable/apps/patchd-central.svg"
)

// centralIconSVG: um escudo simples, sem marca de ninguém.
const centralIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M32 4 8 13v17c0 15 10 26 24 30 14-4 24-15 24-30V13Z" fill="#1d6fd8"/><path d="m21 32 8 8 15-16" fill="none" stroke="#fff" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/></svg>
`

// linuxMenuEntry: o .desktop da Central, com o nome do painel. O nome vem antes do tipo: na ordem comum, o texto daqui é o que a assinatura de um vírus
// de Linux procura (o Ekoms, no ClamAV), e o antivírus tomava o agente por ele (docs/antivirus.md).
func linuxMenuEntry(exe, name string) ([]byte, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return nil, fmt.Errorf("caminho do agente inválido")
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "\r\n\x00") {
		return nil, fmt.Errorf("nome da Central inválido")
	}
	quoted := desktopExecQuote(exe)
	return []byte("[Desktop Entry]\nVersion=1.0\nName=" + name + "\nType=Application\nComment=Atualizações, programas e a sua proteção\nExec=" + quoted +
		" app -abrir\nIcon=patchd-central\nTerminal=false\nCategories=System;Settings;\n"), nil
}

func unixAutostart(exe, platform string) ([]byte, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return nil, fmt.Errorf("caminho do agente inválido")
	}
	if platform == "darwin" {
		var b bytes.Buffer
		if err := xml.EscapeText(&b, []byte(exe)); err != nil {
			return nil, err
		}
		return []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>com.patchd.standardization</string><key>ProgramArguments</key><array><string>` + b.String() + `</string><string>app</string></array><key>RunAtLoad</key><true/><key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict></dict></plist>`), nil
	}
	quoted := desktopExecQuote(exe)
	return []byte("[Desktop Entry]\nVersion=1.0\nName=Padronização patchd\nType=Application\nExec=" + quoted + " app\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\n"), nil
}

func userAutostartPath() string {
	if runtime.GOOS == "darwin" {
		return "/Library/LaunchAgents/com.patchd.standardization.plist"
	}
	return "/etc/xdg/autostart/patchd-standardization.desktop"
}

// desktopExecQuote: o executável entre aspas no Exec= de um .desktop (as regras de escape da
// especificação do freedesktop, mais o % dos códigos de campo).
func desktopExecQuote(exe string) string {
	return `"` + strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "`", "\\\\`", "$", "\\\\$", "%", "%%").Replace(exe) + `"`
}
