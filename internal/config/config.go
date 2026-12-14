// Package config lê a configuração do patchd a partir de variáveis de ambiente.
// Precedência adotada nos binários: flag > variável de ambiente > padrão.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Lookup busca uma variável de ambiente. Em produção é os.LookupEnv; nos testes, um mapa.
type Lookup func(key string) (string, bool)

// String devolve o valor da variável key, ou def se ela não existir ou estiver vazia.
func String(look Lookup, key, def string) string {
	if v, ok := look(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

// Duration lê uma duração no formato do Go (por exemplo 90s, 15m ou 1h30m).
// Se a variável não existir, devolve def sem erro.
func Duration(look Lookup, key string, def time.Duration) (time.Duration, error) {
	v, ok := look(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return def, fmt.Errorf("%s: duração inválida %q (use por exemplo 90s, 15m ou 1h)", key, v)
	}
	return d, nil
}

// Bool lê um liga/desliga: true, 1, sim ou false, 0, não (sem diferença de maiúsculas). Se a
// variável não existir ou estiver vazia, devolve def sem erro (Aula 9.3).
func Bool(look Lookup, key string, def bool) (bool, error) {
	v, ok := look(key)
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case !ok || v == "":
		return def, nil
	case v == "true" || v == "1" || v == "sim":
		return true, nil
	case v == "false" || v == "0" || v == "não" || v == "nao":
		return false, nil
	}
	return def, fmt.Errorf("%s: valor %q inválido (use true ou false)", key, v)
}

// OptionalSecret é o Secret de um segredo opcional, cujo arquivo o compose monta sempre (o
// token do robô do Telegram): o arquivo vazio quer dizer "desligado", não erro. O resto é o
// do Secret (os dois definidos, arquivo ilegível).
func OptionalSecret(look Lookup, key string) (string, error) {
	file, _ := look(key + "_FILE")
	value, _ := look(key)
	if file = strings.TrimSpace(file); file != "" && value == "" {
		if b, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(b)) == "" {
			return "", nil
		}
	}
	return Secret(look, key)
}

// Secret lê um segredo da variável key ou do arquivo indicado em key_FILE
// (padrão dos secrets do Docker). Definir os dois ao mesmo tempo é erro,
// para não haver dúvida sobre qual valor vale. Não existe versão por flag:
// a linha de comando de um processo é visível para outros usuários.
func Secret(look Lookup, key string) (string, error) {
	value, hasValue := look(key)
	file, hasFile := look(key + "_FILE")
	hasValue = hasValue && value != ""
	file = strings.TrimSpace(file)
	hasFile = hasFile && file != ""

	switch {
	case hasValue && hasFile:
		return "", fmt.Errorf("defina apenas um entre %s e %s_FILE", key, key)
	case hasFile:
		content, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("%s_FILE: não foi possível ler o arquivo: %w", key, err)
		}
		secret := strings.TrimSpace(string(content))
		if secret == "" {
			return "", fmt.Errorf("%s_FILE: o arquivo está vazio", key)
		}
		return secret, nil
	case hasValue:
		return value, nil
	default:
		return "", nil
	}
}
