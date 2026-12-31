# Perfis do painel

Três perfis. Cada um faz tudo o que o anterior faz.

| | leitura | atendimento (N1) | admin (N2) |
|---|---|---|---|
| Ver o parque, os inventários, os alertas, os [sistemas](sistemas.md), os [códigos de erro](codigos.md) e os relatórios | sim | sim | sim |
| Fazer o diagnóstico de uma máquina ([diagnostico.md](diagnostico.md)) | não | sim | sim |
| Correções rápidas ([correcoes-rapidas.md](correcoes-rapidas.md)) | não | sim | sim |
| Achar a pessoa que ligou, os computadores e a conta dela ([quem-ligou.md](quem-ligou.md)) | não | sim | sim |
| Ver [qual computador trocar primeiro](renovacao.md), as [versões da BIOS](bios-versoes.md), [o que mudou nela](bios-mudancas.md), os [certificados do Secure Boot](bios-certificados.md) o [relatório do mês](relatorio-do-mes.md) e o [resumo com as planilhas](resumo.md) | sim | sim | sim |
| Pedir a folha [Antes de formatar](antes-de-formatar.md) | não | sim | sim |
| Abrir, alterar e cancelar uma ficha de [provisionamento](provisionamento.md) | não | sim | sim |
| Autorizar a formatação de um computador | não | só com o parâmetro ligado | sim |
| Autorizar a formatação de vários juntos | não | não | sim |
| Baixar o pen drive de instalação de um computador já autorizado | não | sim | sim |
| [Instalar pela ISO](provisionamento-iso.md) um computador cuja formatação já está autorizada | não | sim | sim |
| Instalar pela ISO na hora, sem ficha autorizada antes | não | só com o parâmetro ligado | sim |
| Cadastrar as imagens de instalação, as sequências e as pastas da ISO | não | não | sim |
| Montar a [visita a um prédio](visita.md) | não | sim | sim |
| Instalar um programa da lista do Linux ([linux.md](linux.md)) | não | sim | sim |
| Recado na tela ([mensagem.md](mensagem.md)) | não | sim | sim |
| Conversar com quem está no computador ([conversa.md](conversa.md)) | não | sim | sim |
| Atender os pedidos de ajuda e abrir por quem ligou ([pedir-ajuda.md](pedir-ajuda.md)) | não | sim | sim |
| Anotar na máquina e fixar no topo ([linha-do-tempo.md](linha-do-tempo.md)) | não | sim | sim |
| Marcar um computador como perdido ou roubado, e encerrar ([desaparecidos.md](desaparecidos.md)) | não | sim | sim |
| Cadastrar o próprio [segundo fator](segundo-fator.md) | sim | sim | sim |
| Remover o segundo fator de outra pessoa | não | não | sim |
| Trocar e revelar a senha do administrador local ([admin-local.md](admin-local.md)), também dentro da Tela remota | não | não | sim |
| Ligar o FileVault de um Mac; revelar, conferir e trocar a chave dele ([filevault.md](filevault.md)) | não | não | sim |
| Dar administrador por tempo limitado a quem usa o computador ([admin-temporario.md](admin-temporario.md)) | não | não | sim |
| Isolar um computador da rede, e devolver ([isolar.md](isolar.md)) | não | não | sim |
| Buscar atualizações agora; ligar pela rede | não | sim | sim |
| Reconhecer um alerta de desempenho ou de antivírus | não | sim | sim |
| Apagar anotação; fechar alertas; ações em lote nos de desempenho | não | não | sim |
| Correções de segurança (firewall, SMBv1, antivírus...) | não | não | sim |
| Aprovar, instalar, remover programa, reiniciar, terminal, tela remota | não | não | sim |
| Enviar a lista de conferência e dispensar computadores do agente ([cobertura.md](cobertura.md)) | não | não | sim |
| Configuração, usuários, parâmetros, auditoria, BIOS | não | não | sim |
| Robô do Telegram: atender, diagnóstico, correção rápida, recado, anotação, perdido ou roubado | não | sim, com o parâmetro ligado | sim |
| Robô do Telegram: aprovar, instalar, script, reiniciar, terminal, avisos | não | não | sim |

## Por que existe

Antes, quem atendia o telefone precisava ser admin para limpar uma fila de impressão. Um admin a mais
é alguém que também aprova atualização para o parque inteiro, abre terminal como SYSTEM e muda a
configuração. O atendimento resolve o chamado comum sem nada disso.

## Como dar o perfil

- **AD:** Configuração › Parâmetros › Acesso › *Grupos de atendimento (N1) do AD*
  (`PATCHD_LDAP_SUPPORT_GROUPS`). O sAMAccountName, separados por vírgula.
- **RHBK (OIDC):** *Papéis de atendimento (N1) do RHBK* (`PATCHD_OIDC_SUPPORT_ROLES`).
- **Usuário local:** Configuração › Acesso › Usuários locais, ou
  `patchd-server user create -name ana.souza -role atendimento`.

Quem está em mais de um grupo fica com o maior perfil: admin, depois atendimento, depois leitura. O
mesmo grupo em duas listas é recusado ao gravar. O perfil vale no próximo login; tirar um grupo da
lista encerra as sessões abertas por aquela origem.

O teste do AD, em Configuração › Acesso, diz em qual lista a pessoa está e por qual grupo.

## Como o servidor garante

- Nega por padrão: só as ações marcadas com `supportAction` em `internal/api/api.go` aceitam o
  perfil. Tudo o mais usa `adminAction`, que recusa o atendimento como recusa a leitura (403 e
  `acesso.negado` na auditoria).
- A lista, com o motivo de cada uma, está no teste (`doAtendimento`, em
  `internal/api/rotas_test.go`). Uma rota a mais no perfil quebra o teste até entrar lá de propósito.
- Três rotas têm um pedaço só do admin: `corrigir` recusa as correções de segurança, `anotacoes`
  recusa apagar, e `software/instalar` recusa o pacote que não está na lista.
- Esconder o botão é conforto; quem decide é o servidor. `docs/rotas.md` tem a matriz completa.

## Limites

- Os três perfis são fixos: não há como montar um perfil próprio.
- O atendimento vale para o parque inteiro, sem recorte por prédio.
- No robô do Telegram, o atendimento só entra se um administrador ligar *Robô para o atendimento (N1)*
  (`PATCHD_TELEGRAM_N1`, desligado de fábrica). A pessoa vincula a própria conta no menu da conta › **Meu
  Telegram**. Os botões do que é só do admin não aparecem para ela e, se ela tocar num que outro deixou
  no canal, o robô recusa.
- O atendimento vê o detalhe das execuções e os erros recentes do diagnóstico, que podem citar nomes de
  arquivo e de conta. Precisa disso para atender.
