-- 0131: o robô procura as linhas novas do histórico por data, de vários tipos (docs/pedir-ajuda.md). O
-- índice de antes só valia para quatro deles e não era mais usado.

CREATE INDEX help_events_quando ON help_events (at);
DROP INDEX help_events_avisos;
