# entrega.sh: o pedido de 24/12. Aprovar em Patch, sem pedir nada na página do computador, e a atualização chegar sozinha no contato seguinte.
CATALOGO=12h; case $alvo in fedora*) CATALOGO=0 ;; esac # no Fedora, só o catálogo dele, já na frente
. "$R/sonda/vm/servidor.sh"
case $alvo in fedora*) time $D/patchd-server catalog sync -source fedora 2>&1 | tail -8 ;; esac
envia /painel/configuracao/parametros --data-urlencode "grupo=Agentes" -d PATCHD_CHECKIN_MINUTES=5
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\"; tail -3 /tmp/i.log"
for _ in $(seq 60); do ID=$(sql "select id from machines where capabilities::text like '%diag%' limit 1"); [ -n "$ID" ] && break; sleep 4; done
sql "select 'FATO computador: ' || (state->'linux')::text from machines"
pede "buscar atualizações" buscar -d x=1
itens() { pg "$P/painel/maquinas/$ID?aba=pendencias" -o $D/pag; grep -oE 'href="/painel/patch/item[^"]*"' $D/pag | sort -u | sed 's/href="//; s/"$//; s/&amp;/\&/g' | grep -v 'kernel\|id=linux'; }
for _ in $(seq 150); do [ "$(itens | wc -l)" -ge 2 ] && break; sleep 5; done; echo "FATO pendentes: $(itens | wc -l)"
aprova() { local q=${1#*\?}; ff=$(echo "$q" | tr '&' '\n' | sed -n 's/^fix=//p'); ii=$(echo "$q" | tr '&' '\n' | sed -n 's/^id=//p'); shift; envia /painel/patch/aprovar -d "id=$ii" -d "fix=$ff" -d nota=teste -d entrega=perguntou "$@"; }
UM=$(itens | sed -n 1p); DOIS=$(itens | sed -n 2p); echo "FATO escolhidos: $UM | $DOIS"
diz() { pg "$P/painel/maquinas/$ID?aba=pendencias" | tr '\n' ' ' | grep -oE '<p class="aviso[^>]*>[0-9]+ correç[^<]*' | sed 's/<[^>]*>//' | head -1; }
da_entrega() { sql "select id, type, state, left(replace(detail, chr(10), ' / '), 300) from jobs where created_by='entrega automática' order by id"; }
contato() { local a; a=$(sql "select last_seen_at from machines limit 1"); for _ in $(seq 100); do [ "$(sql "select last_seen_at > '$a' from machines limit 1")" = t ] && return; sleep 4; done; echo "FATO sem contato"; }
echo "##### um servidor (sem área de trabalho): aprovado, e nada vai sem a janela"
aprova "$UM" -d entregar=1; echo "FATO logo depois de aprovar: $(diz)"; contato; sleep 5; echo "FATO depois do contato: $(diz)"; echo "FATO jobs da entrega: $(da_entrega | wc -l)"
echo "##### servidores também no próximo contato"
envia /painel/configuracao/parametros --data-urlencode "grupo=Atualizações" -d PATCHD_ENTREGA_SERVIDORES=contato
aprova "$DOIS"   # só aprovar
for _ in $(seq 200); do sql "select 1 from jobs where created_by='entrega automática' and state not in ('pendente','entregue')" | grep -q 1 && break; sleep 5; done
echo "FATO a entrega: $(da_entrega)"; sql "select 'FATO levou: ' || (payload::jsonb->'params')::text from jobs where created_by='entrega automática'"
sql "select 'FATO do contato ao job: ' || (delivered_at - created_at)::text || '; até terminar: ' || (finished_at - created_at)::text from jobs where created_by='entrega automática'"
N=$(sql "select payload::jsonb->'params'->'packages'->0->>'name' from jobs where created_by='entrega automática' limit 1"); v "dpkg-query -W $N 2>/dev/null || rpm -q $N"
for _ in $(seq 40); do itens | grep -qF "$UM" || break; sleep 5; done; echo "FATO ainda pendente: $(itens | grep -cF "$UM")"
sleep 65; pg "$P$UM" | tr '\n' ' ' | sed 's/<[^>]*>/ /g; s/  */ /g' | grep -oE 'Entrega desde.{0,420}' | head -1
echo "##### o que é só aprovado não vai"; contato; contato; echo "FATO jobs da entrega: $(da_entrega | wc -l)"; pg "$P$DOIS" | tr '\n' ' ' | sed 's/<[^>]*>/ /g; s/  */ /g' | grep -oE 'Entrega Só vai.{0,160}' | head -1
q=${DOIS#*\?}; envia /painel/patch/entrega -d "id=$ii" -d "fix=$ff" -d acao=ligar; for _ in $(seq 200); do [ "$(sql "select count(*) from jobs where created_by='entrega automática' and state not in ('pendente','entregue')")" = 2 ] && break; sleep 5; done; echo "FATO depois de ligar: $(da_entrega | tail -1)"
sql "select 'FATO auditoria: ' || action || ' · ' || left(detail,160) from audit_events where action like '%entrega%' order by id" 2>&1 | head -6
grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; true
