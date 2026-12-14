-- 0100: a etiqueta manual de um endereço da rede (docs/vizinhos.md, "O que é cada vizinho").
-- O palpite automático (internal/devclass) erra às vezes; o admin diz o que o equipamento é
-- ("AP 3Com do 2º andar") e o painel passa a mostrar isso. A chave é o MAC ("mac:aa:bb:...")
-- quando há (o IP muda pelo DHCP) ou o IP ("ip:192.0.2.10"), quando só o servidor viu.

CREATE TABLE device_labels (
    key        text        PRIMARY KEY CHECK (key ~ '^(mac:[0-9a-f]{2}(:[0-9a-f]{2}){5}|ip:[0-9.]{7,15})$'),
    kind       text        NOT NULL CHECK (char_length(kind) <= 20),
    note       text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 80),
    set_by     text        NOT NULL,
    set_at     timestamptz NOT NULL
);
