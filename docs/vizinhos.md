# Vizinhos na rede

Pedido de 11/12/2026: "incluir no desenvolvimento a identificação dos vizinhos, listar os
computadores que existem em volta na mesma faixa de IP que não estão listados ainda no patchd,
para que eu possa fazer a instalação de alguma maneira".

Nenhum valor real (nome de máquina, endereço, MAC) entra aqui.

## 1. O que muda em relação à descoberta do servidor

A **descoberta de rede** (Administração › Descoberta, docs/operacao.md, Aula 23.7) varre faixas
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

Em **Administração › Descoberta**, o cartão **Vizinhos vistos pelos agentes** lista, por rede
(`/24`):

- **só os que não têm o agente.** O cruzamento é o mesmo da descoberta: pelo IP, que o agente
  informa nas interfaces e no check-in, e pelo nome. O MAC, que a descoberta do servidor não
  tem, também é cruzado;
- o IP, o nome, o MAC e o **palpite de sistema** pelas portas (Windows, Linux/SSH, ou "—" para
  impressoras, roteadores e o que não atende em nenhuma delas);
- **quem viu** (a máquina com o agente, com o link) e quando, e se foi pela tabela ARP ou pela
  varredura.

E para instalar:

- **os comandos de instalação** de cada um, os mesmos da descoberta: PowerShell remoto (WinRM),
  PsExec e GPO para Windows, SSH para Linux e macOS;
- **Incluir a faixa na descoberta**: cadastra a `/24` daquela rede nas faixas da descoberta do
  servidor. Se o servidor alcança a rede e a instalação automática está ligada, a próxima
  varredura instala sozinha nas estações Windows (o fluxo da Aula 23.7);
- **Varrer a rede de uma máquina**: o job `vizinhos`, para achar também quem ainda não apareceu
  na tabela ARP.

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
