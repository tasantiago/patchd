# Vizinhos na rede

Pedido de 11/12/2026: "incluir no desenvolvimento a identificação dos vizinhos, listar os
computadores que existem em volta na mesma faixa de IP que não estão listados ainda no patchd,
para que eu possa fazer a instalação de alguma maneira".

Nenhum valor real (nome de máquina, endereço, MAC) entra aqui.

## 1. O que muda em relação à descoberta do servidor

A **descoberta de rede** (menu lateral › Descoberta de rede, docs/operacao.md, Aula 23.7) varre faixas
de IP **a partir do servidor**. Ela só alcança as redes que a VM do servidor enxerga: um prédio
noutra VLAN, atrás de um firewall ou fora da rede (pelo relé) fica de fora.

Os **vizinhos** invertem o ponto de vista: cada **agente** conta quem está em volta dele, na
própria rede. Onde há uma máquina com o agente, aparecem as que ainda não têm, mesmo que o
servidor não alcance aquela rede.

## 2. Como os agentes acham os vizinhos

| Modo | Quando | O que faz | Barulho na rede |
|---|---|---|---|
| **Tabela ARP** (passivo) | Com o parâmetro ligado, a cada poucas horas | Lê a tabela ARP da máquina (quem ela já viu na rede: o servidor de arquivos, a impressora, os colegas) e sonda **só esses**, em 4 portas (445, 3389, 5986 e 22), com o nome pelo DNS reverso | Quase nenhum: os endereços já conversaram com a máquina |
| **Varredura** (ativo) | Só quando um admin pede, para uma máquina | Sonda a rede da máquina inteira, nas mesmas portas: até 1.024 endereços em volta dela (a `/24`, ou a própria rede se for menor) | Uma varredura curta: avise a equipe de rede |

O resultado vai no próximo check-in da máquina, no estado dela, sem tabela nova no banco.

## 3. O que o painel mostra

Abra **Descoberta de rede** diretamente no menu lateral (administradores). O caminho
**Configuração › Mais configurações › Instalação em rede** continua disponível, com um
atalho no início do cartão para a mesma visão consolidada.

A página tem quatro abas:

| Aba | Para que usar |
|---|---|
| **Visão consolidada** | Uma lista de endereços encontrados pelo servidor e pelos agentes, sem repetir o mesmo IP. Pesquise por IP, nome, MAC ou agente que informou; filtre por origem e rede CIDR. Ordene por IP, nome ou observação mais recente. A lista exibe até 50 endereços por página e mantém os filtros ao navegar. |
| **Redes dos agentes** | Consulte as redes em agrupamentos visuais `/24`, inclua uma faixa na descoberta do servidor ou peça uma varredura por um agente. As tabelas de endereços ficam recolhidas por rede. |
| **Faixas e varredura** | Cadastre e habilite as faixas do servidor, inicie a varredura e acompanhe progresso, diagnóstico e histórico. |
| **Instalação e resultados** | Configure a credencial cifrada da instalação automática Windows e consulte as tentativas por estação. |

O resumo mostra endereços sem agente identificado, redes, agentes que enviaram relatos e
endereços vistos pelas duas fontes. Esses totais consideram todos os resultados, antes dos
filtros; o contador da lista informa quantos correspondem aos filtros aplicados.

Use **Exportar CSV** no cabeçalho da lista para baixar **todos os resultados dos filtros**,
incluindo as demais páginas, na mesma ordenação. A exportação usa os últimos dados salvos;
não inicia varredura nem instalação. O arquivo contém IP, nome, MAC informado pelos agentes,
rede, sistema estimado, portas, origem, datas de cada fonte em UTC, método da observação dos
agentes, nomes e IDs dos agentes que informaram e estado da coleta de vizinhos. Campos
sem evidência ficam vazios; sistema desconhecido é identificado como tal. Credenciais,
tokens e comandos de instalação não são exportados.

O formato usa UTF-8 com BOM, separador ponto e vírgula e proteção contra fórmulas, como os
outros relatórios do PatchD, para abrir no Excel. Sem resultados, o arquivo contém apenas o
cabeçalho. Um filtro de rede inválido é recusado. O download exige perfil administrador e
registra a exportação na auditoria.

A correlação com o inventário exclui os registros já identificados por IP ou nome; nos
relatos dos agentes, também pelo MAC. O cruzamento é atualizado ao abrir a página, sem
exigir outra varredura para ocultar uma máquina recém-cadastrada. A consolidação por IP
**não mescla identidades do inventário** nem comprova que dois relatos de épocas distintas
sejam do mesmo aparelho (por exemplo, com DHCP).

Cada linha mostra nome, palpite de sistema pelas portas, origem e data de cada fonte.
Os atributos de nome, portas, palpite e comandos correspondem à observação mais recente;
o MAC e a lista de quem viu vêm dos agentes e aparecem em **Ver detalhes e instalar**.
A origem distingue **Somente servidor**, **Somente agentes** e **Servidor + agentes**.
As datas não comprovam disponibilidade atual. Impressoras, roteadores e equipamentos com
firewall fechado também podem aparecer; sistema desconhecido permanece desconhecido.
Se a coleta de vizinhos for desligada, os relatos anteriores permanecem identificados pelo
estado da coleta e pelas datas, sem serem apresentados como observações novas.

Para instalar:

- Abra **Ver detalhes e instalar** na linha para consultar quem viu o endereço e os comandos
  de PowerShell remoto (WinRM), PsExec, GPO ou SSH, conforme o palpite de sistema.
- Para instalação manual, gere o token em **Configuração › Agente** e guarde o
  `patchd-token.txt` junto ao instalador.
- Em **Redes dos agentes**, **Incluir a faixa na descoberta** cadastra a `/24` nas faixas do
  servidor. A instalação automática depende da credencial, da faixa habilitada e do alcance
  do servidor; ocorre numa próxima varredura solicitada, não ao abrir a página.
- **Varrer a rede** solicita o job assinado `vizinhos` a um agente, incluindo endereços que
  ainda não estavam na tabela ARP. As restrições de rede e relé continuam valendo.

Nenhuma aba inicia sondagem ou instalação ao ser aberta. As ações continuam exigindo
perfil administrador, requisição POST e as verificações de origem existentes.

## 4. Decisões

| | Decisão | Por quê |
|---|---|---|
| D1 | **Desligado por padrão** (`PATCHD_VIZINHOS`, Configuração › Parâmetros) | É coleta nova sobre a rede; liga quem decide |
| D2 | **O passivo não varre**: só sonda quem já está na tabela ARP | Sem barulho na rede e sem alarme no IDS |
| D3 | **A varredura é por pedido**, uma máquina por vez, só na rede dela (até 1.024 endereços), e fica na auditoria (`vizinhos.varrer`) | O servidor não manda faixa para o agente varrer: o agente não vira scanner de rede alheia |
| D4 | **O agente não instala em outra máquina** | Isso exigiria a senha de administrador em cada estação. A instalação segue pelos caminhos que já existem: os comandos e a instalação automática pelo servidor |
| D5 | **O agente não usa o pacote da descoberta do servidor** | Ele traria a biblioteca de WinRM para dentro do agente. A sondagem do agente é um pacote próprio, pequeno (`internal/vizinhos`) |
| D6 | **Até 256 vizinhos por máquina**, só os da própria rede (IPv4) | O estado vai em todo check-in |
| D7 | **Fora da rede, nada**: com o agente falando pelo relé (em casa, num hotel), ele não lê a tabela ARP, não varre e esquece o que leu; o servidor também descarta os vizinhos de um check-in que chega pelo relé e recusa o pedido de varredura para uma máquina cujo último check-in veio pelo relé (os dois valem para o agente anterior) | A rede em volta não é da instituição: seriam a TV, os celulares e o roteador da casa de alguém (dado pessoal, LGPD), e a lista do painel se encheria de aparelhos que não são computadores do parque |

## 5. Limites

- A tabela ARP só tem quem já conversou com a máquina. Uma estação desligada, ou que nunca
  falou com ela, só aparece na varredura (ou na descoberta do servidor).
- O palpite de sistema é pelas portas: uma estação com firewall fechado aparece como "—", com o
  MAC (útil também para o ligar pela rede).
- Só IPv4.

## 6. O que foi testado

- A leitura da tabela ARP do Linux (`/proc/net/arp`), do Windows (`arp -a`, em português e em
  inglês) e do macOS (`arp -an`), com os MAC normalizados e sem broadcast nem multicast.
- O vigia com uma rede falsa: só a rede da máquina (sem ela mesma, a rede e o broadcast), a
  sondagem que não se repete antes de um dia, o esquecimento depois de uma semana, e a
  varredura (a /24 em volta, no máximo 1.024 endereços), que acha também quem está ligado com
  as portas fechadas.
- O servidor: o check-in que liga, o cruzamento com o inventário (IP, MAC e nome), o cartão
  por rede, a faixa incluída na descoberta, a varredura como job assinado (uma vez só, na
  auditoria) e o cartão da máquina. Também de ponta a ponta (`TestVizinhosDePontaAPonta`: o
  vigia, o cliente do agente e o servidor) e no Chromium.
- **Não testado aqui:** numa rede de verdade. Não há outra máquina neste ambiente. A leitura
  do `arp -a` do Windows e do macOS foi testada com saídas de exemplo.
