#!/usr/bin/env bash
# Servidor RustDesk (hbbs e hbbr) no Podman sem root, ao lado do patchd (docs/acesso-remoto.md).
#
#   ./deploy/rustdesk.sh instalar   gera as unidades, baixa a imagem, sobe e mostra servidor e chave
#   ./deploy/rustdesk.sh chave      mostra o servidor e a chave pública (Configuração › Parâmetros)
#   ./deploy/rustdesk.sh estado     os serviços
#   ./deploy/rustdesk.sh remover    para e tira as unidades (o volume, com a chave, fica)
#
# deploy/.env:
#   PATCHD_RUSTDESK_HOST   obrigatório: o nome (ou IP) deste servidor que as máquinas alcançam
#   PATCHD_RUSTDESK_BIND   o IP do host onde as portas abrem (padrão 0.0.0.0, todos)
#   PATCHD_RUSTDESK_IMAGE  a imagem (padrão: a versão fixada abaixo)
#
# Rode como o usuário do serviço (o mesmo do patchd), nunca root. Pod próprio: não mexe no pod
# do patchd. Portas no host: 21115, 21116 (TCP e UDP) e 21117; o firewall do host fica com o
# root (o script mostra o comando).
set -euo pipefail
cd "$(dirname "$0")/.."
IMAGEM_PADRAO=docker.io/rustdesk/rustdesk-server:1.1.16

uso() { sed -n '4,7p' "$0" | sed 's/^# //' >&2; exit 2; }
[ $# -eq 1 ] || uso
[ -s deploy/.env ] || { echo "falta deploy/.env" >&2; exit 1; }
. deploy/comum.sh
[ "$MOTOR" = podman ] || { echo "o deploy/rustdesk.sh é do Podman (PATCHD_MOTOR=podman no deploy/.env); no compose, veja docs/acesso-remoto.md" >&2; exit 1; }
[ "$(id -u)" != 0 ] || { echo "rode como o usuário do serviço (sudo -iu USUARIO), não como root" >&2; exit 1; }

val() { local v; v="$(env_get "$1" | tr -d '\r')"; v="${v#\"}"; v="${v%\"}"; v="${v#\'}"; v="${v%\'}"; printf '%s' "$v"; }
CONF="${XDG_CONFIG_HOME:-$HOME/.config}"
QDIR="$CONF/containers/systemd"
UNIDADES=(patchd-rustdesk.pod patchd-rustdesk-hbbs.container patchd-rustdesk-hbbr.container patchd-rustdesk.volume)

# volume_dir: a pasta do volume no host (sem root, os arquivos do contêiner são deste usuário).
volume_dir() { podman volume inspect patchd-rustdesk --format '{{.Mountpoint}}' 2>/dev/null || true; }

mostra_chave() {
  local d chave host
  d="$(volume_dir)"
  if [ -z "$d" ] || [ ! -s "$d/id_ed25519.pub" ]; then
    echo "a chave ainda não existe: o hbbs a cria na primeira subida (./deploy/rustdesk.sh instalar)" >&2
    return 1
  fi
  chave="$(tr -d '\r\n' < "$d/id_ed25519.pub")"
  host="$(val PATCHD_RUSTDESK_HOST)"
  cat <<MSG
Em Configuração › Parâmetros › Acesso remoto, no painel:
  Servidor RustDesk:                  ${host:-<PATCHD_RUSTDESK_HOST>}
  Chave pública do servidor RustDesk: $chave
(a chave não é segredo; a privada, id_ed25519, fica só no volume patchd-rustdesk)
MSG
}

case "$1" in
  instalar)
    host="$(val PATCHD_RUSTDESK_HOST)"
    [ -n "$host" ] || { echo "defina PATCHD_RUSTDESK_HOST no deploy/.env: o nome ou IP deste servidor que as máquinas alcançam" >&2; exit 1; }
    [[ "$host" =~ ^[A-Za-z0-9]([A-Za-z0-9.-]{0,252})$ ]] || { echo "PATCHD_RUSTDESK_HOST: só o nome ou o IP, sem porta nem protocolo ($host)" >&2; exit 1; }
    bind="$(val PATCHD_RUSTDESK_BIND)"; bind="${bind:-0.0.0.0}"
    [[ "$bind" =~ ^([0-9.]+|\[[0-9A-Fa-f:]+\])$ ]] || { echo "PATCHD_RUSTDESK_BIND: use um IP ($bind)" >&2; exit 1; }
    imagem="$(val PATCHD_RUSTDESK_IMAGE)"; imagem="${imagem:-$IMAGEM_PADRAO}"
    [[ "$imagem" =~ ^[a-z0-9./_:-]+$ ]] || { echo "PATCHD_RUSTDESK_IMAGE inválida ($imagem)" >&2; exit 1; }
    [[ "$CONF" =~ ^/[A-Za-z0-9._/-]+$ ]] || { echo "XDG_CONFIG_HOME com caracteres que o systemd interpreta: $CONF" >&2; exit 1; }
    if command -v ss >/dev/null && ! systemctl --user is-active --quiet patchd-rustdesk-pod.service; then
      for p in 21115 21116 21117; do
        [ -z "$(ss -Hltn "( sport = :$p )" 2>/dev/null)" ] || { echo "a porta $p já está em uso no host" >&2; exit 1; }
      done
    fi
    mkdir -p "$QDIR"
    for f in "${UNIDADES[@]}"; do
      sed -e "s|@HOST@|$host|g" -e "s|@BIND@|$bind|g" -e "s|@IMAGE@|$imagem|g" "deploy/podman/rustdesk/$f" > "$QDIR/$f.novo"
      if grep -q '@[A-Z_]*@' "$QDIR/$f.novo"; then echo "modelo com marcador sem valor: $f" >&2; rm -f "$QDIR/$f.novo"; exit 1; fi
      mv "$QDIR/$f.novo" "$QDIR/$f"
    done
    for q in /usr/libexec/podman/quadlet /usr/lib/podman/quadlet; do
      if [ -x "$q" ]; then
        saida="$("$q" -dryrun -user 2>&1 >/dev/null)" || { printf '%s\n' "$saida" | grep -v 'Loading source unit file' >&2; echo "o Quadlet recusou as unidades (acima)" >&2; exit 1; }
        break
      fi
    done
    systemctl --user daemon-reload
    if ! podman image exists "$imagem"; then
      echo "baixando $imagem"
      podman pull -q "$imagem" >/dev/null || { echo "não consegui baixar $imagem (proxy? registro bloqueado?)" >&2; exit 1; }
    fi
    # O hbbs primeiro (ele cria a chave); o hbbr, com a chave já no volume.
    systemctl --user restart patchd-rustdesk-hbbs.service
    for _ in $(seq 30); do
      d="$(volume_dir)"
      [ -n "$d" ] && [ -s "$d/id_ed25519.pub" ] && break
      sleep 1
    done
    systemctl --user restart patchd-rustdesk-hbbr.service
    systemctl --user is-active --quiet patchd-rustdesk-hbbs.service patchd-rustdesk-hbbr.service ||
      { echo "o RustDesk não ficou no ar: journalctl --user -u patchd-rustdesk-hbbs -u patchd-rustdesk-hbbr -n 30" >&2; exit 1; }
    echo "RustDesk no ar (pod patchd-rustdesk, $imagem): portas $bind:21115-21117 (TCP) e 21116 (UDP)"
    mostra_chave
    cat <<MSG
Firewall do host (como root, se o firewalld estiver ativo):
  firewall-cmd --permanent --add-port=21115-21117/tcp --add-port=21116/udp && firewall-cmd --reload
Os serviços sobem com o boot (linger do usuário, como o patchd).
MSG
    ;;
  chave) mostra_chave ;;
  estado) systemctl --user --no-pager status patchd-rustdesk-hbbs.service patchd-rustdesk-hbbr.service || true ;;
  remover)
    systemctl --user stop patchd-rustdesk-hbbr.service patchd-rustdesk-hbbs.service patchd-rustdesk-pod.service 2>/dev/null || true
    for f in "${UNIDADES[@]}"; do rm -f "$QDIR/$f"; done
    systemctl --user daemon-reload
    echo "RustDesk parado e sem unidades; o volume patchd-rustdesk (com a chave) ficou: podman volume rm patchd-rustdesk apaga"
    echo "esvazie também o Servidor RustDesk em Configuração › Parâmetros › Acesso remoto"
    ;;
  *) uso ;;
esac
