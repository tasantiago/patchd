package store

import (
	"context"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Os programas instalados no parque (Inventário › Programas): o software do inventário atual
// de cada máquina da frota (sem as aposentadas), junto por sistema, nome, fabricante e versão.
// A junção por programa (o nome sem a versão) fica no painel.

// SoftwareRow é uma combinação de software no parque e em quantas máquinas ela está.
type SoftwareRow struct {
	OSFamily, Name, Publisher, Version, Scope, Uninstall string
	Title                                                string // Linux: o nome no menu; vazio: não aparece nele
	Store, StoreID                                       string // Linux: Snap ou Flatpak, e o nome lá; vazios: pacote
	System                                               bool   // componente do sistema ou atualização de outro produto
	Machines                                             int
}

// SoftwareInstall é o programa numa máquina (a página do programa).
type SoftwareInstall struct {
	MachineID, Hostname                            string
	Name, Title, Version, Scope, Uninstall, Source string
	ProductCode, User                              string
}

// FleetSoftware lista as combinações de software do parque. Uma consulta: o jsonb do
// inventário atual de cada máquina, aberto no banco. A repetição sai dentro de cada máquina,
// e o parque só é contado: com count(DISTINCT m.id), o banco ordenava em disco todas as
// entradas de todas as máquinas (3.500 máquinas, um milhão de linhas: 4,4 s e 70 MB de
// arquivos temporários; assim, 1,6 s e nenhum).
func (p *Postgres) FleetSoftware(ctx context.Context) ([]SoftwareRow, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT i.os_family, x.name, x.publisher, x.version, x.scope, x.uninstall, x.title, x.source, x.system, count(*)
		FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL (
			SELECT DISTINCT s->>'name' AS name, coalesce(s->>'publisher', '') AS publisher, coalesce(s->>'version', '') AS version,
			       coalesce(s->>'scope', '') AS scope, coalesce(s->>'uninstall', '') AS uninstall, coalesce(s->>'title', '') AS title,
			       CASE WHEN s->>'source' LIKE 'snap:%' OR s->>'source' LIKE 'flatpak:%' THEN s->>'source' ELSE '' END AS source,
			       coalesce((s->>'system_component')::boolean, false) OR coalesce((s->>'is_update')::boolean, false)
			         OR coalesce(s->>'source', '') = 'pkgutil (recibo de instalação)' AS system
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array'
			                               THEN i.report->'software' ELSE '[]'::jsonb END) s
			WHERE coalesce(s->>'name', '') <> '') x
		WHERE m.retired_at IS NULL
		GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SoftwareRow{}
	for rows.Next() {
		var r SoftwareRow
		var source string
		if err := rows.Scan(&r.OSFamily, &r.Name, &r.Publisher, &r.Version, &r.Scope, &r.Uninstall, &r.Title, &source, &r.System, &r.Machines); err != nil {
			return nil, err
		}
		r.Store, r.StoreID = protocol.Software{Source: source}.Store()
		out = append(out, r)
	}
	return out, rows.Err()
}

// SoftwareInstalls lista as máquinas com o software de um dos nomes (exatos) e do
// fabricante, no sistema.
func (p *Postgres) SoftwareInstalls(ctx context.Context, osFamily string, names []string, publisher string) ([]SoftwareInstall, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(i.hostname, ''), s->>'name', coalesce(s->>'title', ''), coalesce(s->>'version', ''), coalesce(s->>'scope', ''),
		       coalesce(s->>'uninstall', ''), coalesce(s->>'source', ''), coalesce(s->>'product_code', ''), coalesce(s->>'user', '')
		FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array'
		                                             THEN i.report->'software' ELSE '[]'::jsonb END) s
		WHERE m.retired_at IS NULL AND i.os_family = $1 AND s->>'name' = ANY($2) AND coalesce(s->>'publisher', '') = $3
		ORDER BY lower(coalesce(i.hostname, '')), m.id`, osFamily, names, publisher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SoftwareInstall{}
	for rows.Next() {
		var r SoftwareInstall
		if err := rows.Scan(&r.MachineID, &r.Hostname, &r.Name, &r.Title, &r.Version, &r.Scope, &r.Uninstall, &r.Source, &r.ProductCode, &r.User); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MacProgramRow é um programa da pasta Aplicativos dos Macs, pelo nome do arquivo, que é o mesmo em qualquer idioma.
type MacProgramRow struct {
	File, Name, Publisher, Version string // o arquivo sem .app, e o nome como o macOS o mostra
	Machines                       int
}

// MacPrograms lista os programas da pasta Aplicativos dos Macs do parque: sem os do macOS, os da pasta de uma pessoa e os que moram
// dentro de outro (protocol.MacApp).
func (p *Postgres) MacPrograms(ctx context.Context) ([]MacProgramRow, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT substring(s->>'source' from '([^/]+)\.app$'), s->>'name', coalesce(s->>'publisher', ''), coalesce(s->>'version', ''), count(DISTINCT m.id)
		FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array'
		                                             THEN i.report->'software' ELSE '[]'::jsonb END) s
		WHERE m.retired_at IS NULL AND i.os_family = 'darwin' AND coalesce(s->>'name', '') <> ''
		  AND s->>'source' ~ '^/Applications/([^/.][^/]*/)?[^/.][^/]*\.app$' AND s->>'source' !~ '\.app/'
		GROUP BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MacProgramRow{}
	for rows.Next() {
		var r MacProgramRow
		if err := rows.Scan(&r.File, &r.Name, &r.Publisher, &r.Version, &r.Machines); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MacPrograms na memória.
func (m *Memory) MacPrograms(ctx context.Context) ([]MacProgramRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := map[MacProgramRow]map[string]bool{}
	for id, mm := range m.machines {
		if mm.inventory == nil || !mm.retiredAt.IsZero() || mm.inventory.OS.Family != "darwin" {
			continue
		}
		for _, s := range mm.inventory.Software {
			if s.Name == "" || !protocol.MacApp(s.Source) {
				continue
			}
			k := MacProgramRow{File: s.MacBundle(), Name: s.Name, Publisher: s.Publisher, Version: s.Version}
			if count[k] == nil {
				count[k] = map[string]bool{}
			}
			count[k][id] = true
		}
	}
	out := []MacProgramRow{}
	for k, ids := range count {
		k.Machines = len(ids)
		out = append(out, k)
	}
	return out, nil
}

// FleetSoftware na memória.
func (m *Memory) FleetSoftware(ctx context.Context) ([]SoftwareRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	type key struct {
		os, name, pub, ver, scope, un, title, store, id string
		sys                                             bool
	}
	count := map[key]map[string]bool{}
	for id, mm := range m.machines {
		if mm.inventory == nil || !mm.retiredAt.IsZero() {
			continue
		}
		for _, s := range mm.inventory.Software {
			if s.Name == "" {
				continue
			}
			from, storeID := s.Store()
			k := key{mm.inventory.OS.Family, s.Name, s.Publisher, s.Version, s.Scope, s.Uninstall, s.Title, from, storeID, s.Auxiliary()}
			if count[k] == nil {
				count[k] = map[string]bool{}
			}
			count[k][id] = true
		}
	}
	out := []SoftwareRow{}
	for k, ids := range count {
		out = append(out, SoftwareRow{OSFamily: k.os, Name: k.name, Publisher: k.pub, Version: k.ver, Scope: k.scope, Uninstall: k.un,
			Title: k.title, Store: k.store, StoreID: k.id, System: k.sys, Machines: len(ids)})
	}
	return out, nil
}

// SoftwareInstalls na memória.
func (m *Memory) SoftwareInstalls(ctx context.Context, osFamily string, names []string, publisher string) ([]SoftwareInstall, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []SoftwareInstall{}
	for id, mm := range m.machines {
		if mm.inventory == nil || !mm.retiredAt.IsZero() || mm.inventory.OS.Family != osFamily {
			continue
		}
		for _, s := range mm.inventory.Software {
			if slices.Contains(names, s.Name) && s.Publisher == publisher {
				out = append(out, SoftwareInstall{MachineID: id, Hostname: mm.inventory.OS.Hostname, Name: s.Name, Title: s.Title, Version: s.Version,
					Scope: s.Scope, Uninstall: s.Uninstall, Source: s.Source, ProductCode: s.ProductCode, User: s.User})
			}
		}
	}
	slices.SortFunc(out, func(a, b SoftwareInstall) int {
		if c := strings.Compare(strings.ToLower(a.Hostname), strings.ToLower(b.Hostname)); c != 0 {
			return c
		}
		return strings.Compare(a.MachineID, b.MachineID)
	})
	return out, nil
}
