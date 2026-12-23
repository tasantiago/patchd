package platform

import (
	"os"
	"path/filepath"
)

// WriteAtomic grava path de uma vez e só volta com o conteúdo no disco: depois de uma queda de energia,
// fica o arquivo antigo ou o novo, nunca um vazio. Para o estado que o agente precisa para desfazer o que
// fez (um administrador com prazo, um isolamento). A permissão é a de um arquivo só do agente (0600).
func WriteAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // sem efeito depois da renomeação
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return renameDurable(tmp.Name(), path)
}
