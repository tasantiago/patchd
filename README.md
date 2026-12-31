# patchd

**Inventário de ativos, gestão de atualizações e conformidade de endpoints.**

O **patchd** é um projeto de gerenciamento centralizado de estações e servidores, desenvolvido principalmente em **Go**, com arquitetura composta por um agente instalado nos dispositivos e um servidor responsável por receber informações, aplicar políticas e coordenar operações autorizadas.

O objetivo é oferecer uma base para compreender **quais equipamentos existem, o que está instalado, quais atualizações estão pendentes e quais ações tiveram seu resultado efetivamente comprovado** em ambientes Windows, Linux e macOS.

> **Estado do projeto:** em desenvolvimento. A presença de uma funcionalidade nos requisitos ou na Wiki não significa, por si só, que ela esteja implementada ou pronta para produção. Consulte a versão do código, os testes e a documentação operacional antes de utilizá-la.

**[Instalar servidor do zero](#instalar-um-servidor-novo-do-zero)** · **[Gerar e publicar uma nova versão](#gerar-e-publicar-uma-nova-versão-do-servidor-e-do-agente)** · **[Documentação (Wiki)](https://github.com/tasantiago/patchd/wiki)** · **[Trilha Júnior](https://github.com/tasantiago/patchd/wiki/Trilha-junior)** · **[Trilha Pleno](https://github.com/tasantiago/patchd/wiki/Trilha-pleno)** · **[Manual do Usuário](https://github.com/tasantiago/patchd/wiki/Manual-do-usuario)** · **[Como contribuir](https://github.com/tasantiago/patchd/wiki/Como-contribuir)**

---

## Por que o patchd existe?

Em uma rede com muitos dispositivos, uma estação pode aparecer como conectada e ainda assim estar com o inventário antigo; uma atualização pode ter sido executada sem que sua aplicação tenha sido confirmada; e duas fontes de dados podem apresentar informações diferentes sobre o mesmo software.

O patchd procura tratar essas situações de forma verificável, separando:

- **Identificação e comunicação:** o dispositivo está registrado e consegue conversar com o servidor?
- **Inventário:** quais informações foram coletadas, de que fonte e em qual momento?
- **Atualizações:** quais correções estão disponíveis, instaladas ou ainda exigem verificação?
- **Conformidade:** o estado observado atende à política definida?
- **Operações remotas:** uma tarefa foi autorizada, executada e teve seu efeito confirmado?

A distinção entre **dado inexistente**, **dado desatualizado** e **estado conforme** é central para evitar conclusões incorretas.

## Visão geral da arquitetura

```mermaid
flowchart TB
    UI[Operadores / Interface web] --> API[patchd-server / API]
    API <--> DB[(PostgreSQL)]
    API <--> A1[patchd-agent / Windows]
    API <--> A2[patchd-agent / Linux]
    API <--> A3[patchd-agent / macOS]
    A1 --> W[Fontes nativas do Windows]
    A2 --> L[Fontes nativas do Linux]
    A3 --> M[Fontes nativas do macOS]
```

*Diagrama conceitual: os protocolos, fluxos e componentes efetivamente habilitados dependem da versão do projeto.*

| Componente | Responsabilidade principal |
| --- | --- |
| `patchd-agent` | Identificar o endpoint, coletar dados e executar somente ações tipadas e autorizadas. |
| `patchd-server` | Receber e validar dados, persistir observações, avaliar políticas e coordenar tarefas e campanhas. |
| PostgreSQL | Armazenar informações necessárias à operação do servidor. |
| Interface web | Oferecer acesso às informações e operações disponíveis para cada perfil autorizado. |
| Fontes do sistema operacional | Fornecer evidências de software, sistema operacional e atualizações, conforme suporte da versão. |

**Princípio de arquitetura:** o agente coleta e executa; o servidor define as políticas e as autorizações.

Saiba mais em [Arquitetura](https://github.com/tasantiago/patchd/wiki/Arquitetura) e [Fluxos principais](https://github.com/tasantiago/patchd/wiki/Fluxos-principais).

### Um arquivo para instalar

Na página do token de registro, o painel monta o instalador de cada sistema: `.msi` para o Windows, `.pkg` para o Mac, `.deb` e `.rpm` para o Linux. O endereço do servidor, a CA e o token já vão dentro. No Windows, são dois cliques e **Sim**; em muitos computadores de uma vez, o mesmo arquivo com `msiexec /i … /qn`, pela GPO ou pela ferramenta que a equipe já usa. O passo a passo está em [docs/instalar-no-windows.md](docs/instalar-no-windows.md).

### Macs, sem o Apple Business

O agente cuida dos Macs sozinho, sem conta na Apple, perfil nem MDM. O painel monta o instalador (`.pkg`), já com o token de registro. Daí em diante, o agente cuida do inventário, das vulnerabilidades, dos programas, do FileVault e da atualização do próprio macOS, em que a pessoa, no máximo, escolhe a hora. Em **Computadores → Macs** estão todos eles, com o que falta e por que cada um ainda não atualizou. O que dá para fazer, o que a Apple exige e os limites estão em [docs/macos.md](docs/macos.md).

### Computadores com Linux

O painel monta o instalador (`.deb` ou `.rpm`), já com o token de registro. Daí em diante, quem atende resolve de longe o que antes pedia o terminal ou a visita: instalar um programa com um clique, reparar o gerenciador de pacotes, destravar o som, a área de trabalho ou o login do domínio. A pessoa também instala sozinha, pela Central, o que a TI ofereceu. Em **Computadores → Linux** estão todos eles, com o que cada um precisa e até quando a versão da distribuição recebe correções. Valem o Ubuntu, o Debian e os derivados deles (Mint, Zorin, Pop!_OS e outros), o RHEL e os parentes dele, o Fedora e o openSUSE. As versões conferidas e os limites estão em [docs/linux.md](docs/linux.md).

### Apple Business (opcional)

A integração nativa usa o MDM hospedado pela Apple para importar dispositivos, associar Blueprints autorizados e acompanhar campanhas de atualização do macOS pela versão efetivamente instalada. Reutiliza PostgreSQL, inventário e campanhas do PatchD, sem novo servidor MDM ou contêiner obrigatório. O agente continua complementar; a correlação por serial evita duplicar o mesmo equipamento.

Comece em **Configuração → Integrações → Apple Business**. A integração inicia desabilitada e em modo somente leitura. É necessário gerar uma chave mestra externa ao banco e cadastrar a conta API Apple. Consulte [configuração, Docker/Podman, primeiro teste, permissões e limites](docs/apple-business.md). A validação automatizada usa mocks; a conta Apple real ainda precisa confirmar autenticação, permissões e o comportamento dos Macs piloto antes de produção.

## Áreas funcionais

Para acompanhar a proteção pela **Trend Vision One**, use **Proteção → Antivírus e risco**.
As listas de equipamentos sem proteção identificada, com serviços parados e de maior risco
têm filtros e exportação CSV de todos os resultados. Consulte [a configuração e os critérios dos relatórios](docs/visionone.md).

Para o **acesso remoto**, desligado por padrão:

- a **Tela remota** do próprio patchd, no Windows e no Linux: o admin vê, ou vê e controla, a tela
  pelo painel, sem instalar nada e com o aceite de quem está na máquina (nas TVs e nos painéis sem teclado, um
  administrador pode dar uma [exceção](docs/excecoes.md), com motivo e prazo)
  ([docs/tela-remota.md](docs/tela-remota.md)). Cada sessão fica na auditoria.

As áreas abaixo representam o **escopo e a direção do projeto**, e não uma garantia de disponibilidade integral em todas as revisões.

| Área | O que se pretende gerenciar |
| --- | --- |
| Inventário | Dispositivos, sistema operacional, softwares, versões e evidências de coleta. |
| Atualizações | Consultas às fontes nativas e identificação de correções disponíveis ou instaladas. |
| Conformidade | Avaliação baseada em políticas, fonte dos dados e atualidade das observações. |
| Jobs | Solicitação, autorização, acompanhamento e verificação de tarefas específicas. |
| Campanhas | Planejamento de implantações controladas, por etapas ou anéis; executar de novo ou repetir toda semana ou todo mês. |
| Segurança | Identidade dos agentes, autenticação, autorização e rastreabilidade de operações. |
| Autoatendimento | Catálogo, solicitações e sugestões de software, quando suportados e habilitados. |
| Shield | Pontuação de proteção de cada máquina (0–100%), selo 100%, sequência, níveis, conquistas, missões e ranking coletivo; desligado por padrão. |

Para requisitos e limites detalhados, consulte [docs/requisitos.md](docs/requisitos.md), [docs/fontes-de-verdade.md](docs/fontes-de-verdade.md) e [docs/seguranca.md](docs/seguranca.md).

## Por onde começar

| Perfil | Caminho recomendado |
| --- | --- |
| **Usuário ou operador** | [Manual do Usuário](https://github.com/tasantiago/patchd/wiki/Manual-do-usuario) → [Utilização](https://github.com/tasantiago/patchd/wiki/Usuario-03-Utilizacao). |
| **Administrador** | [Servidor novo do zero](#instalar-um-servidor-novo-do-zero) → [Instalação](https://github.com/tasantiago/patchd/wiki/Usuario-01-Instalacao) → [Configuração](https://github.com/tasantiago/patchd/wiki/Usuario-02-Configuracao) → [Diagnóstico](https://github.com/tasantiago/patchd/wiki/Usuario-05-Diagnostico). |
| **Desenvolvedor júnior** | [Trilha Júnior](https://github.com/tasantiago/patchd/wiki/Trilha-junior): funcionamento do sistema, agente, inventário, atualizações e diagnóstico. |
| **Desenvolvedor pleno** | [Trilha Pleno](https://github.com/tasantiago/patchd/wiki/Trilha-pleno): arquitetura, API, persistência, resiliência, jobs e integrações. |
| **Desenvolvedor de interface** | [Módulo de Edição de Layout](https://github.com/tasantiago/patchd/wiki/Modulo-edicao-de-layout). |
| **Colaborador** | [Como contribuir](https://github.com/tasantiago/patchd/wiki/Como-contribuir) e [Primeiras issues](https://github.com/tasantiago/patchd/wiki/Primeiras-issues). |

## Instalar um servidor novo do zero

Escolha o roteiro conforme o sistema e o motor de contêineres da VM:

| Ambiente | Roteiro completo |
| --- | --- |
| Ubuntu 24.04 LTS, Docker Engine e Compose V2 | [Instalação com Docker](#instalação-com-docker-engine-e-compose-v2-ubuntu-2404). |
| RHEL 10, Podman sem root e Quadlet | [Instalação com Podman](#instalação-com-podman-sem-root-e-quadlet-rhel-10). |

Os dois caminhos obtêm o código do Git, criam a configuração e as chaves desta instalação, preparam TLS, sobem PostgreSQL e servidor e criam o primeiro administrador. **Nenhum binário, volume, certificado ou segredo precisa ser extraído do contêiner `dev`.** O host não precisa de Go: o [Dockerfile de produção](deploy/Dockerfile) compila o servidor em uma imagem oficial de Go.

### Instalação com Docker Engine e Compose V2 (Ubuntu 24.04)

Este roteiro usa uma **VM Ubuntu 24.04 LTS de 64 bits (amd64 ou arm64), Docker convencional com daemon rootful e Compose V2**. Para Podman, siga a seção própria abaixo: usuário, permissões e comandos de serviço são diferentes.

#### 1. Preparar a VM

Tenha um nome DNS para o servidor, acesso administrativo à VM e saída HTTPS para GitHub, registro de imagens e módulos Go. Reserve espaço para imagens de build, banco, conteúdo dos pacotes e backups; o primeiro build precisa de vários GB livres. A instalação precisa de um certificado TLS para o nome DNS escolhido.

No Ubuntu novo, abra um terminal administrativo e instale as ferramentas:

```bash
sudo -i
apt-get update
apt-get install -y git ca-certificates curl openssl acl
```

Instale o Docker pelo [repositório oficial para Ubuntu](https://docs.docker.com/engine/install/ubuntu/). Na VM nova, sem outra instalação de Docker/containerd:

```bash
install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
chmod a+r /etc/apt/keyrings/docker.asc

cat > /etc/apt/sources.list.d/docker.sources <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF

apt-get update
apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
systemctl enable --now docker
docker run --rm hello-world
docker compose version
```

Continue no mesmo terminal administrativo. O roteiro usa Docker convencional, com daemon rootful; para operação sem root, use o guia de Podman. Se já houver Docker ou containerd no host, confira os conflitos de pacotes na documentação oficial antes de instalar.

#### 2. Clonar o projeto e definir os dados da instalação

```bash
git clone https://github.com/tasantiago/patchd.git /opt/patchd
cd /opt/patchd
git rev-parse HEAD

# Substitua pelo nome DNS real, apontando para esta VM.
PATCHD_FQDN='patchd.exemplo.invalid'

# Rótulo local da imagem, não uma tag de release publicada no GitHub.
PATCHD_INSTALACAO_VERSION='v0.0.0-instalacao.1'
```

O domínio `.invalid` é ilustrativo: substitua-o antes de continuar e confira a resolução com `getent hosts "$PATCHD_FQDN"`. Para uma implantação aprovada, selecione a tag ou o commit definido pela equipe e registre o hash antes do build. O rótulo passado ao build não faz checkout de uma versão.

Crie a configuração de produção a partir do modelo versionado:

```bash
cp deploy/.env.exemplo deploy/.env
chmod 600 deploy/.env
sed -i "s|^PATCHD_PUBLIC_URL=.*|PATCHD_PUBLIC_URL=https://${PATCHD_FQDN}:8443|" deploy/.env
sed -i 's/^PATCHD_HTTP_BIND=.*/PATCHD_HTTP_BIND=127.0.0.1/' deploy/.env
cat >> deploy/.env <<'ENV'
PATCHD_HTTP_LISTEN_ADDR=
PATCHD_AGENT_CA_FILE=/run/patchd/tls/ca.crt
ENV

umask 077
mkdir -p deploy/secrets deploy/tls releases
chmod 700 deploy/secrets deploy/tls releases
```

Esse início usa login local. AD/LDAP, OIDC/Keycloak, SMTP, descoberta e guarda de BIOS são integrações opcionais; os campos correspondentes podem continuar vazios. O Compose da raiz (`docker-compose.yml`) é de desenvolvimento; para este servidor, use os arquivos de `deploy/` e o wrapper `./deploy/compose.sh`.

#### 3. Compilar a imagem de produção

```bash
docker build -f deploy/Dockerfile \
  --build-arg VERSION="$PATCHD_INSTALACAO_VERSION" \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  -t "patchd-server:$PATCHD_INSTALACAO_VERSION" .

docker run --rm --network none "patchd-server:$PATCHD_INSTALACAO_VERSION" -version
```

O build baixa a imagem oficial do Go e os módulos e produz uma imagem final com o binário, os certificados públicos de confiança e as pastas de dados. Os segredos locais ficam fora do contexto de build pelo `.dockerignore`.

Se a rede usa inspeção TLS, obtenha o certificado **público** da CA com a equipe de infraestrutura e coloque-o em `.docker/certs/` como PEM com extensão `.crt` antes do build. Configure também a confiança e o proxy do host/Docker conforme a rede. A origem desse certificado é a PKI da organização; não é necessário copiá-lo de um ambiente de desenvolvimento.

#### 4. Gerar a chave de jobs desta instalação

Para uma **parque novo**, gere o par usando a imagem recém-compilada:

```bash
docker run --rm --network none --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$PWD/deploy/secrets,dst=/segredos" \
  "patchd-server:$PATCHD_INSTALACAO_VERSION" \
  job keygen -out /segredos/job_signing_key \
  > deploy/secrets/job_signing_key.pub
```

A privada fica em `deploy/secrets/job_signing_key`; a pública, em `job_signing_key.pub`, será usada no build dos agentes. A geração recusa sobrescrever uma privada existente. Guarde uma cópia protegida da privada fora desta VM.

Se estiver **migrando um parque existente**, preserve a chave de jobs de produção e os dados dessa implantação: gerar outra chave faz os agentes antigos recusarem os jobs. Isso é uma migração, diferente de criar uma instalação independente.

#### 5. Preparar TLS

Gere uma chave e uma solicitação de certificado novas nesta VM:

```bash
openssl req -new -newkey rsa:3072 -nodes \
  -keyout deploy/tls/server.key \
  -out deploy/tls/server.csr \
  -subj "/CN=${PATCHD_FQDN}" \
  -addext "subjectAltName=DNS:${PATCHD_FQDN}"
```

Entregue somente o `server.csr` à CA da organização. Prepare os arquivos:

| Arquivo | Conteúdo |
| --- | --- |
| `deploy/tls/server.key` | A chave privada gerada acima, sem senha interativa, protegida por permissões. |
| `deploy/tls/server.crt` | Certificado emitido para esse DNS, seguido das intermediárias necessárias, em PEM. |
| `deploy/tls/ca.crt` | Certificado ou conjunto de certificados públicos da CA para confiar nessa cadeia. |

Para montar um **laboratório isolado sem uma CA existente**, siga [TLS de laboratório](docs/tls-laboratorio.md) depois de gerar o CSR. O exemplo cria uma CA nova fora do repositório e assina esse CSR; não usa arquivos do contêiner de desenvolvimento.

O nome em `PATCHD_PUBLIC_URL` precisa constar no SAN do certificado. Navegadores e agentes devem confiar na CA; distribua apenas o certificado público da CA pelos meios da organização. A privada da CA não pertence ao servidor da aplicação.

#### 6. Preparar os demais segredos e as permissões

Com a chave de jobs, o `.env` e o TLS presentes:

```bash
./deploy/gerar-segredos.sh

# O servidor da imagem roda como UID 65532. Segredos do Compose preservam
# as permissões dos arquivos do host; o diretório TLS também precisa ser legível.
for arquivo in database_url job_signing_key bios_escrow_key oidc_client_secret metrics_token smtp_password telegram_token; do
  setfacl -m u:65532:r "deploy/secrets/$arquivo"
done
setfacl -m u:65532:rx deploy/tls releases
setfacl -m u:65532:r deploy/tls/server.key deploy/tls/server.crt deploy/tls/ca.crt

./deploy/compose.sh config --quiet
./deploy/compose.sh config --services
```

O script gera a senha e a URL do PostgreSQL, o token de métricas e os arquivos vazios das integrações opcionais. Ele não substitui segredos existentes. A senha do PostgreSQL é usada na criação inicial do volume; trocar apenas o arquivo depois não altera a senha de um banco já inicializado.

O resultado de `config --services` deve listar `postgres` e `server`. Use `config --quiet` para validar sem imprimir a configuração inteira. Nos comandos operacionais, o wrapper evita que variáveis `PATCHD_*` exportadas no terminal substituam o `deploy/.env`.

#### 7. Subir o PostgreSQL e o servidor

```bash
./deploy/atualizar.sh "$PATCHD_INSTALACAO_VERSION"
./deploy/compose.sh ps
./deploy/compose.sh logs --tail 50 server
```

O mesmo script atende à primeira instalação: sobe o banco, constrói a imagem do commit atual, identifica que o banco está vazio, registra a versão, sobe o servidor e espera o healthcheck. A construção inicial do passo 3 permite gerar a chave antes desse fluxo; o build seguinte reaproveita o cache.

As migrations são incorporadas ao binário e aplicadas automaticamente antes de abrir a API. O PostgreSQL usa a imagem e o caminho de volume definidos em `deploy/compose.yaml`; não é necessário instalar PostgreSQL nem executar SQL manualmente no host.

Confira HTTPS a partir da VM e depois de uma máquina cliente autorizada:

```bash
curl --fail --show-error --cacert deploy/tls/ca.crt \
  "https://${PATCHD_FQDN}:8443/healthz"
```

Espere HTTP 200 e os dois serviços saudáveis. O `/healthz` diz que o processo está de pé, e é o que o contêiner usa para reiniciar; o `/readyz` diz também que o banco responde (503 quando não), e é o que serve a um balanceador ou a um monitor. Libere o acesso à porta HTTPS nas regras de rede da implantação. Considere as [regras de firewall e portas publicadas pelo Docker](https://docs.docker.com/engine/install/ubuntu/#firewall-limitations), inclusive ao usar UFW.

| Porta | Uso neste roteiro |
| --- | --- |
| TCP 8443 | HTTPS para painel, API e agentes; limitar às redes autorizadas. |
| TCP 5432 | Banco na rede interna do Compose, sem publicação no host. |
| TCP 9090 | Métricas com token, publicadas somente em `127.0.0.1` por padrão. |
| TCP 8080 | Listener HTTP desativado neste roteiro; o mapeamento do Compose fica limitado a `127.0.0.1`. |

#### 8. Criar o primeiro administrador e entrar

Não há usuário ou senha padrão. Crie uma conta local, passando a senha pela entrada padrão:

```bash
read -r -s -p 'Senha do administrador (12 ou mais, sem palavras óbvias): ' PATCHD_ADMIN_PASSWORD
printf '\n'
printf '%s\n' "$PATCHD_ADMIN_PASSWORD" | \
  ./deploy/compose.sh exec -T server /patchd-server user create -name admin -role admin
unset PATCHD_ADMIN_PASSWORD

./deploy/compose.sh exec -T server /patchd-server user list
```

Abra **`https://SEU_FQDN:8443/painel/entrar`** no navegador que confia na CA e use a conta criada. A senha não deve ser colocada como argumento, gravada no `.env` ou enviada a um repositório.

#### 9. Preparar agentes e validar o primeiro equipamento

O servidor já pode operar com banco, HTTPS e login local. Para receber equipamentos, prepare agentes dessa instalação:

| Material | Onde é criado e utilizado |
| --- | --- |
| Chave privada de jobs | Gerada no passo 4; permanece protegida no servidor e assina jobs. |
| Chave pública de jobs | `deploy/secrets/job_signing_key.pub`; embutida no agente como `PATCHD_JOB_PUBKEY`. |
| Chave de assinatura de releases | Gerada na estação de build/administração; a privada fica fora do servidor. A pública é `PATCHD_UPDATE_PUBKEY` no build dos agentes. |
| CA pública do servidor | `deploy/tls/ca.crt`; distribuída aos clientes, conforme o método de instalação. |
| Token de enrollment | Criado no servidor para registrar agentes, com prazo e quantidade de usos definidos. |

Chaves de jobs, assinatura de releases e TLS têm funções diferentes. Um agente compilado com outra pública de jobs não executará as tarefas deste servidor. O código e as ferramentas de build vêm do Git; não reutilize um executável desconhecido extraído de um contêiner.

Para conferir a pública no servidor e criar um token de piloto com um uso e validade de duas horas:

```bash
./deploy/compose.sh exec -T server /patchd-server job pubkey
./deploy/compose.sh exec -T server /patchd-server token create -uses 1 -ttl 2h -note 'piloto inicial'
```

O token é exibido uma única vez: guarde-o pelo meio autorizado, sem publicar a saída. Para build e publicação de agentes, consulte [operação e rotação de chaves](docs/operacao.md); no RHEL/Podman, [deploy/agente.sh](deploy/agente.sh) usa uma imagem oficial de Go no próprio host. No Docker, as ferramentas também podem ser executadas em um contêiner oficial de Go, conforme [build de agentes sem o dev](docs/build-agentes-sem-dev.md).

Com uma versão do agente publicada, o caminho mais curto é o painel: em **Configuração › Agente**, crie o token e baixe, na página dele, o instalador do sistema. É um arquivo só, com a URL, a CA e o token dentro ([Windows](docs/instalar-no-windows.md), [Mac](docs/macos.md), [Linux](docs/linux.md)). Comece por uma máquina de homologação. Confira registro, primeiro check-in e inventário antes de ampliar o parque. Para automação com pacotes ZIP ou scripts avulsos, use [o guia de pacotes de scripts](docs/pacotes-de-scripts.md).

#### 10. Fechar a instalação com backup e recuperação

```bash
./deploy/backup.sh
```

Configure a agenda e ensaie a restauração conforme [docs/operacao.md](docs/operacao.md). Preserve fora desta VM as cópias do banco, a configuração, as chaves e o conteúdo necessário à recuperação.

| Dados | Persistência |
| --- | --- |
| Banco | Volume `pgdata` do Compose. |
| Pacotes e conteúdo | Volume `conteudo`; inclui os ZIPs usados pelos jobs de scripts. |
| Cache de repositórios | Volume `repocache`. |
| Releases de agentes | Diretório `releases/` no host, montado somente para leitura no servidor. |
| Configuração e segredos | `deploy/.env`, `deploy/secrets/` e `deploy/tls/`, fora do Git. |

O backup lógico do banco não contém os arquivos dos volumes e diretórios acima. Não use `down -v` para manutenção rotineira: isso remove os volumes. Excluir um cadastro de script também não é uma política de limpeza dos arquivos usados por jobs emitidos.

#### Problemas na primeira subida

| Sintoma | Conferir |
| --- | --- |
| Build falha com CA desconhecida | Confiança do host/daemon, proxy e CA pública em `.docker/certs/`; refazer o build após corrigir. |
| Arquivo de segredo ou TLS ausente | Passos 4 a 6, nomes de arquivo e execução de `gerar-segredos.sh`. |
| `permission denied` em TLS/segredo | ACL dos arquivos e permissão de travessia da pasta TLS para o UID 65532. |
| Banco não fica saudável | `./deploy/compose.sh logs --tail 50 postgres`, disco e estado do volume. |
| Servidor não fica saudável | `./deploy/compose.sh logs --tail 50 server`; conexão com banco, TLS e migrations. |
| HTTPS falha no cliente | DNS, SAN, cadeia emitida e confiança na CA; testar sem desabilitar TLS. |
| Login negado | Primeiro administrador criado, senha e URL HTTPS corretas. |
| Painel não oferece agente para baixar | Build, assinatura e publicação de uma release ainda precisam ser feitos. |
| Agente recusa jobs | Pública embutida no build precisa corresponder à privada desta instalação. |

### Instalação com Podman sem root e Quadlet (RHEL 10)

Este roteiro usa uma **VM RHEL 10 de 64 bits (amd64 ou arm64), Podman 5 ou superior, systemd e SELinux ativo**. O build vem do Git e do mesmo Dockerfile de produção; não precisa de Docker, Compose, Go no host ou arquivos do contêiner `dev`. O RHEL precisa estar registrado e ter acesso aos repositórios de pacotes, ao GitHub, ao registro de imagens e aos módulos Go.

#### P1. Preparar a VM como root

No terminal administrativo da VM nova:

```bash
sudo -i
dnf install -y git ca-certificates curl openssl
PATCHD_PREPARO_DIR="$(mktemp -d /tmp/patchd-preparo.XXXXXX)"
git clone https://github.com/tasantiago/patchd.git "$PATCHD_PREPARO_DIR"
bash "$PATCHD_PREPARO_DIR/deploy/podman/preparar-vm.sh" \
  -u patchd -d /srv/patchd -p 8443
```

O script instala Podman e dependências, cria o usuário `patchd`, confere as faixas de subuid/subgid, habilita *linger*, prepara o diário persistente do systemd e configura o armazenamento em `/srv/patchd/containers/storage`, com os rótulos do SELinux. Reserve espaço para builds, volumes e crescimento do banco; o script avisa abaixo de 15 GB livres. Decida o local do armazenamento antes do primeiro uso do Podman.

Se o firewalld estiver ativo, o script abre `8443/tcp` na zona padrão; ajuste a regra às redes autorizadas. Se estiver inativo, providencie a liberação no firewall usado pela implantação. O exemplo mantém a URL com `:8443`; o redirecionamento opcional da 443 é explicado em [docs/podman.md](docs/podman.md).

Entre no usuário do serviço. **Todos os próximos comandos deste roteiro são executados como `patchd`, sem `sudo podman`:**

```bash
sudo -iu patchd
export XDG_RUNTIME_DIR="/run/user/$(id -u)"
systemctl --user show-environment >/dev/null
podman version
podman info --format '{{.Store.GraphRoot}}'
```

O último comando deve apontar para `/srv/patchd/containers/storage`. O armazenamento de `root` é outro; executar os comandos como root não encontra os serviços ou as imagens desse usuário. O *linger* mantém o systemd do usuário ativo após logout e no boot.

#### P2. Clonar e configurar a instalação

```bash
git clone https://github.com/tasantiago/patchd.git "$HOME/patchd"
cd "$HOME/patchd"
git rev-parse HEAD

# Substitua pelo DNS real desta VM.
PATCHD_FQDN='patchd.exemplo.invalid'
# Rótulo local de implantação; não faz checkout de uma tag do GitHub.
PATCHD_INSTALACAO_VERSION='v0.0.0-instalacao.1'
getent hosts "$PATCHD_FQDN"

umask 077
cp deploy/.env.exemplo deploy/.env
chmod 600 deploy/.env
sed -i "s|^PATCHD_PUBLIC_URL=.*|PATCHD_PUBLIC_URL=https://${PATCHD_FQDN}:8443|" deploy/.env
sed -i 's/^PATCHD_HTTP_BIND=.*/PATCHD_HTTP_BIND=127.0.0.1/' deploy/.env
# No RHEL, o Cockpit costuma usar 9090; reserve 9091 para as métricas.
sed -i 's/^PATCHD_METRICS_PORT=.*/PATCHD_METRICS_PORT=9091/' deploy/.env
cat >> deploy/.env <<'ENV'
PATCHD_HTTP_LISTEN_ADDR=
PATCHD_AGENT_CA_FILE=/run/patchd/tls/ca.crt
ENV
mkdir -p deploy/secrets deploy/tls releases
chmod 700 deploy/secrets deploy/tls releases

./deploy/podman/instalar.sh
```

Substitua `.invalid` antes de continuar e selecione o commit ou a tag aprovada antes do build. O `instalar.sh` confere Podman, systemd e portas; gera os arquivos do Quadlet em `~/.config/containers/systemd/`, o ambiente em `~/.config/patchd/servidor.env` e o timer de backup. Também baixa a imagem do PostgreSQL e anota `PATCHD_MOTOR=podman` no `deploy/.env`. Ele ainda não inicia os serviços.

Neste início, AD/LDAP, OIDC/Keycloak e SMTP podem permanecer vazios: o primeiro login será local. Se houver proxy ou inspeção TLS, configure a saída e a confiança do host/Podman e coloque a CA pública da organização em `.docker/certs/*.crt` antes do build, conforme [o guia de rede do Podman](docs/podman.md#disco).

#### P3. Compilar e gerar a chave de jobs

```bash
podman build --format docker -f deploy/Dockerfile \
  --build-arg VERSION="$PATCHD_INSTALACAO_VERSION" \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  -t "localhost/patchd-server:$PATCHD_INSTALACAO_VERSION" .

podman run --rm --network none \
  "localhost/patchd-server:$PATCHD_INSTALACAO_VERSION" -version

podman run --rm --network none \
  --userns keep-id:uid=65532,gid=65532 \
  -v "$PWD/deploy/secrets:/segredos:Z" \
  "localhost/patchd-server:$PATCHD_INSTALACAO_VERSION" \
  job keygen -out /segredos/job_signing_key \
  > deploy/secrets/job_signing_key.pub
```

A privada é criada pelo próprio programa e não é sobrescrita. Preserve-a em backup protegido fora da VM; a pública será embutida nos agentes. Este é o procedimento de uma **parque novo**. Para migrar equipamentos existentes, preserve a chave de jobs de produção e siga o plano de migração; trocar essa chave sem preparar os agentes faz os jobs serem recusados.

O `keep-id` apresenta o usuário do serviço como UID 65532 no contêiner. Assim ele lê os segredos e o TLS que pertencem a esse usuário, sem aplicar as ACLs do roteiro Docker. Os sufixos `:Z` preparam os rótulos do SELinux.

#### P4. Emitir TLS e preparar os segredos

Ainda em `~/patchd`, gere uma chave e um CSR novos:

```bash
openssl req -new -newkey rsa:3072 -nodes \
  -keyout deploy/tls/server.key \
  -out deploy/tls/server.csr \
  -subj "/CN=${PATCHD_FQDN}" \
  -addext "subjectAltName=DNS:${PATCHD_FQDN}"
```

Entregue somente o CSR à PKI da organização e receba o certificado emitido e a cadeia pública de confiança. Prepare `deploy/tls/server.crt` (servidor seguido das intermediárias), `deploy/tls/server.key` (a privada gerada aqui) e `deploy/tls/ca.crt` (a CA ou conjunto de CAs públicas). Todos devem pertencer ao usuário `patchd`; não traga a privada da CA para essa pasta. Para laboratório isolado, [o guia de TLS](docs/tls-laboratorio.md) também funciona como esse usuário, a partir de `~/patchd`.

Depois de receber o certificado:

```bash
chmod 600 deploy/tls/server.key deploy/tls/server.crt deploy/tls/ca.crt
openssl verify -CAfile deploy/tls/ca.crt \
  -untrusted deploy/tls/server.crt \
  -verify_hostname "$PATCHD_FQDN" deploy/tls/server.crt
./deploy/gerar-segredos.sh
```

O script gera os arquivos de senha/URL do banco, o token de métricas e os arquivos vazios das integrações opcionais. Ele deve reconhecer o motor Podman; não é necessário instalar Go nem executar `setfacl`. A senha do banco vale na inicialização do volume: alterar só seu arquivo depois não muda a senha de um PostgreSQL existente.

#### P5. Iniciar e conferir o servidor

```bash
./deploy/atualizar.sh "$PATCHD_INSTALACAO_VERSION"
systemctl --user is-active patchd-pod.service patchd-postgres.service patchd-server.service
podman ps
journalctl --user -u patchd-server.service -n 50 --no-pager

curl --fail --show-error --cacert deploy/tls/ca.crt \
  "https://${PATCHD_FQDN}:8443/healthz"
```

O script reaproveita o cache do build, inicia o banco, identifica a primeira instalação sem dados, registra a versão em uso e inicia o servidor, aguardando os healthchecks. As migrations são automáticas. Espere os três serviços `active` e HTTP 200 em `/healthz`; repita o acesso HTTPS de uma máquina cliente autorizada que confie na CA.

| Porta | Uso neste roteiro Podman |
| --- | --- |
| TCP 8443 | HTTPS para painel, API e agentes. |
| TCP 5432 | PostgreSQL dentro do pod, sem publicação no host. |
| TCP 9091 | Métricas com token, vinculadas a `127.0.0.1`; o listener interno é 9090. |
| TCP 8080 | Listener HTTP desativado; o mapeamento do pod fica em `127.0.0.1`. |

O servidor em uso é `localhost/patchd-server:atual`, apontado pelo `atualizar.sh`. Os serviços gerados pelo Quadlet sobem no boot pelo `WantedBy=default.target` e pelo *linger*; não execute `systemctl enable` nas unidades geradas `.service`.

#### P6. Criar administrador e registrar um piloto

```bash
read -r -s -p 'Senha do administrador (12 ou mais, sem palavras óbvias): ' PATCHD_ADMIN_PASSWORD
printf '\n'
printf '%s\n' "$PATCHD_ADMIN_PASSWORD" | \
  podman exec -i patchd-server /patchd-server user create -name admin -role admin
unset PATCHD_ADMIN_PASSWORD
podman exec patchd-server /patchd-server user list
```

Entre em **`https://SEU_FQDN:8443/painel/entrar`**. Não existe senha padrão. Para conferir a pública de jobs e emitir um token de piloto:

```bash
podman exec patchd-server /patchd-server job pubkey
podman exec patchd-server /patchd-server token create -uses 1 -ttl 2h -note 'piloto inicial'
```

O token aparece uma vez e permite registrar um equipamento; guarde-o pelo canal autorizado. Para um parque novo, crie a chave de releases na estação administrativa e faça o [build, assinatura e publicação com Podman](docs/podman.md#agente-compilar-assinar-e-publicar-pelo-servidor-aula-232), usando `deploy/agente.sh`. O painel passa a oferecer, em **Configuração › Agente**, o instalador de cada sistema, com o token dentro. Valide registro, check-in e inventário de uma estação antes de ampliar a instalação.

#### P7. Backup e manutenção

```bash
./deploy/backup.sh
systemctl --user enable --now patchd-backup.timer
systemctl --user list-timers patchd-backup.timer
```

Confira o primeiro backup e configure a cópia para fora da VM, conforme [docs/operacao.md](docs/operacao.md). O timer faz o backup lógico do banco; não inclui os arquivos de conteúdo, as releases, o `.env`, TLS e chaves. No Podman, os volumes se chamam `patchd-pgdata`, `patchd-conteudo` e `patchd-repocache`, no armazenamento do usuário de serviço. Preserve-os e ensaie a recuperação; não remova volumes para manutenção rotineira.

| Alteração ou diagnóstico | Comando como usuário `patchd` |
| --- | --- |
| Nova versão do servidor | `./deploy/atualizar.sh NOVA_VERSAO` após selecionar o código aprovado. |
| Mudança no `.env` | `./deploy/podman/instalar.sh` e `systemctl --user restart patchd-server`. |
| Mudança nas portas | Regerar com `instalar.sh`, depois `systemctl --user restart patchd-pod` e `systemctl --user start patchd-server`; atualizar o firewall. |
| Logs do banco ou servidor | `journalctl --user -u patchd-postgres -u patchd-server -n 60 --no-pager`. |
| Falha ao conectar ao systemd do usuário | Conferir `XDG_RUNTIME_DIR`, usuário de serviço e *linger*. |
| Permissão negada em segredo/TLS | Conferir o dono `patchd` e as negações do SELinux com a administração; manter SELinux ativo. |
| Falha ao subir o pod | Conferir portas ocupadas; 9090 costuma ser usada pelo Cockpit. |

Os comandos de Compose não se aplicam a este modo. Para proxy, LDAPS, recuperação e diagnóstico detalhado, consulte [docs/podman.md](docs/podman.md).


## Gerar e publicar uma nova versão do servidor e do agente

Este roteiro é para uma instalação **já funcionando**. A ordem é: **atualizar o servidor → compilar e assinar o agente → publicar a release → acompanhar os próximos check-ins**. Publicar um commit na `main` não atualiza os contêineres nem os agentes automaticamente.

Preserve `.env`, banco, volumes, TLS, a privada de jobs e a privada de assinatura de releases. **Não execute `keygen` novamente para uma atualização normal**: os agentes instalados precisam continuar confiando nas chaves usadas pela instalação.

### 1. Atualizar o código e subir a nova versão do servidor

Entre na raiz do clone de produção: **`~/patchd`, como usuário `patchd`, no Podman**, ou **`/opt/patchd`, no terminal administrativo, no Docker**. Confira as versões atuais antes de escolher o novo número:

| Ambiente | Servidor em execução | Agente publicado |
| --- | --- | --- |
| Podman | `podman exec patchd-server /patchd-server -version` | `podman exec patchd-server /patchd-server release current` |
| Docker | `./deploy/compose.sh exec -T server /patchd-server -version` | `./deploy/compose.sh exec -T server /patchd-server release current` |

```bash
git status --short
# Se houver alterações locais no código, resolva-as antes de continuar.
git switch main
git pull --ff-only origin main
git rev-parse HEAD

# Exemplo para quem instalou v0.0.0-instalacao.1 pelo roteiro acima.
# Substitua por uma versão nova e maior que as versões da sua implantação.
NOVA_VERSAO='v0.0.0-instalacao.2'
./deploy/atualizar.sh "$NOVA_VERSAO"
```

Use um rótulo `vMAJOR.MINOR.PATCH`, com sufixo opcional como no exemplo, maior que a versão atual do servidor e dos agentes. Não reutilize um número já publicado para outros binários. O rótulo não precisa existir como tag no GitHub e não faz checkout de código; registre o hash aprovado mostrado por `git rev-parse HEAD` para usá-lo no build do agente. Se a equipe aprova uma tag ou um commit específico, selecione essa revisão antes de executar `atualizar.sh`.

O `atualizar.sh` escolhe Docker ou Podman pelo `deploy/.env`, compila a imagem do commit atual, faz o backup do banco existente, aplica a troca e espera o healthcheck. As migrations são automáticas. Confira novamente `-version` com o comando da tabela e teste o painel/HTTPS antes de publicar agentes. Os dashboards do servidor, por exemplo, passam a existir após essa troca, sem depender de atualizar os agentes.

### 2A. No Podman: compilar, assinar e publicar o agente

O servidor já deve estar saudável na nova versão. Na **estação administrativa**, onde a privada de releases atual está guardada, envie somente uma cópia temporária para a memória da VM. Substitua a conta e o nome do servidor:

```bash
scp "$HOME/.config/patchd-signing/release.key" \
  SEU_USUARIO@SEU_SERVIDOR:/dev/shm/patchd-release.key
```

Em outro terminal da VM, **como root**, entregue essa cópia ao usuário do serviço:

```bash
chown patchd /dev/shm/patchd-release.key
chmod 600 /dev/shm/patchd-release.key
```

Volte ao terminal **do usuário `patchd`**, na raiz do clone usado no passo 1, com a mesma `NOVA_VERSAO` definida:

```bash
./deploy/agente.sh "$NOVA_VERSAO" -key /dev/shm/patchd-release.key
podman exec patchd-server /patchd-server release current
```

O script obtém a pública de jobs do servidor em execução e a pública de releases da chave fornecida, compila com a imagem oficial de Go, assina, grava `releases/VERSAO/` e publica o apontador `current`. A cópia em `/dev/shm` é removida ao terminar a fase de build, inclusive se o build falhar. Se houver recusa nas verificações iniciais, remova a cópia temporária que restar. A privada original e o backup ficam na administração; `/dev/shm` também exige a política de proteção/swap da VM.

Se os artefatos **dessa mesma versão** já existem e você precisa apenas oferecê-los novamente:

```bash
./deploy/agente.sh --publicar "$NOVA_VERSAO"
```

Uma release assinada existente não é refeita. Para alterar binários, escolha outro número. Para a primeira chave ou detalhes de rede e permissões, consulte [o guia do Podman](docs/podman.md#agente-compilar-assinar-e-publicar-pelo-servidor-aula-232).

### 2B. No Docker: compilar na administração e publicar no servidor

No **servidor Docker**, confira a pública de jobs atual e guarde somente esse valor público para o build:

```bash
./deploy/compose.sh exec -T server /patchd-server job pubkey
```

Na **estação Linux administrativa com Git, Bash e Docker**, reutilize a privada de releases existente. Não gere outra. O exemplo cria um clone temporário e exige substituir o commit e a pública abaixo:

```bash
PATCHD_BUILD_DIR="$(mktemp -d "$HOME/patchd-release.XXXXXX")"
git clone https://github.com/tasantiago/patchd.git "$PATCHD_BUILD_DIR"
cd "$PATCHD_BUILD_DIR"
git checkout --detach COMMIT_REGISTRADO_NO_SERVIDOR

# Mesma versão do servidor atualizada no passo 1.
export PATCHD_AGENT_VERSION='v0.0.0-instalacao.2'
export PATCHD_JOB_PUBKEY='COLE_A_PUBLICA_BASE64_ATUAL_DE_JOBS'
PATCHD_GO_IMAGE="$(sed -n 's/^FROM \(docker\.io\/library\/golang:[^ ]*\).*/\1/p' deploy/Dockerfile | head -n 1)"
test -s "$HOME/.config/patchd-signing/release.key"
mkdir -p releases

docker run --rm --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$PWD,dst=/src" \
  --mount "type=bind,src=$HOME/.config/patchd-signing,dst=/chaves,readonly" \
  -e PATCHD_AGENT_VERSION -e PATCHD_JOB_PUBKEY \
  -e GOCACHE=/tmp/go-build -e GOMODCACHE=/tmp/go-mod -e GOTELEMETRY=off \
  --workdir /src "$PATCHD_GO_IMAGE" bash -euc '
    export PATCHD_UPDATE_PUBKEY="$(go run ./cmd/release pubkey -key /chaves/release.key)"
    ./scripts/build.sh "$PATCHD_AGENT_VERSION"
    go run ./cmd/release sign -key /chaves/release.key \
      -version "$PATCHD_AGENT_VERSION" -dist dist -out releases
  '

tar -C releases -czf "/tmp/patchd-agentes-${PATCHD_AGENT_VERSION}.tar.gz" "$PATCHD_AGENT_VERSION"
```

Use o número novo real se tiver escolhido outro. Se a rede exige proxy ou CA corporativa, prepare o ambiente de build antes de baixar os módulos, conforme [o guia de build de agentes](docs/build-agentes-sem-dev.md). Transfira somente o arquivo `.tar.gz` pelo canal administrativo para `/tmp/` da VM; a privada de releases permanece na estação administrativa.

No terminal administrativo do **servidor Docker**, volte a `/opt/patchd` e use a mesma `NOVA_VERSAO` do passo 1:

```bash
cd /opt/patchd
PATCHD_AGENT_VERSION="$NOVA_VERSAO"
# Confira a listagem: somente a pasta dessa versão e os artefatos esperados.
tar -tzf "/tmp/patchd-agentes-${PATCHD_AGENT_VERSION}.tar.gz"
tar -xzf "/tmp/patchd-agentes-${PATCHD_AGENT_VERSION}.tar.gz" -C releases
find releases -type d -exec setfacl -m u:65532:rx {} +
find releases -type f -exec setfacl -m u:65532:r {} +

PATCHD_INSTALACAO_VERSION="$(sed -n 's/^PATCHD_VERSION=//p' deploy/.env | tail -n 1)"
test -n "$PATCHD_INSTALACAO_VERSION"
docker run --rm --network none --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=$PWD/releases,dst=/var/lib/patchd/releases" \
  -e PATCHD_RELEASES_DIR=/var/lib/patchd/releases \
  "patchd-server:$PATCHD_INSTALACAO_VERSION" release publish "$PATCHD_AGENT_VERSION"

./deploy/compose.sh exec -T server /patchd-server release current
```

A publicação usa um contêiner temporário com a pasta para escrita: o servidor em execução monta as releases somente para leitura. O comando `release current` deve devolver o novo número. Somente copiar executáveis para `dist/` ou `releases/` não os publica. Criar uma tag ou uma Release no GitHub também não muda a oferta aos agentes: a publicação deste roteiro é feita no próprio patchd.

### 3. Receber a atualização no próximo check-in

Após publicar, **Configuração › Agente** oferece a nova versão e o servidor a anuncia na resposta aos próximos check-ins. A oferta é global aos agentes elegíveis; esse mecanismo de atualização do próprio agente não usa os anéis das campanhas de instalação de software. Homologue os artefatos em um ambiente de teste antes de publicá-los no parque de produção.

O agente instalado precisa estar rodando como serviço, com autoatualização ativa, uma versão válida e a pública correspondente à chave que assinou a release. Ele aceita apenas uma versão **mais nova que a instalada**, e o servidor só oferece agentes com versão **menor ou igual à sua**. O agente verifica assinatura, plataforma, tamanho, SHA-256 e identificação do executável antes de iniciar a substituição e o reinício do serviço. Identidade e credencial de registro são preservadas; não é necessário criar outro token de enrollment.

O intervalo padrão é **1 h com variação de ±10%**; rede indisponível e novas tentativas podem aumentar a espera. Para antecipar em uma estação de teste, reinicie o serviço do agente como administrador: `Restart-Service patchd-agent` no Windows ou `sudo systemctl restart patchd-agent` no Linux. Há um atraso aleatório inicial de até cinco minutos. Um processo executado apenas no terminal não habilita a autoatualização do serviço.

Confira em **Inventário** a versão reportada do agente e o último contato de cada equipamento, depois do reinício e do novo check-in. Veja os logs do agente para confirmar instalação ou erro; `release current` comprova a oferta, não a adoção pelo parque.

| Se o agente não atualizar | Conferir |
| --- | --- |
| Nenhuma oferta nova | `release current`, versão válida do servidor, agente não mais novo que o servidor e último contato. |
| Versão igual ou mais antiga | A autoatualização recusa reinstalação da mesma versão e downgrade. Gere outro número maior. |
| Assinatura recusada ou atualização desligada | Pública de releases embutida no agente instalado, privada usada para assinar e execução como serviço; siga a rotação de chaves quando necessária. |
| Agente com versão `dev` ou sem pública de releases | Reinstale uma vez com uma versão válida e a pública correta; depois ele poderá seguir o fluxo automático. |
| Falha ao baixar/instalar | DNS, TLS, rede, espaço, permissões e logs do serviço. Após uma tentativa, a mesma versão aguarda seis horas antes de tentar novamente; apenas reiniciar não elimina essa espera. |

Para interromper novas ofertas, execute `release withdraw` em um contêiner temporário com a mesma montagem de releases para escrita usada na publicação (no Podman, mantenha `keep-id` e `:z`). Isso não desfaz instalações já feitas. Para devolver um comportamento anterior aos agentes, compile esse código com um número maior e publique uma nova release assinada. A recuperação do servidor é descrita em [docs/operacao.md](docs/operacao.md).


## Desenvolvimento local

O ambiente de desenvolvimento é opcional e separado da instalação descrita acima. Para contribuir com o código, consulte [CONTRIBUTING.md](CONTRIBUTING.md) e [o ambiente de desenvolvimento](https://github.com/tasantiago/patchd/wiki/Ambiente-de-desenvolvimento). Com Go na versão do `go.mod`, as verificações usuais são:

```bash
go build ./cmd/...
go test ./...
go vet ./...
```

## Como contribuir

Contribuições em código, documentação, testes, interface e diagnóstico são bem-vindas.

1. Leia a [Visão geral](https://github.com/tasantiago/patchd/wiki/Visao-geral-do-projeto) e os [requisitos](docs/requisitos.md) relacionados ao que deseja melhorar.
2. Verifique as [Issues](https://github.com/tasantiago/patchd/issues) para evitar retrabalho e alinhar o escopo da mudança.
3. Crie uma branch com uma alteração pequena e explicável.
4. Inclua testes ou evidências apropriadas, além da atualização documental quando necessário.
5. Abra um Pull Request explicando motivação, comportamento esperado, validações, riscos e compatibilidade.

Exemplo de preparação de uma branch:

```bash
git switch main
git pull --ff-only origin main
git switch -c docs/melhoria-documentacao

# Depois de editar os arquivos desejados:
git diff --check
git status --short
```

Antes do PR, revise o conteúdo com atenção: nunca inclua dados de inventário reais, segredos, credenciais ou certificados privados.

Veja [Como contribuir](https://github.com/tasantiago/patchd/wiki/Como-contribuir), [Testes e qualidade](https://github.com/tasantiago/patchd/wiki/Testes-e-qualidade) e [Segurança no desenvolvimento](https://github.com/tasantiago/patchd/wiki/Seguranca-no-desenvolvimento).

## Princípios de segurança e confiabilidade

- Uma comunicação bem-sucedida com o agente **não comprova** que o inventário está atualizado.
- Um código de saída `0` **não comprova sozinho** que a atualização produziu o efeito desejado.
- Dados de fontes indisponíveis ou incompletas não devem ser tratados automaticamente como conformidade.
- Jobs devem ser limitados a operações previstas, com identidade, autorização e rastreabilidade; não ofereça execução arbitrária de shell.
- Mudanças que envolvam privilégios elevados, instalação de software, reboot ou firmware exigem análise e validação específicas.
- Evite registrar tokens, senhas, certificados privados e dados pessoais em código, logs, Issues ou Pull Requests.

Consulte [docs/seguranca.md](docs/seguranca.md) e [Segurança no desenvolvimento](https://github.com/tasantiago/patchd/wiki/Seguranca-no-desenvolvimento).

## Documentação de referência

| Recurso | Finalidade |
| --- | --- |
| [Wiki do patchd](https://github.com/tasantiago/patchd/wiki) | Portal central de documentação e formação. |
| [docs/requisitos.md](docs/requisitos.md) | Requisitos funcionais, não funcionais e restrições. |
| [docs/fontes-de-verdade.md](docs/fontes-de-verdade.md) | Fontes consideradas para inventário e atualizações em cada SO. |
| [docs/dashboard.md](docs/dashboard.md) | Página inicial: indicadores, prioridades, janelas de tempo e limites dos dados. |
| [docs/operacao.md](docs/operacao.md) | Orientações operacionais vinculadas ao código. |
| [docs/seguranca.md](docs/seguranca.md) | Modelo de ameaças e decisões de segurança. |
| [docs/seguranca-owasp.md](docs/seguranca-owasp.md) | Testes de segurança pela OWASP: o que foi atacado, o que falhou e a correção. |
| [RELATORIO-2026-12-24-linux.md](RELATORIO-2026-12-24-linux.md) | Relatório da noite do Linux: o que fazer, o que há de novo, os defeitos corrigidos e o que falta testar num computador de verdade. |
| [RELATORIO-2026-12-23-macos.md](RELATORIO-2026-12-23-macos.md) | Relatório do dia dos Macs sem o Apple Business: o que fazer, o que há de novo, os limites da Apple e a meia hora de teste num Mac de verdade. |
| [RELATORIO-2026-12-23-suporte.md](RELATORIO-2026-12-23-suporte.md) | Relatório da noite de suporte a quem usa o computador: o que configurar, o que há de novo e o que falta testar num Windows real. |
| [RELATORIO-2026-12-23.md](RELATORIO-2026-12-23.md) | Relatório da noite de testes de segurança: o que fazer, o que foi corrigido e o que não foi testado. |
| [docs/podman.md](docs/podman.md) | Operação com Podman sem root, Quadlet, agentes e diagnóstico. |
| [docs/tls-laboratorio.md](docs/tls-laboratorio.md) | TLS com CA nova para laboratório isolado. |
| [docs/build-agentes-sem-dev.md](docs/build-agentes-sem-dev.md) | Build, assinatura e publicação de agentes com imagem oficial de Go. |
| [docs/pacotes-de-scripts.md](docs/pacotes-de-scripts.md) | Cadastro e execução de ZIPs e scripts avulsos, parâmetros, timeout e migração do ITOM. |
| [docs/perfis.md](docs/perfis.md) | Os três perfis do painel: leitura, atendimento (N1) e admin. |
| [docs/investigar.md](docs/investigar.md) | Investigar um computador suspeito: o que inicia sozinho, extensões, pastas. |
| [docs/recuperacao.md](docs/recuperacao.md) | O agente que volta sozinho: parado, desativado, apagado, travado ou com uma versão que não funciona; o que nada no computador resolve, e a GPO que conserta. |
| [docs/isolar.md](docs/isolar.md) | Isolar da rede um computador suspeito: o que continua, como volta e quem não pode ser isolado. |
| [docs/segundo-fator.md](docs/segundo-fator.md) | O código do celular no login do painel: ligar, códigos de reserva e o que fazer se perder o aparelho. |
| [docs/admin-temporario.md](docs/admin-temporario.md) | Administrador por tempo limitado: a pessoa instala o que precisa no computador dela, e o direito sai sozinho. |
| [docs/admin-local.md](docs/admin-local.md) | A senha do administrador local: uma por computador, guardada cifrada e trocada depois de usada. |
| [docs/itsm.md](docs/itsm.md) | Com o sistema de chamados da instituição: a Central leva até ele, e o resumo do computador sai pronto para colar. |
| [docs/pen-drives.md](docs/pen-drives.md) | Pen drives e discos USB: quais foram ligados, em quais computadores e quando. |
| [docs/isca.md](docs/isca.md) | Iscas contra sequestro de arquivos: o aviso (e o isolamento) quando um programa começa a cifrar tudo. |
| [docs/desaparecidos.md](docs/desaparecidos.md) | Computador perdido ou roubado: o que fazer, o que estava protegido e o aviso se ele der sinal. |
| [docs/meu-computador.md](docs/meu-computador.md) | A Central avisa a pessoa antes: senha e certificado que vencem, disco cheio, bateria. |
| [docs/campanhas-que-repetem.md](docs/campanhas-que-repetem.md) | Executar uma campanha de novo, ou deixá-la sair sozinha toda semana ou todo mês. |
| [docs/nao-atrapalhar.md](docs/nao-atrapalhar.md) | A campanha espera a reunião ou a apresentação da pessoa acabar, com limite. |
| [docs/registros-recusados.md](docs/registros-recusados.md) | Quem não consegue se registrar e por quê; renovar o token sem trocar o instalador da GPO. |
| [docs/siem.md](docs/siem.md) | A trilha de auditoria e os eventos de segurança dos computadores no SIEM da instituição, com 33 regras de detecção prontas. |
| [docs/cobertura.md](docs/cobertura.md) | Quem está sem o agente, e quem o tem parado: pela Trend, pela rede e por uma lista do AD, do ITSM ou do patrimônio. |
| [docs/entrega-automatica.md](docs/entrega-automatica.md) | O que é aprovado vai sozinho a cada computador que precisa: quando, a quem não vai e como parar. |
| [docs/como-fazer.md](docs/como-fazer.md) | Guias curtos da TI que a pessoa pesquisa na Central antes de pedir ajuda. |
| [docs/provisionamento-passo-a-passo.md](docs/provisionamento-passo-a-passo.md) | O provisionamento na prática: o que cada pessoa faz em cada tela, do cadastro da imagem à entrega, com a imagem personalizada (`.wim`) e o que fazer quando algo dá errado. |
| [docs/provisionamento-recuperacao.md](docs/provisionamento-recuperacao.md) | Quando a instalação de um computador não termina: o que fazer em cada ponto em que ela pode parar. |
| [docs/provisionamento.md](docs/provisionamento.md) | Formatar, preparar e entregar um computador: as imagens, a ficha de cada um (ou de uma planilha inteira), o pen drive que instala sozinho, para um ou para vários, a entrada no domínio, a troca do antigo pelo novo, a entrega e a história. |
| [docs/provisionamento-iso.md](docs/provisionamento-iso.md) | Uma ISO só, que liga o computador e conecta no servidor: código na tela, sequência e disco escolhidos no painel, imagem `.wim` da pasta de rede do prédio |
| [docs/antes-de-formatar.md](docs/antes-de-formatar.md) | A folha do que só existe num computador, para conferir antes de formatar ou trocar. |
| [docs/computador-novo.md](docs/computador-novo.md) | A loja mostra o que a pessoa tinha no computador anterior e falta neste. |
| [docs/impressoras.md](docs/impressoras.md) | A pessoa adiciona a impressora do andar dela pela Central. |
| [docs/liberar-espaco.md](docs/liberar-espaco.md) | A pessoa vê o que ocupa o disco e limpa a Lixeira e os temporários. |
| [docs/resolver.md](docs/resolver.md) | Resolver um problema: a Central confere o computador, corrige o que a TI liberou e deixa o chamado escrito. |
| [docs/quem-ligou.md](docs/quem-ligou.md) | Quem está ligando? A pessoa pelo nome: onde está, a conta, os computadores e o resumo do chamado. |
| [docs/codigos.md](docs/codigos.md) | O que quer dizer este erro? 350 códigos em português, com o que fazer: no painel, no robô e na Central. |
| [docs/filevault.md](docs/filevault.md) | FileVault nos Macs sem MDM: ligar a distância ou pela própria pessoa, e a chave de recuperação guardada cifrada, conferida e trocada. |
| [docs/linux.md](docs/linux.md) | Computadores com Linux: as distribuições conferidas, o que o agente faz em cada uma e o que fica de fora. |
| [docs/macos.md](docs/macos.md) | Macs sem o Apple Business nem MDM: atualizar o macOS pelo agente, o que a Apple exige e os limites. |
| [docs/resumo.md](docs/resumo.md) | Resumo e planilhas: os números do `/resumo` do Telegram na tela, cada um com a lista de computadores em Excel ou CSV. |
| [docs/relatorio-do-mes.md](docs/relatorio-do-mes.md) | O mês em uma página, para a chefia: o que foi atualizado, resolvido e protegido, ao lado do mês anterior. |
| [docs/fog.md](docs/fog.md) | O que aproveitamos do FOG Project, o que ficou de fora, e o estudo de instalar sem pen drive. |
| [docs/bios-certificados.md](docs/bios-certificados.md) | Os certificados do Secure Boot, que venceram em 2026: quem já recebeu os novos, quem falta e onde a troca falhou. |
| [docs/bios-inicializacao.md](docs/bios-inicializacao.md) | Por onde o computador inicia: ver e mudar a ordem, e iniciar uma vez pelo pen drive ou pela rede, sem apertar F12. |
| [docs/bios-rotacao.md](docs/bios-rotacao.md) | A senha da BIOS que troca sozinha: por prazo, depois de vista, com um computador de cada modelo antes dos outros e a parada quando começa a falhar. |
| [docs/bios-mudancas.md](docs/bios-mudancas.md) | O que mudou na BIOS de cada computador, e se foi o patchd ou alguém por fora; o aviso no canal quando uma proteção é tirada. |
| [docs/bios.md](docs/bios.md) | Controle da BIOS: a entrada para parâmetros, senha e inicialização, em um computador ou em vários. |
| [docs/excecoes.md](docs/excecoes.md) | Exceções por computador (a TV sem teclado, o servidor fora da BIOS), e a lista de servidores e VMs. |
| [docs/bios-versoes.md](docs/bios-versoes.md) | Versões da BIOS: quem está atrasado em relação aos iguais, e a mínima que a casa exige de cada modelo. |
| [docs/renovacao.md](docs/renovacao.md) | Qual trocar primeiro: quem não compensa consertar, quem um SSD resolve e quem está parado, com o motivo, para o pedido de compra. |
| [docs/visita.md](docs/visita.md) | Visita ao prédio: o que precisa de mão naquele lugar, na ordem de andar, e o que levar. |
| [docs/sistemas.md](docs/sistemas.md) | Os sistemas da instituição estão no ar? O servidor confere, e a Central avisa antes de o telefone tocar. |
| [docs/avisos.md](docs/avisos.md) | Avisos da TI na Central, e quando vários pedidos parecem um problema só. |
| [docs/quedas.md](docs/quedas.md) | Queda em massa de um prédio ou de uma rede: no painel e no canal do Telegram. |
| [docs/mensagem.md](docs/mensagem.md) | O recado da TI na tela de quem está no computador. |
| [docs/conversa.md](docs/conversa.md) | O técnico conversa com quem está no computador antes de pedir o acesso remoto. |
| [docs/linha-do-tempo.md](docs/linha-do-tempo.md) | A linha do tempo da máquina (o que mudou) e as anotações da equipe. |
| [docs/pedir-ajuda.md](docs/pedir-ajuda.md) | O pedido de ajuda pela Central, a fila do atendimento (N1 e N2) e o robô. |
| [docs/programas-nao-autorizados.md](docs/programas-nao-autorizados.md) | A lista de programas que a instituição não quer, quem tem, avisos, exceções e remoção. |
| [docs/comparar.md](docs/comparar.md) | "No do colega funciona": o que há de diferente entre dois computadores. |
| [docs/etiquetas.md](docs/etiquetas.md) | Etiqueta com QR para colar no computador: o nome para ler ao telefone e a página dele na câmera do celular. |
| [docs/lentidao.md](docs/lentidao.md) | Lentidão e quedas: quanto cada computador demora para ligar, o que atrasa, e os programas que fecham sozinhos. |
| [docs/diagnostico.md](docs/diagnostico.md) | Diagnóstico da máquina para o atendimento: o que é lido, o que fazer, limites. |
| [docs/correcoes-rapidas.md](docs/correcoes-rapidas.md) | Correções rápidas do atendimento: o catálogo, o que cada uma faz e as travas. |
| [docs/seguranca-dispositivos.md](docs/seguranca-dispositivos.md) | Segurança dos dispositivos: cifra, firewall, antivírus, administradores e o que mais expõe um computador. |
| [docs/shield.md](docs/shield.md) | Atende+ Shield — Missão 100%: pontuação, selo, gamificação, privacidade e operação. |
| [docs/rotas.md](docs/rotas.md) | Inventário de rotas, quando presente na revisão utilizada. |
| [Mapa do repositório](https://github.com/tasantiago/patchd/wiki/Mapa-do-repositorio) | Orientação para localizar entradas e implementações no código. |
| [Exemplos práticos](https://github.com/tasantiago/patchd/wiki/Exemplos-praticos) | Atividades comentadas nas trilhas e manuais. |

## Evolução do projeto

O patchd é um projeto em desenvolvimento contínuo. Para conhecer o estado de uma funcionalidade, considere em conjunto a **revisão do código**, os **testes**, as **Issues** e os **requisitos documentados**. Use a [Wiki de decisões e roadmap](https://github.com/tasantiago/patchd/wiki/Decisoes-e-roadmap) como referência complementar, não como prova de entrega.

---

**Quer ajudar a desenvolver o patchd?** Comece pela [Trilha Júnior](https://github.com/tasantiago/patchd/wiki/Trilha-junior) ou pela [Trilha Pleno](https://github.com/tasantiago/patchd/wiki/Trilha-pleno) e escolha uma contribuição de escopo verificável.


## Padronização de computadores

Em **Gerenciar › Padronização**, crie um padrão básico e grupos como Financeiro e RH, definidos por computadores cadastrados, grupos do AD dos usuários ou ambos. Marque os aplicativos obrigatórios e configure os atalhos da Área de Trabalho por sistema.

Windows usa os instaladores aprovados do catálogo; Windows, Linux e macOS também podem usar pacotes de scripts com detecção pelo inventário. Os atalhos são aplicados na sessão do usuário, preservando arquivos pessoais. Atualize servidor e agentes para disponibilizar a função.

Veja [Padronização: instalação, grupos, aplicativos e atalhos](docs/padronizacao.md) para configurar, ativar e acompanhar os padrões.

## Atende+ Shield — Missão 100%

Em **Shield** (menu Navegação), o painel mostra a pontuação de proteção de cada máquina (0 a 100%), calculada pelo servidor com o que ele já sabe (atualizações do sistema e de terceiros, reinício pendente, padronização, inventário e versão do agente), e quem resolve o que falta. Na Central de software, a pessoa vê a **Minha Proteção**: o anel com a pontuação, o que fazer agora, a sequência de dias protegidos, o nível, as conquistas, as missões e o ranking dos grupos.

O módulo nasce **desligado**. Ligue em **Shield › Política**, de preferência para um grupo piloto. A pontuação nunca mostra 100% sem o selo, o que não se sabe vale zero, e o XP só vem de eventos do servidor. Veja [docs/shield.md](docs/shield.md).
