# Trend Vision One no PatchD

Integração **só de leitura** com a API do Trend Vision One. O PatchD consulta o que o antivírus
sabe do parque e cruza com as máquinas dele. Nenhuma chamada muda nada no Vision One: não isola,
não varre, não fecha caso. Não precisa de agente novo: tudo é do servidor (migração `0092`).

## Visão operacional e relatórios

Abra **Proteção › Antivírus e risco** (`/painel/visionone`). A integração também continua
acessível em Configuração › Integrações. A página inicial mostra computadores, com seis
atalhos para priorizar o atendimento:

| Lista | Evidência usada |
|---|---|
| Sem antivírus identificado | Endpoint da Trend sem agente de proteção (EPP) informado. Confirme a instalação local; não é uma prova de desinstalação. |
| Instalado e inativo | Há evidência de agente instalado na Trend e a coleta recente do agente PatchD mostra serviço obrigatório fora de execução, conforme os nomes configurados no Shield. |
| Mais afetadas | Índice de risco informado pela Trend ou vulnerabilidades abertas observadas. |
| Desconectados da Trend | EPP `off` ou último contato há mais de sete dias. O serviço pode continuar rodando. |
| Sem vínculo com a Trend | Computador do PatchD sem endpoint associado em uma consulta completa e recente; confira cadastro, nome/IP e instalação. |
| Proteção desatualizada | Padrões ou módulos informados como `outdatedVersion`. |

Os cartões têm contagens completas e um link **Baixar CSV desta lista**. A tabela tem busca
por nome, IP, usuário e local; filtros de situação, origem e prédio; e ordem
por risco, pendências, nome ou contato mais antigo. Sensor inativo, isolamento, proteção
ativa e falta de evidência também estão disponíveis no filtro de situação. Um computador
pode atender a vários filtros.

A origem inicial é **Parque do PatchD**, com uma linha por computador ativo, mesmo quando há
mais de um endpoint Trend vinculado. Escolha **Todas as origens** ou **Fora do parque ativo do
PatchD** para investigar os registros externos. Identidades ASRM sem vínculo são mantidas
separadas; o painel não funde máquinas usando nomes parecidos. Múltiplos endpoints sem
confirmação pelos serviços aparecem para conferência.

### Exportar CSV

Use **CSV dos resultados** para exportar a seleção inteira. A tela mostra 50 linhas por
página, mas o arquivo inclui **todas as páginas**, na mesma ordem e com os mesmos filtros.
Endpoint: `GET /painel/visionone/equipamentos.csv` (mesma sessão do painel). Exemplos:

- `?situacao=sem_protecao`: sem agente de proteção informado.
- `?situacao=parado`: instalação indicada pela Trend e serviço obrigatório parado/ausente.
- `?situacao=afetadas&ordem=risco`: maior risco, depois exploração alta e pendências.
- `?situacao=desconectado&predio=SEDE`: desconectados nos prédios com "SEDE" no nome.
- `?origem=trend`: registros fora do parque ativo do PatchD.

O CSV contém identificação, IP, local, prédio, situação, evidência, ação recomendada,
produtos/versões, serviços, risco, vulnerabilidades e datas/fontes. Dados desconhecidos,
inclusive risco e indicadores do sensor, ficam vazios quando não há evidência. Tem BOM
UTF-8, separador `;`, proteção contra fórmulas e registro na auditoria de exportações.
Leitores podem consultar e exportar; alterações de configuração continuam só para admins.

### Risco, vulnerabilidades e atualidade

**Maior risco** usa o índice da Trend (0 a 100), depois vulnerabilidades abertas com
exploração alta e quantidade aberta. Índice ausente não vira zero. **Mais pendências**
prioriza a quantidade aberta. Esses indicadores não são contagens de infecções ou alertas
de malware: esta integração consulta inventário, vulnerabilidades e índice de risco.

Vulnerabilidades abertas são as com mitigação `new` ou `inProgress`. Situação ausente é
contada separadamente, não como aberta nem como resolvida. A mesma vulnerabilidade em
vários IDs Trend vinculados ao mesmo computador conta uma vez. Os números refletem os
registros guardados, limitados às 500 vulnerabilidades prioritárias por dispositivo Trend.

A consulta aos serviços usa a lista configurada em **Shield › Política** e coleta de até
48 horas. Quando esses serviços estão ativos e a Trend está desconectada, as duas evidências
ficam visíveis; o painel não chama isso de serviço parado. Sem coleta válida ou sem lista
configurada, não é possível afirmar o estado dos serviços.

Cada fonte mostra sua atualidade. Uma consulta que falha mantém os dados anteriores e
identifica a falha. Ausência de vínculo e ausência de proteção só são classificadas com
uma consulta de endpoints completa e recente: até o maior prazo entre 24 horas e duas vezes
o intervalo configurado. Integração desligada ou sem sincronização fica identificada.

As CVEs e correções detalhadas ficam na aba **Vulnerabilidades**; a saúde das consultas e
os erros ficam em **Sincronização**. Na página de cada equipamento, o cartão da Trend é
compacto, com risco e proteção visíveis, e detalhes/CVEs recolhidos inicialmente. O link
**Ver na visão de segurança** abre o filtro exato desse equipamento.

A reorganização utiliza o servidor e o banco existentes: não exige nova migração nem
atualização do agente. O filtro de serviços parados depende de um agente que já envie essa
coleta; consulte [diagnóstico dos serviços](antivirus-servicos.md).

## O que é consultado

| Endpoint da API | Para quê | Permissão do papel |
|---|---|---|
| `GET /v3.0/endpointSecurity/endpoints` | inventário: agente de proteção, sensor, isolamento | Endpoint Inventory › View |
| `GET /v3.0/asrm/vulnerableDevices` | as CVEs de cada dispositivo, com os KBs e os pacotes | Dashboards & Reports › Reports › View |
| `GET /v3.0/asrm/highRiskDevices` | o índice de risco de cada dispositivo | Dashboards & Reports › Reports › View |

As duas consultas do `asrm` usam **créditos alocados ao Cyber Risk Exposure Management**. Sem
eles (ou sem a permissão), a seção falha com "sem permissão ou sem créditos" e fica com o
retrato anterior; os endpoints continuam sendo sincronizados.

O último usuário conectado, que o inventário da Trend traz, **não é guardado**: não serve à
segurança do parque e é dado pessoal.

## Configurar

1. **A chave mestra das integrações.** É a mesma do Apple Business (`PATCHD_INTEGRATIONS_KEY_FILE`).
   Se ainda não existe, gere e configure conforme [apple-business.md](apple-business.md), "Preparar
   o servidor". Sem ela, o painel avisa e o token não se guarda.
2. **A chave de API no Vision One.** No console, em Administration › API Keys, crie uma chave com
   um papel **só de visualização**, com as permissões da tabela acima. Anote a região da conta (a
   do endereço do console).
3. **No PatchD**, como administrador, em Configuração › Integrações › Trend Vision One ›
   Configuração: marque **Integração ligada**, escolha a **região**, cole o **token** e o
   **intervalo** (padrão: 6 horas). Grave.
4. **Testar a conexão** faz uma consulta leve (10 endpoints). **Sincronizar agora** pede a
   sincronização, que começa em até 1 minuto, em qualquer servidor (um por vez, pela trava).

## Segurança

- **O token** é cifrado com a chave mestra das integrações (HPKE: ML-KEM-768/X25519,
  ChaCha20-Poly1305) antes de ir para o banco. Ele nunca volta para a tela, o log ou a auditoria;
  o campo do formulário é de senha e, vazio, mantém o guardado. **Apagar o token** desliga a
  integração.
- **O endereço** da API vem só da lista de regiões oficiais. O `nextLink` da paginação só é
  seguido no mesmo host e no mesmo caminho; redirecionamentos não são seguidos (o token iria
  junto). Respostas limitadas a 32 MiB (96 MiB nas páginas de CVEs), até 400 páginas por consulta (4000 nas CVEs), e o `Retry-After` das
  respostas 429 é respeitado (no máximo 60 segundos, 3 tentativas).
- **O vínculo** com a máquina do PatchD é pelo nome curto (sem domínio) quando só uma máquina tem
  esse nome e só um endpoint do Vision One também (vários "MacBook-Pro" lá não são o único do
  PatchD; `localhost` nunca liga); senão, pelo IP, quando só uma máquina tem algum dos IPs, e ela ainda não tem o seu endpoint pelo nome: o
  endereço da casa de cada um (192.168.0.x) se repete, e o notebook de fora do PatchD apareceria na página de outro. Para o vínculo não contam
  os endereços que se repetem em computadores diferentes: link-local (169.254.x.x, fe80::),
  multicast e os gateways padrão das redes virtuais (Docker 172.17.0.1, libvirt 192.168.122.1,
  VirtualBox 192.168.56.1); sem eles, um servidor fora do PatchD com Docker seria ligado ao
  único computador do PatchD com Docker. Ele só diz de quem é a
  informação: não funde identidades nem muda o inventário. Sem vínculo, o dispositivo aparece com
  "fora do PatchD".
- Configurar, testar, sincronizar e apagar o token vão para a auditoria (`visionone.*`).

## Limites

- Além do CVE, o Vision One lista vulnerabilidades com identificador de fabricante ou de outra
  base (ZDI, MS...): elas ficam com o identificador original. Cada seção é gravada à parte: a
  que o banco recusar fica com o retrato anterior e o motivo, sem derrubar as outras.
- A lista recolhível de CVEs da máquina mostra as 25 mais exploradas; de cada dispositivo, o PatchD guarda
  as 500 mais exploradas (a lista inteira fica no console da Trend).
- As CVEs vêm 50 dispositivos por página (cada um traz todas as CVEs com as correções), lidas
  direto da resposta, até 96 MiB por página; se uma página passar disso, a leitura recomeça com
  10 por página.
- O cruzamento com o PatchD é pela correção indicada (KB ou pacote): a página diz o que fazer,
  mas não cria campanha sozinha.
- Testado contra respostas no formato da documentação oficial da API (v3.0), não contra uma conta
  real: confira a primeira sincronização (a tabela de seções mostra o que deu certo).
