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
| **Vigia** (dois agentes por rede) | A cada 5 minutos, com **Vigia da rede** ligado (seção 2b) | Um ping em cada endereço da `/24` em volta dele, um a cada 0,1 s | Baixo e constante: avise a equipe de rede |
| **Varredura** (ativo) | Só quando um admin pede, para uma máquina | Sonda a rede da máquina inteira, nas mesmas portas: até 1.024 endereços em volta dela (a `/24`, ou a própria rede se for menor) | Uma varredura curta: avise a equipe de rede |

O resultado vai no próximo check-in da máquina, no estado dela, sem tabela nova no banco.

Com o servidor novo (que avisa no check-in que entende o detalhe), o agente novo sonda também
as portas que dizem o tipo e lê o que cada vizinho diz de si (seção 2a). Agente anterior ou
servidor anterior: exatamente o de cima.

## 2a. O que é cada vizinho

Pedido de 14/12/2026: identificar se cada vizinho é Linux, Windows ou Mac, switch ou AP,
impressora ou outra coisa ("temos APs 3Com espalhados por toda a rede, em mesh"). O servidor
dá um **palpite com o motivo** (`internal/devclass`), juntando:

| Sinal | De onde | O que diz |
|---|---|---|
| **Fabricante pelo MAC** | A tabela do registro público do IEEE, embutida no servidor (`internal/devclass/oui.tsv.gz`, 35 mil fabricantes); nada novo na rede | 3Com e H3C, Cisco, Ubiquiti, Aruba, impressoras (Brother, Epson, Ricoh, Kyocera, Lexmark...), câmeras, telefones IP, Apple, Dell e Lenovo, máquinas virtuais |
| **MAC aleatório** | O bit "administrado localmente" do MAC | Celular, tablet ou notebook com a privacidade do Wi-Fi ligada |
| **Portas** | As de antes e, no agente novo, 135, 23, 80, 443, 515, 548, 554, 631, 5900, 9100 e 62078 (só TCP, uma tentativa em cada, todas ao mesmo tempo) | Windows (135, 3389), impressão (9100, 631, 515), Mac (548, 5900), iPhone/iPad (62078), câmera (554), equipamento de rede (23) |
| **Cumprimento dos serviços** (agente novo) | A primeira linha do SSH e do telnet (eles falam primeiro), o título (ou o `Server`) da página web depois de um `GET /`, o assunto do certificado HTTPS | `OpenSSH…Ubuntu` é Linux; `Comware`, `Cisco`, `dropbear` são equipamento de rede; o título da página do AP, do switch ou da impressora costuma dizer o modelo |
| **NetBIOS** (agente novo) | A pergunta do nome (UDP 137) a cada vizinho | O nome da estação Windows |
| **mDNS** (agente novo) | Uma pergunta só, para a rede inteira, a cada atualização | Impressoras (`_ipp._tcp`), Macs (`model=MacBookPro…`), serviços da Apple |
| **Nome** (DNS reverso) | O que já vinha | Fraco: `ap-…`, `imp-…`, `sw-…` ajudam, se a instituição usa esse padrão |

Cada sinal soma pontos para um tipo; vence o de mais pontos, com a confiança (alta, média ou
baixa) e a lista dos motivos. Os tipos: Computador Windows, Linux / Unix, Mac, Apple (Mac,
iPhone ou iPad), Computador (sistema não identificado), Impressora, Access point, Equipamento
de rede (switch, roteador ou AP), Câmera ou gravador, Telefone IP, Celular ou tablet e Não
identificado.

No painel (Descoberta de rede):

- **Tipo e portas** em cada linha, com o fabricante, o que o equipamento disse e a confiança;
  em **Ver detalhes**, o porquê.
- O resumo separa os **computadores (e os não identificados)** dos **demais equipamentos**.
  Impressoras, equipamentos de rede, câmeras, telefones e celulares ficam **fora da
  instalação**: sem os comandos e fora da conta de "para instalar". O não identificado fica,
  porque pode ser uma estação com o firewall fechado.
- **Filtro e ordem por tipo**, e a busca também acha pelo fabricante e pelo texto do
  equipamento (`3com`, `laserjet`).
- **Etiqueta manual** (só admin, na auditoria como `descoberta.etiqueta`): em Ver detalhes,
  "O que é" e uma nota ("AP do corredor do 2º andar"). Vale pelo MAC, mesmo que o IP mude
  (sem MAC, pelo IP), e passa por cima do palpite até ser removida (migração 0100).

Os APs 3Com: só com o agente atual, aparecem como **Equipamento de rede**, pelo fabricante do
MAC. Com o agente novo, o título da página de administração ou o telnet costumam dizer que é
um AP. Os que não disserem: uma etiqueta resolve. Modelos posteriores à compra da 3Com pela HP
podem vir com MAC da HP/HPE ou da H3C (a H3C está na tabela como equipamento de rede).

## 2b. Está ligado?

Pedido de 01/01/2027: separar o computador desligado, em que só a placa de rede responde (Wake on LAN), do
ligado, e avisar na hora quando aparece um ligado sem o agente, "porque ele pode ser desligado caso demore".

Toda resposta ao ping traz um número, o TTL, e cada sistema começa de um valor. Na mesma rede ele chega inteiro:

| TTL | Quem responde | No painel |
|---|---|---|
| **240 ou mais** | Só a placa de rede: o computador está desligado (ou dormindo), à espera do Wake on LAN | **Desligado: só a placa de rede responde** |
| **121 a 239** | Windows | **Ligado · Windows** |
| **61 a 120** | Linux ou Mac | **Ligado · Linux ou Mac** |
| Não responde, mas uma porta de computador abre | Um computador com o ping fechado no firewall, como o Windows vem de fábrica | **Ligado · não responde ao ping** |

Impressora, switch e access point também respondem com 255 ligados. Por isso o TTL da placa só vira "desligado" em quem já se sabe
que é computador (pelo nome, pelas portas, pelo fabricante ou pelo sistema que ele tinha antes). No que não se sabe, o painel
diz "computador desligado ou equipamento de rede". O TTL 64 também é de celular, TV e câmera: sozinho, não diz que é computador.

**Quem vigia.** Em cada `/24`, o servidor escolhe dois agentes entre os que estão ligados, e troca quem para de falar. O agente só
aceita vigiar uma rede que é de uma placa dele, e nada fora da rede da instituição. Entre uma volta e outra, ele sabe quem ligou e a que horas,
e adianta o check-in para contar. Os outros agentes só pingam quem já está na tabela ARP deles, nas leituras de costume.

**As redes sem vigia.** Em **Descoberta de rede › Redes dos agentes**, o cartão **Vigias da rede** lista as redes em que ninguém vigia, com o prédio, o
motivo e o que fazer, e as que têm vigia, com o nome de cada um. A visão consolidada avisa quantas estão sem.

| Motivo | O que fazer |
|---|---|
| Nenhum computador com o agente | Instalar em um que costume ficar ligado |
| Nenhum computador com o agente está ligado | Ligar um dos apontados, ou instalar em um que fique ligado |
| Os agentes ligados são de uma versão que não vigia | Atualizar um dos apontados |

A que só espera o servidor escolher (ele acabou de reiniciar) aparece à parte, sem alarme. Entram as redes em que algum agente falou nos últimos
30 dias e as em que se viu computador sem o agente, de `/24` em `/24`. Quem fala pelo relé fica de fora: a rede da casa de alguém não é da instituição.
À noite, com os computadores desligados, é normal a lista crescer.

**O aviso.** O computador ligado, sem o agente, sai no canal do Telegram (e no e-mail, se marcado) com o nome, o endereço, o sistema,
a hora em que ligou e o computador mais perto com o agente, com o prédio. De quando ele liga até o aviso, passam até uns 6 minutos com o vigia a
cada 5. Os que ligam logo depois vão juntos, de 4 em 4 minutos no mínimo. Cada computador avisa **uma vez por dia**; o que só o
TTL 64 identifica avisa uma vez e pronto. Não avisam:

- quem está no inventário, mesmo com o agente calado (esse está em [Quem está sem o agente](cobertura.md));
- quem foi dispensado do agente em [Quem está sem o agente](cobertura.md);
- impressora, equipamento de rede, câmera, telefone e celular, pelo palpite ou pela etiqueta. Um aviso que não era de computador se cala
  com a etiqueta certa, em **Ver detalhes**.

O aviso não instala sozinho: a instalação automática manda a credencial de administrador a quem responder no endereço, e isso segue
restrito às faixas que alguém habilitou.

**Onde ver.** Na Descoberta de rede, cada linha diz se está ligado, o filtro **Situação** separa os ligados e os desligados, e o resumo conta os
**ligados agora**. O CSV ganhou `situacao`, `ttl` e `respondeu_em_utc`. No robô, `/ligados` (só administrador).

**Ligar.** Em **Configuração › Parâmetros**:

1. **Agentes › Vizinhos na rede**: ligado.
2. **Agentes › Vigia da rede: quem está ligado** (`PATCHD_VIZINHOS_VIGIA`): a cada 5 minutos, de fábrica; `0` desliga.
3. **Telegram › Avisos no canal**: se a lista já foi mudada, marque **computador sem o agente ligado na rede**.

Precisa do agente desta versão em pelo menos um computador de cada rede.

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
relatos dos agentes, também pelo MAC. O nome que o vizinho diz de si (NetBIOS) vale mais que o
do DNS reverso, e o IP de um agente calado há mais de um dia não conta: os dois podem ser de
quem tinha o endereço antes ([cobertura.md](cobertura.md#como-ele-decide)). O cruzamento é
atualizado ao abrir a página, sem exigir outra varredura para ocultar uma máquina recém-cadastrada. A consolidação por IP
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
  de PowerShell remoto (WinRM), GPO, `msiexec` ou SSH, conforme o palpite de sistema.
- Para instalação manual, crie o token em **Configuração › Agente** e baixe, na página dele, o
  instalador do sistema: é um arquivo só, com o token dentro.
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
| D2 | **O passivo não varre**: só sonda (e pinga) quem já está na tabela ARP | Sem barulho na rede e sem alarme no IDS |
| D3 | **A varredura é por pedido**, uma máquina por vez, só na rede dela (até 1.024 endereços), e fica na auditoria (`vizinhos.varrer`) | O servidor não manda faixa para o agente varrer: o agente não vira scanner de rede alheia |
| D4 | **O agente não instala em outra máquina** | Isso exigiria a senha de administrador em cada estação. A instalação segue pelos caminhos que já existem: os comandos e a instalação automática pelo servidor |
| D5 | **O agente não usa o pacote da descoberta do servidor** | Ele traria a biblioteca de WinRM para dentro do agente. A sondagem do agente é um pacote próprio, pequeno (`internal/vizinhos`) |
| D6 | **Até 256 vizinhos por máquina**, só os da própria rede (IPv4) | O estado vai em todo check-in |
| D7 | **Fora da rede, nada**: com o agente falando pelo relé (em casa, num hotel), ele não lê a tabela ARP, não varre e esquece o que leu; o servidor também descarta os vizinhos de um check-in que chega pelo relé e recusa o pedido de varredura para uma máquina cujo último check-in veio pelo relé (os dois valem para o agente anterior) | A rede em volta não é da instituição: seriam a TV, os celulares e o roteador da casa de alguém (dado pessoal, LGPD), e a lista do painel se encheria de aparelhos que não são computadores do parque |
| D8 | **O tipo é calculado no servidor**, com o que o agente manda cru (portas, textos, mDNS, NetBIOS) | A regra melhora com o servidor, sem trocar os agentes; a tabela de fabricantes (1 MB) não vai para cada estação |
| D9 | **O detalhe é negociado**: o agente só sonda as portas novas e manda os textos quando o servidor avisa no check-in (`neighbor_detail`) | O servidor anterior descartaria um vizinho com porta fora da lista; um agente novo com um servidor antigo continua como antes |
| D10 | **Na varredura, as portas novas só em quem respondeu** (quem apareceu na tabela ARP depois dela) | Os 1.024 endereços recebem as mesmas 4 tentativas de antes; o resto só vai para os equipamentos ligados |
| D11 | **Sem SNMP por enquanto** | Testar comunidades (`public`) é tentar senha: o IDS registra como ataque. Se for preciso, uma próxima etapa pode ler do Zabbix da instituição (pela API, com um token só de leitura) o que a equipe de rede já cadastrou, sem pacote novo para os equipamentos |

| D12 | **Só dois agentes por rede vigiam**, com um ping a cada 0,1 s, e o servidor só diz qual das redes do próprio agente | Uma rede com 200 agentes não pode ter 200 vigias; e o agente não vira scanner de rede alheia |
| D13 | **O ping é o do sistema** (no Windows, a mesma função do `ping.exe`, pela biblioteca `iphlpapi`; no Linux e no Mac, um soquete ICMP), sem abrir outro programa | O `ping.exe` chamado 250 vezes a cada 5 minutos é o que um antivírus estranha |
| D14 | **As portas não são sondadas enquanto só a placa responde** | Nada abriria, e se perderia o que se sabe do sistema |

## 5. Limites

- O TTL é o padrão de cada sistema, e quem administra pode mudá-lo. Um roteador no caminho tira 1 de cada vez; na mesma rede, nenhum.
- O Windows com o ping fechado e nenhuma das portas conhecidas aberta não aparece como ligado: fica "não se sabe".
- Nem toda placa responde com o computador desligado: o silêncio quer dizer desligado ou fora da rede.
- O vigia alcança a `/24` em volta dele. Numa rede maior, as outras partes precisam de um agente em cada uma.
- Uma rede sem nenhum agente ligado não tem vigia: o painel mostra quais são. A que não tem agente e ninguém viu não aparece, porque o patchd não sabe dela.
- A tabela ARP só tem quem já conversou com a máquina. Uma estação desligada, ou que nunca
  falou com ela, só aparece na varredura (ou na descoberta do servidor).
- O tipo é palpite, com o motivo à vista; a etiqueta corrige. Uma estação com o firewall
  fechado e MAC de fabricante de placa genérica aparece como "Não identificado" e continua na
  lista de instalação.
- O fabricante pelo MAC só existe para quem está no mesmo segmento do agente (a tabela ARP) e
  não vale para MAC aleatório. A descoberta do servidor não vê o MAC: lá, o tipo vem só das
  portas e do nome.
- O mDNS depende de o firewall da estação deixar entrar a resposta (o do Windows costuma
  deixar por alguns segundos depois da pergunta).
- Só IPv4.

## 6. O que foi testado

- A leitura da tabela ARP do Linux (`/proc/net/arp`), do Windows (a da biblioteca do sistema; sem ela, o `arp -a`, em português e em
  inglês) e do macOS (`arp -an`), com os MAC normalizados e sem broadcast nem multicast.
- O vigia com uma rede falsa: só a rede da máquina (sem ela mesma, a rede e o broadcast), a
  sondagem que não se repete antes de um dia, o esquecimento depois de uma semana, e a
  varredura (a /24 em volta, no máximo 1.024 endereços), que acha também quem está ligado com
  as portas fechadas.
- O servidor: o check-in que liga, o cruzamento com o inventário (IP, MAC e nome), o cartão
  por rede, a faixa incluída na descoberta, a varredura como job assinado (uma vez só, na
  auditoria) e o cartão da máquina. Também de ponta a ponta (`TestVizinhosDePontaAPonta`: o
  vigia, o cliente do agente e o servidor) e no Chromium.
- O tipo (`internal/devclass`): a tabela de fabricantes (3Com, H3C, Apple, VMware, Hyper-V) e
  os palpites, um por tipo, com o motivo e a confiança; a etiqueta (só admin, auditada, volta
  ao palpite quando removida) e o filtro na Descoberta (`TestTipoDosVizinhos`).
- O detalhe no agente: só com o servidor pedindo; as portas novas só em quem está ligado na
  varredura; de volta ao formato de antes quando o servidor deixa de pedir. Os cumprimentos
  contra servidores locais de verdade (SSH, telnet com negociação, HTTP com e sem título,
  HTTPS com o certificado), a resposta do NetBIOS e a do mDNS montadas byte a byte. De ponta a
  ponta (`TestTipoDePontaAPonta`): o AP 3Com, a impressora e o Windows com o tipo na tela.
- O vigia: quem liga aparece na volta seguinte, com a hora; um pacote perdido não é desligar; outra placa no mesmo endereço não herda o
  passado; o computador que dormiu não inventa hora; só a rede dele. O ping de verdade no próprio computador e, no Linux, numa rede
  isolada respondendo com 255, 128 e 64. De ponta a ponta (`TestLigouDePontaAPonta`): o agente vê ligar, o servidor avisa, a tela e o
  robô mostram.
- **Não testado aqui:** numa rede de verdade, nem com uma placa de rede respondendo pelo computador desligado. Não há outra máquina neste ambiente. A leitura
  do `arp -a` do Windows e do macOS foi testada com saídas de exemplo.
