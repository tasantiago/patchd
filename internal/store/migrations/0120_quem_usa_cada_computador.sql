-- 0120: em quantos dias cada conta do domínio usou cada computador (docs/computador-novo.md): para a
-- Central mostrar, no computador novo, o que a pessoa tinha no anterior. Um resumo por conta e
-- máquina, sem horários. Sai depois de 180 dias sem uso.

CREATE TABLE machine_people (
    machine_id text    NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    account    text    NOT NULL,
    days       integer NOT NULL,
    first_day  date    NOT NULL,
    last_day   date    NOT NULL,
    PRIMARY KEY (machine_id, account)
);

CREATE INDEX machine_people_conta ON machine_people (account);
CREATE INDEX machine_people_ultimo ON machine_people (last_day);
