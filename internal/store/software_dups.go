package store

import (
	"context"
	"slices"
	"strings"
)

// Programas duplicados (Inventário › Programas duplicados): as entradas de software das
// máquinas que têm o mesmo programa mais de uma vez. O banco faz uma triagem larga (o nome sem
// números nem parênteses, por máquina, fabricante e arquitetura) e devolve só as entradas
// candidatas; quem decide o que é o mesmo programa é o painel (o mesmo nome sem a versão de
// Inventário › Programas instalados). Componentes do sistema e atualizações ficam de fora.

// SoftwareEntry é uma entrada de software numa máquina.
type SoftwareEntry struct {
	MachineID, Hostname                   string
	Name, Publisher, Version, Scope, Arch string
	Uninstall, Source, ProductCode, User  string
	InstallDate                           string
}

// dupCoarseKey: a chave larga da triagem, no banco. Tira os parênteses, as sequências que
// começam por número (as versões: "1.2", "v8.9", "24.09-beta") e o que não é letra.
const dupCoarseKey = `lower(btrim(regexp_replace(regexp_replace(regexp_replace(regexp_replace(s->>'name',
	'\([^)]*\)', ' ', 'g'), '\mv?[0-9][0-9a-z.+_-]*', ' ', 'gi'), '[^[:alpha:] ]', ' ', 'g'), '\s+', ' ', 'g')))`

// SoftwareDuplicates lista as entradas (fora as do sistema) das máquinas do sistema operacional
// que têm duas ou mais com a mesma chave larga, o mesmo fabricante e a mesma arquitetura.
func (p *Postgres) SoftwareDuplicates(ctx context.Context, osFamily string) ([]SoftwareEntry, error) {
	// A conta é feita dentro de cada máquina: com a do parque inteiro, o banco ordenava em disco (107 MB nos Linux de 3.500 máquinas).
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(i.hostname, ''), x.s->>'name', coalesce(x.s->>'publisher', ''), coalesce(x.s->>'version', ''), coalesce(x.s->>'scope', ''),
		       coalesce(x.s->>'arch', ''), coalesce(x.s->>'uninstall', ''), coalesce(x.s->>'source', ''), coalesce(x.s->>'product_code', ''),
		       coalesce(x.s->>'user', ''), coalesce(x.s->>'install_date', '')
		FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL (
			SELECT s, count(*) OVER (PARTITION BY coalesce(s->>'publisher', ''), coalesce(s->>'arch', ''), `+dupCoarseKey+`) AS n
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array'
			                               THEN i.report->'software' ELSE '[]'::jsonb END) s
			WHERE coalesce(s->>'name', '') <> ''
			  AND NOT coalesce((s->>'system_component')::boolean, false) AND NOT coalesce((s->>'is_update')::boolean, false)
			  AND coalesce(s->>'source', '') <> 'pkgutil (recibo de instalação)') x
		WHERE m.retired_at IS NULL AND i.os_family = $1 AND x.n >= 2
		ORDER BY lower(coalesce(i.hostname, '')), m.id, x.s->>'name', coalesce(x.s->>'version', '')`, osFamily)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SoftwareEntry{}
	for rows.Next() {
		var r SoftwareEntry
		if err := rows.Scan(&r.MachineID, &r.Hostname, &r.Name, &r.Publisher, &r.Version, &r.Scope, &r.Arch, &r.Uninstall, &r.Source,
			&r.ProductCode, &r.User, &r.InstallDate); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SoftwareDuplicates na memória: todas as entradas fora as do sistema (a triagem é do painel).
func (m *Memory) SoftwareDuplicates(ctx context.Context, osFamily string) ([]SoftwareEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []SoftwareEntry{}
	for id, mm := range m.machines {
		if mm.inventory == nil || !mm.retiredAt.IsZero() || mm.inventory.OS.Family != osFamily {
			continue
		}
		for _, s := range mm.inventory.Software {
			if s.Name == "" || s.Auxiliary() {
				continue
			}
			out = append(out, SoftwareEntry{MachineID: id, Hostname: mm.inventory.OS.Hostname, Name: s.Name, Publisher: s.Publisher,
				Version: s.Version, Scope: s.Scope, Arch: s.Arch, Uninstall: s.Uninstall, Source: s.Source, ProductCode: s.ProductCode,
				User: s.User, InstallDate: s.InstallDate})
		}
	}
	slices.SortFunc(out, func(a, b SoftwareEntry) int {
		if c := strings.Compare(strings.ToLower(a.Hostname), strings.ToLower(b.Hostname)); c != 0 {
			return c
		}
		return strings.Compare(a.MachineID+a.Name+a.Version, b.MachineID+b.Name+b.Version)
	})
	return out, nil
}

// OpenJobPayloads: os jobs ainda abertos (pendentes ou entregues) do tipo, por máquina, com o
// payload assinado (o painel lê os parâmetros para não pedir duas vezes a mesma coisa).
func (p *Postgres) OpenJobPayloads(ctx context.Context, typ string) (map[string][]string, error) {
	rows, err := p.pool.Query(ctx, `SELECT machine_id, payload FROM jobs WHERE type = $1 AND state IN ('pendente', 'entregue')`, typ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var id, payload string
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, err
		}
		out[id] = append(out[id], payload)
	}
	return out, rows.Err()
}

// OpenJobPayloads na memória.
func (m *Memory) OpenJobPayloads(ctx context.Context, typ string) (map[string][]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string][]string{}
	for _, j := range m.jobs {
		if j.Type == typ && (j.State == "pendente" || j.State == "entregue") {
			out[j.MachineID] = append(out[j.MachineID], j.signed.Payload)
		}
	}
	return out, nil
}
