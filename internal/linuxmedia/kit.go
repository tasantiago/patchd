package linuxmedia

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// Kit são os arquivos do pen drive.
type Kit struct {
	Answer Answer
	// Password é a senha da conta, só para o LEIA-ME: a resposta leva o resumo dela.
	Password string
	Order    int64
	Tombo    string
	Serial   string // vazio: o pen drive não confere o computador
	Image    string
	Source   string
	SHA256   string
	Expiry   string
	Until    time.Time // o mesmo prazo: a conferência o compara com o relógio do computador; zero: sem prazo
	Agent    []byte    // o pacote do agente, com o token da ficha
	Format   string    // "deb" ou "rpm"
	Arch     string    // "amd64" ou "arm64"
	At       time.Time
	// Os sinais que o pen drive dá ao servidor durante a instalação: o endereço (vazio: nenhum), o token da ficha e a CA do servidor (vazia: a do sistema).
	Signal, Token string
	CA            []byte
}

const folder = "patchd"

// server é o nome do servidor, para a pessoa saber o que experimentar abrir.
func (k *Kit) server() string {
	if u, err := url.Parse(k.Signal); err == nil && u.Host != "" {
		return u.Host
	}
	return "o servidor"
}

// signalScript conta ao servidor em que ponto a instalação está, e escreve a resposta: sinal.sh <etapa> <série> [apaga]. Sem rede, ele desiste calado. Com
// "apaga", ele diz também em que partida o computador está, e qual é o disco: a permissão para apagar sem perguntar é gasta nela, e é daquele disco.
const signalScript = `#!/bin/sh
# Conta ao patchd em que ponto a instalacao esta. A resposta diz se a formatacao ainda esta autorizada.
A=$(dirname "$0")
[ -s "$A/token" ] || exit 0
CA=; [ -s "$A/ca.crt" ] && CA=$A/ca.crt
S=$(echo "$2" | tr -cd 'A-Za-z0-9._ -' | tr ' ' '+') # o wget nao codifica o que envia
W=nao; [ "$3" = apaga ] && W=sim
M=; [ -n "$MOTIVO" ] && M=$(echo "$MOTIVO" | tr '\n\t' '; ' | tr -cd 'A-Za-z0-9._:/;, -' | cut -c1-400)
P=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null)
mais() { echo "$1" | tr ' ' '+'; } # o wget nao codifica o que envia
for i in 1 2 3; do
  if command -v curl >/dev/null 2>&1; then
    R=$(curl -s -m 10 ${CA:+--cacert "$CA"} -H "Authorization: Bearer $(cat "$A/token")" --data-urlencode "etapa=$1" --data-urlencode "serie=$2" --data-urlencode "apaga=$W" --data-urlencode "partida=$P" --data-urlencode "disco=$D_ID" --data-urlencode "modelo=$D_MODELO" --data-urlencode "tamanho=$D_BYTES" --data-urlencode "vazio=$D_VAZIO" --data-urlencode "motivo=$M" '{{SINAL}}' 2>/dev/null)
  else
    R=$(wget -q -T 10 -O - ${CA:+--ca-certificate="$CA"} --header="Authorization: Bearer $(cat "$A/token")" --post-data="etapa=$1&serie=$S&apaga=$W&partida=$P&disco=$(mais "$D_ID")&modelo=$(mais "$D_MODELO")&tamanho=$D_BYTES&vazio=$D_VAZIO&motivo=$(mais "$M")" '{{SINAL}}' 2>/dev/null)
  fi
  [ -n "$R" ] && { echo "$R"; exit 0; }
  sleep 4
done
exit 0
`

// failScript roda quando o instalador para com erro: conta ao patchd as últimas linhas que ele escreveu sobre isso. O que fala de senha ou de token fica de fora.
const failScript = `#!/bin/sh
# O instalador parou com erro: conta ao patchd o que ele escreveu, sem nada que fale de senha.
A=$(dirname "$0")
MOTIVO=$1
for f in /var/log/installer/curtin-install.log /var/log/installer/subiquity-server-debug.log /tmp/anaconda.log /tmp/packaging.log /tmp/storage.log /tmp/program.log /var/log/syslog; do
  [ -s "$f" ] || continue
  L=$(tail -n 400 "$f" 2>/dev/null | grep -i -e error -e fail -e fatal -e 'no space' -e 'not found' | grep -v -i -e passw -e senha -e token -e secret -e crypt -e authoriz -e '[$][0-9y]' -e patchd_ | tail -n 2 | cut -c1-180)
  [ -n "$L" ] && MOTIVO="$MOTIVO
$L"
done
export MOTIVO
sh "$A/sinal.sh" falhou "$(cat /sys/class/dmi/id/product_serial 2>/dev/null)" >/dev/null
exit 0
`

// watchScript é o do Debian, que não chama ninguém quando falha: o menu dele escreve no registro, e daqui se lê. Termina sozinho com o instalador.
const watchScript = `#!/bin/sh
# O instalador do Debian nao avisa quando um passo falha: o menu dele escreve no registro, e daqui se le.
A=$(dirname "$0"); N=0
while sleep 20; do
  L=$(grep 'main-menu.*failed with error code' /var/log/syslog 2>/dev/null | tail -n 1)
  [ -n "$L" ] || continue
  # O passo que o proprio menu refaz e da certo nao interessa: so se conta o que continua sendo o ultimo dois minutos depois.
  [ "$L" = "$ANTES" ] || { ANTES=$L; N=0; continue; }
  N=$((N + 1)); [ $N = 6 ] || continue
  [ -e /target/usr/lib/patchd-primeira-partida ] || sh "$A/falhou.sh" "passo${L##*Configuring}"
done
`

// stopScript: ler a série e parar com um aviso, no sh de cada instalador.
const stopScript = `arruma() { tr 'abcdefghijklmnopqrstuvwxyz' 'ABCDEFGHIJKLMNOPQRSTUVWXYZ' | tr -s ' \t\n' ' ' | sed 's/^ //; s/ $//'; }
# mostra: o aviso na tela, em $1, $2 e $3. No instalador do Debian, quem manda na tela e o debconf: o aviso sai pela janela dele, e so volta quando alguem continua.
mostra() {
  { echo; echo; echo "  $1"; echo; echo "  $2"; echo; echo "  $3"; echo; } > /tmp/patchd-aviso
  for t in /dev/tty8 /dev/tty1 /dev/console; do cat /tmp/patchd-aviso > $t 2>/dev/null; done
  chvt 8 2>/dev/null
  cat /tmp/patchd-aviso >&2
  if command -v debconf-loadtemplate >/dev/null 2>&1; then
    printf 'Template: patchd/aviso\nType: error\nDescription: %s\n %s\n .\n %s\n' "$1" "$2" "$3" > /tmp/patchd.templates
    debconf-loadtemplate patchd /tmp/patchd.templates
    [ -n "$JANELA" ] || { JANELA=1; . /usr/share/debconf/confmodule; }
    db_fset patchd/aviso seen false; db_input critical patchd/aviso; db_go
  fi
}
para() {
  while :; do
    mostra "$1" "$2" "Nada foi apagado agora. Desligue, tire o pen drive e {{CONFIRA}}."
    [ -n "$JANELA" ] && sleep 1 || sleep 60
  done
}
`

// checkScript roda antes de o instalador tocar no disco, no sh de cada um (dash, bash ou busybox). Se não for o computador da ficha, avisa numa
// tela própria e espera ser desligado: nada foi apagado.
const checkScript = `#!/bin/sh
# Confere se este e o computador da ficha, antes de tocar no disco.
{{COMUM}}A=$(dirname "$0")
CERTA='{{SERIE}}'
SERIE=$(cat /sys/class/dmi/id/product_serial 2>/dev/null | arruma)
if [ -n "$CERTA" ] && [ "$SERIE" != "$CERTA" ]; then
  sh "$A/sinal.sh" outro-computador "$SERIE" >/dev/null
  para "ESTE NAO E O COMPUTADOR DA FICHA {{FICHA}}." "A ficha e do {{NOME}}, de serie $CERTA. Este computador diz: ${SERIE:-nada}."
fi
# rede: por que o servidor pode nao estar respondendo, com o que da para ver daqui.
rede() {
  IP=$(ip addr 2>/dev/null | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | grep -v -e '^127\.' -e '^169\.254\.' | head -n 1)
  VIA=$(ip route 2>/dev/null | sed -n 's/^default via \([^ ]*\).*/\1/p' | head -n 1)
  if [ -z "$IP" ] && command -v ip >/dev/null 2>&1; then
    echo "Este computador nao recebeu endereco de rede: confira o cabo e a tomada."
  elif [ "$(date +%s)" -lt {{FEITO}} ] 2>/dev/null; then
    echo "O relogio deste computador marca $(date +%d/%m/%Y), e por isso o certificado do servidor e recusado. Acerte a data na BIOS."
  else
    echo "Este computador tem o endereco ${IP:-?}, e sai por ${VIA:-nenhum roteador}. Veja se {{SERVIDOR}} abre desta rede."
  fi
}
# Pergunta ao servidor. Quem escolhe o disco na tela segue mesmo sem resposta; quem apaga sem perguntar so segue ouvindo que pode, e a permissao vale uma vez.
comeca() {
  ANTES=; TELA=$(cat /sys/class/tty/tty0/active 2>/dev/null)
  while :; do
    R=$(sh "$A/sinal.sh" comecou "$SERIE" $1)
    case $R in
    pode) [ -n "$ANTES" ] && chvt "${TELA#tty}" 2>/dev/null; exit 0 ;;
    nao) para "A FORMATACAO NAO ESTA MAIS AUTORIZADA." "Ela venceu ou foi desfeita, ou ha um pen drive mais novo desta ficha. Baixe os arquivos de novo no painel." ;;
    repetida) set -- "$1" "ESTE PEN DRIVE JA APAGOU ESTE COMPUTADOR UMA VEZ." "Se a instalacao terminou, tire o pen drive e ligue de novo. Para apagar e instalar outra vez, libere na ficha {{FICHA}}." ;;
    disco) set -- "$1" "O DISCO NAO E O QUE SE ESPERAVA NESTE COMPUTADOR." "Este e: ${D_MODELO:-sem modelo}, $((D_BYTES / 1000000000)) GB. Confira o computador; se o disco foi trocado, libere na ficha {{FICHA}}." ;;
    *) [ "$1" = apaga ] || exit 0
       set -- "$1" "O SERVIDOR DO PATCHD NAO RESPONDE." "$(rede) Para instalar sem rede, baixe os arquivos com o disco escolhido na tela." ;;
    esac
    [ "$ANTES" = "$2 $3" ] && ! command -v debconf-loadtemplate >/dev/null 2>&1 || mostra "$2" "$3" "Nada foi apagado agora. Ele pergunta de novo sozinho, e segue quando puder."
    ANTES="$2 $3"
    sleep 10
  done
}
# O prazo, pelo relogio do computador, com um dia de folga: vale tambem quando nao ha rede para perguntar.
if [ "$(date +%s)" -gt {{LIMITE}} ] 2>/dev/null; then
  para "A AUTORIZACAO PARA FORMATAR VENCEU." "O relogio deste computador marca $(date +%d/%m/%Y). Se ele esta certo, peca outra autorizacao na ficha {{FICHA}} e baixe os arquivos de novo; se nao, acerte a data na BIOS."
fi
[ "$1" = um-disco ] || comeca
# Um disco interno so: com dois, quem escolhe e uma pessoa.
N=0; DISCO=
for d in /sys/block/*; do
  n=${d##*/}
  case $n in loop* | ram* | zram* | sr* | fd* | dm-* | md* | nbd* | mtd* | mmcblk*boot* | mmcblk*rpmb*) continue ;; esac
  [ "$(cat "$d/removable" 2>/dev/null)" = 1 ] && continue
  [ "$(cat "$d/size" 2>/dev/null)" -gt 0 ] 2>/dev/null || continue
  case $(readlink -f "$d") in */usb[0-9]*) continue ;; esac
  N=$((N + 1)); DISCO=/dev/$n
done
[ "$N" = 0 ] && { MOTIVO="nenhum disco interno" sh "$A/sinal.sh" parou "$SERIE" >/dev/null; para "O INSTALADOR NAO ENXERGA NENHUM DISCO INTERNO." "Na configuracao da placa, procure VMD, RST ou RAID e mude para AHCI (ou NVMe). O disco pode tambem estar com defeito."; }
[ "$N" = 1 ] || { MOTIVO="$N discos internos" sh "$A/sinal.sh" parou "$SERIE" >/dev/null; para "NAO DA PARA APAGAR SEM PERGUNTAR." "Este computador tem $N discos internos. Baixe os arquivos de novo com o disco escolhido na tela."; }
echo "$DISCO" > /tmp/patchd-disco
# Qual disco e: o que o fabricante gravou nele, o modelo, o tamanho, e se ha algo no comeco dele.
B=/sys/block/${DISCO#/dev/}
limpa() { tr -cd 'A-Za-z0-9._ -' | tr -s ' ' | sed 's/^ //; s/ $//' | cut -c1-100; }
D_ID=; for f in wwid device/wwid device/serial; do [ -n "$D_ID" ] || D_ID=$(cat "$B/$f" 2>/dev/null | limpa); done
D_MODELO=$(cat "$B/device/model" 2>/dev/null | limpa)
D_BYTES=$(($(cat "$B/size") * 512))
D_VAZIO=nao; I=$(dd if="$DISCO" bs=1024 count=1024 2>/dev/null | wc -c)
[ "$I" = 1048576 ] && [ "$(dd if="$DISCO" bs=1024 count=1024 2>/dev/null | tr -d '\000' | wc -c)" = 0 ] && D_VAZIO=sim
export D_ID D_MODELO D_BYTES D_VAZIO
comeca apaga
`

// firstDir: onde o pacote do agente espera a primeira partida do sistema novo. Instalá-lo ainda dentro do instalador registraria um computador
// que não existe: a identidade do sistema só nasce na primeira partida.
const firstDir = "/usr/lib/patchd-primeira-partida"

// agentScript põe o pacote e a unidade da primeira partida no sistema recém-instalado: agente.sh <raiz do sistema novo> <nome na rede>.
const agentScript = `#!/bin/sh
# Deixa o agente pronto para se instalar na primeira partida do sistema novo. $1: onde ele esta montado; $2: o nome na rede.
A=$(dirname "$0"); R=$1; D=` + firstDir + `
erro() { echo "patchd: $1"; sh "$A/falhou.sh" "agente: $1"; exit 1; }
[ -d "$R/etc/systemd/system" ] || erro "nao achei o sistema novo em $R"
mkdir -p "$R$D" && chmod 0700 "$R$D" || erro "nao deu para gravar no sistema novo"
cp "$A/agente.{{FORMATO}}" "$R$D/agente.{{FORMATO}}" && chmod 0600 "$R$D/agente.{{FORMATO}}" || erro "nao deu para copiar o agente"
cp "$A/primeira-partida.sh" "$R$D/instalar.sh" && chmod 0755 "$R$D/instalar.sh" || erro "nao deu para copiar a primeira partida"
cp "$A/primeira-partida.service" "$R/etc/systemd/system/patchd-primeira-partida.service" && chmod 0644 "$R/etc/systemd/system/patchd-primeira-partida.service" || erro "nao deu para copiar a unidade da primeira partida"
mkdir -p "$R/etc/systemd/system/multi-user.target.wants"
ln -sf /etc/systemd/system/patchd-primeira-partida.service "$R/etc/systemd/system/multi-user.target.wants/patchd-primeira-partida.service"
[ -s "$R/etc/hostname" ] || echo "$2" > "$R/etc/hostname"
# Com o SELinux, os arquivos postos daqui precisam do rotulo do sistema novo.
C=/etc/selinux/targeted/contexts/files/file_contexts
if [ -f "$R$C" ] && [ -x "$R/usr/sbin/setfiles" ]; then
  chroot "$R" /usr/sbin/setfiles -F $C $D /etc/hostname /etc/systemd/system/patchd-primeira-partida.service /etc/systemd/system/multi-user.target.wants >/dev/null 2>&1
fi
sh "$A/sinal.sh" copiado >/dev/null
echo "patchd: o agente se instala na primeira partida"
exit 0
`

const firstUnit = `[Unit]
Description=Instala o agente da equipe de TI (patchd) na primeira partida
Wants=network-online.target
After=network-online.target
ConditionPathExists=` + firstDir + `/instalar.sh

[Service]
Type=oneshot
ExecStart=/bin/sh ` + firstDir + `/instalar.sh
TimeoutStartSec=30min

[Install]
WantedBy=multi-user.target
`

// firstScript instala o pacote e some. O gerenciador de pacotes pode estar ocupado na primeira partida: por isso as tentativas.
const firstScript = `#!/bin/sh
# Instala o agente da equipe de TI, uma vez, na primeira partida, e se remove. O registro: journalctl -u patchd-primeira-partida
D=` + firstDir + `
cd "$D" || exit 0
i=0
until {{COMANDO}}; do
  i=$((i + 1))
  [ $i -ge 40 ] && exit 1
  sleep 20
done
systemctl disable patchd-primeira-partida.service
rm -f /etc/systemd/system/patchd-primeira-partida.service
cd / && rm -rf "$D"
exit 0
`

func safeInShell(s string) bool {
	return !strings.ContainsAny(s, "'\"\\$`\r\n{}") && strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

func (k Kit) readme() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("PEN DRIVE DE INSTALAÇÃO: %s (ficha nº %d)", k.Answer.Computer, k.Order)
	p("")
	p("Este pacote NÃO tem o Linux dentro. Ele responde às perguntas do instalador e põe o agente do patchd.")
	p("")
	p("1. Faça o pen drive de instalação com a ISO:")
	p("   %s", k.Image)
	if k.Source != "" {
		p("   Onde está: %s", k.Source)
	}
	if k.SHA256 != "" {
		p("   SHA-256 da ISO: %s", k.SHA256)
	}
	k.instructions(p)
	p("4. Confira o equipamento: tombo %s, série %s.", or(k.Tombo, "não informado"), or(k.Serial, "não informada"))
	if k.Serial != "" {
		p("   Se não for o computador da ficha, o instalador para antes de tocar no disco e avisa.")
	}
	if k.Answer.WipeOnlyDisk {
		p("   ATENÇÃO: o disco interno é APAGADO INTEIRO, sem perguntar. Com mais de um disco, a instalação para e avisa.")
		p("   Isso vale UMA VEZ, e com o computador na rede: antes de apagar, ele pergunta ao servidor. Para apagar de novo, ou se o")
		p("   disco foi trocado, libere na ficha.")
	} else {
		p("   Escolha na tela o disco e a partição. O que estiver nela é apagado.")
	}
	p("5. Espere. O computador reinicia, volta com o nome %s e instala o agente sozinho; a ficha percebe quando ele falar com o servidor.", k.Answer.Computer)
	p("")
	if k.Answer.Account != "" {
		p("Conta de administrador (sudo): %s", k.Answer.Account)
		p("Senha: %s", k.Password)
		p("")
		p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem a senha acima e o token que registra este computador.")
	} else {
		p("O instalador vai pedir para criar a primeira conta.")
		p("")
		p("GUARDE ESTE PEN DRIVE COMO UMA SENHA: ele tem o token que registra este computador.")
	}
	if k.Expiry != "" {
		p("A autorização para formatar vale até %s.", k.Expiry)
	}
	p("Depois de usar, apague o que copiou: com esses arquivos, o pen drive só serve para este computador.")
	return strings.ReplaceAll(b.String(), "\n", "\r\n")
}

// instructions: como se faz o pen drive de cada instalador.
func (k Kit) instructions(p func(string, ...any)) {
	switch k.Answer.Family {
	case Ubuntu:
		p("2. Formate um SEGUNDO pen drive em FAT32, com o rótulo CIDATA, e copie para a raiz dele tudo o que está neste pacote.")
		p("   O instalador do Ubuntu procura esse rótulo sozinho.")
		p("3. Ligue o computador com os dois pen drives, pelo de instalação. Quando ele perguntar \"Continue with autoinstall?\", responda yes.")
	case Kickstart:
		p("2. Formate um SEGUNDO pen drive em FAT32, com o rótulo OEMDRV, e copie para a raiz dele tudo o que está neste pacote.")
		p("   O instalador do Fedora e do RHEL procura esse rótulo sozinho. Use a ISO de DVD ou a de rede (netinst): a \"Live\" não lê respostas.")
		p("3. Ligue o computador com os dois pen drives, pelo de instalação.")
	case Debian:
		p("2. O pen drive precisa aceitar arquivos: grave a ISO no modo \"ISO\" do Rufus (FAT32), ou copie o conteúdo dela para um pen drive em FAT32.")
		p("   Copie tudo o que está neste pacote para a RAIZ dele, trocando o boot\\grub\\grub.cfg pelo daqui.")
		p("3. Ligue o computador por ele, em UEFI. O menu tem uma linha só, a deste computador.")
	}
	if m := k.Answer.Mirror; m != "" {
		p("   Os pacotes vêm do espelho %s: o computador precisa de rede com ele.", m)
	}
}

func or(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

type file struct {
	name string
	data string
}

// files são os arquivos do pacote.
func (k Kit) files() ([]file, error) {
	if err := k.Answer.Validate(); err != nil {
		return nil, err
	}
	switch {
	case len(k.Agent) == 0 || k.Format != "deb" && k.Format != "rpm":
		return nil, errors.New("o pacote precisa do instalador do agente")
	case !safeInShell(k.Serial):
		return nil, errors.New("o número de série tem um caractere que o instalador não entende")
	case k.Answer.WipeOnlyDisk && k.Signal == "":
		return nil, errors.New("sem o endereço do servidor, o pen drive não tem a quem perguntar, e não pode apagar o disco sem perguntar")
	case k.Answer.WipeOnlyDisk && k.Serial == "":
		return nil, errors.New("sem o número de série, o pen drive não confere o computador, e não pode apagar o disco sem perguntar")
	}
	limit := int64(1) << 40
	if !k.Until.IsZero() {
		limit = k.Until.Add(24 * time.Hour).Unix()
	}
	install := "dpkg -i ./agente.deb"
	if k.Format == "rpm" {
		install = "dnf -y --disablerepo='*' install ./agente.rpm"
	}
	stop := strings.ReplaceAll(stopScript, "{{CONFIRA}}", fmt.Sprintf("confira a ficha %d", k.Order))
	fill := strings.NewReplacer("{{COMUM}}", stop, "{{SERIE}}", k.Serial, "{{NOME}}", k.Answer.Computer, "{{FICHA}}", fmt.Sprint(k.Order), "{{FORMATO}}", k.Format, "{{COMANDO}}", install, "{{SINAL}}", k.Signal, "{{SERVIDOR}}", k.server(), "{{FEITO}}", fmt.Sprint(k.At.Add(-24*time.Hour).Unix()), "{{LIMITE}}", fmt.Sprint(limit), "{{ESPELHO}}", k.Answer.mirror()).Replace
	files := []file{{folder + "/LEIA-ME.txt", "\ufeff" + k.readme()}, {folder + "/" + wholeScript, fill(checkWhole)}, {folder + "/confere.sh", fill(checkScript)}, {folder + "/sinal.sh", fill(signalScript)}, {folder + "/agente.sh", fill(agentScript)}, {folder + "/falhou.sh", failScript},
		{folder + "/primeira-partida.sh", fill(firstScript)}, {folder + "/primeira-partida.service", firstUnit}, {folder + "/agente." + k.Format, string(k.Agent)}}
	if k.Signal != "" {
		if !safeInShell(k.Signal) {
			return nil, errors.New("o endereço do servidor tem um caractere que o instalador não entende")
		}
		files = append(files, file{folder + "/token", k.Token})
		if len(k.CA) > 0 {
			files = append(files, file{folder + "/ca.crt", string(k.CA)})
		}
	}
	switch k.Answer.Family {
	case Ubuntu:
		files = append(files, file{"user-data", k.Answer.ubuntu()}, file{"meta-data", fmt.Sprintf("instance-id: patchd-ficha-%d\n", k.Order)})
	case Kickstart:
		files = append(files, file{"ks.cfg", k.Answer.kickstart()})
		if k.Answer.Mirror != "" {
			files = append(files, file{folder + "/espelho.sh", fill(mirrorCheck)})
		}
	case Debian:
		files = append(files, file{folder + "/vigia.sh", watchScript}, file{"preseed.cfg", k.Answer.debian()}, file{"boot/grub/grub.cfg", k.Answer.debianMenu(k.Arch)})
	}
	return append(files, file{folder + "/" + wholeList, list(files)}), nil
}

// Put põe o agente no pacote.
func (k *Kit) Put(agent []byte) { k.Agent = agent }

// Preview devolve os arquivos do pacote em texto, para se ler antes de gerar. O agente fica de fora.
func (k Kit) Preview() (out [][2]string, err error) {
	k.Agent = []byte("-")
	files, err := k.files()
	for _, f := range files {
		if f.name != folder+"/agente."+k.Format {
			if f.name == folder+"/"+wholeList { // o agente só existe na hora de gerar
				f.data = strings.Replace(f.data, fmt.Sprintf("%x", sha256.Sum256(k.Agent)), "(o do agente, ao gerar)", 1)
			}
			out = append(out, [2]string{f.name, strings.TrimPrefix(f.data, "\ufeff")})
		}
	}
	return out, err
}

// Write escreve o pacote, um .zip.
func (k Kit) Write(w io.Writer) error {
	files, err := k.files()
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	if err := writeFiles(z, "", files, k.At); err != nil {
		return err
	}
	return z.Close()
}

func writeFiles(z *zip.Writer, dir string, files []file, at time.Time) error {
	for _, f := range files {
		h := &zip.FileHeader{Name: dir + f.name, Method: zip.Deflate, Modified: at}
		if strings.HasPrefix(f.name, folder+"/agente.") && !strings.HasSuffix(f.name, ".sh") {
			h.Method = zip.Store // já vem comprimido
		}
		e, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(e, f.data); err != nil {
			return err
		}
	}
	return nil
}
