package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

type escrowKind struct{ Kind, table, id string }

// sql põe a tabela e a coluna, que só vêm da lista abaixo, no texto da consulta.
func (k escrowKind) sql(text string) string {
	return strings.NewReplacer("{tabela}", k.table, "{id}", k.id).Replace(text)
}

// EscrowKinds: tudo que a chave de guarda fecha, com a coluna que identifica cada linha. Uma tabela nova com escrow_key_id entra aqui
// (TestTodaTabelaDaGuardaTroca confere).
var EscrowKinds = []escrowKind{
	{"senhas da BIOS", "bios_passwords", "id"},
	{"senhas padrão da BIOS, por fabricante", "bios_fleet_passwords", "vendor"},
	{"senhas do administrador local", "local_admin_passwords", "id"},
	{"senha de hoje da conta de suporte dos Macs", "mac_support_passwords", "account"},
	{"chaves do FileVault", "disk_keys", "id"},
	{"senhas da BIOS para digitar, das fichas", "provision_bios_passwords", "order_id"},
}

// RekeyResult: de cada tipo, quantos envelopes passaram, e quantos ficam com uma chave que não é nenhuma das duas.
type RekeyResult struct {
	Kind         string
	Moved, Other int
}

// RekeyEscrow passa todos os envelopes da chave from para a chave to, numa transação só: ou todos, ou nenhum. reseal abre com a de antes e fecha com a nova. Nem o
// estado nem as datas mudam: a senha é a mesma. apply falso desfaz no fim: é o ensaio, com a mesma conta. Rodar de novo é seguro: só vê quem ainda está na antiga.
func (p *Postgres) RekeyEscrow(ctx context.Context, from, to string, apply bool, reseal func(kind string, sealed []byte) ([]byte, error)) ([]RekeyResult, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out := make([]RekeyResult, 0, len(EscrowKinds))
	for _, k := range EscrowKinds {
		// Uma senha nova não entra no meio com a chave antiga: quem lê continua lendo.
		q := k.sql(`LOCK TABLE {tabela} IN SHARE ROW EXCLUSIVE MODE`)
		if _, err := tx.Exec(ctx, q); err != nil {
			return nil, err
		}
		r := RekeyResult{Kind: k.Kind}
		q = k.sql(`SELECT count(*) FROM {tabela} WHERE escrow_key_id NOT IN ($1, $2)`)
		if err := tx.QueryRow(ctx, q, from, to).Scan(&r.Other); err != nil {
			return nil, err
		}
		q = k.sql(`SELECT {id}::text, escrow FROM {tabela} WHERE escrow_key_id = $1 ORDER BY {id}`)
		rows, err := tx.Query(ctx, q, from)
		if err != nil {
			return nil, err
		}
		type row struct {
			ID     string
			Escrow []byte
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
		if err != nil {
			return nil, err
		}
		b := &pgx.Batch{}
		q = k.sql(`UPDATE {tabela} SET escrow = $2, escrow_key_id = $3 WHERE {id}::text = $1`)
		for _, x := range list {
			sealed, err := reseal(k.Kind, x.Escrow)
			if err != nil {
				return nil, fmt.Errorf("%s, %s: %w", k.Kind, x.ID, err)
			}
			b.Queue(q, x.ID, sealed, to)
		}
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return nil, err
		}
		r.Moved = len(list)
		out = append(out, r)
	}
	if !apply {
		return out, nil
	}
	return out, tx.Commit(ctx)
}
