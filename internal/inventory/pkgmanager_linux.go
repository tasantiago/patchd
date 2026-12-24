package inventory

import "bytes"

// DetectPackageManager lê o os-release e devolve o banco de pacotes da distribuição
// ("dpkg" ou "rpm") e o ID da distribuição. Distribuição sem suporte: manager vazio.
// É a mesma decisão do inventário de software (Aula 2.3), reaproveitada pela busca.
func DetectPackageManager(readFile func(string) ([]byte, error)) (manager, id string, err error) {
	c := &linuxCollector{readFile: readFile}
	fields, _, err := c.readOSRelease()
	if err != nil {
		return "", "", err
	}
	return c.packageManager(fields), fields["ID"], nil
}

const dpkgStatusPath = "/var/lib/dpkg/status"

// packageManager: pelo que a distribuição diz de si. A que não diz de quem é parente (o Deepin) é um derivado do Debian se o próprio dpkg foi instalado
// por ele: num openSUSE ou num Arch com o dpkg à mão, a lista dele está vazia.
func (c *linuxCollector) packageManager(fields map[string]string) string {
	if m := packageManagerFor(fields["ID"], fields["ID_LIKE"]); m != "" {
		return m
	}
	if b, err := c.readFile(dpkgStatusPath); err == nil && (bytes.HasPrefix(b, []byte("Package: dpkg\n")) || bytes.Contains(b, []byte("\nPackage: dpkg\n"))) {
		return "dpkg"
	}
	return ""
}
