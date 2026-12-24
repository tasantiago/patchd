# impressora.sh: a impressora do andar pela Central, com o CUPS de cada distribuição, o agente posto pelo pacote e o SELinux ligado.
. "$R/sonda/vm/servidor.sh"
T=$(token 5); baixa $T a.$F; pega a.$F /tmp/a.$F; v "cd /tmp && $poe ./a.$F > /tmp/i.log 2>&1; echo \"FATO pacote, saiu \$?\""
if [ $F = deb ]; then v 'sudo apt-get update -qq >/dev/null 2>&1; sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq cups cups-client cups-ipp-utils curl > /tmp/c.log 2>&1; echo "FATO cups $?"'
else v 'sudo dnf -y -q install cups cups-client curl > /tmp/c.log 2>&1; sudo dnf -y -q install cups-printerapp >> /tmp/c.log 2>&1 || sudo dnf -y -q install /usr/bin/ippeveprinter >> /tmp/c.log 2>&1; echo "FATO cups $?"; tail -2 /tmp/c.log'; fi
v 'sudo systemctl enable --now cups >/dev/null 2>&1; systemctl is-active cups; cups-config --version 2>/dev/null || (rpm -q cups 2>/dev/null || dpkg -l cups | tail -1); E=$(command -v ippeveprinter || ls /usr/sbin/ippeveprinter 2>/dev/null); echo "FATO ippeveprinter: $E"; mkdir -p /tmp/impressas; (setsid nohup $E -r off -p 8631 -d /tmp/impressas -k -M Exemplo -m Laser1 -f application/pdf,image/pwg-raster,image/urf,image/jpeg Colorida > /tmp/ippeve.log 2>&1 &); sleep 2; pgrep -a ippeve | cut -c1-80; tail -2 /tmp/ippeve.log'
envia /painel/atendimento/impressoras/incluir --data-urlencode 'lista=Colorida do 3º andar; ipp://127.0.0.1:8631;;;ao lado da copa
Preta da recepção; ipp://127.0.0.1:8632
Do Windows; \\impressao.exemplo.local\cor'
for _ in $(seq 40); do [ "$(sql "select state->'linux' is not null from machines limit 1")" = t ] && break; sleep 4; done
cat > central.sh <<'X'
export LC_ALL=C.UTF-8
(setsid nohup /usr/local/sbin/patchd-agent app -no-tray > /tmp/central.log 2>&1 &); for _ in $(seq 30); do U=$(grep -oE 'http://127[^ ]+' /tmp/central.log | tail -1); [ -n "$U" ] && break; sleep 1; done
O=$(echo "$U" | grep -oE '^http://[^/]+'); echo "FATO central $O"
pag() { curl -sS "$U?aba=impressoras" | tr '\n' ' ' | sed 's/<style.*<\/style>//; s/<[^>]*>/ /g; s/  */ /g' | grep -oE '(Copa|Colorida|Preta|Não|Impressoras).{0,500}' | head -1 | cut -c1-420; }
faz() { curl -sS -o /dev/null -w '%{http_code} ' -H "Origin: $O" -d "id=$1" -d "acao=$2" "${U}impressora"; pag; }
echo "FATO antes: $(pag)"; ID=$(curl -sS "$U?aba=impressoras" | grep -oE 'name="id" value="[0-9]+"' | grep -oE '[0-9]+' | tr '\n' ' '); echo "FATO ids $ID"
set -- $ID; echo "FATO adicionar: $(time faz $1 adicionar)"; lpstat -v; echo "FATO padrão: $(faz $1 padrao)"; lpstat -d
echo oi > /tmp/t.txt; lp /tmp/t.txt; sleep 8; ls -la /tmp/impressas | tail -2; echo "FATO impressas $(ls /tmp/impressas | wc -l)"
echo "FATO desligada: $(faz $2 adicionar)"; lpstat -v; echo "FATO de novo: $(faz $1 adicionar)"; lpstat -v | wc -l
X
pega central.sh /tmp/central.sh; v 'bash /tmp/central.sh' 2>&1 | cut -c1-600
v 'sudo journalctl -u patchd-agent -q -o cat | grep -i impressora | cut -c1-300; sudo journalctl -b -q _TRANSPORT=audit -o cat 2>/dev/null | grep -i "avc:.*denied" | cut -c1-260 | sort | uniq -c | head -8; getenforce 2>/dev/null; true'
