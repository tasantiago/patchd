package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// A instalação pela ISO (docs/provisionamento-iso.md): as sequências e as pastas de imagens.

// ErrProvisionSameName: já existe uma sequência, ou uma pasta, com esse nome.
var ErrProvisionSameName = errors.New("já existe outra com esse nome")

func sameName(err error) error {
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "23505" {
		return ErrProvisionSameName
	}
	return err
}

// ProvisionSequences: todas, por nome.
func (p *Postgres) ProvisionSequences(ctx context.Context) ([]provision.Sequence, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, name, image_id, file, drivers, standards, active, updated_at, updated_by FROM provision_sequences ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s provision.Sequence, err error) {
		err = r.Scan(&s.ID, &s.Name, &s.ImageID, &s.File, &s.Drivers, &s.Standards, &s.Active, &s.UpdatedAt, &s.UpdatedBy)
		s.UpdatedAt = s.UpdatedAt.UTC()
		return s, err
	})
}

// SaveProvisionSequence grava a sequência: ID zero, uma nova. id 0: a que se ia alterar não existe.
func (p *Postgres) SaveProvisionSequence(ctx context.Context, s provision.Sequence) (id int64, err error) {
	texto.CleanAll(&s)
	if s.ID == 0 {
		err = p.pool.QueryRow(ctx, `INSERT INTO provision_sequences (name, image_id, file, drivers, standards, active, updated_at, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			s.Name, s.ImageID, s.File, s.Drivers, ids(s.Standards), s.Active, s.UpdatedAt, s.UpdatedBy).Scan(&id)
	} else {
		err = ignoreNoRows(p.pool.QueryRow(ctx, `UPDATE provision_sequences SET name = $2, image_id = $3, file = $4, drivers = $5, standards = $6, active = $7, updated_at = $8, updated_by = $9 WHERE id = $1 RETURNING id`,
			s.ID, s.Name, s.ImageID, s.File, s.Drivers, ids(s.Standards), s.Active, s.UpdatedAt, s.UpdatedBy).Scan(&id))
	}
	return id, sameName(err)
}

// ProvisionShares: todas, por nome, com a senha fechada.
func (p *Postgres) ProvisionShares(ctx context.Context) ([]provision.Share, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, name, path, networks, username, sealed_password, active, updated_at, updated_by FROM provision_shares ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s provision.Share, err error) {
		err = r.Scan(&s.ID, &s.Name, &s.Path, &s.Networks, &s.User, &s.Sealed, &s.Active, &s.UpdatedAt, &s.UpdatedBy)
		s.UpdatedAt = s.UpdatedAt.UTC()
		return s, err
	})
}

// SaveProvisionShare grava a pasta: ID zero, uma nova. id 0: a que se ia alterar não existe.
func (p *Postgres) SaveProvisionShare(ctx context.Context, s provision.Share) (id int64, err error) {
	texto.CleanAll(&s)
	if s.ID == 0 {
		err = p.pool.QueryRow(ctx, `INSERT INTO provision_shares (name, path, networks, username, sealed_password, active, updated_at, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			s.Name, s.Path, list(s.Networks), s.User, s.Sealed, s.Active, s.UpdatedAt, s.UpdatedBy).Scan(&id)
	} else {
		err = ignoreNoRows(p.pool.QueryRow(ctx, `UPDATE provision_shares SET name = $2, path = $3, networks = $4, username = $5, sealed_password = $6, active = $7, updated_at = $8, updated_by = $9 WHERE id = $1 RETURNING id`,
			s.ID, s.Name, s.Path, list(s.Networks), s.User, s.Sealed, s.Active, s.UpdatedAt, s.UpdatedBy).Scan(&id))
	}
	return id, sameName(err)
}

// ChooseProvisionDisk prende a ficha ao disco que a pessoa confirmou no painel. false: a ficha já não pode ser formatada.
func (p *Postgres) ChooseProvisionDisk(ctx context.Context, order int64, d provision.Disk, at time.Time) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	o, err := lockProvision(ctx, tx, order)
	if err != nil || !o.MayFormat(at) {
		return false, ignoreNoRows(err)
	}
	texto.CleanAll(&d)
	o.ChooseDisk(d)
	if _, err := saveProvisionStage(ctx, tx, o); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func byName[T any](l []T, name func(T) string) []T {
	slices.SortFunc(l, func(a, b T) int { return strings.Compare(strings.ToLower(name(a)), strings.ToLower(name(b))) })
	return l
}

// namedSlot: o lugar de x na lista (o ID é a posição mais um), sem repetir o nome. 0: uma nova, ou uma que não existe.
func namedSlot[T any](l []T, x T, id int64, name func(T) string) (int64, error) {
	if id < 0 || id > int64(len(l)) {
		return 0, nil
	}
	for i, o := range l {
		if int64(i+1) != id && strings.EqualFold(name(o), name(x)) {
			return 0, ErrProvisionSameName
		}
	}
	return id, nil
}

func (m *Memory) ProvisionSequences(_ context.Context) ([]provision.Sequence, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.provision.sequences)
	for i := range out {
		out[i].Standards = slices.Clone(out[i].Standards)
	}
	return byName(out, func(s provision.Sequence) string { return s.Name }), nil
}

func (m *Memory) SaveProvisionSequence(_ context.Context, s provision.Sequence) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&s)
	l := &m.provision.sequences
	id, err := namedSlot(*l, s, s.ID, func(x provision.Sequence) string { return x.Name })
	if err != nil || id == 0 && s.ID != 0 {
		return 0, err
	}
	s.UpdatedAt, s.Standards = s.UpdatedAt.UTC().Truncate(time.Microsecond), slices.Clone(ids(s.Standards))
	if id == 0 {
		s.ID = int64(len(*l) + 1)
		*l = append(*l, s)
		return s.ID, nil
	}
	(*l)[id-1] = s
	return id, nil
}

func (m *Memory) ProvisionShares(_ context.Context) ([]provision.Share, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.provision.shares)
	for i := range out {
		out[i].Networks, out[i].Sealed = slices.Clone(out[i].Networks), slices.Clone(out[i].Sealed)
	}
	return byName(out, func(s provision.Share) string { return s.Name }), nil
}

func (m *Memory) SaveProvisionShare(_ context.Context, s provision.Share) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&s)
	l := &m.provision.shares
	id, err := namedSlot(*l, s, s.ID, func(x provision.Share) string { return x.Name })
	if err != nil || id == 0 && s.ID != 0 {
		return 0, err
	}
	s.UpdatedAt, s.Networks, s.Sealed = s.UpdatedAt.UTC().Truncate(time.Microsecond), slices.Clone(list(s.Networks)), slices.Clone(s.Sealed)
	if id == 0 {
		s.ID = int64(len(*l) + 1)
		*l = append(*l, s)
		return s.ID, nil
	}
	(*l)[id-1] = s
	return id, nil
}

func (m *Memory) ChooseProvisionDisk(_ context.Context, order int64, d provision.Disk, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(order)
	if o == nil || !o.MayFormat(at) {
		return false, nil
	}
	texto.CleanAll(&d)
	o.ChooseDisk(d)
	return true, nil
}
