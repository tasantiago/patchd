//go:build linux || darwin

package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func userAppRenamer(*slog.Logger) func(string) (bool, error) { return nil }

// removeCentralLink: o atalho da Central na área de trabalho é só do Windows.
func removeCentralLink() error { return nil }

func managedAppPath() string { return "" }

func syncUserApp(logger *slog.Logger, enabled bool, name string) {
	if os.Geteuid() != 0 {
		return
	}
	path := userAutostartPath()
	if !enabled {
		for _, p := range []string{path, linuxMenuPath, linuxIconPath} {
			if runtime.GOOS != "linux" && p != path {
				continue
			}
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				logger.Warn("Central: remover do sistema", "arquivo", p, "error", err)
			}
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		logger.Warn("padronização: executável indisponível", "error", err)
		return
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return
	}
	data, err := unixAutostart(exe, runtime.GOOS)
	if err != nil {
		logger.Warn("padronização: configurar início de sessão", "error", err)
		return
	}
	writeIfChanged(logger, path, data)
	if runtime.GOOS == "linux" {
		// A Central no menu de aplicativos: abre a página (ou pede à Central aberta que abra).
		if menu, err := linuxMenuEntry(exe, name); err == nil {
			writeIfChanged(logger, linuxIconPath, []byte(centralIconSVG))
			writeIfChanged(logger, linuxMenuPath, menu)
		} else {
			logger.Warn("Central: item do menu de aplicativos", "error", err)
		}
	}
}

func writeIfChanged(logger *slog.Logger, path string, data []byte) {
	if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, data) { // #nosec G304 -- caminhos fixos do sistema
		return
	}
	if err := writeRootFile(path, data, 0644); err != nil {
		logger.Warn("Central: gravar no sistema", "arquivo", path, "error", err)
	}
}

// O item da Central no menu de aplicativos do Linux (GNOME, KDE, XFCE...) e o ícone dele.
const (
	linuxMenuPath = "/usr/share/applications/patchd-central.desktop"
	linuxIconPath = "/usr/share/icons/hicolor/scalable/apps/patchd-central.svg"
)

// centralIconSVG: um escudo simples, sem marca de ninguém.
const centralIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M32 4 8 13v17c0 15 10 26 24 30 14-4 24-15 24-30V13Z" fill="#1d6fd8"/><path d="m21 32 8 8 15-16" fill="none" stroke="#fff" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/></svg>
`

// linuxMenuEntry: o .desktop da Central, com o nome do painel.
func linuxMenuEntry(exe, name string) ([]byte, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return nil, fmt.Errorf("caminho do agente inválido")
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "\r\n\x00") {
		return nil, fmt.Errorf("nome da Central inválido")
	}
	quoted := desktopExecQuote(exe)
	return []byte("[Desktop Entry]\nType=Application\nName=" + name + "\nComment=Atualizações, programas e a sua proteção\nExec=" + quoted +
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
	return []byte("[Desktop Entry]\nType=Application\nName=Padronização patchd\nExec=" + quoted + " app\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\n"), nil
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
