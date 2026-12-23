# Relatório da noite: suporte a quem usa o computador (23/12/2026)

**A Central agora responde a 17 problemas comuns sem ninguém ligar.** A pessoa escolhe "a impressora não imprime" ou escreve com
as palavras dela; o computador confere em segundos, diz o que achou, resolve com um clique o que dá e, se não bastar, deixa o
chamado escrito para o ITSM de vocês. **Tudo funciona com a fila de pedidos do patchd desligada.** Quem atende ganhou quatro
páginas novas e os mesmos dados no robô do Telegram.

Nada foi instalado em produção: vale depois que você atualizar o servidor e os agentes.

## O que você precisa fazer

1. **Atualizar o servidor primeiro, depois os agentes.** Há três migrações de banco (0133 a 0135), que só acrescentam. Os agentes
   antigos continuam funcionando com o servidor novo: conferi.
2. **Cadastrar os sistemas da casa** em *Sistemas*, no menu. Comece pelos três ou quatro que mais geram ligação. **Inclua a VPN**, com
   "VPN" no nome e o endereço que as pessoas usam de casa.
3. **Liberar as correções que a pessoa pode pedir** (Parâmetros › Atendimento). Vem sem nenhuma, e sem isso o botão *Resolver
   agora* não aparece. Sugiro as três primeiras: destravar a impressão, limpar o cache de DNS, acertar o relógio.
4. **Pôr `{resumo}` no endereço do ITSM** (`PATCHD_ITSM_URL`), se o formulário aceitar a descrição. O chamado abre preenchido.
5. **Pensar em quem está sem rede.** Ponha o telefone do atendimento (`PATCHD_SUPORTE_TELEFONE`, em Parâmetros › Atendimento; só
   aparece a quem precisa ligar) e escreva um guia *Como fazer* de como ligar a VPN de casa. Os dois funcionam sem o servidor.
6. **Marcar "sistemas"** em Parâmetros › Telegram, se a lista de avisos já foi gravada alguma vez, e no e-mail, se quiser.
7. **Dar dez minutos num Windows real**, com a lista do fim deste relatório.

## O que há de novo

**Para quem usa o computador, na Central**

| | |
|---|---|
| Resolver um problema | Site, internet, VPN, pasta de rede, lentidão, teclado e mouse, tela, projetor, som, câmera, impressora, pen drive, arquivo sumido, arquivo em uso, programa que fecha, senha e certificado |
| Os sistemas estão no ar? | "O Processo está fora do ar desde 10:12. A TI já sabe", antes de a pessoa ligar |
| O que quer dizer este erro? | Cola a mensagem e lê em português: cerca de 350 códigos |
| O que mudou neste computador | 30 dias de programas, atualizações e reinícios, e se foi a TI |
| **Funciona sem internet** | Sem falar com o servidor, a Central abre direto em Resolver um problema, com os guias da TI e o telefone. Antes, ela mostrava só um erro, justo para quem estava sem rede |

Alguns exemplos do que ela lê: *Plantão.xlsx está com Ana Souza desde 09:12*. *As teclas de filtragem estão ligadas, e por isso
parece que o teclado parou*, com o botão que desliga. *Não clique em Formatar: apaga tudo*. *A TI não permite pen drive neste
computador: não é defeito*. *Esta rede pede uma confirmação antes de liberar a internet*, no Wi-Fi do hotel.

**Para quem atende, no painel e no robô**

| | Painel | Robô |
|---|---|---|
| Sistemas no ar, quedas, certificado vencendo | Sistemas | `/sistemas` |
| **Manutenção programada:** quem usa sabe na véspera, e o canal não alarma durante | Sistemas › Alterar | aparece no `/sistemas` |
| Quem está ligando? Busca por pedaço do nome, com o resumo do chamado | Pessoas | `/pessoa maria conc` |
| Código de erro, com o que a TI faz | Códigos de erro, e a busca do topo | `/erro 0x0000011b` |
| O que precisa de mão naquele prédio, e o que levar | Visita ao prédio (imprime) | `/visita anexo` |

O diagnóstico também passou a contar **quantas vezes a rede caiu em 7 dias**, com a hora, e a velocidade do cabo.

## Defeitos achados e corrigidos

| O que acontecia | Agora |
|---|---|
| **Todos os sistemas davam erro ao mesmo tempo, e ninguém era avisado.** Se o banco que serve a todos caía, o servidor desconfiava da própria rede | Quem responde com erro prova que a rede funciona: agora é queda |
| A página Sistemas levava até 10 segundos para abrir quando um sistema não respondia, justo na queda | Abre na hora |
| "O Windows está em dia" com a busca de atualizações falhando | Só diz "em dia" quando a busca respondeu |
| Teams, Zoom e outros programas instalados só para uma pessoa apareciam como removidos à noite, e o não autorizado virava aviso novo toda manhã | A comparação é por conta, e espera a pessoa voltar |
| "Reparar o Windows Update" falhava com a pasta presa por outro programa | Insiste, e devolve tudo se não der |
| Num Windows em português, o motivo de um site não abrir saía errado | Usa o número do erro, e não o texto |
| Com o servidor sem responder, a conferência da rede levava 40 segundos e não dizia que o problema era ele | 8 segundos, e diz |
| O diagnóstico do Linux mostrava uma tarefa do sistema gastando processador que não gastava | Corrigido |
| O "Aviso da TI" informativo saía espremido em três colunas na Central | Corrigido |

Os três primeiros, e o do servidor sem resposta, só apareceram com tudo ligado de verdade.

## Como foi testado

- Mais de 180 testes novos, e o CI verde (Linux, Windows, macOS e PostgreSQL) antes de cada entrega entrar na `main`.
- O agente e a Central de **Windows rodaram no Wine**, contra um servidor de verdade: os 17 problemas, os cliques e a manutenção
  programada do começo ao fim. As leituras novas também rodaram no Windows Server do CI, sem Wine.
- A Central de Linux funcionou com o servidor desligado, congelado e com os pacotes perdidos, e voltou sozinha.
- Varredura do painel e da Central: 4.420 pedidos, a maioria com valores estranhos, e nenhum erro 500.

## O que não foi testado de verdade

- Um Windows de domínio, com conta bloqueada ou senha vencida.
- VPN, token, pen drive, projetor e fone **de verdade**: as leituras seguem a documentação, e foram conferidas com dados de teste.
- Arquivo aberto por outra pessoa com o Office de verdade, numa pasta de rede.
- Rede caindo de fato, Wi-Fi de hotel, proxy que pede senha; som no macOS.

**Dez minutos num Windows real que valem por tudo isso:** abra a Central e, em Resolver um problema, (1) ligue as teclas de
filtragem segurando o Shift da direita por 8 segundos e desligue pelo botão; (2) aperte Windows+Espaço e volte o teclado pelo
botão; (3) abra uma planilha da rede em dois computadores e confira o arquivo no segundo; (4) desligue a VPN e confira; (5) ponha
um pen drive; (6) desligue o Wi-Fi e abra a Central. Se algo sair errado, o texto do chamado que a página monta me diz o que ela leu.

## Escolhas que fiz sozinho

- **Nada depende da fila do patchd**, e nenhuma tela compete com o ITSM de vocês.
- O que a Central confere **não vai ao servidor**. Só sai do computador se a pessoa abrir o chamado, e ela lê antes.
- Uma correção que você já tinha marcado para os pedidos de ajuda volta a aparecer, agora em Resolver um problema.
- Fechar programa: só no Windows, nunca o navegador nem o Explorador de Arquivos, e à força só o que travou, depois de perguntar.
- *O que mudou* não mostra terminal, perguntas, isolamento, alertas nem anotações da equipe, nem o nome de ninguém.
- Pessoas: o nome fica guardado 180 dias depois da última vez em que ela apareceu. O perfil de leitura não vê a página.
- Manutenção: só o administrador marca. Vale para o que cai a partir de 10 minutos antes da hora.
- Recursos de acessibilidade são ditos, e não desligados sozinhos: há quem precise deles.
- Para funcionar sem o servidor, a Central guarda um arquivo pequeno na pasta da pessoa, com o próprio nome, o endereço do ITSM,
  o telefone e o nome dos sistemas. Os pedidos e os avisos não ficam nele.
- Nove entregas entraram numa PR só (#150), com um commit para cada: o executor de macOS do GitHub levou mais de meia hora por PR
  esta noite.

## Ideias para depois

- O agente guardar os programas de quem está com a sessão fechada. Hoje o servidor contorna isso com a última vez em que a viu.
- Uma busca só na Central, para problemas, programas e guias.

As entregas são as PRs a partir da #141. A documentação está em [docs/resolver.md](docs/resolver.md),
[docs/sistemas.md](docs/sistemas.md), [docs/quem-ligou.md](docs/quem-ligou.md), [docs/codigos.md](docs/codigos.md) e
[docs/visita.md](docs/visita.md).
