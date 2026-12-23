# Senha do administrador local

Quando todos os computadores têm a mesma senha de administrador local, quem a descobre em um entra em todos. E
quando cada um tem uma que ninguém anotou, o suporte fica do lado de fora justamente no dia em que o computador
perde o domínio. O patchd sorteia **uma senha para cada computador**, guarda cifrada e mostra a quem precisa, com
motivo. No Windows, a da conta de fábrica; [nos Macs](#nos-macs), a da conta de suporte que você escolher.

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
todos os Windows ligados (e dos Macs, se houver conta de suporte escolhida), até 300 por hora.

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
| existe, e é administradora | o patchd assume: a senha de hoje deixa de valer |
| existe, e **abre o disco** (tem o token seguro) | só com a senha de agora: veja abaixo |
| existe, e não é administradora | recusa: pode ser de uma pessoa |
| está com a sessão aberta | recusa; peça de novo depois |

**A conta que já abre o disco.** O macOS só troca a senha dela com a de antes: sem isso, ela deixaria de abrir o FileVault. Para
o patchd assumir, tire dela o token, no Terminal daquele Mac, com outra conta que também o tenha:

```bash
sudo sysadminctl -secureTokenOff suporte -password - -adminUser OUTRA_CONTA -adminPassword -
```

O comando pede duas senhas, nesta ordem: a da OUTRA_CONTA e a da conta suporte. Depois, peça a troca no painel.

**A conta criada pelo patchd não tem o token**, nem a que o perdeu assim. Ela instala programa e muda ajuste, mas não abre o disco
ao ligar nem autoriza a atualização do macOS no Apple Silicon. Se precisar disso, revele a senha no painel e dê o token, no
Terminal daquele Mac. As senhas são pedidas na mesma ordem, e as próximas trocas mantêm o token:

```bash
sudo sysadminctl -secureTokenOn suporte -password - -adminUser OUTRA_CONTA -adminPassword -
```

A conta aparece na tela de entrada do Mac, de propósito: quem usa o computador vê que ela existe. Em *Administradores locais*, na
segurança dos dispositivos, ela não conta como fora do esperado.

Trocou a conta no parâmetro? A nova é criada na próxima troca. A de antes continua no Mac, com a última senha dela no quadro:
apague-a quando não precisar mais.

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
- O Linux: não tem a conta de administrador de fábrica com senha compartilhada.
- Os Macs, enquanto a conta de suporte não for escolhida.

## Como funciona

No Windows, a conta é a de fábrica (RID 500), com o nome que tiver. Se estiver desligada, ganha a senha e **continua
desligada**. A senha viaja num job assinado, fechada para a chave daquele computador: não aparece no banco, no
caminho nem em log nenhum. O agente só aceita senhas no formato do sorteio, então o job não serve para pôr uma
senha escolhida por alguém. No banco (`local_admin_passwords`, migrações 0125 e 0136) fica só o envelope.

No Mac, o pedido diz a conta e leva também a senha de antes, fechada do mesmo jeito. O agente a passa ao macOS pela entrada do
comando, nunca pelos argumentos, que qualquer pessoa daquele Mac poderia ler.

A máquina aposentada com uma senha guardada não pode ser excluída: ela ainda abre o computador.
