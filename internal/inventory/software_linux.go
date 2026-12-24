package inventory

import (
	"context"
	"errors"
	"fmt"
)

// Software consulta o banco de pacotes da distribuição (dpkg ou rpm), escolhido pelo os-release.
// Em falha parcial (linhas ilegíveis, pacotes quebrados), devolve a lista junto com o erro.
func (c *linuxCollector) Software(ctx context.Context) ([]Software, error) {
	fields, _, err := c.readOSRelease()
	if err != nil {
		return nil, err
	}

	var list []Software
	manager := packageManagerFor(fields["ID"], fields["ID_LIKE"])
	switch manager {
	case "dpkg":
		// Sem shell: o formato chega literalmente ao dpkg-query, sem expansão de ${...}.
		out, err := c.run.Run(ctx, dpkgQueryPath, "-W", "--showformat="+dpkgFormat)
		if err != nil {
			return nil, err
		}
		list, err = parseDpkgQuery(out)
		return c.withStores(ctx, manager, list, err)
	case "rpm":
		out, err := c.run.Run(ctx, rpmPath, "-qa", "--queryformat", rpmFormat)
		if err != nil {
			return nil, err
		}
		list, err = parseRPMQuery(out)
		return c.withStores(ctx, manager, list, err)
	default:
		return nil, fmt.Errorf("distribuição %q sem inventário de pacotes: %w", fields["ID"], ErrNotImplemented)
	}
}

// withStores põe na lista dos pacotes o nome de cada programa no menu e o que veio do Snap e do Flatpak. A falha de uma loja não esconde
// os pacotes: a lista sai, com o erro.
func (c *linuxCollector) withStores(ctx context.Context, manager string, list []Software, err error) ([]Software, error) {
	if c.stores != nil {
		more, storeErr := c.stores.add(ctx, manager, list)
		list, err = append(list, more...), errors.Join(err, storeErr)
	}
	sortSoftware(list)
	return list, err
}
