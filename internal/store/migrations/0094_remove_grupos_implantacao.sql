-- 0094: fim dos grupos de implantação (rings). A implantação é por prédio e andar (0085): as
-- janelas são as dos prédios, as campanhas têm escopo de prédios e andares, e o piloto do
-- Shield passa a ser por prédio. Esta migração apaga os vínculos, as janelas e os nomes dos
-- grupos, e a coluna do grupo de cada máquina.

-- As campanhas legadas (por grupo) ainda abertas são canceladas: o motor não sabe mais
-- liberá-las. O histórico fica (as encerradas continuam na lista, sem os grupos).
UPDATE campaigns
   SET state = 'cancelada', updated_at = now(),
       detail = 'cancelada na remoção dos grupos de implantação; crie a campanha por prédios e andares'
 WHERE scope IS NULL AND provider IS DISTINCT FROM 'apple_business'
   AND state NOT IN ('concluida', 'cancelada');

-- Os jobs dessas campanhas que ainda não saíram também param (o mesmo que cancelar no painel).
UPDATE jobs j
   SET state = 'cancelado', finished_at = now(), detail = 'cancelado na remoção dos grupos de implantação'
  FROM campaigns c
 WHERE j.campaign_id = c.id AND j.state = 'pendente'
   AND c.scope IS NULL AND c.provider IS DISTINCT FROM 'apple_business';

ALTER TABLE campaigns DROP CONSTRAINT IF EXISTS campaigns_scope_or_rings;
ALTER TABLE campaigns DROP COLUMN rings;

-- O piloto do Shield: os grupos marcados viram os prédios ligados a eles (building_rings). Se
-- havia piloto e nenhum prédio corresponde, o Shield é desligado (nunca abre para o parque
-- inteiro sem o administrador decidir); a nova versão da política fica registrada.
-- A política sem piloto grava "pilot_rings": null (ou nem tem a chave): nada muda nela. Só a
-- lista é lida, e dela só os números de grupo; o CASE garante a ordem (o Postgres não promete
-- avaliar o filtro antes do cast). Corrigida depois de publicada: a primeira versão falhava
-- com o null ("cannot extract elements from a scalar"); onde ela passou, o resultado é o mesmo
-- (migrate.go aceita o checksum dela).
INSERT INTO shield_policies (body, note, created_by)
SELECT jsonb_set(
           CASE WHEN p.ids = '[]'::jsonb THEN jsonb_set(p.body, '{enabled}', 'false'::jsonb) ELSE p.body END
               - 'pilot_rings',
           '{pilot_buildings}', p.ids),
       CASE WHEN p.ids = '[]'::jsonb
            THEN 'piloto por grupo de implantação sem prédio correspondente: Shield desligado; escolha os prédios piloto'
            ELSE 'piloto convertido de grupos de implantação para os prédios ligados a eles' END,
       'migracao-0094'
  FROM (SELECT sp.body,
               coalesce((SELECT jsonb_agg(DISTINCT b.id ORDER BY b.id)
                           FROM building_rings br JOIN buildings b ON b.name = br.building
                          WHERE br.ring IN (SELECT CASE WHEN r.v ~ '^[0-9]{1,9}$' THEN r.v::int END
                                              FROM jsonb_array_elements_text(sp.rings) AS r(v))),
                        '[]'::jsonb) AS ids,
               jsonb_array_length(sp.rings) AS n
          FROM (SELECT body, version,
                       CASE WHEN jsonb_typeof(body -> 'pilot_rings') = 'array' THEN body -> 'pilot_rings' ELSE '[]'::jsonb END AS rings
                  FROM shield_policies) sp
         ORDER BY sp.version DESC LIMIT 1) p
 WHERE p.n > 0;

-- Missões do Shield restritas a um grupo: as que ainda valem são canceladas (o público não se
-- amplia sozinho para o parque inteiro); as demais só perdem o grupo.
UPDATE shield_missions SET state = 'cancelada', updated_at = now()
 WHERE ring IS NOT NULL AND state = 'publicada' AND completed_at IS NULL AND ends_at > now();
ALTER TABLE shield_missions DROP COLUMN ring;
ALTER TABLE shield_daily DROP COLUMN ring;

DROP TABLE maintenance_windows;
DROP TABLE building_rings;
DROP TABLE ip_rings;
DROP TABLE ring_names;
ALTER TABLE machines DROP COLUMN ring_manual;
ALTER TABLE machines DROP COLUMN ring;
