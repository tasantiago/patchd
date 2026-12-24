# atualiza.sh: o agente de antes desta noite, instalado pelo comando de terminal, recebe a versão nova; e a nova, a seguinte. Com o SELinux ligado.
NOVA=v0.90.1
. "$R/sonda/vm/servidor.sh"
VELHO=15a42e8cedb45fedf2dfaf48eeade79a5bccd64a
(cd "$R" && git fetch -q --depth 1 origin $VELHO && git worktree add -q --detach /tmp/velho $VELHO && cd /tmp/velho && GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X $M/internal/buildinfo.Version=v0.89.0 -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o /tmp/vm/velho-agente ./cmd/agent) || echo "FATO não compilou o de antes"
T=$(token 2); echo "$T" > tk; pega velho-agente /tmp/patchd-agent; pega $D/ca.crt /tmp/ca.crt; pega tk /tmp/tk
v 'sudo mkdir -p /etc/patchd; sudo cp /tmp/ca.crt /etc/patchd/ca.crt; chmod +x /tmp/patchd-agent; sudo /tmp/patchd-agent install -server https://10.0.2.2:8443 -enroll-token-file /tmp/tk -ca-file /etc/patchd/ca.crt; echo "FATO instalou $?"; echo "FATO SELinux: $(getenforce 2>/dev/null)"'
espera() { for _ in $(seq 130); do [ "$(sql "select agent_version from machines limit 1")" = $1 ] && break; sleep 5; done; echo "FATO $2: $(sql "select agent_version from machines limit 1") (queria $1)"; }
conta() { v 'sudo journalctl -u patchd-agent-update -q -o cat | tail -5 | cut -c1-300; sudo journalctl -u patchd-agent -q -o cat | tail -4 | cut -c1-300; sudo ls -laZ /var/lib/patchd/update; sudo cat /var/lib/patchd/update/attempt.json; echo; systemctl is-active patchd-agent; ls -laZ /usr/local/sbin/patchd-agent; sudo journalctl -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i "avc:.*denied" | cut -c1-300 | sort | uniq -c | sort -rn | head -6'; }
espera v0.90.0 "o agente de antes recebe a versão nova"; conta
ID=$(sql "select id from machines limit 1")
if [ "$(sql "select agent_version from machines limit 1")" != v0.90.0 ]; then
  envia /painel/configuracao/parametros --data-urlencode "grupo=Agentes" -d PATCHD_TERMINAL=1; envia "/painel/maquinas/$ID/terminal/abrir" --data-urlencode "motivo=chamado 1234, atualizar o agente"
  envia "/painel/maquinas/$ID/terminal/comando" -d shell=bash -d tempo=60 --data-urlencode 'comando=chcon -t bin_t /var/lib/patchd/update && rm -f /var/lib/patchd/update/attempt.json; ls -laZ /var/lib/patchd/update'
  sleep 45; echo "FATO pelo terminal: $(sql "select left(command,60), exit_code, replace(output, chr(10), ' / ') from terminal_commands order by id desc limit 1" 2>&1 | cut -c1-500)"
  espera v0.90.0 "o de antes, depois do comando pelo terminal"; conta
fi
(cd "$R"; for x in windows/amd64/.exe windows/arm64/.exe linux/amd64/ linux/arm64/ darwin/amd64/ darwin/arm64/; do IFS=/ read o a e <<<"$x"; GOOS=$o GOARCH=$a go build -ldflags "-s -w -X $M/internal/buildinfo.Version=$NOVA -X $M/internal/jobs.PublicKey=$J -X $M/internal/release.PublicKey=$U" -o $D/dist/patchd-agent-$o-$a$e ./cmd/agent; done; $D/patchd-release sign -key $D/release.key -version $NOVA -dist $D/dist -out $D/versoes 2>&1 | head -1; $D/patchd-server release publish $NOVA)
pede "chamar o agente" buscar -d x=1
espera $NOVA "o novo se atualiza sozinho"; conta
grep "level=ERROR" $D/srv.log | cut -c1-300 | head -5; true
