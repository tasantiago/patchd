-- 0128: o retorno combinado de um pedido de ajuda (docs/pedir-ajuda.md): até essa hora, ele fica no fim da
-- fila; na hora, volta para o começo e avisa quem atende. Vazio: não há.

ALTER TABLE help_tickets ADD COLUMN return_at timestamptz;
