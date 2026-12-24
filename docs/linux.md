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
