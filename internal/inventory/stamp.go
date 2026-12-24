package inventory

import (
	"os"
	"strconv"
	"strings"
)

// packageDBFiles: os arquivos do banco de pacotes do Linux, e os das lojas. O dpkg reescreve o status a cada
// instalação, remoção ou atualização; o rpm, o rpmdb (sqlite nas versões novas, em dois
// lugares conforme a distribuição, ou o Packages antigo).
var packageDBFiles = []string{
	"/var/lib/dpkg/status",
	"/var/lib/rpm/rpmdb.sqlite",
	"/usr/lib/sysimage/rpm/rpmdb.sqlite",
	"/var/lib/rpm/Packages",
	"/var/lib/snapd/snaps",      // a pasta em que o Snap guarda cada revisão
	"/var/lib/flatpak/.changed", // o Flatpak o toca a cada mudança
}

// PackageDBStamp: um carimbo barato do banco de pacotes (data e tamanho de cada arquivo que
// existe), para a sentinela do agente só listar o software quando ele mudou (P4): a lista é um
// processo dpkg-query ou rpm -qa, e o carimbo, um stat. "" quando nenhum arquivo existe (outro
// sistema): sem carimbo, a sentinela lista sempre.
func PackageDBStamp() string { return packageDBStamp(os.Stat) }

func packageDBStamp(stat func(string) (os.FileInfo, error)) string {
	var b strings.Builder
	for _, p := range packageDBFiles {
		fi, err := stat(p)
		if err != nil {
			continue
		}
		b.WriteString(p)
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(fi.ModTime().UnixNano(), 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(fi.Size(), 10))
		b.WriteByte(';')
	}
	return b.String()
}
