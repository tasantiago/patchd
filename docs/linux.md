# Computadores com Linux

O que o patchd faz num computador com Linux, em que distribuições, e o que fica de fora. As perguntas de instalação estão no
[README](../README.md); as campanhas e as aprovações, em [operacao.md](operacao.md).

## Distribuições

| Família | Distribuições conferidas | Atualizações |
|---|---|---|
| Debian | Ubuntu 22.04 e 24.04, Debian 12 e 13, Linux Mint 22 | `apt` |
| Red Hat | RHEL 9, Rocky 8, 9 e 10, AlmaLinux 9 e 10, Oracle Linux 9 | `dnf` 4 |
| Fedora | Fedora 42 e 43 | `dnf` 5 |

Conferido em 24/12/2026, nos contêineres de cada uma, com o `systemd` rodando: o agente lê os pacotes, busca as correções de segurança,
instala as pedidas e busca de novo para provar que saíram da lista. O kernel e o reinício não se conferem num contêiner.

As outras da mesma família (Zorin, Pop!_OS, CentOS Stream) seguem o mesmo caminho, porque o agente decide pelo `ID` e pelo `ID_LIKE` do
`/etc/os-release`. O openSUSE e o Arch ainda não têm inventário nem busca.

**Há dois `dnf`, com o mesmo nome.** O 5 é o da Fedora; o 4, o do RHEL e dos parentes dele. Os comandos e as respostas são diferentes, e o
agente pergunta a versão antes. Os agentes de antes de
24/12/2026 só falam com o 5: neles, a busca falha sempre no RHEL, no Rocky, no Alma e no Oracle.

## O que falta em cada computador

O patchd diz o que falta de dois jeitos, conforme a distribuição:

| Distribuição | De onde vem a lista | Diz as CVEs exploradas? |
|---|---|---|
| Ubuntu, Fedora | do catálogo do servidor (os avisos do Ubuntu e o Bodhi) | sim |
| RHEL, Rocky, Alma, Oracle, CentOS Stream | da busca da própria máquina (`dnf`) | sim, das que o aviso cita |
| Debian, Mint, Zorin, Pop!_OS | da busca da própria máquina (`apt`) | não: o `apt` não diz as CVEs |

Na busca da própria máquina, contam as correções de segurança do que está instalado, nos repositórios que ela já usa. A página da máquina
mostra *busca da própria máquina* no lugar do catálogo; aprovar, atualizar e fazer campanha é igual ao resto. O que a pessoa atualizou por
conta própria depois da busca sai da lista no inventário seguinte.

- **Antes de buscar, o agente renova as listas do `apt`** quando elas têm mais de uma hora. O Ubuntu faz isso sozinho todo dia; o Debian e
  o Mint de fábrica, não, e a máquina pareceria em dia para sempre. Sem rede, a busca sai com as listas que há, e a página avisa quando
  elas passam de 7 dias.
- **Um pacote com versão própria é um item à parte**: o `bsdutils` vem do mesmo código do `util-linux`, mas é numerado de outro jeito.
- **"A busca de atualizações da máquina falhou"**: o motivo vem junto. Os mais comuns são o `dpkg` parado no meio de uma instalação e um
  repositório que não responde.
