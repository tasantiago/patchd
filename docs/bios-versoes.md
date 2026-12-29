# Versões da BIOS

Uma BIOS antiga traz falhas de segurança que nenhuma atualização do Windows corrige, e defeitos que parecem do sistema: a dock que cai, o notebook que não
acorda, o ventilador que não para. **Computadores › Controle da BIOS › Versões da BIOS** diz quem está atrasado, modelo por modelo.

A ideia da versão mínima por modelo vem do [FOG Project](https://github.com/FOGProject/fog-docs), que recusa instalar uma imagem num computador abaixo dela.

## Como usar

- **Os números do alto** escolhem a lista: *Abaixo da mínima*, *Atrasados*, *Em dia* e *Sem comparar*. Clicar de novo volta.
- **Por modelo**: os que têm mais a resolver vêm antes. Abra um para ver as versões dele no parque e os computadores, do mais antigo para o mais novo.
- **A mínima que a casa exige** (só o administrador) é escolhida entre as versões que os computadores daquele modelo informam. Escolha a que já foi testada em
  alguns deles, não a mais nova por ser a mais nova.
- **Baixar planilha** leva a lista que está na tela.
- Na aba **BIOS** de cada equipamento, o resumo diz a versão dele e quantos iguais têm uma mais nova.

## O que o patchd compara

**O parque com ele mesmo.** Ele não pergunta ao fabricante qual é a última versão: *em dia* quer dizer que nenhum computador igual, aqui dentro, tem uma mais nova.
Se todos estiverem atrasados por igual, só a mínima mostra isso.

- **Qual é a mais nova**: pela data de publicação, que a placa informa; sem ela, pelo número. Quando não dá para saber (famílias diferentes, sem data), o
  computador vai para *Sem comparar*. O patchd não chuta.
- **O mesmo modelo**: *HP* e *Hewlett-Packard* são um só. Na Lenovo, contam os quatro primeiros caracteres do código (*10T8*S0AB00).
- **Ficam de fora**: máquinas virtuais (a BIOS é do hipervisor), Macs (vem com o macOS) e placas que não dizem o modelo.

## O que ele não faz

Não baixa nem grava firmware. Um firmware errado, ou uma queda de energia no meio, perde a placa. A versão nova vem do site do fabricante ou da ferramenta dele, e vale
testar em um de cada modelo antes.

## Por dentro

`internal/biosver` compara; `bios_minimums` guarda a mínima, com quem escolheu e quando. A trilha registra `bios.minima.definir` e `bios.minima.retirar`. A versão e a
data já vinham no inventário: o agente não mudou.
