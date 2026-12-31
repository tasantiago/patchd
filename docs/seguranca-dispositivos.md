# Segurança dos dispositivos

As atualizações em dia não bastam: um notebook sem cifra, um firewall desligado "para testar" ou
uma conta de pessoa no grupo de administradores deixam a máquina exposta com o compliance em 100%.
O agente lê essas proteções e o patchd diz, por computador e no parque, o que está aberto, qual é
o risco e como fechar.

- **Proteção › Segurança dos dispositivos** (`/painel/seguranca`): quantos computadores em cada
  situação, uma linha por conferência (clique no número para ver quais), a lista com busca, o CSV
  e as máquinas que **pioraram** nos últimos 7 dias.
- **Aba Segurança** de cada máquina: o que corrigir e como, os administradores, os discos, o
  antivírus e o histórico das mudanças.

É outra pergunta, separada: **não muda o compliance nem a pontuação do Shield**.

## As conferências

| Conferência | Windows | Linux | macOS | Quando não está em ordem |
|---|---|---|---|---|
| Cifra do disco | BitLocker | LUKS (também sob LVM) | FileVault | **grave** no notebook, atenção no de mesa; não se aplica na máquina virtual |
| Firewall | os três perfis (a política vence) | firewalld, ufw, nftables | Firewall do macOS | grave |
| Antivírus | Central de Segurança e Defender | — | — | grave |
| Assinaturas do antivírus | assinaturas de até 7 dias | — | — | atenção |
| Administradores locais | grupo Administradores | sudo, wheel, UID 0 | grupo admin | atenção |
| Início suspeito | registro, pasta Inicializar, tarefas, Winlogon | cron, systemd, autostart | launchd | atenção |
| Tentativas de senha | log de segurança (evento 4625) | SSH, no journal | — | atenção; grave se vem de outro computador, 100 vezes ou mais, ou em várias contas |
| Contas sem senha | — | `/etc/shadow` | — | grave |
| Logon automático | Winlogon, e se a senha está gravada em texto | GDM, LightDM, SDDM | tela de login | grave |
| Conta convidado | sim | — | sim | atenção |
| Acesso remoto | RDP com NLA | root pelo SSH com senha | Login Remoto | grave |
| SMBv1 | sim | — | — | grave |
| Controle de Conta de Usuário | sim | — | — | grave |
| Senha na memória (WDigest) | sim | — | — | grave |
| SELinux ou AppArmor | — | sim | — | atenção |
| Proteções do macOS (SIP, Gatekeeper) | — | — | sim | grave |
| Secure Boot | do inventário | — | — | atenção |
| Bloqueio por inatividade | política da máquina, até 15 min | — | — | atenção |

A aba mostra ainda, sem contar como problema: LAPS, LSASS protegido, RDP e SSH ligados.

**Início suspeito** é um programa que volta sozinho depois do reinício e que: roda de uma pasta
temporária, de downloads ou pública; chama o PowerShell, o `cmd`, o `mshta` e parecidos com um comando
escondido em base64, para baixar e rodar, ou com um arquivo de pasta temporária; ou troca o que o Windows
abre ao entrar. No cron, só o que baixa e entrega ao shell ou vem em base64. O agente olha a cada 4
horas, só lê, e cobre as senhas dos argumentos. A lista inteira do que inicia sozinho, com o que é
normal, está em [Investigar](investigar.md). Agente anterior a esta versão não mostra a conferência.
É um indício, não um antivírus: um golpe com nome e pasta comuns passa.

**Tentativas de senha** são 20 senhas erradas ou mais, em 24 horas, vindas do mesmo lugar. Pode ser alguém
testando senhas (de fora, ou de um computador já invadido na rede), ou uma senha velha gravada numa unidade
de rede, tarefa ou serviço, que vai travando a conta da pessoa: a aba diz a origem, o caminho e as contas,
e é por ali que se acha de onde vem o bloqueio que sempre volta. A contagem vai arredondada para baixo. O
nome digitado que não é de uma conta existente nunca sai do computador: às vezes é a senha, escrita no
campo errado. Um verificador de vulnerabilidades da própria instituição também aparece; se for o caso,
desligue a conferência nos Parâmetros. No Shield ela não conta: quem é atacado não perde ponto.

**"Sem informação" não é "em ordem".** O que o agente não conseguiu ler aparece assim, e não soma.

## Corrigir

Na aba Segurança da máquina, o achado que tem correção traz o botão (só para o admin); no robô,
`/seguranca NOME`. O que cada uma faz, e o que ficou de fora: [correções rápidas](correcoes-rapidas.md).
O `/seguranca` sem nome mostra o parque: quantos expostos, o que mais expõe e quem piorou em 24 h.

## Evolução

A página mostra quantos computadores tinham problema em cada um dos últimos 30 dias, e a tabela diz
quanto cada conferência melhorou ou piorou no período. Serve para mostrar que uma correção em massa
funcionou, ou que algo está voltando.

O servidor não guarda uma foto por dia: refaz a conta a partir do histórico de mudanças de cada
máquina. Por isso o gráfico só aparece depois da primeira mudança e começa na véspera dela; a máquina
que entrou no meio do período conta, antes disso, como estava na primeira vez; e as conferências
desligadas nos Parâmetros ficam de fora do período inteiro. O relatório da semana, no canal do Telegram,
diz quantos tinham problema grave uma semana antes.

## Configurar

Em **Configuração › Parâmetros › Segurança dos dispositivos**:

- **Administradores esperados** (`PATCHD_SEGURANCA_ADMINS`): quem pode estar no grupo local, por
  exemplo `EXEMPLO\Suporte, EXEMPLO\Domain Admins, administrador`, com `*` no começo ou no fim. Um
  nome sem a barra vale para qualquer domínio. Sem a lista, toda conta de pessoa aparece como
  atenção (grupos e a conta de fábrica, não).
- **Inícios esperados** (`PATCHD_SEGURANCA_INICIO`): os itens suspeitos que são da instituição (um script
  de logon, a tarefa do inventário), pelo nome ou pelo que rodam, com `*` no começo ou no fim.
- **Conferências que não contam** (`PATCHD_SEGURANCA_IGNORAR`): o que a instituição decidiu não
  exigir some da página, da aba, do CSV e dos avisos.

As regras são do servidor: mudam na hora, para todas as máquinas, sem atualizar agente.

### O computador que não falou com o domínio

O grupo Administradores do Windows guarda o número de cada conta (o SID), e o nome o computador
pergunta ao domínio na hora da leitura. Fora da rede, logo depois de ligar ou com a relação de
confiança quebrada, o Windows devolve só `EXEMPLO\`, igual para todos. O servidor não toma isso por
gente nova: mantém os nomes da leitura anterior, diz na aba Segurança que são dela, e não avisa. O
agente novo manda também o SID, e aí quem entrou no grupo nesse meio-tempo aparece e
gera o aviso, com o número no lugar do nome.

Se a observação não some de um computador ligado na rede, a causa está nele: a página
**Diagnóstico** diz se a relação de confiança com o domínio se quebrou.

## Avisos

Com **computadores menos protegidos** marcado (Parâmetros › Telegram › Avisos no canal, já no
padrão; e Notificações, no e-mail, fora do padrão), sai um aviso em até 5 minutos quando a
proteção de um computador cai, aparece um administrador novo, um início suspeito novo ou uma origem nova de senhas erradas. Vão juntos por conferência: uma
política que desliga o firewall do parque sai em uma linha, não em mil.

## No Shield

O critério **Computador protegido** (Shield › Política) usa estas conferências. **Nasce
desligado**: ligue depois que os agentes estiverem atualizados, porque critério sem informação
impede o selo. Fora do prazo (15 dias por padrão), um item grave é não conforme e um de atenção é
parcial. A responsabilidade é da TI: a sequência da pessoa não quebra.

O critério **Antivírus ativo** passou a aceitar o que o próprio Windows informa, quando a política
não lista os serviços do antivírus.

## Como funciona

- O agente (`internal/posturescan`) coleta a cada 4 horas e manda a última coleta em todo
  check-in, dentro do estado; o servidor a tira do estado e a guarda em `machine_posture`.
- Só leitura, e **nunca o valor de uma senha**: do logon automático vai só o fato de ela estar
  gravada; do `/etc/shadow`, só os nomes das contas com o campo vazio.
- Quando algo muda, o servidor compara com o **último resultado conhecido** de cada conferência e
  grava um evento (`machine_posture_events`, 400 dias). A primeira coleta não é mudança; uma
  leitura que falha uma vez, também não.
- As regras são puras, em `internal/posture`.

## Limites conhecidos

- No Windows Server não há Central de Segurança: sem o Defender, o antivírus fica sem informação.
- O firewall do Windows pode ser de outro fabricante (com o do Windows desligado de propósito):
  desligue a conferência, ou trate como exceção.
- O bloqueio por inatividade é o da política da máquina; o protetor de tela de cada usuário não é
  lido.
- No Linux sem firewalld nem ufw, "sem informação": pode haver regras postas por outro programa.
- O BitLocker, a Central de Segurança e um domínio de verdade não foram testados: o CI roda a
  coleta em Windows Server, Ubuntu e macOS.
