# Isolar um computador da rede

*"Abri o anexo e os arquivos estão mudando de nome."* Nessa hora, cada minuto na rede é mais uma pasta
compartilhada perdida. **Isolar da rede** corta o computador de tudo, menos do patchd: o que está nele
para de se espalhar e de falar para fora, e a TI continua podendo olhar e agir de longe.

## Isolar

Na página do computador, aba **Segurança › Isolar da rede** (só o admin): o motivo, por quanto tempo
(4 horas, 24 horas ou 3 dias) e se quem está usando recebe um recado na tela. Desmarque o recado se quem
usa for parte da suspeita. No robô, `/maquina nome` › **🚧 Isolar da rede**, com o motivo e o código do
autenticador: 24 horas, sempre com o recado. Se o recado não puder ser enviado (no Linux, sem o
`zenity`), a página e o robô dizem: avise a pessoa por outro meio.

O computador desligado é isolado assim que ligar, se ainda estiver no prazo.

| Continua funcionando | Para de funcionar |
|---|---|
| o patchd: terminal, diagnóstico, perguntas, tela remota, correções, a Central | internet, e-mail, pastas e impressoras da rede |
| o DNS (só a porta dele) e o DHCP | Área de Trabalho Remota, SSH, compartilhamento: ninguém entra |
| o `ping` | o contato com o controlador de domínio (o login já usado neste computador continua valendo) |

As conexões que já estavam abertas caem também.

## Voltar

- **Devolver à rede**, no mesmo lugar ou no robô.
- **Sozinho, no fim do prazo**, mesmo sem contato com o servidor. Para mais tempo: **Mudar o prazo**.
- **Na hora, se algo der errado**: depois de isolar, o agente tenta falar com o servidor numa conexão
  nova. Se não conseguir, desfaz tudo e responde que falhou, em vez de deixar o computador perdido.
- **No próprio computador**, como administrador, se nada mais funcionar:
  `patchd-agent isolamento -desfazer`. Sem o agente: `netsh advfirewall firewall delete rule
  name="patchd-isolamento"` no Windows, `nft delete table inet patchd_isolamento` no Linux,
  `sudo pfctl -a com.apple/000.patchd -F rules` no Mac.

## Avisos

O canal do Telegram e o e-mail recebem **sempre** (não dá para desligar): quem foi isolado, por quem, o
motivo e até quando; e como terminou. Toca mesmo no horário de silêncio quando o computador é isolado,
quando o isolamento falha e quando é **desfeito no próprio computador sem a TI pedir**. Se alguém fizer
isso, trate como sinal de que há uma pessoa mexendo nele.

A auditoria guarda quem isolou e quem devolveu; a aba Segurança mostra os isolamentos anteriores.

## Quem não pode ser isolado

O agente recusa, e o painel mostra o motivo:

- o próprio servidor do patchd e o relé: isolados, tirariam o contato de todos os computadores;
- o controlador de domínio: pararia o login de todo mundo;
- o Windows em que uma política de grupo desliga o firewall ou manda ignorar as regras locais: as regras
  não valeriam;
- o Mac em que as regras principais do `pf` foram trocadas (outro firewall, ou o `/etc/pf.conf` mudado): o
  isolamento não valeria;
- o Linux sem o `nftables`: o cartão diz que falta e traz o botão que o instala.

Outros servidores **podem** ser isolados. Confira o que depende dele antes.

## Como funciona

- O job `isolar` é assinado como os outros e leva só o prazo. **O servidor não escolhe o que fica
  liberado**: o agente usa os endereços com que ele já fala (o servidor, o relé e os DNS da máquina). Um
  servidor invadido não consegue usar o pedido para abrir uma porta.
- **Windows**: regras de bloqueio no firewall do sistema, todas com o nome `patchd-isolamento`. O bloqueio
  vence qualquer regra que libera, então nenhuma regra existente muda. Se o firewall estava desligado, ele
  é ligado, e volta a como estava no fim. As regras ficam depois do reinício.
- **Linux**: uma tabela própria do `nftables`; as regras do `firewalld` e do `ufw` não são tocadas. Depois
  do reinício, o agente repõe a tabela na partida.
- **Mac**: um trecho próprio do `pf`, o filtro do sistema, dentro do que as regras da Apple já chamam. Nenhum
  arquivo muda. O `pf` é ligado se estava desligado, e desliga no fim se ninguém mais o usa. Depois do
  reinício, o agente repõe o trecho na partida.
- A cada minuto o agente confere o prazo, se as regras continuam lá e se o endereço do servidor ou a rede
  mudaram.
- Depois de isolar, ele tenta uma conexão para fora. Se ela não for barrada pela própria máquina, o painel
  diz que o **bloqueio não foi confirmado**: outro firewall pode estar no lugar do sistema. No Mac, a conexão
  barrada espera em vez de ser recusada, então a prova é a conta de pacotes da própria regra.

## Limites conhecidos

- O agente também isola sozinho, se você ligar isso nas [iscas contra sequestro de arquivos](isca.md).
- **Não é um antivírus**: impede que se espalhe, não limpa. O que já rodava continua rodando.
- Quem é administrador do computador consegue desfazer. O canal avisa.
- Se uma instalação longa estiver em andamento, o isolamento começa quando ela terminar.
- No Linux e no Mac, há alguns segundos entre o computador ligar e o agente repor as regras.
- No Mac com o FileVault, um reinício o deixa parado na tela de senha, sem falar com ninguém: nem isolado, nem
  ao alcance do patchd.
- O DNS continua: um programa malicioso feito para conversar por perguntas de DNS ainda consegue. Para esse
  caso, desligue o cabo.
- O firewall do Windows em uso (com política de grupo, com o de outro fabricante) não foi testado: o CI
  confere se o Windows aceita as regras, sem ligá-las. No Linux foi, com servidor e agente reais. No Mac, o CI
  isola e solta uma máquina de verdade a cada mudança do agente. Faça um teste num computador seu antes de
  precisar.
