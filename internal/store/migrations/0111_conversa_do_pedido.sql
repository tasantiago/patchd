-- 0111: a conversa do pedido de ajuda (docs/pedir-ajuda.md): o robô procura as mensagens novas de
-- quem pediu e os pedidos encaminhados ao N2.

CREATE INDEX help_events_avisos ON help_events (at) WHERE kind IN ('pessoa', 'nao-resolveu', 'cancelado', 'encaminhar');
