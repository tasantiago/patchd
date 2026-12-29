package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// Provisionamento de computadores (migração 0151, docs/provisionamento.md).

var (
	// ErrProvisionName: já existe uma imagem com esse nome.
	ErrProvisionName = errors.New("já existe uma imagem com esse nome")
	// ErrProvisionBusy: o computador (ou o nome dele) já está numa ficha aberta.
	ErrProvisionBusy = errors.New("este computador, ou o nome escolhido, já está em outra ficha aberta")
	// ErrProvisionReplaced: o computador antigo já é trocado por outra ficha aberta.
	ErrProvisionReplaced = errors.New("o computador antigo já está sendo trocado em outra ficha aberta")
)

// ProvisionFilter: os campos vazios não filtram.
type ProvisionFilter struct {
	ID        int64
	MachineID string // o registro de antes, ou o de depois de formatado
	Replaces  string // o registro do computador que a ficha troca
	Tombo     string
	Serial    string
	Hostname  string // sem diferenciar maiúsculas
	Open      bool
	Since     time.Time // as que mudaram desde então
	Limit     int
}

func provisionConflict(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return err
	}
	if pg.ConstraintName == "provision_images_nome" {
		return ErrProvisionName
	}
	return ErrProvisionBusy
}

// SaveProvisionImage grava a imagem: ID zero, uma nova. O que se instala com ela ganha uma versão a cada mudança, e as de antes ficam. ok falso: a que se ia
// alterar não existe.
func (p *Postgres) SaveProvisionImage(ctx context.Context, i provision.Image) (id int64, ok bool, err error) {
	texto.CleanAll(&i)
	answer, err := json.Marshal(i.Answer)
	if err != nil {
		return 0, false, err
	}
	content, err := json.Marshal(i.Content())
	if err != nil {
		return 0, false, err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)
	changed := true
	i.Revision = 1
	if i.ID == 0 {
		err = tx.QueryRow(ctx, `
			INSERT INTO provision_images (name, os, kind, version, edition, arch, source, sha256, notes, active, created_at, created_by, updated_at, updated_by, answer, product, media)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $11, $12, $13, $14, $15) RETURNING id`,
			i.Name, i.OS, i.Kind, i.Version, i.Edition, i.Arch, i.Source, i.SHA256, i.Notes, i.Active, i.UpdatedAt, i.UpdatedBy, answer, i.Product, i.Media).Scan(&i.ID)
	} else {
		var doc []byte
		if err := tx.QueryRow(ctx, `
			SELECT i.revision, r.content FROM provision_images i JOIN provision_image_revisions r ON r.image_id = i.id AND r.number = i.revision WHERE i.id = $1 FOR UPDATE OF i`, i.ID).
			Scan(&i.Revision, &doc); err != nil {
			return 0, false, ignoreNoRows(err)
		}
		var old provision.Content
		if err := json.Unmarshal(doc, &old); err != nil {
			return 0, false, err
		}
		if changed = old != i.Content(); changed {
			i.Revision++
		}
		_, err = tx.Exec(ctx, `
			UPDATE provision_images SET name = $2, os = $3, kind = $4, version = $5, edition = $6, arch = $7, source = $8, sha256 = $9, notes = $10, active = $11,
			       updated_at = $12, updated_by = $13, answer = $14, revision = $15, product = $16, media = $17 WHERE id = $1`,
			i.ID, i.Name, i.OS, i.Kind, i.Version, i.Edition, i.Arch, i.Source, i.SHA256, i.Notes, i.Active, i.UpdatedAt, i.UpdatedBy, answer, i.Revision, i.Product, i.Media)
	}
	if err != nil {
		return 0, false, provisionConflict(err)
	}
	if changed {
		if _, err := tx.Exec(ctx, `INSERT INTO provision_image_revisions (image_id, number, at, by, content) VALUES ($1, $2, $3, $4, $5)`, i.ID, i.Revision, i.UpdatedAt, i.UpdatedBy, content); err != nil {
			return 0, false, err
		}
		// Quem está lendo uma ficha dela para autorizar leu outra coisa: a ficha muda junto, e a autorização pede que se leia de novo.
		if _, err := tx.Exec(ctx, `
			WITH f AS (
				UPDATE provision_orders SET updated_at = greatest($2, updated_at + interval '1 microsecond')
				WHERE image_id = $1 AND (state = 'preparada' OR state = 'autorizada' AND expires_at <= $2) RETURNING id)
			INSERT INTO provision_events (order_id, at, kind, detail, by) SELECT id, $2, $3, $4, $5 FROM f`,
			i.ID, i.UpdatedAt, provision.EventImage, revisionText(i), i.UpdatedBy); err != nil {
			return 0, false, err
		}
	}
	return i.ID, true, tx.Commit(ctx)
}

func revisionText(i provision.Image) string {
	return fmt.Sprintf("%s, revisão %d", i.Name, i.Revision)
}

// ProvisionRevisions: as versões de uma imagem, da mais nova para a mais antiga.
func (p *Postgres) ProvisionRevisions(ctx context.Context, image int64) ([]provision.Revision, error) {
	rows, err := p.pool.Query(ctx, `SELECT number, at, by, content FROM provision_image_revisions WHERE image_id = $1 ORDER BY number DESC`, image)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (v provision.Revision, err error) {
		var doc []byte
		if err = r.Scan(&v.Number, &v.At, &v.By, &doc); err == nil {
			err = json.Unmarshal(doc, &v.Content)
		}
		v.At = v.At.UTC()
		return v, err
	})
}

// ProvisionImages: as em uso antes, por nome, com quantas fichas cada uma já teve. A entrega de antes das revisões conta para a primeira.
func (p *Postgres) ProvisionImages(ctx context.Context) ([]provision.Image, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT i.id, i.name, i.os, i.kind, i.version, i.edition, i.arch, i.source, i.sha256, i.notes, i.active, i.created_at, i.created_by, i.updated_at, i.updated_by,
		       (SELECT count(*) FROM provision_orders o WHERE o.image_id = i.id AND o.state <> 'cancelada'), i.answer, i.revision, i.product, i.media,
		       (SELECT count(*) FROM provision_orders o WHERE o.image_id = i.id AND o.state = 'entregue' AND greatest(o.image_revision, 1) = i.revision),
		       (SELECT count(*) FROM provision_orders o WHERE o.image_id = i.id AND o.state IN ('autorizada', 'instalando', 'instalada') AND o.image_revision = i.revision)
		FROM provision_images i ORDER BY i.active DESC, lower(i.name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (i provision.Image, err error) {
		var answer []byte
		err = r.Scan(&i.ID, &i.Name, &i.OS, &i.Kind, &i.Version, &i.Edition, &i.Arch, &i.Source, &i.SHA256, &i.Notes, &i.Active, &i.CreatedAt, &i.CreatedBy, &i.UpdatedAt, &i.UpdatedBy, &i.Uses, &answer, &i.Revision, &i.Product, &i.Media, &i.Proven, &i.Trying)
		if err == nil {
			err = json.Unmarshal(answer, &i.Answer)
		}
		i.CreatedAt, i.UpdatedAt = i.CreatedAt.UTC(), i.UpdatedAt.UTC()
		return i, err
	})
}

// ids: a lista vazia, e nunca a que não existe (a coluna não a aceita).
func ids(l []int64) []int64 {
	if l == nil {
		return []int64{}
	}
	return l
}

// provisionEvent guarda uma linha na história da ficha.
func provisionEvent(ctx context.Context, tx pgx.Tx, order int64, at time.Time, kind, detail, by string) error {
	_, err := tx.Exec(ctx, `INSERT INTO provision_events (order_id, at, kind, detail, by) VALUES ($1, $2, $3, $4, $5)`, order, at, kind, texto.Clean(detail), texto.Clean(by))
	return err
}

// provisionReplaced: um computador é trocado por uma ficha aberta de cada vez. A trava é a linha dele: duas pessoas não abrem a mesma troca juntas.
func provisionReplaced(ctx context.Context, tx pgx.Tx, o provision.Order) error {
	if o.ReplacesID == "" {
		return nil
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provision_orders o WHERE o.replaces_id = m.id AND o.closed_at IS NULL AND o.id <> $2) FROM machines m WHERE m.id = $1 FOR UPDATE OF m`,
		o.ReplacesID, o.ID).Scan(&taken); err != nil {
		return ignoreNoRows(err)
	}
	if taken {
		return ErrProvisionReplaced
	}
	return nil
}

// CreateProvisionOrder abre a ficha, na hora o.CreatedAt. ErrProvisionBusy: o computador já tem uma aberta.
func (p *Postgres) CreateProvisionOrder(ctx context.Context, o provision.Order, detail string) (int64, error) {
	texto.CleanAll(&o)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := provisionReplaced(ctx, tx, o); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO provision_orders (state, tombo, serial, machine_id, image_id, image_name, hostname, building, room, unit, person, ticket, reason, created_at, created_by, updated_at, previous, standards, replaces_id, replaces)
		VALUES ('preparada', $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $13, $15, $16, $17, $18) RETURNING id`,
		o.Tombo, o.Serial, nullable(o.MachineID), o.ImageID, o.ImageName, o.Hostname, o.Building, o.Room, o.Unit, o.Person, o.Ticket, o.Reason, o.CreatedAt, o.CreatedBy, o.Previous, ids(o.Standards),
		nullable(o.ReplacesID), o.Replaces).Scan(&id)
	if err != nil {
		return 0, provisionConflict(err)
	}
	if err := provisionEvent(ctx, tx, id, o.CreatedAt, provision.EventCreated, detail, o.CreatedBy); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// UpdateProvisionOrder altera a ficha que ninguém autorizou, ou cuja autorização venceu (e aí volta a pedir outra). ok falso: ela não está nesse ponto.
func (p *Postgres) UpdateProvisionOrder(ctx context.Context, o provision.Order, detail, by string) (bool, error) {
	texto.CleanAll(&o)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err := provisionReplaced(ctx, tx, o); err != nil {
		return false, err
	}
	t, err := tx.Exec(ctx, `
		UPDATE provision_orders SET tombo = $2, serial = $3, machine_id = $4, image_id = $5, image_name = $6, hostname = $7, building = $8, room = $9, unit = $10, person = $11,
		       ticket = $12, reason = $13, updated_at = $14, state = 'preparada', authorized_at = NULL, authorized_by = '', expires_at = NULL, previous = $15, standards = $16, stage = '', stage_at = NULL, image_revision = 0, wipe_at = NULL, wipe_boot = '', disks = '[]', disk_id = '', disk_seen = NULL,
		       replaces_id = $17, replaces = $18
		WHERE id = $1 AND (state = 'preparada' OR state = 'autorizada' AND expires_at <= $14)`,
		o.ID, o.Tombo, o.Serial, nullable(o.MachineID), o.ImageID, o.ImageName, o.Hostname, o.Building, o.Room, o.Unit, o.Person, o.Ticket, o.Reason, o.UpdatedAt, o.Previous, ids(o.Standards),
		nullable(o.ReplacesID), o.Replaces)
	if err != nil || t.RowsAffected() == 0 {
		return false, provisionConflict(err)
	}
	if err := provisionEvent(ctx, tx, o.ID, o.UpdatedAt, provision.EventChanged, detail, by); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// AuthorizeProvisionOrder autoriza a formatação até expires. seen: a última mudança da ficha que a pessoa leu; se ela mudou desde então, nada acontece
// (ok falso), porque quem autorizou viu outra coisa.
func (p *Postgres) AuthorizeProvisionOrder(ctx context.Context, id int64, seen time.Time, by, detail string, disks []provision.Disk, at, expires time.Time) (bool, error) {
	texto.CleanAll(&disks)
	if disks == nil {
		disks = []provision.Disk{}
	}
	known, err := json.Marshal(disks)
	if err != nil {
		return false, err
	}
	return p.moveProvision(ctx, id, at, provision.EventAuthorized, detail, by, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		// Autorizada de novo depois de vencer: o pen drive de antes tem a imagem e o disco daquela autorização, e não pode voltar a valer com esta.
		if _, err := tx.Exec(ctx, `
			UPDATE enrollment_tokens SET revoked_at = now()
			WHERE revoked_at IS NULL AND provision_order_id = (SELECT id FROM provision_orders WHERE id = $1 AND state = 'autorizada' FOR UPDATE)`, id); err != nil {
			return pgconn.CommandTag{}, err
		}
		return tx.Exec(ctx, `
			UPDATE provision_orders SET state = 'autorizada', authorized_at = $2, authorized_by = $3, expires_at = $4, updated_at = $2,
			       image_revision = (SELECT i.revision FROM provision_images i WHERE i.id = image_id), disks = $6, disk_id = '', disk_seen = NULL, stage = '', stage_at = NULL
			WHERE id = $1 AND updated_at = $5 AND (state = 'preparada' OR state = 'autorizada' AND expires_at <= $2)`, id, at, texto.Clean(by), expires, seen, known)
	})
}

// RevokeProvisionOrder desfaz a autorização. ok falso: ela não estava autorizada, ou o computador já voltou.
func (p *Postgres) RevokeProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error) {
	return p.moveProvision(ctx, id, at, provision.EventRevoked, note, by, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, `
			UPDATE provision_orders SET state = 'preparada', authorized_at = NULL, authorized_by = '', expires_at = NULL, stage = '', stage_at = NULL, image_revision = 0, wipe_at = NULL, wipe_boot = '',
			       disks = '[]', disk_id = '', disk_seen = NULL, updated_at = $2
			WHERE id = $1 AND state IN ('autorizada', 'instalando')`, id, at)
	})
}

// ArriveProvisionOrder: o computador da ficha voltou, com o registro machineID, ou voltou de novo, com a instalação refeita. ok falso: a ficha não estava
// esperando por ele.
func (p *Postgres) ArriveProvisionOrder(ctx context.Context, id int64, machineID, by, detail string, at time.Time) (bool, error) {
	return p.moveProvision(ctx, id, at, provision.EventArrived, detail, by, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, `
			UPDATE provision_orders SET state = 'instalada', new_machine_id = $2, installed_at = $3, updated_at = $3
			WHERE id = $1 AND (state IN ('preparada', 'autorizada', 'instalando') OR state = 'instalada' AND new_machine_id IS DISTINCT FROM $2)`, id, machineID, at)
	})
}

// DeliverProvisionOrder entrega o computador que já voltou, com o destino que valeu (setor, sala, prédio e quem vai usar) e o relatório da hora. ok falso: a
// ficha não estava pronta para entregar.
func (p *Postgres) DeliverProvisionOrder(ctx context.Context, o provision.Order, d provision.Delivery) (bool, error) {
	texto.CleanAll(&o)
	texto.CleanAll(&d)
	doc, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	return p.moveProvision(ctx, o.ID, d.At, provision.EventDelivered, deliveryDetail(d), d.By, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, `
			UPDATE provision_orders SET state = 'entregue', closed_at = $2, closed_by = $3, close_note = $4, updated_at = $2, delivery = $5, building = $6, room = $7, unit = $8, person = $9
			WHERE id = $1 AND state = 'instalada'`, o.ID, d.At, d.By, d.Note, doc, o.Building, o.Room, o.Unit, o.Person)
	})
}

func deliveryDetail(d provision.Delivery) string {
	s := "a " + d.To
	switch n := d.PendingItems(); {
	case n == 1:
		s += ", com 1 item sem estar conforme"
	case n > 1:
		s += fmt.Sprintf(", com %d itens sem estar conformes", n)
	}
	return s
}

// moveProvision muda o estado da ficha (move) e guarda o acontecimento, juntos.
func (p *Postgres) moveProvision(ctx context.Context, id int64, at time.Time, kind, detail, by string, move func(tx pgx.Tx) (pgconn.CommandTag, error)) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	t, err := move(tx)
	if err != nil || t.RowsAffected() == 0 {
		return false, provisionConflict(err)
	}
	if err := provisionEvent(ctx, tx, id, at, kind, detail, by); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// CancelProvisionOrder encerra a ficha aberta sem formatar. ok falso: ela já não estava aberta.
func (p *Postgres) CancelProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error) {
	return p.moveProvision(ctx, id, at, provision.EventCanceled, note, by, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, `UPDATE provision_orders SET state = 'cancelada', closed_at = $2, closed_by = $3, close_note = $4, updated_at = $2 WHERE id = $1 AND closed_at IS NULL`,
			id, at, texto.Clean(by), texto.Clean(note))
	})
}

// ProvisionOrders: as abertas antes, da mais nova para a mais antiga.
func (p *Postgres) ProvisionOrders(ctx context.Context, f ProvisionFilter) ([]provision.Order, error) {
	var since *time.Time
	if !f.Since.IsZero() {
		since = &f.Since
	}
	rows, err := p.pool.Query(ctx, `
		SELECT o.id, o.state, o.tombo, o.serial, coalesce(o.machine_id, ''), o.image_id, o.image_name, coalesce(r.content->>'sistema', i.os), coalesce(r.content->>'instalador', i.kind), o.image_revision, i.revision, o.hostname, o.building, o.room, o.unit, o.person, o.ticket, o.reason,
		       o.created_at, o.created_by, o.updated_at, o.authorized_at, o.authorized_by, o.expires_at, o.previous, coalesce(o.new_machine_id, ''), o.installed_at, o.closed_at, o.closed_by, o.close_note, o.delivery,
		       o.channel_chat, o.channel_msg, o.channel_state, o.channel_at, o.stage, o.stage_at, o.wipe_at, o.wipe_boot, o.disks, o.disk_id, o.disk_seen, o.standards, coalesce(o.replaces_id, ''), o.replaces, o.steps
		FROM provision_orders o JOIN provision_images i ON i.id = o.image_id LEFT JOIN provision_image_revisions r ON r.image_id = o.image_id AND r.number = o.image_revision
		WHERE ($1::bigint = 0 OR o.id = $1) AND ($2 = '' OR o.machine_id = $2 OR o.new_machine_id = $2) AND ($3 = '' OR o.tombo = $3) AND ($4 = '' OR o.serial = $4)
		  AND ($5 = '' OR lower(o.hostname) = lower($5)) AND (NOT $6 OR o.closed_at IS NULL) AND ($8::timestamptz IS NULL OR o.updated_at >= $8) AND ($9 = '' OR o.replaces_id = $9)
		ORDER BY (o.closed_at IS NULL) DESC, o.id DESC LIMIT $7`, f.ID, f.MachineID, f.Tombo, f.Serial, f.Hostname, f.Open, limitOr(f.Limit, 500), since, f.Replaces)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o provision.Order, err error) {
		var doc, steps, disks, diskSeen []byte
		err = r.Scan(&o.ID, &o.State, &o.Tombo, &o.Serial, &o.MachineID, &o.ImageID, &o.ImageName, &o.ImageOS, &o.ImageKind, &o.ImageRevision, &o.ImageLatest, &o.Hostname, &o.Building, &o.Room, &o.Unit, &o.Person, &o.Ticket, &o.Reason,
			&o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.AuthorizedAt, &o.AuthorizedBy, &o.ExpiresAt, &o.Previous, &o.NewMachineID, &o.InstalledAt, &o.ClosedAt, &o.ClosedBy, &o.CloseNote, &doc,
			&o.Channel.Chat, &o.Channel.Msg, &o.Channel.State, &o.Channel.At, &o.Stage, &o.StageAt, &o.WipeAt, &o.WipeBoot, &disks, &o.DiskID, &diskSeen, &o.Standards, &o.ReplacesID, &o.Replaces, &steps)
		if err == nil && doc != nil {
			err = json.Unmarshal(doc, &o.Delivery)
		}
		if err == nil {
			err = json.Unmarshal(steps, &o.Steps)
		}
		if err == nil {
			err = readDisks(&o, disks, diskSeen)
		}
		o.CreatedAt, o.UpdatedAt, o.ClosedAt = o.CreatedAt.UTC(), o.UpdatedAt.UTC(), utc(o.ClosedAt)
		o.AuthorizedAt, o.ExpiresAt, o.InstalledAt, o.Channel.At = utc(o.AuthorizedAt), utc(o.ExpiresAt), utc(o.InstalledAt), utc(o.Channel.At)
		o.StageAt, o.WipeAt = utc(o.StageAt), utc(o.WipeAt)
		return o, err
	})
}

// CreateProvisionToken cria o token de registro que vai no pen drive da ficha. Os que ela já tinha deixam de valer: só o pen drive mais novo registra. id 0: a
// ficha foi encerrada neste meio-tempo, e não ganha token.
func (p *Postgres) CreateProvisionToken(ctx context.Context, order int64, hash []byte, note string, expires time.Time, uses int) (int64, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM provision_orders WHERE id = $1 AND closed_at IS NULL FOR UPDATE`, order).Scan(&id); err != nil {
		return 0, ignoreNoRows(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE enrollment_tokens SET revoked_at = now() WHERE provision_order_id = $1 AND revoked_at IS NULL`, order); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO enrollment_tokens (token_hash, note, expires_at, max_uses, provision_order_id) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		hash, texto.Clean(note), expires, uses, order).Scan(&id); err != nil {
		return 0, err
	}
	o, err := lockProvision(ctx, tx, order)
	if err != nil {
		return 0, err
	}
	o.NewStick()
	if _, err := saveProvisionStage(ctx, tx, o); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// RevokeProvisionTokens: a ficha foi cancelada, ou a autorização, desfeita; o pen drive dela não registra mais ninguém.
func (p *Postgres) RevokeProvisionTokens(ctx context.Context, order int64) error {
	_, err := p.pool.Exec(ctx, `UPDATE enrollment_tokens SET revoked_at = now() WHERE provision_order_id = $1 AND revoked_at IS NULL`, order)
	return err
}

// ProvisionOrderByToken: a ficha do pen drive com que o computador se registrou (0: nenhuma).
func (p *Postgres) ProvisionOrderByToken(ctx context.Context, machineID string) (int64, error) {
	var id *int64
	err := p.pool.QueryRow(ctx, `SELECT t.provision_order_id FROM machines m JOIN enrollment_tokens t ON t.id = m.enrollment_token_id WHERE m.id = $1`, machineID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) || id == nil {
		return 0, ignoreNoRows(err)
	}
	return *id, err
}

// StageProvisionOrder guarda o sinal que o pen drive deu, com o token dele (o hash), e devolve o que se responde. known falso: o token não é de ficha nenhuma.
func (p *Postgres) StageProvisionOrder(ctx context.Context, hash []byte, s provision.Signal, at time.Time) (id int64, answer string, known bool, err error) {
	at = at.UTC().Truncate(time.Microsecond)
	texto.CleanAll(&s)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, "", false, err
	}
	defer tx.Rollback(ctx)
	var order int64
	var alive bool
	if err := tx.QueryRow(ctx, `SELECT provision_order_id, revoked_at IS NULL AND expires_at > $2 FROM enrollment_tokens WHERE token_hash = $1 AND provision_order_id IS NOT NULL`, hash, at).
		Scan(&order, &alive); err != nil {
		return 0, "", false, ignoreNoRows(err)
	}
	o, err := lockProvision(ctx, tx, order)
	if err != nil {
		return 0, "", false, ignoreNoRows(err)
	}
	answer, stage := o.Take(s, alive, at)
	if _, err := saveProvisionStage(ctx, tx, o); err != nil {
		return 0, "", false, err
	}
	if stage != "" {
		if err := provisionEvent(ctx, tx, o.ID, at, provision.EventStage+stage, s.Detail, ""); err != nil {
			return 0, "", false, err
		}
	}
	return o.ID, answer, true, tx.Commit(ctx)
}

// ReleaseProvisionWipe deixa o pen drive da ficha apagar sem perguntar mais uma vez. ok falso: não havia o que liberar, ou a autorização venceu.
func (p *Postgres) ReleaseProvisionWipe(ctx context.Context, id int64, by string, at time.Time) (bool, error) {
	at = at.UTC().Truncate(time.Microsecond)
	return p.moveProvision(ctx, id, at, provision.EventReleased, "", by, func(tx pgx.Tx) (tag pgconn.CommandTag, err error) {
		o, err := lockProvision(ctx, tx, id)
		if err != nil || !o.Release(at) {
			return tag, ignoreNoRows(err)
		}
		return saveProvisionStage(ctx, tx, o)
	})
}

// lockProvision lê da ficha o que o pen drive muda, e a prende até o fim da transação.
func lockProvision(ctx context.Context, tx pgx.Tx, id int64) (o provision.Order, err error) {
	var disks, seen []byte
	if err = tx.QueryRow(ctx, `
		SELECT o.id, o.state, o.expires_at, o.closed_at, o.stage, o.stage_at, o.updated_at, o.wipe_at, o.wipe_boot, o.disks, o.disk_id, o.disk_seen
		FROM provision_orders o WHERE o.id = $1 FOR UPDATE`, id).
		Scan(&o.ID, &o.State, &o.ExpiresAt, &o.ClosedAt, &o.Stage, &o.StageAt, &o.UpdatedAt, &o.WipeAt, &o.WipeBoot, &disks, &o.DiskID, &seen); err != nil {
		return o, err
	}
	return o, readDisks(&o, disks, seen)
}

func readDisks(o *provision.Order, disks, seen []byte) error {
	if err := json.Unmarshal(disks, &o.Disks); err != nil {
		return err
	}
	if seen == nil {
		return nil
	}
	return json.Unmarshal(seen, &o.DiskSeen)
}

func saveProvisionStage(ctx context.Context, tx pgx.Tx, o provision.Order) (pgconn.CommandTag, error) {
	var seen []byte
	if o.DiskSeen != nil {
		var err error
		if seen, err = json.Marshal(o.DiskSeen); err != nil {
			return pgconn.CommandTag{}, err
		}
	}
	return tx.Exec(ctx, `
		UPDATE provision_orders SET state = $2, stage = $3, stage_at = $4, updated_at = $5, wipe_at = $6, wipe_boot = $7, disk_id = $8, disk_seen = $9 WHERE id = $1`,
		o.ID, o.State, o.Stage, o.StageAt, o.UpdatedAt, o.WipeAt, o.WipeBoot, o.DiskID, seen)
}

// ProvisionPlaybook: o roteiro da casa (vazio: ninguém o escreveu).
func (p *Postgres) ProvisionPlaybook(ctx context.Context) (b provision.Playbook, err error) {
	err = p.pool.QueryRow(ctx, `SELECT before, after, terms, updated_at, updated_by FROM provision_playbook`).Scan(&b.Before, &b.After, &b.Terms, &b.UpdatedAt, &b.UpdatedBy)
	b.UpdatedAt = b.UpdatedAt.UTC()
	return b, ignoreNoRows(err)
}

// SaveProvisionPlaybook grava o roteiro. As fichas já entregues guardam o delas.
func (p *Postgres) SaveProvisionPlaybook(ctx context.Context, b provision.Playbook) error {
	texto.CleanAll(&b)
	_, err := p.pool.Exec(ctx, `
		INSERT INTO provision_playbook (id, before, after, terms, updated_at, updated_by) VALUES (1, $1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET before = $1, after = $2, terms = $3, updated_at = $4, updated_by = $5`, list(b.Before), list(b.After), b.Terms, b.UpdatedAt, b.UpdatedBy)
	return err
}

func list(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// tickSteps: os passos da ficha depois de marcar on e desmarcar off, e o que mudou, por extenso (vazio: nada).
func tickSteps(have []provision.Tick, on, off []string, by string, at time.Time) (now []provision.Tick, changes string) {
	now = []provision.Tick{}
	var done, undone []string
	for _, t := range have {
		if slices.Contains(off, t.Step) {
			undone = append(undone, t.Step)
			continue
		}
		now = append(now, t)
	}
	for _, s := range on {
		if !slices.ContainsFunc(now, func(t provision.Tick) bool { return t.Step == s }) {
			now, done = append(now, provision.Tick{Step: s, By: by, At: at}), append(done, s)
		}
	}
	if len(done) > 0 {
		changes = "feito: " + strings.Join(done, "; ")
	}
	if len(undone) > 0 {
		if changes != "" {
			changes += ". "
		}
		changes += "desmarcado: " + strings.Join(undone, "; ")
	}
	return now, changes
}

// TickProvisionSteps marca e desmarca passos do roteiro na ficha aberta. Quem marcou primeiro continua sendo quem fez. changes vazio: nada mudou, ou ela está
// encerrada. Não conta como mudança da ficha: quem a está lendo para autorizar continua lendo a mesma.
func (p *Postgres) TickProvisionSteps(ctx context.Context, id int64, on, off []string, by string, at time.Time) (changes string, err error) {
	by, at = texto.Clean(by), at.UTC().Truncate(time.Microsecond)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var doc []byte
	if err := tx.QueryRow(ctx, `SELECT steps FROM provision_orders WHERE id = $1 AND closed_at IS NULL FOR UPDATE`, id).Scan(&doc); err != nil {
		return "", ignoreNoRows(err)
	}
	var have []provision.Tick
	if err := json.Unmarshal(doc, &have); err != nil {
		return "", err
	}
	now, changes := tickSteps(have, on, off, by, at)
	if changes == "" {
		return "", nil
	}
	if doc, err = json.Marshal(now); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE provision_orders SET steps = $2 WHERE id = $1`, id, doc); err != nil {
		return "", err
	}
	if err := provisionEvent(ctx, tx, id, at, provision.EventSteps, changes, by); err != nil {
		return "", err
	}
	return changes, tx.Commit(ctx)
}

func ignoreNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// SetProvisionPost guarda a mensagem da ficha no canal. Não conta como mudança da ficha.
func (p *Postgres) SetProvisionPost(ctx context.Context, id int64, c provision.ChannelPost) error {
	_, err := p.pool.Exec(ctx, `UPDATE provision_orders SET channel_chat = $2, channel_msg = $3, channel_state = $4, channel_at = $5 WHERE id = $1`, id, c.Chat, c.Msg, c.State, c.At)
	return err
}

// ProvisionEvents: a história da ficha, do começo para o fim.
func (p *Postgres) ProvisionEvents(ctx context.Context, order int64) ([]provision.Event, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, order_id, at, kind, detail, by FROM provision_events WHERE order_id = $1 ORDER BY id LIMIT 1000`, order)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e provision.Event, err error) {
		err = r.Scan(&e.ID, &e.OrderID, &e.At, &e.Kind, &e.Detail, &e.By)
		e.At = e.At.UTC()
		return e, err
	})
}

// ProvisionAttempts: o que a história diz da instalação de cada ficha. A que não está na resposta não deu sinal nenhum.
func (p *Postgres) ProvisionAttempts(ctx context.Context) (map[int64]provision.Attempt, error) {
	rows, err := p.pool.Query(ctx, `SELECT order_id, count(*) FILTER (WHERE kind = 'etapa:falhou') FROM provision_events
		WHERE kind IN ('etapa:comecou', 'etapa:copiado', 'etapa:falhou', 'instalada') GROUP BY order_id`)
	if err != nil {
		return nil, err
	}
	out := map[int64]provision.Attempt{}
	var id int64
	var stops int
	_, err = pgx.ForEachRow(rows, []any{&id, &stops}, func() error {
		out[id] = provision.Attempt{Began: true, Stops: stops}
		return nil
	})
	return out, err
}

// mergeProvision: na mescla, as fichas seguem com o equipamento.
func mergeProvision(ctx context.Context, tx pgx.Tx, source, target string) error {
	_, err := tx.Exec(ctx, `
		UPDATE provision_orders SET machine_id = CASE WHEN machine_id = $1 THEN $2 ELSE machine_id END, new_machine_id = CASE WHEN new_machine_id = $1 THEN $2 ELSE new_machine_id END,
		       replaces_id = CASE WHEN replaces_id = $1 THEN $2 ELSE replaces_id END
		WHERE machine_id = $1 OR new_machine_id = $1 OR replaces_id = $1`, source, target)
	return err
}

// --- Memória --------------------------------------------------------------------------------

type memProvision struct {
	images    []provision.Image      // ID = posição + 1
	revisions [][]provision.Revision // de cada imagem, da mais antiga para a mais nova
	orders    []provision.Order      // idem
	events    []provision.Event
	book      provision.Playbook
	sequences []provision.Sequence // ID = posição + 1
	shares    []provision.Share    // idem
	bios      map[int64]ProvisionBIOS
}

func (m *Memory) ProvisionPlaybook(_ context.Context) (provision.Playbook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b := m.provision.book
	b.Before, b.After = slices.Clone(b.Before), slices.Clone(b.After)
	return b, nil
}

func (m *Memory) SaveProvisionPlaybook(_ context.Context, b provision.Playbook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&b)
	b.Before, b.After, b.UpdatedAt = slices.Clone(list(b.Before)), slices.Clone(list(b.After)), b.UpdatedAt.UTC().Truncate(time.Microsecond)
	m.provision.book = b
	return nil
}

func (m *Memory) TickProvisionSteps(_ context.Context, id int64, on, off []string, by string, at time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	if o == nil || o.ClosedAt != nil {
		return "", nil
	}
	at = at.UTC().Truncate(time.Microsecond)
	now, changes := tickSteps(o.Steps, on, off, texto.Clean(by), at)
	if changes != "" {
		o.Steps = now
		m.provisionEvent(id, at, provision.EventSteps, changes, by)
	}
	return changes, nil
}

func (m *Memory) SaveProvisionImage(_ context.Context, i provision.Image) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&i)
	if i.ID < 0 || i.ID > int64(len(m.provision.images)) {
		return 0, false, nil
	}
	for _, x := range m.provision.images {
		if x.ID != i.ID && strings.EqualFold(x.Name, i.Name) {
			return 0, false, ErrProvisionName
		}
	}
	i.UpdatedAt, i.Uses, i.Revision = i.UpdatedAt.UTC().Truncate(time.Microsecond), 0, 1
	if i.ID == 0 {
		i.ID, i.CreatedAt, i.CreatedBy = int64(len(m.provision.images)+1), i.UpdatedAt, i.UpdatedBy
		m.provision.images = append(m.provision.images, i)
		m.provision.revisions = append(m.provision.revisions, []provision.Revision{{Number: 1, At: i.UpdatedAt, By: i.UpdatedBy, Content: i.Content()}})
		return i.ID, true, nil
	}
	old := &m.provision.images[i.ID-1]
	i.CreatedAt, i.CreatedBy, i.Revision = old.CreatedAt, old.CreatedBy, old.Revision
	changed := old.Content() != i.Content()
	if changed {
		i.Revision++
		m.provision.revisions[i.ID-1] = append(m.provision.revisions[i.ID-1], provision.Revision{Number: i.Revision, At: i.UpdatedAt, By: i.UpdatedBy, Content: i.Content()})
	}
	*old = i
	for n := range m.provision.orders {
		if o := &m.provision.orders[n]; changed && o.ImageID == i.ID && o.Editable(i.UpdatedAt) {
			o.UpdatedAt = o.UpdatedAt.Add(time.Microsecond)
			if i.UpdatedAt.After(o.UpdatedAt) {
				o.UpdatedAt = i.UpdatedAt
			}
			m.provisionEvent(o.ID, i.UpdatedAt, provision.EventImage, revisionText(i), i.UpdatedBy)
		}
	}
	return i.ID, true, nil
}

func (m *Memory) ProvisionRevisions(_ context.Context, image int64) ([]provision.Revision, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if image < 1 || image > int64(len(m.provision.revisions)) {
		return nil, nil
	}
	out := slices.Clone(m.provision.revisions[image-1])
	slices.Reverse(out)
	return out, nil
}

func (m *Memory) ProvisionImages(_ context.Context) ([]provision.Image, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.provision.images)
	for i := range out {
		for _, o := range m.provision.orders {
			if o.ImageID == out[i].ID && o.State != provision.Canceled {
				out[i].Uses++
			}
			switch {
			case o.ImageID != out[i].ID:
			case o.State == provision.Delivered && max(o.ImageRevision, 1) == out[i].Revision:
				out[i].Proven++
			case (o.State == provision.Authorized || o.State == provision.Installing || o.State == provision.Installed) && o.ImageRevision == out[i].Revision:
				out[i].Trying++
			}
		}
	}
	slices.SortStableFunc(out, func(a, b provision.Image) int {
		if a.Active != b.Active {
			if a.Active {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// provisionBusy: outra ficha aberta com o mesmo computador ou o mesmo nome, com a trava já pega.
func (m *Memory) provisionBusy(o provision.Order) bool {
	return slices.ContainsFunc(m.provision.orders, func(x provision.Order) bool {
		return x.ID != o.ID && x.ClosedAt == nil && (o.Tombo != "" && x.Tombo == o.Tombo || o.Serial != "" && x.Serial == o.Serial || strings.EqualFold(x.Hostname, o.Hostname))
	})
}

// provisionReplaced: outra ficha aberta já troca o mesmo computador, com a trava já pega.
func (m *Memory) provisionReplaced(o provision.Order) bool {
	return o.ReplacesID != "" && slices.ContainsFunc(m.provision.orders, func(x provision.Order) bool { return x.ID != o.ID && x.ClosedAt == nil && x.ReplacesID == o.ReplacesID })
}

func (m *Memory) provisionEvent(order int64, at time.Time, kind, detail, by string) {
	m.provision.events = append(m.provision.events, provision.Event{ID: int64(len(m.provision.events) + 1), OrderID: order, At: at.UTC(), Kind: kind, Detail: texto.Clean(detail), By: texto.Clean(by)})
}

func (m *Memory) CreateProvisionOrder(_ context.Context, o provision.Order, detail string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&o)
	o.ID = 0
	if o.ImageID < 1 || o.ImageID > int64(len(m.provision.images)) {
		return 0, errors.New("imagem inexistente")
	}
	if m.provisionReplaced(o) {
		return 0, ErrProvisionReplaced
	}
	if m.provisionBusy(o) {
		return 0, ErrProvisionBusy
	}
	o.ID, o.State, o.CreatedAt = int64(len(m.provision.orders)+1), provision.Prepared, o.CreatedAt.UTC().Truncate(time.Microsecond) // como o PostgreSQL
	o.UpdatedAt, o.ClosedAt = o.CreatedAt, nil
	m.provision.orders = append(m.provision.orders, o)
	m.provisionEvent(o.ID, o.CreatedAt, provision.EventCreated, detail, o.CreatedBy)
	return o.ID, nil
}

// provisionOrder: a ficha pelo número (nil: não existe), com a trava já pega.
func (m *Memory) provisionOrder(id int64) *provision.Order {
	if id < 1 || id > int64(len(m.provision.orders)) {
		return nil
	}
	return &m.provision.orders[id-1]
}

func (m *Memory) UpdateProvisionOrder(_ context.Context, o provision.Order, detail, by string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&o)
	old := m.provisionOrder(o.ID)
	if old == nil || !old.Editable(o.UpdatedAt) {
		return false, nil
	}
	if m.provisionReplaced(o) {
		return false, ErrProvisionReplaced
	}
	if m.provisionBusy(o) {
		return false, ErrProvisionBusy
	}
	old.Tombo, old.Serial, old.MachineID, old.ImageID, old.ImageName, old.Hostname = o.Tombo, o.Serial, o.MachineID, o.ImageID, o.ImageName, o.Hostname
	old.Building, old.Room, old.Unit, old.Person, old.Ticket, old.Reason, old.UpdatedAt = o.Building, o.Room, o.Unit, o.Person, o.Ticket, o.Reason, o.UpdatedAt.UTC().Truncate(time.Microsecond)
	old.Standards, old.ReplacesID, old.Replaces = slices.Clone(o.Standards), o.ReplacesID, o.Replaces
	old.Previous, old.Stage, old.StageAt, old.ImageRevision = o.Previous, "", nil, 0
	old.WipeAt, old.WipeBoot, old.Disks, old.DiskID, old.DiskSeen = nil, "", nil, "", nil
	old.State, old.AuthorizedAt, old.AuthorizedBy, old.ExpiresAt = provision.Prepared, nil, "", nil
	m.provisionEvent(o.ID, o.UpdatedAt, provision.EventChanged, detail, by)
	return true, nil
}

func (m *Memory) AuthorizeProvisionOrder(_ context.Context, id int64, seen time.Time, by, detail string, disks []provision.Disk, at, expires time.Time) (bool, error) {
	texto.CleanAll(&disks)
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	if o == nil || !o.UpdatedAt.Equal(seen) || !o.Editable(at) {
		return false, nil
	}
	at, expires = at.UTC().Truncate(time.Microsecond), expires.UTC().Truncate(time.Microsecond)
	if o.State == provision.Authorized {
		m.revokeProvisionTokens(id)
	}
	o.State, o.AuthorizedAt, o.AuthorizedBy, o.ExpiresAt, o.UpdatedAt = provision.Authorized, &at, texto.Clean(by), &expires, at
	o.ImageRevision = m.provision.images[o.ImageID-1].Revision
	o.Disks, o.DiskID, o.DiskSeen, o.Stage, o.StageAt = slices.Clone(disks), "", nil, "", nil
	m.provisionEvent(id, at, provision.EventAuthorized, detail, by)
	return true, nil
}

func (m *Memory) ArriveProvisionOrder(_ context.Context, id int64, machineID, by, detail string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	if o == nil || o.State != provision.Prepared && o.State != provision.Authorized && o.State != provision.Installing && (o.State != provision.Installed || o.NewMachineID == machineID) {
		return false, nil
	}
	at = at.UTC().Truncate(time.Microsecond)
	o.State, o.NewMachineID, o.InstalledAt, o.UpdatedAt = provision.Installed, machineID, &at, at
	m.provisionEvent(id, at, provision.EventArrived, detail, by)
	return true, nil
}

func (m *Memory) DeliverProvisionOrder(_ context.Context, n provision.Order, d provision.Delivery) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&n)
	texto.CleanAll(&d)
	o := m.provisionOrder(n.ID)
	if o == nil || o.State != provision.Installed {
		return false, nil
	}
	at := d.At.UTC().Truncate(time.Microsecond)
	d.At = at
	o.State, o.ClosedAt, o.ClosedBy, o.CloseNote, o.UpdatedAt, o.Delivery = provision.Delivered, &at, d.By, d.Note, at, &d
	o.Building, o.Room, o.Unit, o.Person = n.Building, n.Room, n.Unit, n.Person
	m.provisionEvent(o.ID, at, provision.EventDelivered, deliveryDetail(d), d.By)
	return true, nil
}

func (m *Memory) RevokeProvisionOrder(_ context.Context, id int64, by, note string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	if o == nil || o.State != provision.Authorized && o.State != provision.Installing {
		return false, nil
	}
	o.Stage, o.StageAt, o.ImageRevision, o.WipeAt, o.WipeBoot = "", nil, 0, nil, ""
	o.Disks, o.DiskID, o.DiskSeen = nil, "", nil
	o.State, o.AuthorizedAt, o.AuthorizedBy, o.ExpiresAt, o.UpdatedAt = provision.Prepared, nil, "", nil, at.UTC().Truncate(time.Microsecond)
	m.provisionEvent(id, at, provision.EventRevoked, note, by)
	return true, nil
}

func (m *Memory) CancelProvisionOrder(_ context.Context, id int64, by, note string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	if o == nil || o.ClosedAt != nil {
		return false, nil
	}
	at = at.UTC()
	o.State, o.ClosedAt, o.ClosedBy, o.CloseNote, o.UpdatedAt = provision.Canceled, &at, texto.Clean(by), texto.Clean(note), at
	m.provisionEvent(id, at, provision.EventCanceled, note, by)
	return true, nil
}

func (m *Memory) ProvisionOrders(_ context.Context, f ProvisionFilter) ([]provision.Order, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []provision.Order{}
	for _, open := range []bool{true, false} {
		for _, o := range slices.Backward(m.provision.orders) {
			if (o.ClosedAt == nil) != open || f.Open && !open || f.ID != 0 && o.ID != f.ID || f.MachineID != "" && o.MachineID != f.MachineID && o.NewMachineID != f.MachineID || f.Replaces != "" && o.ReplacesID != f.Replaces ||
				f.Tombo != "" && o.Tombo != f.Tombo || f.Serial != "" && o.Serial != f.Serial || f.Hostname != "" && !strings.EqualFold(o.Hostname, f.Hostname) || !f.Since.IsZero() && o.UpdatedAt.Before(f.Since) {
				continue
			}
			c := m.provision.images[o.ImageID-1].Content()
			o.ImageLatest = m.provision.images[o.ImageID-1].Revision
			if o.ImageRevision > 0 {
				c = m.provision.revisions[o.ImageID-1][o.ImageRevision-1].Content
			}
			o.ImageOS, o.ImageKind = c.OS, c.Kind
			out = append(out, o)
		}
	}
	return out[:min(len(out), limitOr(f.Limit, 500))], nil
}

func (m *Memory) CreateProvisionToken(ctx context.Context, order int64, hash []byte, note string, expires time.Time, uses int) (int64, error) {
	m.mu.RLock()
	o := m.provisionOrder(order)
	closed := o == nil || o.ClosedAt != nil
	m.mu.RUnlock()
	if closed {
		return 0, nil
	}
	if err := m.RevokeProvisionTokens(ctx, order); err != nil {
		return 0, err
	}
	id, err := m.CreateEnrollmentToken(ctx, hash, texto.Clean(note), expires, uses)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		if t.ID == id {
			t.Order = order
			if o := m.provisionOrder(order); o != nil {
				o.NewStick()
			}
		}
	}
	return id, nil
}

func (m *Memory) RevokeProvisionTokens(_ context.Context, order int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revokeProvisionTokens(order)
	return nil
}

// revokeProvisionTokens é chamada com m.mu travado.
func (m *Memory) revokeProvisionTokens(order int64) {
	now := m.now()
	for _, t := range m.tokens {
		if t.Order == order && t.RevokedAt == nil {
			t.RevokedAt = &now
		}
	}
}

func (m *Memory) ProvisionOrderByToken(_ context.Context, machineID string) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mm := m.machines[machineID]
	if mm == nil {
		return 0, nil
	}
	for _, t := range m.tokens {
		if t.ID == mm.tokenID {
			return t.Order, nil
		}
	}
	return 0, nil
}

func (m *Memory) StageProvisionOrder(_ context.Context, hash []byte, s provision.Signal, at time.Time) (id int64, answer string, known bool, err error) {
	at = at.UTC().Truncate(time.Microsecond)
	texto.CleanAll(&s)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		if t.Order == 0 || !bytes.Equal(t.hash, hash) {
			continue
		}
		o := m.provisionOrder(t.Order)
		answer, stage := o.Take(s, t.RevokedAt == nil && at.Before(t.ExpiresAt), at)
		if stage != "" {
			m.provisionEvent(o.ID, at, provision.EventStage+stage, s.Detail, "")
		}
		return o.ID, answer, true, nil
	}
	return 0, "", false, nil
}

func (m *Memory) ReleaseProvisionWipe(_ context.Context, id int64, by string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.provisionOrder(id)
	at = at.UTC().Truncate(time.Microsecond)
	if o == nil || !o.Release(at) {
		return false, nil
	}
	m.provisionEvent(id, at, provision.EventReleased, "", by)
	return true, nil
}

func (m *Memory) SetProvisionPost(_ context.Context, id int64, c provision.ChannelPost) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o := m.provisionOrder(id); o != nil {
		o.Channel = c
	}
	return nil
}

func (m *Memory) ProvisionEvents(_ context.Context, order int64) ([]provision.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []provision.Event{}
	for _, e := range m.provision.events {
		if e.OrderID == order {
			out = append(out, e)
		}
	}
	return out[:min(len(out), 1000)], nil
}

func (m *Memory) ProvisionAttempts(_ context.Context) (map[int64]provision.Attempt, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[int64]provision.Attempt{}
	for _, e := range m.provision.events {
		if provision.Touched([]provision.Event{e}) {
			a := out[e.OrderID]
			if a.Began = true; e.Kind == provision.EventStage+provision.StageFailed {
				a.Stops++
			}
			out[e.OrderID] = a
		}
	}
	return out, nil
}

func (m *Memory) mergeProvision(source, target string) {
	for i := range m.provision.orders {
		if m.provision.orders[i].MachineID == source {
			m.provision.orders[i].MachineID = target
		}
		if m.provision.orders[i].NewMachineID == source {
			m.provision.orders[i].NewMachineID = target
		}
		if m.provision.orders[i].ReplacesID == source {
			m.provision.orders[i].ReplacesID = target
		}
	}
}
