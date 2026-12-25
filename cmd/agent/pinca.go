package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tasantiago/patchd/internal/credential"
)

// pinCA guarda na pasta de dados a CA que veio de uma pasta de passagem (temporários, a pasta do
// instalador, um compartilhamento) e devolve as opções do serviço apontando para a cópia. O serviço lê
// a CA a cada partida: com o caminho original, ele não subia mais depois que a pasta era limpa, e quem
// pudesse escrever nela escolheria em que servidor o agente confia. changed: o conteúdo é outro, e o
// serviço em execução precisa reiniciar para usá-lo.
func pinCA(cfg *agentConfig, svcArgs []string) (args []string, changed bool, err error) {
	if cfg.CAFile != "" && permanentCA(runtime.GOOS, cfg.CAFile, cfg.DataDir) {
		return svcArgs, false, nil
	}
	data, err := caData(*cfg)
	if err != nil || data == nil {
		return svcArgs, false, err
	}
	// Conferida aqui, e não só na leitura das opções: o arquivo pode ter mudado, e a cópia boa não pode
	// ser trocada por uma que não serve.
	if _, _, err := parseCA(data); err != nil {
		return nil, false, err
	}
	dest := filepath.Join(cfg.DataDir, credential.ServerCAFile)
	// #nosec G304 G703 -- nome fixo na pasta de dados do agente
	if old, err := os.ReadFile(dest); err != nil || !bytes.Equal(old, data) {
		changed = err == nil
		if err := credential.SaveSecret(cfg.DataDir, credential.ServerCAFile, data); err != nil {
			return nil, false, fmt.Errorf("guardar a CA do servidor: %w", err)
		}
	}
	cfg.CAFile = dest // o registro também usa a cópia
	return append(withoutOption(svcArgs, "ca-file"), "-ca-file", dest), changed, nil
}

// caData: a CA do servidor: a do -ca-file ou a que veio no próprio instalador (setup.go). nil: as do sistema.
func caData(cfg agentConfig) ([]byte, error) {
	if cfg.CAFile == "" {
		if ownSetup != nil && ownSetup.CA != "" {
			return []byte(ownSetup.CA), nil
		}
		return nil, nil
	}
	data, err := os.ReadFile(cfg.CAFile) // #nosec G304 G703 -- opção de quem instala, já administrador da máquina
	if err != nil {
		return nil, fmt.Errorf("-ca-file: %w", err)
	}
	return data, nil
}

// permanentCA: o caminho é um lugar definitivo, mantido por um administrador: fica como está, e trocar
// a CA continua sendo trocar o arquivo.
func permanentCA(goos, path, dataDir string) bool {
	in := func(dir string) bool {
		if dir == "" {
			return false
		}
		p, d := filepath.Clean(path), filepath.Clean(dir)
		if goos != "linux" { // Windows e Mac não diferenciam maiúsculas
			p, d = strings.ToLower(p), strings.ToLower(d)
		}
		return strings.HasPrefix(p, d+string(filepath.Separator))
	}
	if in(dataDir) {
		return true
	}
	if goos == "windows" {
		return in(os.Getenv("ProgramFiles"))
	}
	for _, d := range []string{"/etc", "/private/etc", "/usr", "/opt", "/Library", "/var/lib"} {
		if in(d) {
			return true
		}
	}
	return false
}

// withoutOption tira a opção name, com o valor, da lista.
func withoutOption(args []string, name string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		n, _, hasValue := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if strings.HasPrefix(args[i], "-") && n == name {
			if !hasValue {
				i++
			}
			continue
		}
		out = append(out, args[i])
	}
	return out
}
