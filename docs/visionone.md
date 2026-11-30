# Trend Vision One no PatchD

Integração **só de leitura** com a API do Trend Vision One. O PatchD consulta o que o antivírus
sabe do parque e cruza com as máquinas dele. Nenhuma chamada muda nada no Vision One: não isola,
não varre, não fecha caso. Não precisa de agente novo: tudo é do servidor (migração `0092`).

## O que aparece

Em **Configuração › Integrações › Trend Vision One** (`/painel/visionone`):

- **Máquinas do PatchD que o Vision One não conhece:** nenhum endpoint da Trend com o mesmo nome
  ou IP. Provavelmente estão sem o antivírus.
- **Agente de proteção desconectado:** status `off`, ou sem contato há mais de 7 dias.
- **Padrões e módulos desatualizados** (`componentVersion = outdatedVersion`).
- **Sem agente de proteção:** só o sensor, ou nada.
- **Sensor de detecção e resposta desligado ou desconectado.**
- **Isoladas da rede pelo Vision One.**
- **CVEs mais exploradas no parque:** as CVEs que a Trend vê nos dispositivos, na ordem da
  exploração no mundo (a Trend acompanha ataques reais), das tentativas vistas e do CVSS. Para
  cada uma: os dispositivos (e quantos estão no PatchD), quantos com a mitigação ainda aberta, e
  a correção que a Trend indica: o **KB** do Windows ou o **pacote e a versão** do Linux. Daí o
  caminho no PatchD: aprovar e instalar o KB em Patch › Sistema, ou atualizar os pacotes.
- **Dispositivos de maior risco**, com o índice de risco do Vision One.

Na **página da máquina** (aba Resumo), o cartão **Trend Vision One**: o agente de proteção
(conectado, versão, padrões), o sensor, o isolamento, o índice de risco e as CVEs da máquina, as
mais exploradas primeiro, com o KB ou o pacote que corrige.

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
  esse nome; senão, pelo IP, quando só uma máquina tem algum dos IPs. Ele só diz de quem é a
  informação: não funde identidades nem muda o inventário. Sem vínculo, o dispositivo aparece com
  "fora do PatchD".
- Configurar, testar, sincronizar e apagar o token vão para a auditoria (`visionone.*`).

## Limites

- Além do CVE, o Vision One lista vulnerabilidades com identificador de fabricante ou de outra
  base (ZDI, MS...): elas ficam com o identificador original. Cada seção é gravada à parte: a
  que o banco recusar fica com o retrato anterior e o motivo, sem derrubar as outras.
- A lista de CVEs da máquina mostra as 25 mais exploradas; de cada dispositivo, o PatchD guarda
  as 500 mais exploradas (a lista inteira fica no console da Trend).
- As CVEs vêm 50 dispositivos por página (cada um traz todas as CVEs com as correções), lidas
  direto da resposta, até 96 MiB por página; se uma página passar disso, a leitura recomeça com
  10 por página.
- O cruzamento com o PatchD é pela correção indicada (KB ou pacote): a página diz o que fazer,
  mas não cria campanha sozinha.
- Testado contra respostas no formato da documentação oficial da API (v3.0), não contra uma conta
  real: confira a primeira sincronização (a tabela de seções mostra o que deu certo).
