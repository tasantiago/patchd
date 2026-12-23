# Apple Business no PatchD

> Opcional. O agente cuida dos Macs sozinho, inclusive da atualização do macOS, sem conta na Apple nem MDM: veja [Macs sem o Apple Business](macos.md).

A integração usa o servidor Go e o PostgreSQL já existentes. O PatchD consulta a API REST oficial e associa equipamentos a Blueprints autorizados; a comunicação MDM e a instalação das atualizações continuam sob responsabilidade do serviço Apple. Nenhum NanoMDM, MicroMDM, servidor ou contêiner adicional é necessário.

O cadastro na organização e o gerenciamento pelo MDM são consultas distintas. Um Mac pode ter somente agente, somente Apple Business, os dois mecanismos ou apenas um cadastro na organização. Um serial ausente, genérico ou duplicado impede a associação automática. Nome e IP nunca são usados para fundir identidades.

## Preparar o servidor

Atualize o **servidor**, execute as migrations automáticas na partida e confira a migração `0091_apple_business.sql`. Esta funcionalidade não exige uma nova versão do agente. As migrations anteriores permanecem inalteradas.

Gere uma chave mestra **nova**, fora do banco, com o binário da versão instalada:

```bash
patchd-server integration keygen -out /caminho/seguro/integrations.key
```

O arquivo é criado com permissão `0600`, e o comando recusa sobrescrever um arquivo existente. Configure `PATCHD_INTEGRATIONS_KEY_FILE` com o caminho que **o processo do servidor** consegue ler. Guarde uma cópia segura da chave separadamente do backup do PostgreSQL. Sem ela não será possível abrir os envelopes já armazenados.

O projeto reutiliza `internal/machinebox`: HPKE híbrido ML-KEM-768/X25519, HKDF-SHA256 e ChaCha20-Poly1305. A chave PEM da Apple e o segredo opcional do webhook são cifrados com finalidades distintas. Tokens ficam somente em memória. O painel e a API nunca devolvem esses segredos. Client ID, Key ID e impressão da chave pública são metadados de identificação, visíveis a quem configura a integração.

Uma chave mestra ausente ou inválida impede a autenticação Apple, sem impedir a partida do restante do PatchD. A integração inicia **desabilitada e em modo somente leitura**.

### Docker Compose

Depois de construir a imagem atual, é possível gerar a chave pelo próprio serviço, sem extrair arquivos de um ambiente de desenvolvimento. Na raiz do repositório:

```bash
./deploy/compose.sh run --rm --no-deps \
  --user "$(id -u):$(id -g)" \
  -v "$PWD/deploy/secrets:/keys" \
  server integration keygen -out /keys/integrations.key
```

Em `deploy/.env`, defina:

```dotenv
PATCHD_INTEGRATIONS_KEY_HOST_FILE=./secrets/integrations.key
PATCHD_INTEGRATIONS_KEY_FILE=/run/patchd/integrations.key
```

A imagem executa como UID 65532. No Docker convencional, conceda leitura apenas a esse usuário, mantendo o proprietário do arquivo:

```bash
setfacl -m u:65532:r deploy/secrets/integrations.key
./deploy/compose.sh up -d --no-deps --force-recreate server
```

O Compose já contém o bind mount somente leitura. Quando a integração não é usada, as variáveis ficam vazias e não há segredo adicional obrigatório.

### Podman e Quadlet

Use a imagem já construída e o usuário que administra o serviço rootless. Para gerar uma chave em uma pasta do host:

```bash
podman run --rm --userns=keep-id --user "$(id -u):$(id -g)" \
  -v "$PWD/deploy/secrets:/keys:Z" \
  localhost/patchd-server:SUA_VERSAO \
  integration keygen -out /keys/integrations.key
```

Substitua o nome da imagem pelo usado na instalação. Configure as mesmas duas variáveis no `deploy/.env`. Conceda a leitura ao UID **dentro do namespace do Podman**, instale novamente os Quadlets e reinicie:

```bash
podman unshare setfacl -m u:65532:r deploy/secrets/integrations.key
./deploy/podman/instalar.sh
systemctl --user restart patchd-server.service
```

Em hosts com SELinux, o `instalar.sh` monta a chave com `:Z`, como os demais segredos da instalação (o arquivo ganha o rótulo do contêiner); com uma versão anterior do `instalar.sh`, o servidor não lê a chave ("permissão negada") mesmo com o ACL: atualize o repositório e rode o `instalar.sh` de novo. O `instalar.sh` recusa uma chave configurada no `.env` cujo arquivo não existe. Não torne a chave legível para todos para contornar permissões. Consulte também [Podman](podman.md).

## Configurar e fazer o primeiro teste

1. No Apple Business, um administrador da organização cria uma conta API e obtém Client ID, Key ID e a chave privada P-256 em PEM. Confirme que a organização tem acesso ao serviço de gerenciamento da Apple e às operações pretendidas.
2. Abra **Configuração → Integrações → Apple Business → Conexão**. Os grupos do formulário começam recolhidos.
3. Preencha a identificação, as credenciais e os limites. Habilite a integração mantendo **somente leitura**, gerenciamento de Blueprints e campanhas desabilitados.
4. Salve e use **Testar conexão e validar permissões**. São feitas consultas reais de leitura a `orgDevices`, `mdmDevices`, `blueprints` e `configurations`. Não existe um endpoint fictício de permissões; sucesso em leitura não comprova permissão de escrita.
5. Use **Sincronizar agora** e acompanhe **Sincronizações**. A solicitação manual é persistida e coalescida; reiniciar o servidor não perde a solicitação.
6. Confira seriais, estado MDM, informações desconhecidas e o vínculo no inventário geral. Resolva divergências individualmente após conferir a identidade física do equipamento.
7. Defina a versão mínima institucional e, se necessário, build, FileVault, firewall e período máximo sem comunicação. Consulte o denominador do percentual de compliance.

O fluxo OAuth usa Client Credentials, `scope=business.api` e Client Assertion ES256. Os JWTs têm identificação única, duração curta e tolerância inicial de 30 segundos; o token é renovado antecipadamente, com controle de concorrência. Diferença de relógio superior a cinco minutos gera diagnóstico de NTP. TLS permanece validado e redirecionamentos são recusados.

**Ponto a conferir na validação real:** a documentação OAuth da Apple consultada informa audience `https://account.apple.com/auth/oauth2/v2/token`, enquanto o exemplo de POST usa `https://account.apple.com/auth/oauth2/token`. O cliente mantém esses valores distintos, conforme o artigo. A conta real precisa confirmar o contrato; o PatchD não altera endpoints por tentativa nem desabilita TLS.

## Atualizações do macOS e campanhas

Crie ou configure previamente no portal Apple os Blueprints e suas políticas nativas `SOFTWARE_UPDATE`. Os nomes são livres. O PatchD consulta essas configurações, mas **não altera políticas nativas de atualização pela API** e não envia comandos MDM arbitrários.

A configuração de atualização precisa incluir a plataforma macOS. Configurações distintas do mesmo tipo aplicáveis ao Mac, em Blueprints diferentes, são tratadas conservadoramente como conflito e exigem revisão do administrador.

Na aba **Blueprints**, autorize individualmente os Blueprints que o PatchD poderá administrar. É possível registrar parâmetros como anotações locais; elas são declarações do administrador e não comprovam o conteúdo ou o prazo da política Apple.

Para executar uma campanha:

1. Configure a política no portal Apple e sincronize.
2. Autorize o Blueprint de destino. Desative somente leitura e habilite gerenciamento de Blueprints e campanhas quando a organização estiver pronta para operações de escrita.
3. Em **Campanhas**, selecione Blueprint, versão/build desejadas, início, prazo de acompanhamento, tamanho do lote, equipamentos, grupos ou localizações. Selecione piloto e exceções, quando necessários.
4. Gere a prévia. Ela consulta os vínculos remotos, verifica inventário recente, gerenciamento MDM, conflitos e compatibilidade por modelo no catálogo GDMF em cache. Dados insuficientes bloqueiam a elegibilidade. Uma versão globalmente recente não é aplicada a todos por suposição. A compatibilidade verifica versões disponíveis que atendam ou superem o mínimo desejado, sempre por modelo; não exige que uma versão mínima antiga continue publicada exatamente no catálogo.
5. Confira os alvos e confirme. A criação recalcula a prévia; mudanças de configuração, versão ou vínculos exigem nova conferência. A prévia sozinha não grava associações nem cria uma campanha.
6. Acompanhe a associação e a versão efetivamente instalada. Um HTTP 204 indica apenas aceitação da associação. Não há barras fictícias de download, instalação ou reinicialização.

A build mínima se aplica quando a versão instalada é exatamente a versão mínima informada; uma versão de SO superior já atende à meta. Informe uma build correspondente à versão escolhida.

Quando há piloto, os demais lotes aguardam confirmação recente da versão instalada e o intervalo de observação, contado a partir da confirmação ou do início da campanha, o que ocorrer depois. Um piloto inteiramente em exceção não libera a implantação. Exceções temporárias locais são reavaliadas até vencerem; as exceções selecionadas explicitamente na campanha permanecem fora dela.

O prazo de acompanhamento local **não modifica** o prazo de instalação configurado na Apple. Pausar interrompe novas associações. Cancelar encerra o acompanhamento, preservando vínculos e atualizações já solicitados; não há rollback automático.

Uma escrita com resultado desconhecido não é repetida cegamente. O sistema consulta o vínculo remoto e mantém a pendência de validação quando não consegue confirmar. A aba Blueprints oferece uma operação manual separada de associação ou remoção, sempre com prévia e confirmação. Somente o Blueprint autorizado e o vínculo selecionado podem ser alterados.

As campanhas são gravadas na tabela comum `campaigns`, com provedor `apple_business`. O motor do agente ignora esse provedor e não cria jobs concorrentes de atualização do macOS. Os detalhes ficam acessíveis também a partir da lista geral de campanhas.

## Inventário, fontes e histórico

As observações da organização, detalhes MDM e inventário do agente têm fontes e datas próprias. A hora da sincronização não é apresentada como hora de comunicação do dispositivo. Campos ausentes continuam desconhecidos, inclusive FileVault e firewall.

Os detalhes MDM documentados não incluem build do SO nem situação do Bootstrap Token. Uma build pode ser confirmada pelo inventário existente do agente; sem evidência suficiente, o estado fica desconhecido. As capacidades de armazenamento são preservadas como valores brutos porque a unidade não está explicitada no contrato consultado.

Macs que têm somente o agente também aparecem na visão unificada, sem identificadores Apple inventados. Nas prévias, a ausência de MDM ou a falta de confirmação ficam explícitas; esses equipamentos não recebem associações. Equipamentos aposentados ficam fora da implantação.

O inventário geral reutiliza a identidade existente quando serial e validações da plataforma permitem. Um primeiro agente macOS também pode assumir atomicamente a identidade de um registro exclusivamente Apple, sem substituir credenciais já existentes. Divergências de MAC, plataforma ou seriais geram tratamento conservador. Histórico não é apagado quando um dispositivo deixa de aparecer na Apple.

Falha de paginação, página repetida ou resposta inválida impede considerar a lista completa. Uma falha parcial preserva as observações anteriores da fase que falhou. O desaparecimento de um dispositivo só é registrado após uma listagem completa bem-sucedida, e não exclui a máquina do PatchD.

Exceções temporárias de compliance são autorizadas no detalhe do dispositivo, com motivo, responsável e validade máxima de 90 dias. A sincronização preserva essas decisões locais.

O percentual desta área explicita os critérios institucionais de versão/build e segurança selecionados. As CVEs e os achados do catálogo continuam na Situação do parque; acrescentar um mínimo institucional não apaga essas pendências nem transforma uma avaliação geral desconhecida em conforme.

O CSV usa o exportador existente, com BOM UTF-8, separador `;` e proteção contra fórmulas. Compliance e observações têm histórico próprio no banco. Toda mudança mandada à Apple (Blueprint criado ou editado, computador associado ou removido) fica na auditoria, mesmo que o resultado seja incerto ou que quem pediu feche a página antes da resposta. Retenção padrão: sincronizações finalizadas por 90 dias; auditoria, observações e avaliações por 365 dias. Registros de deduplicação de webhook expiram em sete dias.

## Agendamento, limites e indisponibilidade

- Inventário e relações de Blueprints: intervalo configurável, padrão de 60 minutos.
- Catálogo GDMF: cache existente, atualização a cada seis horas; a tela não faz consulta externa.
- Campanhas ativas: avaliação periódica e consulta de cada dispositivo em intervalos de 15 minutos, com solicitação de nova sincronização quando necessário.
- Compliance: reavaliado após sincronização e na consulta da política atual.

Esses intervalos são escolhas internas do PatchD, não limites oficiais da Apple. A concorrência HTTP é configurável de 1 a 32. Operações manuais em relacionamentos aceitam até 100 recursos por solicitação do PatchD, sem alegar que esse seja o limite oficial da Apple.

Um advisory lock do PostgreSQL, cancelamento ao perder a conexão reservada e validação do job antes da gravação impedem sincronizações e escritas concorrentes entre réplicas. A aplicação não mantém uma transação de banco aberta durante as requisições remotas. Jobs interrompidos são identificados após a retomada. Requisições GET transitórias têm backoff com jitter; `Retry-After` é respeitado. Falhas da Apple não interrompem o agente nem os fluxos Windows e Linux.

## Webhook opcional

O receptor é `POST /api/v1/integrations/apple-business/webhook`. Ele fica inutilizável sem integração habilitada e segredo configurado. Valida HMAC-SHA256 dos bytes originais pelo cabeçalho `x-apple-signature: hmacsha256=...`, data recente da entrega e deduplicação persistente. Somente enfileira sincronização; não interpreta notificações como conclusão de atualização.

O receptor aceita o recurso `WebhookDelivery` documentado, com `type=webhookDeliveries`, `id` e `sentDateTime` ou `createdDateTime`. Entregas fora da janela de cinco minutos e formatos insuficientes são recusados. A resposta diz de quem é o problema: 401 (assinatura ou data), 400 (formato), 503 (o banco do PatchD falhou: a entrega pode ser repetida). O envelope e as redeliveries precisam ser conferidos com notificações da organização real antes da habilitação. Cadastre o webhook pela API ou pelos mecanismos oficiais da Apple, com o mesmo segredo; a integração não cria webhooks automaticamente.

O funcionamento principal não depende de webhooks. Não exponha o PatchD publicamente apenas para ativar esse recurso.

## Permissões e API interna

Administradores mantêm acesso completo. Outras sessões têm somente a visão geral por padrão e podem receber permissões explícitas em Conexão:

| Permissão | Operação |
| --- | --- |
| `apple.view` | Visão geral |
| `apple.configure` | Configuração, teste e rotação de credenciais |
| `apple.inventory` | Inventário e detalhes |
| `apple.sync` | Solicitar e acompanhar sincronização |
| `apple.blueprints.view` | Consultar Blueprints e configurações |
| `apple.blueprints.manage` | Autorizar, criar e editar Blueprints |
| `apple.devices.associate` | Vínculos locais e associações autorizadas |
| `apple.campaigns.create` | Planejar campanhas e consultar seus detalhes |
| `apple.campaigns.run` | Confirmar, pausar e retomar campanhas |
| `apple.campaigns.cancel` | Cancelar acompanhamento, junto à permissão de operação |
| `apple.compliance` | Compliance e catálogo |
| `apple.export` | Exportação, junto ao acesso ao inventário |
| `apple.audit` | Auditoria e histórico de sincronização |

Somente administradores podem substituir permissões de outros usuários. As ações usam a mesma sessão e proteção contra requisições de outra origem do painel. [Matriz de rotas](rotas.md).

| Endpoint interno | Uso |
| --- | --- |
| `GET /painel/apple?tab=...` | Interface administrativa |
| `GET /painel/apple.csv` | Inventário e compliance em CSV |
| `GET /painel/apple/campanhas/{id}/relatorio.csv` | Relatório de campanha, versões e evidências |
| `GET /api/v1/apple-business` | Configuração pública e inventário, sem envelopes nem segredos |
| `POST /api/v1/apple-business/{op}` | Ações autenticadas, corpo JSON |
| `POST /painel/apple/acoes/{op}` | As mesmas ações, por formulário |
| `POST /api/v1/integrations/apple-business/webhook` | Notificações opcionais autenticadas por HMAC |

Operações: `save`, `disable`, `test`, `sync`, `authorize`, `permissions`, `link`, `blueprint_create`, `blueprint_edit`, `campaign_preview`, `campaign_create`, `campaign_change`, `association_preview`, `association_execute`, `exception`.

Para campanhas, `spec` contém `name`, `blueprint_id`, `minimum_version`, `minimum_build`, `starts_at`, `deadline`, `device_ids`, `pilot_ids`, `exception_ids`, `batch_size` e `observe_hours`. IDs de dispositivos são os IDs locais do inventário Apple. Datas JSON usam RFC3339. A confirmação exige o `preview_hash` devolvido pela prévia. Para associações, use `id` do Blueprint, `device_ids`, `mode=add|remove` e, na execução, `preview_hash`.

## Testes e validação em uma organização real

Os testes automatizados usam TLS local, chaves geradas durante os testes, mocks derivados dos objetos oficiais e schemas PostgreSQL descartáveis. Não há credenciais reais nem escrita em uma organização Apple durante o desenvolvimento.

```bash
go test -race ./internal/integrations/applebusiness ./internal/api ./internal/campaign
PATCHD_TEST_DATABASE_URL='postgres://usuario:senha@localhost:5432/patchd_test' \
  go test -race ./internal/store -run TestApplePostgres
go vet ./...
go build ./cmd/server ./cmd/agent
```

Os testes com PostgreSQL são pulados quando `PATCHD_TEST_DATABASE_URL` não está configurada. Use um banco de teste, nunca a organização ou o banco de produção.

Antes da implantação, valide com uma conta real: disponibilidade do MDM Apple para a organização, OAuth e audience, permissões de leitura/escrita, paginação, identificadores/modelos reais, garantia disponível, envelope dos webhooks, associação em um Mac piloto autorizado e confirmação posterior da versão instalada. Um resultado aprovado em mock não equivale a validação em produção.

Não são implementados apagamento, bloqueio, liberação da organização, remoção do MDM, exclusão de servidor MDM, exclusão de Blueprint ou alteração de políticas nativas somente leitura. O agente permanece complementar para aplicativos, scripts e inventário; esta entrega não coleta o conteúdo de Bootstrap Tokens nem credenciais administrativas.

## Referências oficiais

- [Apple Business API](https://developer.apple.com/documentation/applebusinessapi)
- [OAuth](https://developer.apple.com/documentation/apple-school-and-business-manager-api/implementing-oauth-for-the-apple-school-manager-and-apple-business-api)
- [Criar conta API](https://support.apple.com/pt-br/guide/business/axm33189f66a/web)
- [Associação a Blueprints](https://developer.apple.com/documentation/applebusinessapi/add-org-devices-to-a-blueprint)
- [Detalhes MDM](https://developer.apple.com/documentation/applebusinessapi/get-the-details-for-apple-mdm-enrolled-device)
- [Políticas de atualização](https://support.apple.com/guide/business/axm5c4b3c81d/web)
- [Webhooks](https://developer.apple.com/documentation/apple-school-and-business-manager-api/understanding-apple-business-api-webhook-events)
- [Catálogo GDMF](https://gdmf.apple.com/v2/pmv)
