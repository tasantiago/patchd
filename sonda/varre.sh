#!/bin/bash
# Todos os pedidos que o servidor sabe fazer a um Mac, num Mac de verdade e contra um servidor de verdade. Só num executor descartável.
D=/private/tmp/varre; U=http://127.0.0.1:18080; M=github.com/tasantiago/patchd; mkdir -p "$D/conteudo"
passo() { echo; echo "### $* [$(date +%H:%M:%S)]"; }
uname -m; sw_vers -productVersion
passo "PostgreSQL e servidor"; PG="$D/pgsql"
for v in 17.6-1 17.5-1 17.4-1; do curl -fsSL -m 240 -o "$D/pg.zip" "https://get.enterprisedb.com/postgresql/postgresql-$v-osx-binaries.zip" && unzip -q -o "$D/pg.zip" 'pgsql/bin/*' 'pgsql/lib/*' 'pgsql/share/*' -d "$D" && break; done; rm -f "$D/pg.zip"
"$PG/bin/initdb" -D "$D/pg" -U postgres -A trust > "$D/initdb.log" 2>&1 || tail -3 "$D/initdb.log"
"$PG/bin/pg_ctl" -D "$D/pg" -o "-p 5439 -c listen_addresses=127.0.0.1 -k /private/tmp" -l "$D/pg.log" -w start > /dev/null || tail -5 "$D/pg.log"
"$PG/bin/createdb" -h 127.0.0.1 -p 5439 -U postgres patchd
Q() { "$PG/bin/psql" -h 127.0.0.1 -p 5439 -U postgres -At -F ' | ' -c "$1" patchd; }
go build -o "$D/srv" ./cmd/server && go build -o "$D/pede" ./sonda/pede || exit 1
"$D/srv" job keygen -out "$D/job.key" > "$D/keygen.txt" 2>&1; PUB=$(grep -oE '[A-Za-z0-9+/]{43}=' "$D/keygen.txt" | head -1)
go build -ldflags "-X $M/internal/jobs.PublicKey=$PUB" -o "$D/ag" ./cmd/agent || exit 1
export PATCHD_DATABASE_URL="postgres://postgres@127.0.0.1:5439/patchd?sslmode=disable" PATCHD_LISTEN_ADDR=127.0.0.1:18080 PATCHD_CATALOG_INTERVAL=0 PATCHD_LOG_FORMAT=text PATCHD_JOB_SIGNING_KEY_FILE="$D/job.key" PATCHD_CONTENT_DIR="$D/conteudo" PATCHD_TERMINAL=1
nohup "$D/srv" > "$D/srv.log" 2>&1 &
for i in $(seq 60); do curl -fsS $U/healthz > /dev/null 2>&1 && break; sleep 0.5; done
SENHA=$(head -c 18 /dev/urandom | base64 | tr -d '/+='); echo "$SENHA" | "$D/srv" user create -name adm -role admin 2>&1 | tail -1
"$D/srv" token create -note varre > "$D/tok.txt" 2>&1; grep -oE '[A-Za-z0-9_-]{30,}' "$D/tok.txt" | head -1 > "$D/tok"; chmod 600 "$D/tok"
C() { curl -s -b "$D/jar" -c "$D/jar" "$@"; }
C -o /dev/null -w 'entrar: %{http_code}\n' --data-urlencode usuario=adm --data-urlencode "senha=$SENHA" $U/painel/entrar
passo "o catálogo dos programas de terceiros"; "$D/srv" catalog sync -source terceiros 2>&1 | grep -iE "chrome|firefox|visual|installomator|falh|erro" | head -12 &
CAT=$!
curl -fsSL -m 200 -o "$D/ff.pkg" "https://releases.mozilla.org/pub/firefox/releases/160.0/mac/en-US/Firefox%20160.0.pkg" && sudo -n rm -rf /Applications/Firefox.app && sudo -n installer -pkg "$D/ff.pkg" -target / | tail -1; defaults read /Applications/Firefox.app/Contents/Info CFBundleShortVersionString
sudo -n "$D/ag" install -server $U -enroll-token-file "$D/tok" -checkin-interval 1m 2>&1 | tail -2
MAQ=; for i in $(seq 90); do MAQ=$(Q "SELECT id FROM machines WHERE current_scan_id IS NOT NULL LIMIT 1"); [ -n "$MAQ" ] && break; sleep 2; done; echo "maquina=$MAQ"; P=$U/painel/maquinas/$MAQ
passo "perguntas ao parque, limpeza e comandos"
TMP=/Library/Caches/patchd-varre-velho; sudo -n mkdir -p "$TMP"
"$D/pede" "$MAQ" "$D/job.key" <<'L'
buscar agora | rescan | 
arquivo que existe | pergunta | {"sensor":"arquivo","arg":"/etc/hosts"}
arquivo que não existe | pergunta | {"sensor":"arquivo","arg":"/etc/nao-existe"}
arquivo, uma pasta | pergunta | {"sensor":"arquivo","arg":"/Applications"}
processo Finder | pergunta | {"sensor":"processo","arg":"Finder"}
processo que não há | pergunta | {"sensor":"processo","arg":"nao-existe"}
serviço do agente | pergunta | {"sensor":"servico","arg":"io.github.tasantiago.patchd.agent"}
serviço ssh | pergunta | {"sensor":"servico","arg":"com.openssh.sshd"}
serviço que não há | pergunta | {"sensor":"servico","arg":"com.exemplo.nada"}
registro (é do Windows) | pergunta | {"sensor":"registro","arg":"HKLM\\SOFTWARE\\Exemplo"}
programa Safari | pergunta | {"sensor":"programa","arg":"Safari"}
programa Chrome | pergunta | {"sensor":"programa","arg":"Google Chrome"}
extensões | pergunta | {"sensor":"extensoes","arg":""}
arquivo de cada usuário | pergunta | {"sensor":"arquivo-usuario","arg":"~/Library/Preferences"}
compartilhamentos | pergunta | {"sensor":"compartilhamentos","arg":""}
o que inicia sozinho | pergunta | {"sensor":"inicializacao","arg":""}
certificados (é do Windows) | pergunta | {"sensor":"certificados","arg":""}
limpeza, todos os itens | limpeza | {"items":["temp_sistema","temp_usuarios","patchd","cache_atualizacoes","componentes"]}
comando | comando | {"shell":"bash","command":"id -un; sw_vers -productVersion; echo açúcar; echo erro >&2; exit 3","timeout_sec":60}
comando que demora demais | comando | {"shell":"bash","command":"echo antes; sleep 60; echo depois","timeout_sec":10}
comando do Windows | comando | {"shell":"powershell","command":"Get-Date","timeout_sec":30}
vizinhos | vizinhos | {}
diagnóstico | diagnostico | {}
recado | mensagem | {"text":"Teste do patchd: pode fechar.","by":"TI"}
L
Q "SELECT DISTINCT type FROM jobs ORDER BY 1" | tr '\n' ' '; echo
passo "terminal pelo painel"
C -o /dev/null -w 'abrir: %{http_code} %{redirect_url}\n' --data-urlencode 'motivo=teste do terminal no Mac' "$P/terminal/abrir" | cut -c1-200
a=$(Q "SELECT coalesce(max(id),0) FROM jobs"); C -o /dev/null -w 'comando: %{http_code} %{redirect_url}\n' -d shell=bash -d tempo=30 --data-urlencode 'comando=echo olá do terminal; uname -sm' "$P/terminal/comando" | cut -c1-200
for i in $(seq 30); do l=$(Q "SELECT id, state, coalesce(detail,'') FROM jobs WHERE id > $a ORDER BY id DESC LIMIT 1"); case "$l" in *"| pendente |"*|*"| entregue |"*|"") sleep 2;; *) break;; esac; done; echo "   $l"
C "$P?aba=terminal" | grep -o 'olá do terminal' | head -1; C -o /dev/null -w 'fechar: %{http_code}\n' -d x=1 "$P/terminal/fechar"
passo "pacote de scripts"
mkdir -p "$D/z/bin" && printf '#!/bin/bash\necho "do pacote: $1, $(cat "$(dirname "$0")/dado.txt")"; id -un\n' > "$D/z/bin/rodar.sh" && echo "arquivo ao lado" > "$D/z/bin/dado.txt" && (cd "$D/z" && zip -qr ../pacote.zip .)
C -o /dev/null -w 'enviar: %{http_code} %{redirect_url}\n' -F "arquivo=@$D/pacote.zip" --form-string nome=teste-mac --form-string "nota=teste no Mac" $U/painel/scripts | cut -c1-200
B=$(Q "SELECT max(id) FROM script_bundles"); a=$(Q "SELECT coalesce(max(id),0) FROM jobs"); C -o /dev/null -w 'executar: %{http_code} %{redirect_url}\n' -d "maquina=$MAQ" -d entrada=bin/rodar.sh --data-urlencode 'argumentos="com espaço"' -d prazo=60 $U/painel/scripts/$B/executar | cut -c1-200
for i in $(seq 30); do l=$(Q "SELECT id, state, coalesce(detail,'') FROM jobs WHERE id > $a ORDER BY id DESC LIMIT 1"); case "$l" in *"| pendente |"*|*"| entregue |"*|"") sleep 2;; *) break;; esac; done; echo "   $l"
passo "programas de terceiros"; wait $CAT; ls -l "$D/conteudo/pacotes" 2>/dev/null | head -5
Q "SELECT DISTINCT p->>'name' || ' ' || (p->>'version') FROM jsonb_array_elements((SELECT report->'software' FROM inventory_reports ORDER BY id DESC LIMIT 1)) p WHERE p->>'name' ~* 'firefox|chrome|visual studio code'"
C "$U/painel/patch/terceiros" > "$D/tp.html"; sed 's/<[^>]*>/ /g' "$D/tp.html" | grep -iE "firefox|chrome|visual studio code" | tr -s ' ' | head -6
for app in mozilla-firefox google-chrome vscode; do
  V=$(Q "SELECT version FROM thirdparty_versions WHERE app='$app' AND os='macos' LIMIT 1" 2>/dev/null)
  echo "aprovar $app $V: $(C -o /dev/null -w '%{http_code} %{redirect_url}' -d app=$app -d "version=$V" --data-urlencode 'nota=teste no Mac' "$U/painel/patch/terceiros/aprovar" | sed "s#$U##")"
  T=$(Q "SELECT coalesce(max(id),0) FROM jobs"); echo "$app: $(C -o /dev/null -w '%{http_code} %{redirect_url}' -d app=$app "$P/terceiros/atualizar" | sed "s#$U##")"
  [ "$(Q "SELECT count(*) FROM jobs WHERE id > $T")" = 0 ] && continue
  for i in $(seq 200); do l=$(Q "SELECT id, type, state, coalesce(detail,'') FROM jobs WHERE id > $T ORDER BY id DESC LIMIT 1"); case "$l" in *"| pendente |"*|*"| entregue |"*|"") sleep 2;; *) break;; esac; done; echo "   $l" | cut -c1-500; done
defaults read /Applications/Firefox.app/Contents/Info CFBundleShortVersionString; ls -ld /Applications/Firefox.app
passo "a Central, como a pessoa"; A=/usr/local/sbin/patchd-agent
"$A" selfservice whoami 2>&1 | head -5; "$A" selfservice catalog 2>&1 | head -5; ls -l /Library/LaunchAgents 2>/dev/null | grep -i patchd; ps axo user,command | grep "[p]atchd-agent" | cut -c1-160
passo "as telas do painel sobre este Mac"
for aba in inventario pendencias seguranca diagnostico software desempenho historico terminal jobs rede discos; do C -o "$D/t.html" -w "$aba %{http_code}\n" "$P?aba=$aba"; done; for t in "" /macs /seguranca /inventario /descoberta /patch /patch/terceiros /investigar; do C -o "$D/t.html" -w "painel$t %{http_code}\n" "$U/painel$t"; done
passo "log do agente"; sudo -n cat "/Library/Application Support/patchd/logs/agent.log" | python3 -c '
import json,sys
for l in sys.stdin:
    try: d=json.loads(l)
    except Exception: print(l[:300].rstrip()); continue
    if d.get("level") in ("WARN","ERROR"): print(d["level"], d.get("msg"), {k:v for k,v in d.items() if k not in ("time","level","msg","app","version")})' | cut -c1-420 | sort | uniq -c | tail -40
passo "log do servidor"; grep -E 'level=(WARN|ERROR)' "$D/srv.log" | cut -c1-300 | sort | uniq -c | tail -20
passo "o que ficou no estado"; Q "SELECT state - 'mac' FROM machines WHERE id='$MAQ'" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(json.dumps({k:v for k,v in d.items() if k not in ("software","network")}, ensure_ascii=False)[:3000])'
sudo -n "$A" service uninstall 2>&1 | tail -1
