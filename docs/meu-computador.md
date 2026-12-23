# Meu computador

A senha venceu no meio da audiência; o certificado digital parou de assinar no último dia do prazo; o disco
encheu e o editor travou. Quase sempre dava para saber dias antes. A aba **Meu computador**, na Central,
diz à pessoa o que está para atrapalhar o trabalho dela, sem termos técnicos e com o que fazer.

O disco cheio leva a [Liberar espaço](liberar-espaco.md). Quando algo já não funciona, o lugar é
[Resolver um problema](resolver.md), que aparece junto com esta aba.

## O que aparece

| Assunto | Quando pede ação | Sistemas |
|---|---|---|
| Senha | vence em até 7 dias, ou já venceu | Windows; no Linux, a da conta local |
| Conta | bloqueada, ou com a validade encerrada | Windows |
| Certificado digital (e-CPF, e-CNPJ) | vence em até 30 dias, ou já venceu | Windows |
| Disco | menos de 5% livre (com menos de 20 GB), ou menos de 5 GB; abaixo de 10%, só um lembrete | todos |
| Relógio | mais de um minuto errado | todos |
| Reinício | ligado há mais de 14 dias | Windows, macOS |
| Bateria | segura menos da metade da carga de nova | todos |

O que está em ordem aparece embaixo, numa linha cada. O botão ao lado leva a **Pedir ajuda** ou a
**Reinício**, quando a pessoa tem essas abas. No terminal: `patchd-agent selfservice computer`.

## O que mudou neste computador

*"Ontem funcionava." "Sumiu um programa." "Quem reiniciou o meu computador?"* No fim da aba, **O que mudou neste computador**
responde sem ligação: os últimos 30 dias, por dia, com quem pediu.

| Aparece | Exemplo |
|---|---|
| Programa que entrou, mudou de versão ou saiu | *Google Chrome (131 → 132) atualizado*, pela equipe de TI |
| Atualizações e versão do sistema | *Atualizações do Windows instaladas* |
| O que a TI, ou alguém pela Central, mandou fazer | *Computador reiniciado*, *Correção feita: Destravar a impressão* |
| Acesso à tela | Só o que teve a permissão dada no próprio computador |

*Pela equipe de TI*, *a seu pedido* ou *a pedido de outra pessoa* (sem o nome dela). Sem nada escrito: o programa se atualizou
sozinho, ou não foi pelo patchd. Quem abre **Resolver um problema** por causa de um programa, da lentidão ou da impressora
ganha o link para cá.

**O que não aparece**, de propósito: comandos do terminal, perguntas ao parque, isolamento da rede, alertas de segurança,
diagnósticos e as anotações da equipe. São assunto da TI, e às vezes de uma apuração em andamento. O que a TI escreveu no
resultado de uma tarefa também não vai.

Os programas que **outra pessoa** instalou só para ela, no mesmo computador, também não aparecem. E o computador que a TI
acompanha há menos de 30 dias diz desde quando: *Nada mudou neste computador desde 09/12/2026, até onde o registro alcança*.

Quem monta a lista é o servidor, com o que já guarda na [linha do tempo](linha-do-tempo.md); nada novo é lido do computador.

## O ícone também avisa (opcional)

Em Configuração › Parâmetros › Atendimento, **Meu computador, na Central** (`PATCHD_MEU_COMPUTADOR`):

- *ligado, sem avisos no ícone* (o de fábrica): só a aba;
- *ligado, e o ícone avisa do que precisa de ação*: um balão perto do relógio, no máximo uma vez por dia em
  cada assunto. Senha e conta, todo dia; certificado, perto de 30 e de 15 dias e na última semana (vencido,
  uma vez por semana); disco cheio, a cada três dias. O que é só lembrete nunca vira balão;
- *desligado*.

## Privacidade

- O agente lê e responde só a quem perguntou, pela conta do token do sistema. A situação de outra pessoa
  com a sessão aberta no mesmo computador não aparece.
- **Nada do que a aba confere vai ao servidor.** Ele só diz se a aba existe, e conta o que mudou. A TI vê a mesma situação quando faz o
  [diagnóstico](diagnostico.md), e a página conta isso à pessoa.
- O CPF do certificado é cortado antes de qualquer coisa. Nenhuma senha ou chave é lida.

## Limites

- Os do diagnóstico: conta só da nuvem (Entra ID, conta Microsoft) não aparece; com uma política de senha
  própria (PSO), a data pode não bater; o certificado em token só aparece onde ele já foi ligado.
- Fora da rede e sem VPN, a senha e a conta do domínio não aparecem: quem responde é o controlador.
- A leitura vale por 10 minutos: depois de trocar a senha, o aviso some na consulta seguinte a isso.
