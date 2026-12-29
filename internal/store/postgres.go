package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Postgres guarda os relatórios no PostgreSQL. Cumpre a mesma interface da Memory.
type Postgres struct {
	pool *pgxpool.Pool
}

// NewPostgres usa um pool já conectado e com as migrations aplicadas.
func NewPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Ping: o banco responde agora?
func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

// Connect abre o pool e espera o banco responder por até wait (o PostgreSQL pode estar
// subindo junto com o servidor). Erro de configuração da URL não é repetido.
func Connect(ctx context.Context, url string, wait time.Duration) (*pgxpool.Pool, error) {
	return ConnectNotify(ctx, url, wait, nil)
}

// sessionDefaults ajusta as conexões do patchd, sem passar por cima do que a URL já diz.
//
// jit=off: o PostgreSQL compila (JIT) as consultas de custo estimado alto. As do patchd que
// passam do limite são as listas do parque com uma subconsulta por máquina: a estimativa é
// alta, a execução é de dezenas de milissegundos, e a compilação custava 300 a 400 ms a cada
// chamada (medido com 4.000 máquinas: a lista das fontes falhando, de 437 ms para 23 ms).
// Nenhuma consulta daqui é analítica a ponto de o JIT se pagar. Quem quiser de volta põe
// "jit=on" na URL do banco.
//
// pool_max_conns: o padrão do pgx é o número de núcleos (no mínimo 4). Com 2 núcleos, 4
// conexões não bastam para um parque de milhares de máquinas: os pedidos esperavam conexão
// (em média 8 s, o pool cheio em 16% dos minutos, medido num parque real) enquanto o banco
// tinha folga de conexões. O padrão do patchd é 4 por núcleo, de 8 a 16; a URL manda.
func sessionDefaults(cfg *pgxpool.Config) {
	sessionDefaultsFor(cfg, runtime.NumCPU(), "")
}

// sessionDefaultsFor é o sessionDefaults com os núcleos e a URL explícitos (os testes).
func sessionDefaultsFor(cfg *pgxpool.Config, cpus int, url string) {
	if !strings.Contains(url, "pool_max_conns") {
		cfg.MaxConns = int32(min(max(4*cpus, 8), 16)) // #nosec G115 -- entre 8 e 16
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	if _, set := cfg.ConnConfig.RuntimeParams["jit"]; !set {
		cfg.ConnConfig.RuntimeParams["jit"] = "off"
	}
}

// ConnectNotify é o Connect com aviso (Aula 9.1b): waiting, se não for nil, é chamada uma
// vez, na primeira falha do ping, com o erro. Sem isso, a partida do servidor ficava muda
// por até wait com o banco fora (nome que não resolve, container parado).
func ConnectNotify(ctx context.Context, url string, wait time.Duration, waiting func(error)) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// A mensagem do pgx pode conter a URL inteira, com a senha: não repassar.
		return nil, errors.New("URL do banco inválida")
	}
	sessionDefaultsFor(cfg, runtime.NumCPU(), url)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pool do banco: %w", err)
	}

	deadline := time.Now().Add(wait)
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if waiting != nil {
			waiting(err)
			waiting = nil
		}
		if ctx.Err() != nil {
			pool.Close()
			return nil, fmt.Errorf("espera pelo banco interrompida: %w", err)
		}
		if time.Now().After(deadline) {
			pool.Close()
			return nil, fmt.Errorf("banco indisponível após %s: %w", wait, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// upsertMachine registra a máquina (ou atualiza o último contato) e trava a linha dela
// até o fim da transação: dois relatórios simultâneos da mesma máquina são serializados.
// Devolve o hash do inventário atual (nil se ainda não houver).
//
// São dois comandos de propósito. No READ COMMITTED, cada comando enxerga os dados
// confirmados no instante em que COMEÇA. Uma leitura no mesmo comando do upsert usaria a
// foto tirada antes de esperar a trava e não veria o inventário que a outra transação
// acabou de gravar. O SELECT seguinte começa depois da trava e enxerga.
func upsertMachine(ctx context.Context, tx pgx.Tx, id string) (*string, error) {
	if _, err := tx.Exec(ctx, `
		INSERT INTO machines (id) VALUES ($1)
		ON CONFLICT (id) DO UPDATE SET last_seen_at = now()`, id); err != nil {
		return nil, err
	}
	var current *string
	err := tx.QueryRow(ctx, `
		SELECT r.hash FROM machines m
		LEFT JOIN inventory_reports r ON r.id = m.current_inventory_id
		WHERE m.id = $1`, id).Scan(&current)
	return current, err
}

// SaveInventory grava o relatório se o hash for diferente do atual da máquina.
func (p *Postgres) SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error) {
	body, err := json.Marshal(rep)
	if err != nil {
		return false, err
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) // sem efeito depois do Commit

	current, err := upsertMachine(ctx, tx, id)
	if err != nil {
		return false, fmt.Errorf("máquina: %w", err)
	}
	if current != nil && *current == rep.Hash {
		// Nada mudou: fica só o último contato.
		if _, err := tx.Exec(ctx, `UPDATE machines SET inventory_confirmed_at=now() WHERE id=$1`, id); err != nil {
			return false, err
		}
		return false, tx.Commit(ctx)
	}

	// Hardware em colunas (Aula 12.2): a lista de Equipamentos não relê o relatório.
	var hw protocol.Hardware
	if rep.Hardware != nil {
		hw = *rep.Hardware
	}
	var fw protocol.Firmware // Aula 21.2: o firmware em colunas também
	if hw.Firmware != nil {
		fw = *hw.Firmware
	}
	// O firmware inteiro (com as configurações da BIOS) numa coluna só dele: as telas de
	// BIOS em lote não releem o relatório, com a lista de programas, de cada máquina.
	var fwDetail []byte // NULL: o agente não informou
	if hw.Firmware != nil {
		if fwDetail, err = json.Marshal(hw.Firmware); err != nil {
			return false, err
		}
	}
	var reportID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO inventory_reports
			(machine_id, hash, schema_version, agent_version, collected_at, hostname, os_family, os_name, os_version, report,
			 hw_manufacturer, hw_model, hw_serial, hw_chassis,
			 fw_mode, fw_secure_boot, fw_tpm, fw_interface, fw_admin_password, fw_detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
		RETURNING id`,
		id, rep.Hash, rep.SchemaVersion, rep.AgentVersion, rep.CollectedAt,
		rep.OS.Hostname, rep.OS.Family, rep.OS.Name, rep.OS.Version, body,
		hw.Manufacturer, hw.Model, hw.SerialNumber, hw.ChassisType,
		fw.Mode, fw.SecureBoot, fw.TPM, fw.Interface, fw.AdminPassword, fwDetail,
	).Scan(&reportID)
	if err != nil {
		return false, fmt.Errorf("inventário: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE machines SET current_inventory_id = $1,inventory_confirmed_at=NULL WHERE id = $2", reportID, id); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// LatestInventory devolve o inventário atual da máquina.
func (p *Postgres) LatestInventory(ctx context.Context, id string) (protocol.InventoryReport, bool, error) {
	var rep protocol.InventoryReport
	found, err := p.latest(ctx, `
		SELECT r.report FROM machines m
		JOIN inventory_reports r ON r.id = m.current_inventory_id
		WHERE m.id = $1`, id, &rep)
	return rep, found, err
}

// SaveScan grava a busca e a torna a atual da máquina.
func (p *Postgres) SaveScan(ctx context.Context, id string, rep protocol.PatchScanReport) error {
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	var reboot *bool
	if rep.Reboot != nil {
		reboot = rep.Reboot.Pending
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := upsertMachine(ctx, tx, id); err != nil {
		return fmt.Errorf("máquina: %w", err)
	}
	var scanID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO scan_reports (machine_id, schema_version, agent_version, scanned_at, reboot_pending, report)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		id, rep.SchemaVersion, rep.AgentVersion, rep.ScannedAt, reboot, body,
	).Scan(&scanID)
	if err != nil {
		return fmt.Errorf("busca: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE machines SET current_scan_id = $1 WHERE id = $2", scanID, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// LatestScan devolve a busca atual da máquina.
func (p *Postgres) LatestScan(ctx context.Context, id string) (protocol.PatchScanReport, bool, error) {
	var rep protocol.PatchScanReport
	found, err := p.latest(ctx, `
		SELECT r.report FROM machines m
		JOIN scan_reports r ON r.id = m.current_scan_id
		WHERE m.id = $1`, id, &rep)
	return rep, found, err
}

// latest lê um relatório JSONB e o decodifica em dst; sem linha = não encontrado.
func (p *Postgres) latest(ctx context.Context, query, id string, dst any) (bool, error) {
	var body []byte
	err := p.pool.QueryRow(ctx, query, id).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return false, fmt.Errorf("relatório guardado ilegível: %w", err)
	}
	return true, nil
}

// Machines resume as máquinas da frota (sem as aposentadas) em ordem de ID. COLLATE "C"
// ordena byte a byte, como o Go, sem depender do locale do banco.
func (p *Postgres) Machines(ctx context.Context) ([]protocol.MachineSummary, error) {
	list, err := collectMachines(p.pool.Query(ctx, machinesSQL+` ORDER BY m.id COLLATE "C"`, false))
	if err != nil {
		return nil, err
	}
	out := make([]protocol.MachineSummary, len(list))
	for i, m := range list {
		out[i] = m.MachineSummary
	}
	return out, nil
}

// Machine devolve uma máquina da frota; false se ela não existe ou está aposentada.
func (p *Postgres) Machine(ctx context.Context, id string) (protocol.MachineSummary, bool, error) {
	list, err := collectMachines(p.pool.Query(ctx, machinesSQL+` AND m.id = $2`, false, id))
	if err != nil || len(list) == 0 {
		return protocol.MachineSummary{}, false, err
	}
	return list[0].MachineSummary, true, nil
}

// RetiredMachines lista as máquinas aposentadas (Aula 7.5).
func (p *Postgres) RetiredMachines(ctx context.Context) ([]RetiredMachine, error) {
	return collectMachines(p.pool.Query(ctx, machinesSQL+` ORDER BY m.id COLLATE "C"`, true))
}

// machinesSQL: as da frota ($1 falso) ou as aposentadas.
const machinesSQL = `
		SELECT m.id, m.last_seen_at, m.agent_version,
		       i.hostname, i.os_name, i.os_version, i.hash, i.received_at,
		       s.received_at, s.reboot_pending, m.retired_at, coalesce(m.retired_reason, ''), coalesce(m.retired_by, ''),
		       m.last_checkin_tls
		FROM machines m
		LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id
		LEFT JOIN scan_reports s      ON s.id = m.current_scan_id
		WHERE (m.retired_at IS NOT NULL) = $1`

func collectMachines(rows pgx.Rows, err error) ([]RetiredMachine, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []RetiredMachine{}
	for rows.Next() {
		var r RetiredMachine
		s := &r.MachineSummary
		var hostname, osName, osVersion, hash *string
		var invAt, scanAt, retiredAt *time.Time
		if err := rows.Scan(&s.ID, &s.LastSeenAt, &s.AgentVersion, &hostname, &osName, &osVersion, &hash, &invAt, &scanAt,
			&s.RebootPending, &retiredAt, &r.Reason, &r.RetiredBy, &s.CheckinTLS); err != nil {
			return nil, err
		}
		s.LastSeenAt = s.LastSeenAt.UTC()
		s.Hostname, s.OSName, s.OSVersion, s.InventoryHash = deref(hostname), deref(osName), deref(osVersion), deref(hash)
		s.InventoryChangedAt, s.ScanReceivedAt = utc(invAt), utc(scanAt)
		if retiredAt != nil {
			r.RetiredAt = retiredAt.UTC()
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// CheckIn registra o contato periódico da máquina e diz se o inventário atual dela tem o
// hash informado. Não há corrida que importe: no pior caso, o agente reenvia um
// inventário que o servidor acabou de receber, e o envio volta "unchanged".
func (p *Postgres) CheckIn(ctx context.Context, id, agentVersion, inventoryHash string, viaTLS bool) (bool, error) {
	var current *string
	err := p.pool.QueryRow(ctx, `
		UPDATE machines m SET last_seen_at = now(), agent_version = $2, last_checkin_tls = $3
		WHERE m.id = $1
		RETURNING (SELECT r.hash FROM inventory_reports r WHERE r.id = m.current_inventory_id)`,
		id, agentVersion, viaTLS).Scan(&current)
	if err != nil {
		return false, err
	}
	return current != nil && *current == inventoryHash, nil
}

// Checkin é tudo o que um check-in grava: o contato, o canal, por onde veio, o que o agente
// sabe fazer, o estado (rede, discos, usuários) e o endereço de onde chegou.
type Checkin struct {
	AgentVersion  string
	InventoryHash string
	TLS           bool                   // chegou por HTTPS
	Relay         bool                   // chegou pela porta do relé (docs/rele.md)
	Capabilities  []string               // como vão para o banco (já limpas e em ordem)
	State         *protocol.MachineState // nil mantém o anterior (agente antigo, estado recusado)
	Addr          string                 // de onde veio; vazio ou ilegível mantém o anterior; com Relay, fica vazio (o servidor vê o relé)
	At            time.Time              // a hora do servidor: a resposta a um "ligar pela rede"
}

// CheckInAll grava o check-in inteiro numa ida ao banco, e diz se o inventário atual da
// máquina tem o hash informado. Eram cinco comandos, quatro deles regravando a mesma linha
// da máquina a cada check-in (quatro versões da linha, com o estado dentro, e quatro idas ao
// banco com a conexão do pool ocupada); agora a linha é regravada uma vez, e a resposta ao
// "ligar pela rede" (docs/wake-on-lan.md) vai no mesmo envio.
func (p *Postgres) CheckInAll(ctx context.Context, id string, c Checkin) (bool, error) {
	var body []byte
	if c.State != nil {
		var err error
		if body, err = json.Marshal(c.State); err != nil {
			return false, err
		}
	}
	var addr *string
	if a := cleanAddr(c.Addr); a != "" {
		addr = &a
	}
	caps := c.Capabilities
	if caps == nil {
		caps = []string{}
	}
	b := &pgx.Batch{}
	b.Queue(`
		UPDATE machines m SET last_seen_at = now(), agent_version = $2, last_checkin_tls = $3,
			last_checkin_relay = $4, capabilities = $5,
			last_checkin_addr = CASE WHEN $4 THEN NULL ELSE coalesce($6::inet, last_checkin_addr) END,
			state    = coalesce($7::jsonb, state),
			state_at = CASE WHEN $7::jsonb IS NULL THEN state_at ELSE now() END,
			inventory_confirmed_at = CASE WHEN $8<>'' AND (SELECT r.hash FROM inventory_reports r WHERE r.id=m.current_inventory_id)=$8 THEN now() ELSE NULL END
		WHERE m.id = $1
		RETURNING (SELECT r.hash FROM inventory_reports r WHERE r.id = m.current_inventory_id)`,
		id, c.AgentVersion, c.TLS, c.Relay, caps, addr, body, c.InventoryHash)
	b.Queue(`
		UPDATE wake_requests SET answered_at = $2
		WHERE machine_id = $1 AND answered_at IS NULL AND sent_at IS NOT NULL AND sent_at <= $2 AND sent_at >= $3`,
		id, c.At.UTC(), c.At.Add(-WakeAnswerWindow).UTC())
	res := p.pool.SendBatch(ctx, b)
	var current *string
	err := res.QueryRow().Scan(&current)
	if err == nil {
		_, err = res.Exec()
	}
	if cerr := res.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	return current != nil && *current == c.InventoryHash, nil
}

// CheckInAll na memória: os mesmos passos, um a um.
func (m *Memory) CheckInAll(ctx context.Context, id string, c Checkin) (bool, error) {
	known, err := m.CheckIn(ctx, id, c.AgentVersion, c.InventoryHash, c.TLS)
	if err != nil {
		return false, err
	}
	if err := m.SaveHostState(ctx, id, c.State, c.Addr); err != nil {
		return false, err
	}
	if err := m.SetCheckinRelay(ctx, id, c.Relay); err != nil {
		return false, err
	}
	if c.Relay {
		m.mu.Lock()
		if mm := m.machines[id]; mm != nil {
			mm.checkinAddr = "" // como o Postgres: o endereço do relé não é o da máquina
		}
		m.mu.Unlock()
	}
	if err := m.SetMachineCapabilities(ctx, id, c.Capabilities); err != nil {
		return false, err
	}
	return known, m.MarkWakeAnswered(ctx, id, c.At)
}

// CheckinTLS diz por qual canal chegou o último check-in da máquina (Aula 9.2): nil se
// nenhum desde a 0021 ou máquina desconhecida.
func (p *Postgres) CheckinTLS(ctx context.Context, id string) (*bool, error) {
	var v *bool
	err := p.pool.QueryRow(ctx, `SELECT last_checkin_tls FROM machines WHERE id = $1`, id).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// PruneScans apaga as buscas recebidas antes de before, exceto a atual de cada máquina.
// Devolve quantas foram apagadas.
func (p *Postgres) PruneScans(ctx context.Context, before time.Time) (int64, error) {
	tag, err := p.pool.Exec(ctx, `
		DELETE FROM scan_reports s
		WHERE s.received_at < $1
		  AND NOT EXISTS (SELECT 1 FROM machines m WHERE m.current_scan_id = s.id)`, before)
	return tag.RowsAffected(), err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
