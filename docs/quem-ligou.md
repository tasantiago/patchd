# Quem está ligando?

*"Oi, meu computador travou."* Quem atende precisa saber quem é, em que computador está, onde ele fica e o que há de
errado, antes de a pessoa terminar a frase. A página **Pessoas** junta isso a partir de um pedaço do nome.

## Achar a pessoa

- **Pessoas**, no menu do painel: `maria conc` acha *Maria da Conceição*. Vale o nome ou a conta, em qualquer ordem, sem
  acento. Com uma pessoa só, a página dela abre direto. Quem está num computador ligado vem na frente.
- **A busca do topo**, em qualquer tela: o que só casa com gente cai aqui. Nome de computador, IP, série e tombo continuam
  abrindo o computador.
- **Na página do computador**, o nome de quem está conectado leva à pessoa.
- **No Telegram**, `/pessoa maria conc`.

## O que a página mostra

| Parte | O quê |
|---|---|
| Onde está agora | O computador, a sala, se está ligado e se a pessoa está na frente dele, pela Área de Trabalho Remota ou só com a sessão aberta |
| A conta dela | Bloqueada, senha vencida ou por vencer, certificado digital, pastas de rede que não abrem, com o que fazer. Vem do [diagnóstico](diagnostico.md) mais novo, de até 7 dias, feito com ela conectada |
| O que ela pediu pela Central | Programas, reinícios e correções dos últimos 30 dias, com o resultado: a instalação que falhou explica muita ligação |
| Outros computadores | Os que ela usou nos últimos 180 dias, com o último dia |
| Resumo para o chamado | O mesmo do [ITSM](itsm.md), com o nome dela, e o botão que abre o sistema de chamados já preenchido. A conta de outra pessoa que use o mesmo computador não entra |

## Do ITSM para cá

O caminho contrário também funciona. No sistema de chamados, um link com o nome de quem abriu leva direto ao que importa:

```text
https://patchd.exemplo.local/painel/buscar?q=ana.souza
https://patchd.exemplo.local/painel/buscar?q=SALA-900001
```

Quem clica passa pelo login do patchd, se ainda não entrou, e só vê o que o perfil dele deixa.

## Quem vê, e o que é guardado

- Só os perfis atendimento e administrador ([perfis.md](perfis.md)). O perfil leitura não abre a página, e a busca do topo não o
  leva até ela.
- O patchd conhece quem usou um computador com o agente, com a **conta do domínio**. A conta local "ana" de dois
  computadores pode ser de duas pessoas, e fica de fora.
- Por pessoa e computador: a conta, o nome que o sistema mostra, em quantos dias, o primeiro e o último. Sem horário
  ([computador-novo.md](computador-novo.md)). Some 180 dias depois do último uso.
- Nada novo é lido do computador: a página só junta o que o painel já tinha espalhado.

## Limites

- **O nome** começa a ser guardado com esta versão: quem está com o computador desligado aparece pelo nome depois de usá-lo
  uma vez; antes disso, só pela conta.
- **"Onde está agora"** é o que o agente disse no último check-in.
- **A conta** depende de um diagnóstico recente: sem ele, a página oferece fazer um.
