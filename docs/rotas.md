# Matriz de rotas

Gerada pelo teste `TestMatrizDeRotas` (internal/api/rotas_test.go) a partir do `api.go`: não edite à mão.
Para atualizar: `go test ./internal/api -run TestMatrizDeRotas -update`. O teste `TestMatrizDeRotasNaPratica`
chama cada rota sem sessão, com a credencial de uma máquina, com sessão de leitura e, nos formulários,
de outra origem. As rotas do processo (`/healthz`, `/repo/`, o proxy do apt e a porta de métricas)
ficam em cmd/server e estão no modelo de ameaças (docs/seguranca.md).

## Pública (12)

Quem pode: qualquer um. Sem sessão: atende.

| Método | Caminho | Por que é aberta |
|---|---|---|
| POST | `/api/v1/enroll` | registro da máquina: exige um token de enrollment no corpo |
| GET | `/api/v1/provision/boot/file/{nome}` | idem: os arquivos da ficha dele, com a mesma chave |
| POST | `/api/v1/provision/boot/next` | idem: exige a chave que ele recebeu com o código, e o plano só sai depois que alguém com conta escolhe no painel |
| POST | `/api/v1/provision/boot/start` | o computador ligado na ISO pede um código: ele ainda não tem credencial, não recebe nada além do código, e há limite por endereço |
| POST | `/api/v1/provision/stage` | o pen drive de uma ficha conta em que ponto está: exige o token de registro dela, e a resposta só diz se a formatação está autorizada |
| GET | `/painel/entrar` | tela de login |
| GET | `/painel/escuro.css` | modo escuro da folha de estilo: a tela de login também usa |
| GET | `/painel/estilo.css` | folha de estilo do painel (Aula 20.4): a tela de login também usa |
| GET | `/painel/favicon.svg` | ícone |
| GET | `/painel/logo` | logotipo da tela de login (Aula 19.1) |
| GET | `/painel/oidc/entrar` | início do login pelo RHBK (state, nonce e PKCE) |
| GET | `/painel/oidc/retorno` | volta do RHBK (confere state, nonce e o ID token) |

## Formulário público (3)

Quem pode: qualquer um, só da própria origem. Sem sessão: atende. De outra origem: 403.

| Método | Caminho | Por que é aberta |
|---|---|---|
| POST | `/painel/entrar/codigo` | a segunda etapa do login: exige o bilhete cifrado da primeira (5 minutos) e tem limite de tentativas |
| POST | `/painel/entrar` | login (conferência de origem, limite de tentativas) |
| POST | `/painel/sair` | saída (conferência de origem) |

## Agente (32)

Quem pode: máquina registrada (credencial). Sem sessão: 401.

| Método | Caminho |
|---|---|
| POST | `/api/v1/agent/canal` |
| POST | `/api/v1/agent/checkin` |
| GET | `/api/v1/agent/content/bundles/{file}` |
| GET | `/api/v1/agent/content/pacotes/{file}` |
| GET | `/api/v1/agent/content/wsusscn2/{sha256}` |
| POST | `/api/v1/agent/conversa` |
| POST | `/api/v1/agent/disk-key` |
| POST | `/api/v1/agent/inventory` |
| POST | `/api/v1/agent/jobs/{id}/result` |
| POST | `/api/v1/agent/recovery` |
| GET | `/api/v1/agent/releases/{version}/{file}` |
| POST | `/api/v1/agent/scan` |
| POST | `/api/v1/agent/selfservice/catalog` |
| POST | `/api/v1/agent/selfservice/changes` |
| POST | `/api/v1/agent/selfservice/guides/vote` |
| POST | `/api/v1/agent/selfservice/guides` |
| POST | `/api/v1/agent/selfservice/help/close` |
| POST | `/api/v1/agent/selfservice/help/fix` |
| POST | `/api/v1/agent/selfservice/help/photo` |
| POST | `/api/v1/agent/selfservice/help/reply` |
| POST | `/api/v1/agent/selfservice/help` |
| GET | `/api/v1/agent/selfservice/logo` |
| POST | `/api/v1/agent/selfservice/notices` |
| POST | `/api/v1/agent/selfservice/printers` |
| POST | `/api/v1/agent/selfservice/request` |
| POST | `/api/v1/agent/selfservice/suggest` |
| POST | `/api/v1/agent/shield` |
| POST | `/api/v1/agent/standardization/report` |
| POST | `/api/v1/agent/standardization` |
| POST | `/api/v1/agent/tela/{sessao}` |
| GET | `/api/v1/agent/wucache/{key}` |
| POST | `/api/v1/agent/wucache` |

## Sessão (página) (95)

Quem pode: sessão do painel (leitura ou admin). Sem sessão: 303 → /painel/entrar.

| Método | Caminho |
|---|---|
| GET | `/painel/ajuda` |
| GET | `/painel/alertas/antivirus` |
| GET | `/painel/alertas` |
| GET | `/painel/aneis` |
| GET | `/painel/ao-vivo` |
| GET | `/painel/aposentadas` |
| GET | `/painel/apple.csv` |
| GET | `/painel/apple/campanhas/{id}/relatorio.csv` |
| GET | `/painel/apple` |
| GET | `/painel/atendimento/guias` |
| GET | `/painel/atendimento/impressoras` |
| GET | `/painel/atendimento/numeros.csv` |
| GET | `/painel/atendimento/numeros` |
| GET | `/painel/atendimento/respostas` |
| GET | `/painel/atendimento/{id}` |
| GET | `/painel/atendimento` |
| GET | `/painel/autenticador` |
| GET | `/painel/autoatendimento` |
| GET | `/painel/avisos` |
| GET | `/painel/bios/certificados.csv` |
| GET | `/painel/bios/certificados` |
| GET | `/painel/bios/inicializacao` |
| GET | `/painel/bios/mudancas` |
| GET | `/painel/bios/versoes.csv` |
| GET | `/painel/bios/versoes` |
| GET | `/painel/bios` |
| GET | `/painel/buscar` |
| GET | `/painel/campanhas/{id}/resultado.csv` |
| GET | `/painel/campanhas/{id}` |
| GET | `/painel/campanhas` |
| GET | `/painel/comparar` |
| GET | `/painel/desaparecidos/{id}` |
| GET | `/painel/desaparecidos` |
| GET | `/painel/erros` |
| GET | `/painel/etiquetas` |
| GET | `/painel/frota.csv` |
| GET | `/painel/frota` |
| GET | `/painel/grupos-implantacao` |
| GET | `/painel/imagens` |
| GET | `/painel/implantacao/janelas` |
| GET | `/painel/implantacao` |
| GET | `/painel/inventario.csv` |
| GET | `/painel/inventario/acesso-remoto` |
| GET | `/painel/inventario/duplicado` |
| GET | `/painel/inventario/duplicados` |
| GET | `/painel/inventario/nao-autorizados.csv` |
| GET | `/painel/inventario/nao-autorizados` |
| GET | `/painel/inventario/programa.csv` |
| GET | `/painel/inventario/programa` |
| GET | `/painel/inventario/programas.csv` |
| GET | `/painel/inventario/programas` |
| GET | `/painel/inventario/sem-agente.csv` |
| GET | `/painel/inventario/sem-agente` |
| GET | `/painel/inventario` |
| GET | `/painel/jobs` |
| GET | `/painel/lentidao` |
| GET | `/painel/linux.csv` |
| GET | `/painel/linux` |
| GET | `/painel/macs.csv` |
| GET | `/painel/macs/programas` |
| GET | `/painel/macs` |
| GET | `/painel/maquinas/{id}/pendencias.csv` |
| GET | `/painel/maquinas/{id}` |
| GET | `/painel/mes` |
| GET | `/painel/parque.csv` |
| GET | `/painel/parque` |
| GET | `/painel/patch/item` |
| GET | `/painel/patch/programa` |
| GET | `/painel/patch` |
| GET | `/painel/provisionamento/bancada` |
| GET | `/painel/provisionamento/etiquetas` |
| GET | `/painel/provisionamento/historico.csv` |
| GET | `/painel/provisionamento/historico` |
| GET | `/painel/provisionamento/iso` |
| GET | `/painel/provisionamento/resultados.csv` |
| GET | `/painel/provisionamento/resultados` |
| GET | `/painel/provisionamento/roteiro` |
| GET | `/painel/provisionamento/{id}/entrega` |
| GET | `/painel/provisionamento/{id}` |
| GET | `/painel/provisionamento` |
| GET | `/painel/renovacao.csv` |
| GET | `/painel/renovacao` |
| GET | `/painel/resumo/{lista}/{formato}` |
| GET | `/painel/resumo` |
| GET | `/painel/seguranca.csv` |
| GET | `/painel/seguranca` |
| GET | `/painel/servidores` |
| GET | `/painel/shield/equipamentos.csv` |
| GET | `/painel/shield/pessoas.csv` |
| GET | `/painel/shield` |
| GET | `/painel/sistemas` |
| GET | `/painel/telegram` |
| GET | `/painel/visionone/equipamentos.csv` |
| GET | `/painel/visionone` |
| GET | `/painel/{$}` |

## Sessão (API) (11)

Quem pode: sessão do painel (leitura ou admin). Sem sessão: 401.

| Método | Caminho |
|---|---|
| GET | `/api/v1/apple-business` |
| GET | `/api/v1/compliance` |
| GET | `/api/v1/identity-links` |
| GET | `/api/v1/machines/{id}/compliance` |
| GET | `/api/v1/machines/{id}/inventory` |
| GET | `/api/v1/machines/{id}/scan` |
| GET | `/api/v1/machines` |
| GET | `/api/v1/provision/orders/{id}/preview` |
| GET | `/api/v1/provision/orders/{id}` |
| GET | `/api/v1/provision/orders` |
| GET | `/api/v1/provision/platforms` |

## Sessão (ação na própria conta) (4)

Quem pode: sessão do painel (qualquer perfil), só na própria conta e só da própria origem. Sem sessão: 303 → /painel/entrar. De outra origem: 403.

| Método | Caminho |
|---|---|
| POST | `/painel/autenticador/confirmar` |
| POST | `/painel/autenticador/novo` |
| POST | `/painel/autenticador/remover` |
| POST | `/painel/autenticador/reserva` |

## Atendimento (ação) (41)

Quem pode: sessão de atendimento ou de admin, só da própria origem. Sem sessão: 303 → /painel/entrar. Sessão de leitura: 403, com o evento acesso.negado na auditoria. De outra origem: 403.

| Método | Caminho |
|---|---|
| POST | `/painel/alertas/antivirus/reconhecer` |
| POST | `/painel/alertas/{id}/reconhecer` |
| POST | `/painel/atendimento/lote` |
| POST | `/painel/atendimento/novo` |
| POST | `/painel/atendimento/{id}/acao` |
| POST | `/painel/atendimento/{id}/passar` |
| POST | `/painel/atendimento/{id}/retorno` |
| POST | `/painel/conversas/{id}/chamar` |
| POST | `/painel/conversas/{id}/dizer` |
| POST | `/painel/conversas/{id}/encerrar` |
| POST | `/painel/desaparecidos/{id}/encerrar` |
| POST | `/painel/maquinas/{id}/anotacoes` |
| POST | `/painel/maquinas/{id}/buscar` |
| POST | `/painel/maquinas/{id}/conversa` |
| POST | `/painel/maquinas/{id}/corrigir` |
| POST | `/painel/maquinas/{id}/desaparecido` |
| POST | `/painel/maquinas/{id}/diagnostico` |
| POST | `/painel/maquinas/{id}/formatar` |
| POST | `/painel/maquinas/{id}/ligar` |
| POST | `/painel/maquinas/{id}/recado` |
| POST | `/painel/maquinas/{id}/software/instalar` |
| POST | `/painel/provisionamento/iso/pc/{sessao}/ficha` |
| POST | `/painel/provisionamento/iso/pc/{sessao}/instalar` |
| POST | `/painel/provisionamento/iso` |
| POST | `/painel/provisionamento/lote` |
| POST | `/painel/provisionamento/pendrive` |
| POST | `/painel/provisionamento/{id}/autorizar` |
| POST | `/painel/provisionamento/{id}/bios-senha` |
| POST | `/painel/provisionamento/{id}/cancelar` |
| POST | `/painel/provisionamento/{id}/desautorizar` |
| POST | `/painel/provisionamento/{id}/entregar` |
| POST | `/painel/provisionamento/{id}/liberar` |
| POST | `/painel/provisionamento/{id}/pendrive` |
| POST | `/painel/provisionamento/{id}/pronto` |
| POST | `/painel/provisionamento/{id}/roteiro` |
| POST | `/painel/provisionamento/{id}` |
| POST | `/painel/provisionamento` |
| POST | `/painel/telegram/autenticador/novo` |
| POST | `/painel/telegram/autenticador` |
| POST | `/painel/telegram/codigo` |
| POST | `/painel/telegram/desvincular` |

## Atendimento (leitura) (18)

Quem pode: sessão de atendimento ou de admin. Sem sessão: 303 → /painel/entrar. Sessão de leitura: 403, com o evento acesso.negado na auditoria.

| Método | Caminho |
|---|---|
| GET | `/painel/atendimento/lote` |
| GET | `/painel/atendimento/novo` |
| GET | `/painel/atendimento/{id}/foto/{foto}` |
| GET | `/painel/conversas/{id}/mensagens` |
| GET | `/painel/conversas/{id}` |
| GET | `/painel/linux/programas` |
| GET | `/painel/maquinas/{id}/formatar` |
| GET | `/painel/maquinas/{id}/resumo` |
| GET | `/painel/pessoas/ver` |
| GET | `/painel/pessoas` |
| GET | `/painel/provisionamento/iso/pc/{sessao}` |
| GET | `/painel/provisionamento/lote` |
| GET | `/painel/provisionamento/nova` |
| GET | `/painel/provisionamento/pendrive` |
| GET | `/painel/provisionamento/{id}/alterar` |
| GET | `/painel/provisionamento/{id}/simular` |
| GET | `/painel/seguranca/pen-drives` |
| GET | `/painel/visita` |

## Admin (leitura) (34)

Quem pode: sessão de admin. Sem sessão: 303 → /painel/entrar. Sessão de leitura ou de atendimento: 403, com o evento acesso.negado na auditoria.

| Método | Caminho |
|---|---|
| GET | `/painel/bios/lote` |
| GET | `/painel/bios/padrao` |
| GET | `/painel/bios/parametros` |
| GET | `/painel/bios/rotacao.csv` |
| GET | `/painel/bios/rotacao` |
| GET | `/painel/configuracao/agente/arquivo/{name}` |
| GET | `/painel/configuracao/agente/ca.crt` |
| GET | `/painel/configuracao/agente/token/{id}` |
| GET | `/painel/configuracao/auditoria.csv` |
| GET | `/painel/configuracao` |
| GET | `/painel/descoberta.csv` |
| GET | `/painel/descoberta` |
| GET | `/painel/excecoes` |
| GET | `/painel/imagens/{id}` |
| GET | `/painel/macs/programas/incluir` |
| GET | `/painel/maquinas/{id}/bios/iguais` |
| GET | `/painel/maquinas/{id}/historico/{kind}/{report}` |
| GET | `/painel/maquinas/{id}/historico` |
| GET | `/painel/maquinas/{id}/mesclar` |
| GET | `/painel/padronizacao` |
| GET | `/painel/patch/terceiros/incluir` |
| GET | `/painel/perguntas/{id}/csv` |
| GET | `/painel/perguntas/{id}/item` |
| GET | `/painel/perguntas/{id}` |
| GET | `/painel/perguntas` |
| GET | `/painel/provisionamento/autorizar` |
| GET | `/painel/provisionamento/iso/ajustes` |
| GET | `/painel/provisionamento/iso/arquivos.zip` |
| GET | `/painel/scripts` |
| GET | `/painel/tela/{sessao}/senha/conta` |
| GET | `/painel/tela/{sessao}/senha` |
| GET | `/painel/tela/{sessao}/video` |
| GET | `/painel/tela/{sessao}` |
| GET | `/painel/terminal` |

## Admin (ação) (170)

Quem pode: sessão de admin, só da própria origem. Sem sessão: 303 → /painel/entrar. Sessão de leitura ou de atendimento: 403, com o evento acesso.negado na auditoria. De outra origem: 403.

| Método | Caminho |
|---|---|
| POST | `/painel/alertas/lote` |
| POST | `/painel/aposentadas/excluir` |
| POST | `/painel/atendimento/guias/gravar` |
| POST | `/painel/atendimento/guias/{id}/apagar` |
| POST | `/painel/atendimento/impressoras/incluir` |
| POST | `/painel/atendimento/impressoras/{id}/apagar` |
| POST | `/painel/atendimento/respostas/incluir` |
| POST | `/painel/atendimento/respostas/{id}/apagar` |
| POST | `/painel/autenticador/zerar` |
| POST | `/painel/autoatendimento/pedidos/{id}/aprovar` |
| POST | `/painel/autoatendimento/pedidos/{id}/recusar` |
| POST | `/painel/autoatendimento/sugestoes/{id}/responder` |
| POST | `/painel/avisos/publicar` |
| POST | `/painel/avisos/{id}/encerrar` |
| POST | `/painel/bios/copia` |
| POST | `/painel/bios/inicializacao` |
| POST | `/painel/bios/lote` |
| POST | `/painel/bios/padrao/continuar` |
| POST | `/painel/bios/padrao` |
| POST | `/painel/bios/parametros` |
| POST | `/painel/bios/rotacao/continuar` |
| POST | `/painel/bios/versoes/minima` |
| POST | `/painel/campanhas/arquivar-encerradas` |
| POST | `/painel/campanhas/nova` |
| POST | `/painel/campanhas/{id}/{op}` |
| POST | `/painel/configuracao/acesso/conferir-contas` |
| POST | `/painel/configuracao/acesso/sessoes/usuario` |
| POST | `/painel/configuracao/acesso/sessoes/{id}/encerrar` |
| POST | `/painel/configuracao/acesso/testar-ad` |
| POST | `/painel/configuracao/acesso/testar-oidc` |
| POST | `/painel/configuracao/acesso/usuarios/{name}/remover` |
| POST | `/painel/configuracao/acesso/usuarios/{name}/senha` |
| POST | `/painel/configuracao/acesso/usuarios` |
| POST | `/painel/configuracao/agente/linux` |
| POST | `/painel/configuracao/agente/mac` |
| POST | `/painel/configuracao/agente/recusados/limpar` |
| POST | `/painel/configuracao/agente/token/{id}/renovar` |
| POST | `/painel/configuracao/agente/token/{id}/revogar` |
| POST | `/painel/configuracao/agente/token` |
| POST | `/painel/configuracao/agente/windows` |
| POST | `/painel/configuracao/aparencia/logo` |
| POST | `/painel/configuracao/auditoria/conferir` |
| POST | `/painel/configuracao/auditoria/siem` |
| POST | `/painel/configuracao/autoatendimento` |
| POST | `/painel/configuracao/bios/senha-padrao/remover` |
| POST | `/painel/configuracao/bios/senha-padrao` |
| POST | `/painel/configuracao/descoberta` |
| POST | `/painel/configuracao/localizacoes` |
| POST | `/painel/configuracao/notificacoes/teste` |
| POST | `/painel/configuracao/parametros/restaurar` |
| POST | `/painel/configuracao/parametros` |
| POST | `/painel/configuracao/patrimonio` |
| POST | `/painel/configuracao/telegram/canal-teste` |
| POST | `/painel/descoberta/etiqueta` |
| POST | `/painel/descoberta/faixas/{id}/{op}` |
| POST | `/painel/descoberta/faixas` |
| POST | `/painel/descoberta/varrer` |
| POST | `/painel/descoberta/vizinhos/varrer` |
| POST | `/painel/excecoes/{id}/encerrar` |
| POST | `/painel/excecoes` |
| POST | `/painel/imagens/{id}/voltar` |
| POST | `/painel/imagens` |
| POST | `/painel/implantacao/janelas` |
| POST | `/painel/implantacao/predios/janela` |
| POST | `/painel/inventario/acesso-remoto/tela/{sessao}/encerrar` |
| POST | `/painel/inventario/aposentar` |
| POST | `/painel/inventario/duplicado/remover` |
| POST | `/painel/inventario/nao-autorizados/incluir` |
| POST | `/painel/inventario/nao-autorizados/{id}/autorizar` |
| POST | `/painel/inventario/nao-autorizados/{id}/remover` |
| POST | `/painel/inventario/nao-autorizados/{id}/tirar` |
| POST | `/painel/inventario/sem-agente/contar` |
| POST | `/painel/inventario/sem-agente/dispensar` |
| POST | `/painel/inventario/sem-agente/lista/apagar` |
| POST | `/painel/inventario/sem-agente/lista` |
| POST | `/painel/jobs/{id}/cancelar` |
| POST | `/painel/linux/conta-de-suporte` |
| POST | `/painel/linux/programas/incluir` |
| POST | `/painel/linux/programas/tirar` |
| POST | `/painel/macs/atualizar` |
| POST | `/painel/macs/conta-de-suporte/{acao}` |
| POST | `/painel/macs/programas/incluir` |
| POST | `/painel/macs/programas/tirar` |
| POST | `/painel/macs/programas/{acao}` |
| POST | `/painel/maquinas/{id}/admin-local/trocar` |
| POST | `/painel/maquinas/{id}/admin-local/{guarda}/revelar` |
| POST | `/painel/maquinas/{id}/admin-tempo/{n}/tirar` |
| POST | `/painel/maquinas/{id}/admin-tempo` |
| POST | `/painel/maquinas/{id}/aposentar` |
| POST | `/painel/maquinas/{id}/atualizar` |
| POST | `/painel/maquinas/{id}/bios/configurar` |
| POST | `/painel/maquinas/{id}/bios/herdar` |
| POST | `/painel/maquinas/{id}/bios/iguais` |
| POST | `/painel/maquinas/{id}/bios/ordem` |
| POST | `/painel/maquinas/{id}/bios/parar` |
| POST | `/painel/maquinas/{id}/bios/preparar` |
| POST | `/painel/maquinas/{id}/bios/{guarda}/gravar` |
| POST | `/painel/maquinas/{id}/bios/{guarda}/resolver` |
| POST | `/painel/maquinas/{id}/bios/{guarda}/revelar` |
| POST | `/painel/maquinas/{id}/filevault/{acao}` |
| POST | `/painel/maquinas/{id}/filevault/{chave}/revelar` |
| POST | `/painel/maquinas/{id}/https` |
| POST | `/painel/maquinas/{id}/isolar/voltar` |
| POST | `/painel/maquinas/{id}/isolar` |
| POST | `/painel/maquinas/{id}/macos/atualizar` |
| POST | `/painel/maquinas/{id}/mesclar` |
| POST | `/painel/maquinas/{id}/reiniciar` |
| POST | `/painel/maquinas/{id}/restaurar` |
| POST | `/painel/maquinas/{id}/software/remover` |
| POST | `/painel/maquinas/{id}/tela` |
| POST | `/painel/maquinas/{id}/terceiros/atualizar` |
| POST | `/painel/maquinas/{id}/terminal/abrir` |
| POST | `/painel/maquinas/{id}/terminal/comando` |
| POST | `/painel/maquinas/{id}/terminal/fechar` |
| POST | `/painel/maquinas/{id}/windows/instalar` |
| POST | `/painel/padronizacao/{id}/excluir` |
| POST | `/painel/padronizacao` |
| POST | `/painel/patch/aprovar-lote` |
| POST | `/painel/patch/aprovar` |
| POST | `/painel/patch/correcao` |
| POST | `/painel/patch/entrega` |
| POST | `/painel/patch/revogar` |
| POST | `/painel/patch/terceiros/aprovar-lote` |
| POST | `/painel/patch/terceiros/aprovar` |
| POST | `/painel/patch/terceiros/assinante` |
| POST | `/painel/patch/terceiros/baixar` |
| POST | `/painel/patch/terceiros/entrega` |
| POST | `/painel/patch/terceiros/enviar` |
| POST | `/painel/patch/terceiros/excluir` |
| POST | `/painel/patch/terceiros/fonte` |
| POST | `/painel/patch/terceiros/incluidos/excluir` |
| POST | `/painel/patch/terceiros/incluir` |
| POST | `/painel/patch/terceiros/revogar` |
| POST | `/painel/patch/terceiros/tentar-aberto` |
| POST | `/painel/perguntas` |
| POST | `/painel/provisionamento/autorizar` |
| POST | `/painel/provisionamento/iso/pastas` |
| POST | `/painel/provisionamento/iso/sequencias` |
| POST | `/painel/provisionamento/roteiro` |
| POST | `/painel/provisionamento/{id}/bios` |
| POST | `/painel/scripts/{id}/configurar` |
| POST | `/painel/scripts/{id}/excluir` |
| POST | `/painel/scripts/{id}/executar` |
| POST | `/painel/scripts/{id}/plantao` |
| POST | `/painel/scripts` |
| POST | `/painel/shield/andares` |
| POST | `/painel/shield/competicoes/{id}/excluir` |
| POST | `/painel/shield/competicoes` |
| POST | `/painel/shield/excecoes/{id}/revogar` |
| POST | `/painel/shield/excecoes` |
| POST | `/painel/shield/missoes/{id}/estado` |
| POST | `/painel/shield/missoes` |
| POST | `/painel/shield/pessoas/{id}/ajuste` |
| POST | `/painel/shield/politica` |
| POST | `/painel/shield/zerar` |
| POST | `/painel/sistemas/gravar` |
| POST | `/painel/sistemas/{id}/apagar` |
| POST | `/painel/sistemas/{id}/manutencao` |
| POST | `/painel/tela/{sessao}/clique` |
| POST | `/painel/tela/{sessao}/encerrar` |
| POST | `/painel/tela/{sessao}/rolar` |
| POST | `/painel/tela/{sessao}/senha/digitar` |
| POST | `/painel/tela/{sessao}/senha/exibir` |
| POST | `/painel/tela/{sessao}/senha/trocar` |
| POST | `/painel/tela/{sessao}/tecla` |
| POST | `/painel/tela/{sessao}/texto` |
| POST | `/painel/visionone/config` |
| POST | `/painel/visionone/sincronizar` |
| POST | `/painel/visionone/testar` |
| POST | `/painel/visionone/token/apagar` |

## Apple Business (permissão da operação) (2)

Quem pode: sessão de admin ou permissão Apple específica da operação, só da própria origem. Sem sessão: 303 → /painel/entrar. De outra origem: 403.

| Método | Caminho |
|---|---|
| POST | `/api/v1/apple-business/{op}` |
| POST | `/painel/apple/acoes/{op}` |

## Apple Business (assinatura HMAC) (1)

Quem pode: assinatura HMAC-SHA256 Apple, data recente e deduplicação persistente. Sem sessão: 401.

| Método | Caminho |
|---|---|
| POST | `/api/v1/integrations/apple-business/webhook` |
