-- 0140: a entrega automática que parou sozinha, porque falhou em muitos computadores, fica parada até alguém retomar
-- (docs/entrega-automatica.md). Antes a parada era refeita a cada vez, com os resultados mais novos do parque, e se desfazia quando os das
-- outras correções tomavam o lugar. Guarda {"failed": 5, "total": 5, "reason": "..."}; vazio, não parou.

ALTER TABLE patch_approvals ADD COLUMN deliver_stop jsonb;
ALTER TABLE thirdparty_approvals ADD COLUMN deliver_stop jsonb;
