package localadmin

// NewWatch confere a conta de suporte deste computador. dir: a pasta de dados do agente.
func NewWatch(dir string, warn func(string, ...any)) *Watch { return newWatch(dir, linux, warn) }
