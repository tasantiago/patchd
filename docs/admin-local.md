# Senha do administrador local

Quando todos os computadores têm a mesma senha de administrador local, quem a descobre em um entra em todos. E
quando cada um tem uma que ninguém anotou, o suporte fica do lado de fora justamente no dia em que o computador
perde o domínio. O patchd sorteia **uma senha para cada Windows**, guarda cifrada e mostra a quem precisa, com
motivo.

## Usar

Na página do computador, aba **Segurança › Senha do administrador local** (só o admin):

- **Trocar:** o servidor sorteia e guarda, e só então manda. O computador troca no próximo contato.
- **Revelar:** pede o motivo (o número do chamado). Fica na auditoria e vira aviso de ação sensível. **Oito horas
  depois, a senha é trocada sozinha**: a que alguém viu não vale para sempre.

No login do Windows, escreva `.\` antes do nome da conta. A senha tem o formato `abCD-2efg-HJ3k-mnpq`, com os
hífens, sem letras e números que se confundem.

## Trocar no parque

Configuração › Parâmetros › Segurança dos dispositivos › **Trocar a senha do administrador local**
(`PATCHD_ADMIN_LOCAL_DIAS`): só a pedido (padrão), ou a cada 7, 30 ou 60 dias. Com um prazo, o servidor troca a de
todos os Windows ligados, até 300 por hora.

**Antes de escolher um prazo:**

1. Procure serviços, tarefas agendadas e scripts que usem essa conta: eles param quando a senha muda.
2. Troque a de alguns computadores pelo botão, revele e entre com ela.
3. Confira que a chave de guarda (`PATCHD_BIOS_ESCROW_KEY_FILE`, a mesma da senha da BIOS) está no backup. **Sem ela,
   nenhuma senha guardada abre.**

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
- Linux e macOS: não têm a conta de administrador de fábrica com senha compartilhada.

## Como funciona

A conta é a de fábrica (RID 500), com o nome que tiver. Se estiver desligada, ganha a senha e **continua
desligada**. A senha viaja num job assinado, fechada para a chave daquele computador: não aparece no banco, no
caminho nem em log nenhum. O agente só aceita senhas no formato do sorteio, então o job não serve para pôr uma
senha escolhida por alguém. No banco (`local_admin_passwords`, migração 0125) fica só o envelope.

A máquina aposentada com uma senha guardada não pode ser excluída: ela ainda abre o computador.
