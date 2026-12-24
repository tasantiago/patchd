#!/bin/bash
# lista.sh <imagem|lojas>: que nomes da lista existem nos repositórios de cada distribuição.
T=$PWD/sonda/lista.tsv
if [ "$1" = lojas ]; then
  sudo apt-get update -qq; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq flatpak >/dev/null 2>&1
  sudo flatpak remote-add --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
  flatpak remote-ls --system --app --columns=application flathub | sort > /tmp/fh; wc -l /tmp/fh
  while IFS=$'\t' read -r id apt dnf snap fp; do
    r=""
    if [ "$snap" != - ]; then x=$(snap info "$snap" 2>&1); if echo "$x" | grep -q "^name:"; then r="snap ok $(echo "$x" | grep -E 'latest/stable:' | tr -s ' ') pub=$(echo "$x" | awk -F': *' '/^publisher:/{print $2}')"; else r="SNAP-FALTA"; fi; fi
    [ "$fp" = - ] || { grep -qx "$fp" /tmp/fh && r="$r | flatpak ok" || r="$r | FLATPAK-FALTA $fp ($(grep -i "$(echo "$fp" | awk -F. '{print $NF}')" /tmp/fh | head -4 | tr '\n' ' '))"; }
    echo "$id: $r"
  done < $T
  exit
fi
cat > /tmp/dentro.sh <<'X'
. /etc/os-release; echo "## $PRETTY_NAME"
if command -v apt-get >/dev/null; then
  apt-get update -qq 2>/dev/null
  while IFS="$(printf '\t')" read -r id apt dnf snap fp; do
    [ "$apt" = - ] && continue; falta=""; usa=""
    for item in $apt; do achou=""; for n in $(echo "$item" | tr '|' ' '); do c=$(LC_ALL=C apt-cache policy "$n" 2>/dev/null | awk '/Candidate:/{print $2}'); [ -n "$c" ] && [ "$c" != "(none)" ] && { achou="$n=$c"; break; }; done; [ -n "$achou" ] && usa="$usa $achou" || falta="$falta $item"; done
    [ -z "$falta" ] && echo "$id: ok$usa" || echo "$id: FALTA$falta (tem:$usa)"
  done < /t.tsv
else
  if grep -qE 'ID="?(rocky|almalinux)' /etc/os-release; then dnf -y -q install epel-release dnf-plugins-core >/dev/null 2>&1; dnf config-manager --set-enabled crb >/dev/null 2>&1; fi
  dnf -q makecache >/dev/null 2>&1
  dnf -q repoquery --qf '%{name} %{version}\n' $(cut -f3 /t.tsv | tr '|' '\n' | tr ' ' '\n' | grep -v '^-$' | sort -u) 2>/dev/null | sort -u > /tmp/tem
  while IFS="$(printf '\t')" read -r id apt dnf snap fp; do
    [ "$dnf" = - ] && continue; falta=""; usa=""
    for item in $dnf; do achou=""; for n in $(echo "$item" | tr '|' ' '); do c=$(awk -v n="$n" '$1==n{print $2}' /tmp/tem | tail -1); [ -n "$c" ] && { achou="$n=$c"; break; }; done; [ -n "$achou" ] && usa="$usa $achou" || falta="$falta $item"; done
    [ -z "$falta" ] && echo "$id: ok$usa" || echo "$id: FALTA$falta (tem:$usa)"
  done < /t.tsv
fi
X
docker run --rm -v $T:/t.tsv:ro -v /tmp/dentro.sh:/d.sh:ro "$1" sh /d.sh 2>&1
