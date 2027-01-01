# Funções comuns dos scripts de produção (Aulas 10.4 e 23.1). Carregado com ".", a partir da
# raiz do repositório; não é executado sozinho.
#
# Variáveis PATCHD_* exportadas no shell valem mais que o deploy/.env na interpolação do
# compose: nas Aulas 10.1 e 10.3, o servidor de produção subiu com a configuração do
# desenvolvimento. Todo compose daqui roda sem elas; quem decide é o deploy/.env (e, na
# atualização, só PATCHD_VERSION e PATCHD_COMMIT, passados de propósito).
#
# Motor (Aula 23.1): PATCHD_MOTOR no deploy/.env. "compose" (o padrão): Docker com o
# deploy/compose.yaml. "podman": Podman sem root, com as unidades do Quadlet que o
# deploy/podman/instalar.sh gera (RHEL). Os scripts usam só as funções abaixo, nunca o
# docker ou o podman direto.

COMPOSE="${PATCHD_COMPOSE_FILE:-deploy/compose.yaml}"

# Aula 18.5: o compose monta deploy/secrets/smtp_password mesmo com as notificações
# desligadas; o arquivo nasce vazio (preencha só se o SMTP pedir login). O mesmo com o token
# do robô do Telegram (docs/telegram.md): vazio, o Telegram fica desligado.
# E com a senha da conta de leitura do AD (docs/contas-desativadas.md).
for _segredo in smtp_password telegram_token ldap_service_password; do
  if [ -d deploy/secrets ] && [ ! -e "deploy/secrets/$_segredo" ]; then
    ( umask 077; : > "deploy/secrets/$_segredo" )
  fi
done
unset _segredo

# sem_patchd CMD...: roda CMD sem nenhuma PATCHD_* do ambiente.
sem_patchd() {
  local tirar=() v
  while IFS= read -r v; do
    tirar+=(-u "$v")
  done < <(compgen -e | grep -E '^PATCHD_' || true)
  env ${tirar[@]+"${tirar[@]}"} "$@"
}

# env_get CHAVE: o valor da chave no deploy/.env (vazio se não houver).
env_get() { sed -n "s/^$1=//p" deploy/.env 2>/dev/null | tail -1; }
# backup_dir: a pasta das cópias do banco. PATCHD_BACKUP_DIR do ambiente, senão a do
# deploy/.env, senão deploy/backups. (Antes só o ambiente valia: a do .env era ignorada.)
backup_dir() {
  local d="${PATCHD_BACKUP_DIR:-}"
  [ -n "$d" ] || d="$(env_get PATCHD_BACKUP_DIR | tr -d '\r"'"'")"
  echo "${d:-deploy/backups}"
}
# env_tem CHAVE: a chave está no deploy/.env (mesmo vazia).
env_tem() { grep -q "^$1=" deploy/.env 2>/dev/null; }

# env_set CHAVE VALOR: troca ou acrescenta a linha no deploy/.env. O valor já vem validado
# (versão ou hash), sem caracteres especiais para o sed.
env_set() {
  if grep -q "^$1=" deploy/.env; then
    sed -i "s|^$1=.*|$1=$2|" deploy/.env
  else
    printf '%s=%s\n' "$1" "$2" >> deploy/.env
  fi
}

# pg_exec CMD...: o exec do Postgres (pg) com a entrada certa. Com a entrada no terminal, o
# podman exec -i não devolvia o controle quando o comando terminava: ficava esperando uma
# tecla. A atualização parava no "2/4 cópia do banco" até alguém dar Enter, e a sessão SSH
# ociosa caía no meio. Nenhum comando daqui lê do teclado: do terminal, vai /dev/null.
pg_exec() {
  if [ -t 0 ]; then "$@" < /dev/null; else "$@"; fi
}

# aguarda TEXTO CMD...: roda CMD e, com o terminal na saída de erro, escreve "TEXTO... Ns" a
# cada AGUARDA_INTERVALO segundos (padrão 30) enquanto ele trabalha. A cópia de um banco
# grande leva minutos calada, e uma sessão SSH sem tráfego cai pelo tempo ocioso (levando a
# atualização junto). Devolve o código de saída de CMD. Fora do terminal (cron, systemd), só roda.
aguarda() {
  local txt="$1" pid s=0 rc=0 cada="${AGUARDA_INTERVALO:-30}"
  shift
  if [ ! -t 2 ]; then "$@"; return; fi
  # Grupo próprio (set -m): no Ctrl-C ou na queda da sessão, o grupo inteiro para (o pg_dump
  # dentro do podman exec, o age do pipe), em vez de seguir solto depois do fim do script.
  set -m
  "$@" &
  pid=$!
  set +m
  trap 'kill -TERM -- -"$pid" 2>/dev/null; wait "$pid" 2>/dev/null; trap - INT TERM HUP; exit 130' INT TERM HUP
  while kill -0 "$pid" 2>/dev/null; do
    sleep 1
    s=$((s + 1))
    if [ $((s % cada)) -eq 0 ] && kill -0 "$pid" 2>/dev/null; then echo "  $txt... ${s}s" >&2; fi
  done
  wait "$pid" || rc=$?
  trap - INT TERM HUP
  return "$rc"
}

# dc_versao VERSAO COMMIT ARGS...: compose com a versão explícita (build e troca da imagem).
dc_versao() {
  local v="$1" c="$2"
  shift 2
  sem_patchd env PATCHD_VERSION="$v" PATCHD_COMMIT="$c" docker compose -f "$COMPOSE" "$@"
}
dc() { sem_patchd docker compose -f "$COMPOSE" "$@"; }

MOTOR="$(env_get PATCHD_MOTOR)"
MOTOR="${MOTOR:-compose}"

# O que os scripts usam (os dois motores têm as mesmas):
#   IMAGEM                    o nome da imagem do servidor, sem a tag
#   motor ARGS...             docker ou podman (inspect, image inspect, run)
#   pg CMD...                 CMD dentro do container do Postgres, com a entrada padrão
#                             (arquivo, pipe ou heredoc; do terminal, nenhuma: veja pg_exec)
#   aguarda TEXTO CMD...      CMD com uma linha de vida a cada 30 s no terminal
#   banco_subir               sobe só o Postgres e espera ficar saudável
#   marcar_versao VER COMMIT  anota a versão no .env; é a que a próxima subida usa
#   servidor_trocar           (re)cria o servidor na versão marcada e espera o healthcheck
#   servidor_iniciar          sobe o servidor parado, na versão marcada
#   servidor_parar            para o servidor (o banco continua)
#   servidor_container        id ou nome do container do servidor no ar (vazio: nenhum)
#   servidor_log N            as últimas N linhas do log do servidor
#   construir VER COMMIT      constrói IMAGEM:VER do commit atual
#   preparar_host             o que o motor precisa no host antes de criar o servidor
#   ensaiar VER               cria e descarta um container como o do servidor: a imagem VER sobe
#                             neste host? Sem segredo nenhum, e sem tocar no que está no ar
#   DICA_LOG                  o comando do log, para as mensagens
case "$MOTOR" in
  compose)
    IMAGEM=patchd-server
    DICA_LOG="./deploy/compose.sh logs --tail 30 server"
    motor() { docker "$@"; }
    pg() { pg_exec dc exec -T postgres "$@"; }
    banco_subir() { dc up -d --wait postgres; }
    marcar_versao() { env_set PATCHD_VERSION "$1"; env_set PATCHD_COMMIT "$2"; }
    servidor_trocar() { dc up -d --wait --wait-timeout 180 server; }
    servidor_iniciar() { dc up -d server; }
    servidor_parar() { dc stop server; }
    servidor_container() { dc ps -q server 2>/dev/null || true; }
    servidor_log() { dc logs --tail "$1" server; }
    construir() { dc_versao "$1" "$2" build server; }
    preparar_host() { :; }
    ensaiar() { :; }
    ;;
  podman)
    # Podman sem root: os containers, as imagens e as unidades são do usuário do serviço.
    # Como root, o podman veria outro armazenamento (vazio) e o systemctl --user, nada.
    # (COMUM_SO_LEITURA=true: quem só lê o .env, como o instalar.sh --env, pula a conferência.)
    if [ "${COMUM_SO_LEITURA:-}" != true ]; then
      if [ "$(id -u)" = 0 ]; then
        echo "PATCHD_MOTOR=podman: rode como o usuário do serviço (sudo -iu USUARIO), não como root" >&2
        exit 1
      fi
      # sudo -iu não abre sessão: sem XDG_RUNTIME_DIR, o systemctl --user não acha o systemd
      # do usuário e o podman usaria outra pasta de estado.
      if [ -z "${XDG_RUNTIME_DIR:-}" ] && [ -d "/run/user/$(id -u)" ]; then
        export XDG_RUNTIME_DIR="/run/user/$(id -u)"
      fi
    fi
    IMAGEM=localhost/patchd-server
    DICA_LOG="journalctl --user -u patchd-server -n 30"
    motor() { podman "$@"; }
    pg() { pg_exec podman exec -i patchd-postgres "$@"; }
    # reset-failed (Aula 23.1b): depois de algumas falhas seguidas, o systemd recusa novas
    # tentativas ("Start request repeated too quickly") até alguém zerar a contagem.
    banco_subir() {
      systemctl --user reset-failed patchd-pod.service patchd-postgres.service 2>/dev/null || true
      systemctl --user start patchd-postgres.service
    }
    # A unidade do Quadlet sobe sempre IMAGEM:atual; trocar de versão é mudar essa tag.
    marcar_versao() {
      podman tag "$IMAGEM:$1" "$IMAGEM:atual"
      env_set PATCHD_VERSION "$1"; env_set PATCHD_COMMIT "$2"
    }
    # Notify=healthy na unidade: o restart só volta quando o healthcheck passa (ou falha
    # pelo TimeoutStartSec).
    servidor_trocar() {
      systemctl --user reset-failed patchd-server.service 2>/dev/null || true
      systemctl --user restart patchd-server.service
    }
    servidor_iniciar() {
      systemctl --user reset-failed patchd-server.service 2>/dev/null || true
      systemctl --user start patchd-server.service
    }
    servidor_parar() { systemctl --user stop patchd-server.service; }
    servidor_container() {
      if podman container exists patchd-server; then echo patchd-server; fi
    }
    servidor_log() { journalctl --user -u patchd-server.service -n "$1" --no-pager -o cat; }
    # --format docker: o formato OCI descarta o HEALTHCHECK do Dockerfile. A unidade também
    # declara o seu, mas a imagem fica igual à do compose.
    construir() {
      sem_patchd podman build --format docker --build-arg VERSION="$1" --build-arg COMMIT="$2" \
        -f deploy/Dockerfile -t "$IMAGEM:$1" .
    }
    # No RHEL, o Podman põe as assinaturas do host em /run/secrets de todo container, e somente leitura quando o container é
    # somente leitura, como o nosso. Os segredos do servidor entram ali dentro, e o crun 1.31 em diante não cria mais o ponto de
    # montagem que falta: o servidor não subia ("open .../run/secrets/database_url: No such file or directory"). Um mounts.conf
    # vazio do usuário do serviço dispensa as assinaturas, que nenhum container do patchd usa.
    preparar_host() {
      local f="$HOME/.config/containers/mounts.conf"
      [ -e "$f" ] && return 0
      mkdir -p "$(dirname "$f")"
      printf '# patchd (deploy/comum.sh): sem as assinaturas do host nos containers deste usuário\n' > "$f"
    }
    ensaiar() {
      local vazio rc=0
      vazio="$(mktemp)"
      podman run --rm --network none --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
        -v "$vazio:/run/secrets/database_url:ro" "$IMAGEM:$1" -version >/dev/null || rc=$?
      rm -f "$vazio"
      return "$rc"
    }
    ;;
  *)
    echo "PATCHD_MOTOR=$MOTOR no deploy/.env: use compose ou podman" >&2
    exit 2
    ;;
esac
