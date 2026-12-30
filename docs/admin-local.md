# Senha do administrador local

Quando todos os computadores têm a mesma senha de administrador local, quem a descobre em um entra em todos. E
quando cada um tem uma que ninguém anotou, o suporte fica do lado de fora justamente no dia em que o computador
perde o domínio. O patchd sorteia **uma senha para cada computador**, guarda cifrada e mostra a quem precisa, com
motivo. No Windows, a da conta de fábrica; [nos Macs](#nos-macs) e [nos computadores com Linux](#no-linux), a da conta de suporte que você
escolher.

## Usar

Na página do computador, aba **Segurança › Senha do administrador local** (só o admin):

- **Trocar:** o servidor sorteia e guarda, e só então manda. O computador troca no próximo contato.
- **Revelar:** pede o motivo (o número do chamado). Fica na auditoria e vira aviso de ação sensível. A que alguém viu não vale
  para sempre: **a senha é trocada sozinha em 5 minutos ou em 8 horas**, como você escolher ao lado do botão. No Mac, que não tem a Tela remota,
  já vêm escolhidos os 5 minutos; nos outros, as 8 horas. A conta continua ligada.
- **Na Tela remota:** a senha fica borrada em cima da imagem, e um clique a exibe, sem pedir outro motivo. Ela é trocada
  **5 minutos depois** ([como usar](tela-remota.md#9-a-senha-do-administrador-na-sessão)). No Windows, a conta de fábrica que estiver desligada
  é [ligada só nesse tempo](tela-remota.md#a-conta-desligada-do-windows).

A hora da troca fica no banco: vale também se o servidor reiniciar. Vista duas vezes, vale a hora mais cedo. Computador desligado na
hora troca quando voltar a falar com o servidor. Se a troca falhar, o patchd tenta de novo em 5 minutos, e depois cada vez mais devagar,
até uma vez por dia.

No login do Windows, escreva `.\` antes do nome da conta. A senha tem o formato `abCD-2efg-HJ3k-mnpq`, com os
hífens, sem letras e números que se confundem.

## Trocar no parque

Configuração › Parâmetros › Segurança dos dispositivos › **Trocar a senha do administrador local**
(`PATCHD_ADMIN_LOCAL_DIAS`): só a pedido (padrão), ou a cada 7, 30 ou 60 dias. Com um prazo, o servidor troca a de
todos os Windows ligados (e dos Macs e dos computadores com Linux, se houver conta de suporte escolhida), até 300 por hora.

**Antes de escolher um prazo:**

1. Procure serviços, tarefas agendadas e scripts que usem essa conta: eles param quando a senha muda.
2. Troque a de alguns computadores pelo botão, revele e entre com ela.
3. Confira que a chave de guarda (`PATCHD_BIOS_ESCROW_KEY_FILE`, a mesma da senha da BIOS) está no backup. **Sem ela,
   nenhuma senha guardada abre.**

## Nos Macs

O Mac não tem uma conta de administrador de fábrica. O costume é criar uma igual em todos, com a mesma senha, e o risco é o
mesmo do Windows.

1. Escolha a conta em Configuração › Parâmetros › Segurança dos dispositivos › **Conta de suporte dos Macs**
   (`PATCHD_ADMIN_LOCAL_MAC`), pelo nome curto: `suporte`, por exemplo. **Nunca a de uma pessoa.**
2. Na página de um Mac, aba Segurança, clique em **Cuidar da conta suporte neste Mac**.

| Naquele Mac | O que acontece |
|---|---|
| a conta não existe | é criada, administradora, com a senha sorteada |
| existe, é administradora e não abre o disco | o patchd assume: a senha de hoje deixa de valer |
| existe, é administradora e **abre o disco** (tem o token seguro) | o patchd assume com a senha de hoje: veja abaixo |
| existe, e não é administradora | recusa: pode ser de uma pessoa |
| está com a sessão aberta | recusa; peça de novo depois |

### Assumir a conta que já existe em todos

É o caso mais comum: a TI criou a mesma conta em todos os Macs, com a mesma senha, e ela abre o disco. O macOS só troca a senha
dela com a de hoje. Diga-a ao patchd uma vez, em **Computadores › Macs**, no quadro *Conta de suporte dos Macs*:

1. **Guardar a senha de hoje.** Ela fica cifrada na guarda, não volta a aparecer e só serve para a primeira troca de cada Mac.
2. **Assumir a conta nos marcados**, até 200 por clique. A lista mostra quem falta, com o serial, a pessoa e quando o Mac se
   registrou. **Deixe marcados só os que você reconhece:** a senha de hoje vai, cifrada, para cada um, e quem controla o Mac
   consegue lê-la. O registrado há menos de 7 dias vem desmarcado, porque quem copia um instalador consegue registrar um Mac que
   não existe. Por isso a senha de hoje nunca vai sozinha, nem com a troca automática ligada. Cada Mac faz a troca no próximo contato, fica com uma senha só dele e
   **continua abrindo o disco**. Com isso, o patchd liga o [FileVault](filevault.md) a distância e
   [atualiza o Mac com Apple Silicon](macos.md#apple-silicon-sem-ninguém-na-frente) sem depender da pessoa.
3. Todos trocados? **Apague a senha de hoje**, no mesmo quadro.

É um Mac só, ou a senha dele é outra? Escreva-a na aba Segurança daquele Mac, ao lado do botão de cuidar da conta.

Se a senha não for a daquele Mac, nada muda nele: a troca falha, e o quadro diz. **Ninguém sabe a senha de hoje?** Tire o token
da conta, no Terminal daquele Mac, com outra que também o tenha, e peça a troca no painel:

```bash
sudo sysadminctl -secureTokenOff suporte -password - -adminUser OUTRA_CONTA -adminPassword -
```

O comando pede duas senhas, nesta ordem: a da OUTRA_CONTA e a da conta suporte.

### A conta que não abre o disco

A que o patchd cria nasce sem o token seguro, e a que o perdeu também não o tem. Ela instala programa e muda ajuste, mas não abre
o disco ao ligar nem autoriza a atualização do macOS no Apple Silicon. Se precisar disso, revele a senha no painel e dê o token, no
Terminal daquele Mac. As senhas são pedidas na mesma ordem, e as próximas trocas mantêm o token:

```bash
sudo sysadminctl -secureTokenOn suporte -password - -adminUser OUTRA_CONTA -adminPassword -
```

### No dia a dia

Precisa do administrador no meio de um atendimento? Na aba **Segurança** do Mac, escreva o motivo e clique em **Revelar**, com *trocar em 5
minutos*. Se a conta de suporte estiver com a sessão aberta no Mac quando a hora chegar, a troca espera: saia da sessão, e o patchd tenta de novo.

A conta aparece na tela de entrada do Mac, de propósito: quem usa o computador vê que ela existe. Em *Administradores locais*, na
segurança dos dispositivos, ela não conta como fora do esperado.

Trocou a conta no parâmetro? A nova é criada na próxima troca. A de antes continua no Mac, com a última senha dela no quadro:
apague-a quando não precisar mais.

## No Linux

O Linux também não tem um administrador de fábrica igual ao do Windows. Em uns, a instalação pede uma senha para o `root`; em outros, a TI cria
uma conta. Nos dois casos, ela costuma ser a mesma em todos.

1. Escolha a conta em Configuração › Parâmetros › Segurança dos dispositivos › **Conta de suporte dos computadores com Linux**
   (`PATCHD_ADMIN_LOCAL_LINUX`): um nome, como `suporte`, ou `root`. **Nunca a de uma pessoa.**
2. Em **Computadores › Linux**, no quadro *Conta de suporte*, clique em **Cuidar da conta nos que faltam**, até 200 por clique. Para um só, use o
   botão da aba Segurança dele.

| Naquele computador | O que acontece |
|---|---|
| a conta não existe | é criada, administradora (no grupo `sudo` ou `wheel`), com a senha sorteada |
| existe e é administradora | o patchd assume: a senha de hoje deixa de valer. Ninguém precisa dizer qual é |
| é o `root` | ganha a senha sorteada, mesmo onde nasceu sem nenhuma, como no Ubuntu |
| existe, e não é administradora | recusa: pode ser de uma pessoa |
| é uma conta do domínio | recusa: a senha dela não é deste computador |
| não tem o `sudo` | recusa; instale-o, ou escolha o `root` |
| é um openSUSE, e a conta já existe | recusa: lá, o `sudo` pede a senha do `root` a todos. Escolha o `root`, ou um nome que ainda não exista |

**Usar na mesa da pessoa, sem fechar nada dela:**

- **Numa janela que pede um administrador**, digite a senha revelada. Se houver uma lista de contas, escolha *Suporte de TI*. No GNOME e no
  Cinnamon não há lista: a janela já pede a da conta de suporte, mesmo que o computador tenha outro administrador.
- **A pessoa também é administradora?** Aí a janela pede a senha dela, como sempre.
- **No terminal**, `su - suporte`, e depois `sudo`. Com o `root`, só `su -`.
- **O computador não abre a área de trabalho?** `Ctrl` `Alt` `F3` leva a uma tela de texto, onde a conta entra. No modo de emergência, o
  sistema pede a senha do `root`: é a melhor razão para escolher o `root`.

A conta aparece na tela de entrada, como a dos Macs, e não conta como administrador fora do esperado. Se o acesso por SSH com senha estiver
ligado no computador, ela entra também por ele; o `root`, de fábrica, não.

### Se alguém mexer na conta

Quem tem `sudo` para montar o próprio ambiente também consegue mudar a senha do `root` ou da conta de suporte, e a equipe perde o acesso. O agente
confere a conta a cada minuto. Se a senha mudou, se a conta foi bloqueada ou apagada, ou se perdeu o `sudo`:

1. O computador conta ao servidor em cerca de um minuto, e o servidor pede uma senha nova na mesma resposta. Ela vai para a guarda, e a conta volta
   a administrar, com o mesmo número, o mesmo terminal e sem o bloqueio.
2. **A conta da pessoa e o `sudo` dela não mudam.** Nada aparece na tela.
3. O caso fica na aba **Segurança** do computador, no quadro *Conta de suporte* de **Computadores › Linux**, na auditoria e no SIEM, e vai para o
   canal, no aviso **computadores menos protegidos** ([telegram.md](telegram.md)). O aviso espera até 10 minutos, para já dizer se foi consertado.

**O freio.** Na quarta vez em 7 dias, no mesmo computador, o patchd para de consertar e só avisa: aí é caso de conversa. **Trocar agora**, na aba
Segurança, conserta quando você quiser. Um conserto que não dá é tentado de novo em 15 minutos, depois em 1 hora, 4 horas, e uma vez por dia.

Para só avisar, sem consertar: Configuração › Parâmetros › Segurança dos dispositivos › **Se mexerem na conta de suporte dos Linux**
(`PATCHD_ADMIN_LOCAL_PROTEGER`).

**Prefira uma conta só da TI, como `suporte`, ao `root`.** O `root` é a conta que os guias da internet mandam mudar; numa conta à parte, quase
ninguém mexe sem querer.

**Quem já tem a senha na guarda** só passa a ser conferido depois de uma troca feita pelo agente desta versão. O quadro da página Linux diz quantos
faltam, e o mesmo botão resolve.

**O que isto não faz:**

- Não impede. Quem tem `sudo` completo pode tudo, até parar o agente: aí vale o aviso de computador ligado sem o agente. Para impedir, a pessoa não
  pode ter `sudo` permanente: veja o [administrador por um tempo](admin-temporario.md).
- Não diz quem mexeu, só o que mudou e quando foi visto.
- Vale no Linux. No Windows e no Mac, a senha mudada por fora só volta a valer na próxima troca.

## O que cada situação quer dizer

| Situação | |
|---|---|
| vale agora | o computador confirmou a troca |
| trocando | mandada, sem resposta ainda |
| não confirmada | o computador recebeu e não respondeu: pode valer esta ou a anterior. As duas podem ser reveladas, e o servidor troca de novo no dia seguinte |
| não foi posta | o computador recusou ou não apareceu no prazo: a anterior continua |

## Quem fica de fora

- O **controlador de domínio**: nele, essa conta é a do domínio inteiro.
- O computador em que o **LAPS da Microsoft** já cuida da senha: os dois trocariam a senha um do outro.
- Os Macs e os computadores com Linux, enquanto a conta de suporte de cada sistema não for escolhida.

## Como funciona

No Windows, a conta é a de fábrica (RID 500), com o nome que tiver. Se estiver desligada, ganha a senha e **continua
desligada**, menos durante um atendimento pela Tela remota: aí outro job (`admin-local-ligar`) a liga, e o agente a desliga na troca da senha
ou no fim do prazo. O prazo fica na pasta do agente (`admin-local-ligada.json`), e a desinstalação dele também a desliga. A senha viaja num job assinado, fechada para a chave daquele computador: não aparece no banco, no
caminho nem em log nenhum. O agente só aceita senhas no formato do sorteio, então o job não serve para pôr uma
senha escolhida por alguém. No banco (`local_admin_passwords`, migrações 0125 e 0136) fica só o envelope.

No Mac, o pedido diz a conta e leva também a senha de antes, fechada do mesmo jeito. O agente a passa ao macOS pela entrada do
comando, nunca pelos argumentos, que qualquer pessoa daquele Mac poderia ler. A senha de hoje, a que você guarda para assumir a
conta em todos, fica no banco só fechada (`mac_support_passwords`, migração 0138), e só o servidor a abre, na hora de pedir a
troca.

No Linux, a senha passa ao `chpasswd` pela entrada dele, fora das proteções do serviço do agente. Depois, o agente confere que a conta mudou e
pergunta ao PAM se a senha nova abre; se ele disser que não, o quadro avisa. Uma regra do polkit (`/etc/polkit-1`) põe a conta de suporte no
começo da lista de administradores, para quem não é um deles; o que o computador já aceitava continua valendo.

Para saber se mexeram na conta, o agente guarda, na pasta dele (`admin-local-suporte.json`, só para o `root`), um resumo (SHA-256) da linha da conta em
`/etc/shadow`, e nunca a senha. As ocorrências ficam em `support_incidents` (migração 0178).

A máquina aposentada com uma senha guardada não pode ser excluída: ela ainda abre o computador.
