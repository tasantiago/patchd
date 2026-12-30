# 🌅 Relatório de Desenvolvimento Noturno

O relatório anterior, do agente que volta sozinho, está em [RELATORIO-2026-12-29-recuperacao.md](RELATORIO-2026-12-29-recuperacao.md).

## 1. Resumo executivo

- **Início:** 30/12/2026, 00:41 UTC (20:41 de 29/12 no horário do servidor).
- **Última atualização:** 30/12/2026, 03:08 UTC. **Tempo observado:** 2 h 27 min.
- **Tarefas concluídas:** 18 da Fase 30, todas. Bloqueadas: nenhuma.
- **Defeitos corrigidos:** 9. **Funcionalidades:** 8.
- **Testes:** 20 funções de teste novas; 3.884 aprovados, nenhum com falha, 24 não executados.
- **Commits:** 23 de código e testes, e 2 de documentos, no `main`.
- **Estado geral:** compila, todos os testes passam, nada foi implantado.

## 2. Funcionalidades implementadas

| O que | Para que serve | Como usar | Commit |
| --- | --- | --- | --- |
| A busca do topo acha telas | O painel tem mais de cem telas, muitas dentro de abas. Ninguém precisa saber em que menu elas estão | Digitar `senha da BIOS em lote`, `duplicados`, `wsus` ou `roubado` | `711595de` |
| Alertas em páginas | Eram 38 mil pixels numa página só | *Alertas*: buscar por computador, prédio ou sala, e **Reconhecer** na própria linha | `01f00c86` |
| Computadores colados na Padronização | Era marcar um a um numa lista de 3.500 | No grupo, colar nomes, patrimônios ou séries, um por linha | `9191004a` |
| Sem o agente em páginas | A lista tinha de 19 a 40 mil pixels | *Inventário › Sem o agente* | `87f8aea6` |
| Ações raras recolhidas | A página do computador abria com botões que quase ninguém usa | Página do computador: *Perdido ou roubado* e *Aposentar* abrem num clique | `9d5ee1e1` |
| Histórico do equipamento | Mostrava o código do job; agora diz o que era, o estado e quando | Página do computador, *Histórico* | `8ce56bf0` |
| Página de erro que explica | Endereço errado ou formulário recusado dava uma linha preta em inglês | Abrir `/painel/nao-existe` | `7e592e6c` |
| "Reinício pendente" em todas as telas | O mesmo estado tinha nomes diferentes | *Situação do parque* | `af086eff` |

Os arquivos de cada uma estão no próprio commit (`git show --stat HASH`).

## 3. Bugs corrigidos

| Problema | Causa | Solução | Commit |
| --- | --- | --- | --- |
| **As campanhas podiam ficar paradas enquanto o catálogo sincronizava** | As duas tarefas usavam o mesmo número de trava no banco | Cada uma com o seu, e um teste que reprova número repetido | `a366194c` |
| `-catalog-interval` e outras três opções da linha de comando eram ignoradas | O servidor aceitava a opção, e depois lia o valor da variável de ambiente | A opção digitada vale | `9f3a5ac4` |
| **A campanha pausada sumia da lista, do número do menu e do alerta** | As que se repetem todo dia ocupavam os primeiros lugares | As abertas vêm primeiro, e a lista tem páginas | `9dda8dc6` |
| Pesquisar um prédio apagava o formulário da campanha | A pesquisa recarregava sem o que já estava escrito | O formulário volta como estava | `5843f4a5` |
| A entrega dizia "a Padronização confere quando a pessoa entra" para computador já conferido | Procurava entre os 500 mais recentes do parque | Consulta o próprio computador | `e46211e9` |
| Datas em UTC e palavras em inglês no Apple Business e na auditoria do Shield | O valor saía como vinha do código | Horário do servidor e nomes em português | `7ee984dc` |
| "joao" não achava João, e "predio" não achava Prédio, em vinte buscas do painel | A comparação só ignorava maiúsculas | Nenhuma busca olha o acento | `711595de` |
| Na Central, o pedido adiado sem detalhe terminava com "()" | A frase abria os parênteses sempre | Só com detalhe | `a81d6cc8` |
| Frase cortada no Shield, aviso desalinhado, nome quebrado no hífen | Estilo | Acertos em cada tela | `069b3a14`, `951d2187` |

## 4. Melhorias

### Performance

Medido com 3.500 computadores e meses de histórico, no mesmo servidor de teste. No seu servidor os números serão outros; a proporção deve se manter.

| Página | Antes | Depois |
| --- | --- | --- |
| Programas instalados | 4.503 ms | 1.741 ms na primeira vez, depois 3 ms |
| Programas duplicados | 1.296 ms | 890 ms na primeira vez, depois 5 ms |
| Relatório do mês | 396 ms | 218 ms |
| Renovação | 194 ms | 103 ms |
| Início | 154 ms | 65 ms |
| Segurança dos dispositivos | 130 ms | 55 ms |
| Página de um computador | 39 ms | 10 ms |
| As 163 páginas somadas | 6.467 ms | 4.371 ms |

O contato dos agentes já estava bom e não foi mexido: o parque inteiro cabe em 1,5 a 2,9 segundos.

### Interface

Altura das páginas, em pixels: Alertas de 38.458 para 3.959; Padronização de 36.120 para 2.695; Sem o agente de 19 a 40 mil para 2.203; Programas no celular de 9.467 para 5.152. A tela dos pacotes de scripts deixou de falar em *Bundles*, *Run* e *Timeout*.

### Segurança

Nada mudou nas permissões. A busca só oferece a tela que o perfil abre, e um teste compara a lista com a permissão de cada rota.

### Arquitetura, estabilidade e documentação

Uma lista guardada por 15 segundos serve a todas as páginas abertas. Documentos: `docs/saude-servidor.md` (quinta rodada), `docs/interface-painel.md` (a busca do topo) e `docs/pacotes-de-scripts.md`.

## 5. Resultados dos testes

| Categoria | Total | Sucesso | Falha | Não executados |
| --- | --- | --- | --- | --- |
| Painel (unidade, integração e regressão) | 888 | 881 | 0 | 7 |
| Banco, em memória e no PostgreSQL | 319 | 319 | 0 | 0 |
| Os outros pacotes | 2.701 | 2.684 | 0 | 17 |
| Interface no navegador (painel com nomes longos, acessibilidade, Central) | 3 | 3 | 0 | 0 |

- **Compilação, `go vet` (Linux, Windows e Mac), `gofmt` e `staticcheck`:** sem nenhum aviso.
- **Não executados:** pedem Windows, Mac, um equipamento, ou o parque grande de medida, que rodei à parte.
- **Antes desta noite** (`46063207`): 3.866 aprovados, nenhum com falha, 22 não executados. Nenhuma regressão.
- **No GitHub:** PostgreSQL, Windows, Ubuntu e Mac com Intel passaram na versão final (`3f10d036`). As análises de segurança e o antivírus (Defender e ClamAV) passaram no grupo anterior (`bb7c5447`). O Mac com Apple Silicon não rodou: ver a seção 8.

## 6. Histórico de commits

"Conferência inteira" é a compilação, o `go vet` dos três sistemas, todos os testes e as duas provas no navegador, sobre o conteúdo do commit ou do grupo dele.

| Hash | Tipo | Descrição | Validação |
| --- | --- | --- | --- |
| `0e2a289d` | test(perf) | mede todas as páginas do painel com um parque de 3.500 computadores | conferência inteira |
| `041f06ee` | perf(inventario) | programas e duplicados respondem na hora, e a lista nova é feita atrás | conferência inteira |
| `01f00c86` | feat(alertas) | páginas, busca por computador, prédio ou sala, e reconhecer com um clique | conferência inteira |
| `9191004a` | feat(padronizacao) | os computadores do grupo são colados, pelo nome, patrimônio ou série | conferência inteira |
| `87f8aea6` | feat(inventario) | Sem o agente em páginas, e o aviso do catálogo sem termos de linha de comando | conferência inteira |
| `951d2187` | feat(painel) | o Parque começa pelo nome do computador, e acertos de alinhamento em cinco telas | conferência inteira |
| `a366194c` | fix(campanhas) | a sincronização do catálogo não para mais as campanhas | conferência inteira |
| `9f3a5ac4` | fix(servidor) | -catalog-interval e as outras opções que também são parâmetro da tela valem | conferência inteira |
| `98cb9cb1` | test(perf) | mede o check-in de um parque inteiro, e a quinta rodada em docs/saude-servidor.md | conferência inteira |
| `5732a1e1` | perf(painel) | toda página aberta usa a lista do parque guardada por 15 segundos | conferência inteira |
| `af086eff` | feat(painel) | o estado se chama reinício pendente em todas as telas | conferência inteira |
| `9d5ee1e1` | feat(painel) | na página do computador, as ações raras ficam recolhidas | conferência inteira |
| `5843f4a5` | fix(campanhas) | pesquisar um prédio não apaga mais o formulário | conferência inteira |
| `069b3a14` | style(painel) | frase do Shield inteira, aviso do isolamento alinhado, e o nome do computador não quebra no hífen | conferência inteira |
| `e46211e9` | fix(padronizacao) | o acompanhamento em páginas, com o que falta primeiro, e a entrega que lê o computador certo | conferência inteira |
| `8ce56bf0` | feat(painel) | o histórico do equipamento mostra o que cada job era, o estado e quando | conferência inteira |
| `7ee984dc` | fix(painel) | Apple Business e auditoria do Shield sem código interno nem data em UTC | conferência inteira |
| `7e592e6c` | feat(painel) | endereço que não existe e erro curto viram página, com o motivo, a busca e a volta | conferência inteira |
| `9dda8dc6` | fix(campanhas) | a campanha pausada não some mais atrás das que se repetem, e a lista tem páginas | conferência inteira |
| `711595de` | feat(painel) | a busca do topo também acha telas, e nenhuma busca do painel tropeça em acento | conferência inteira |
| `b1363f71` | style(painel) | a tela dos pacotes de scripts em português, e zero sem cor no Ao vivo | conferência inteira |
| `bb7c5447` | test(painel) | as telas da busca cabem em seis atalhos, e as listas sem diferença de acento | conferência inteira |
| `a81d6cc8` | fix(central) | o pedido adiado sem detalhe não termina mais com parênteses vazios | conferência inteira |

## 7. Decisões técnicas

- **Medir com um parque de mentira do tamanho do de verdade** (3.500 computadores, meses de histórico), e só mexer no que a medida apontar.
- **A lista do parque pode ter até 15 segundos.** O agente fala a cada vários minutos; ninguém nota, e a página responde na hora.
- **Enviado ao `main` em grupos**, como você autorizou, para um teste não cancelar o outro e encher o seu e-mail.
- **Uma expectativa de teste mudou** (`TestCampanhas` do banco, a ordem da lista), porque a ordem das campanhas mudou de propósito.

## 8. Problemas não resolvidos

**O Mac com Apple Silicon não foi testado nesta noite.**

- **Impacto:** baixo. O mesmo teste passou no Mac com Intel, e quase tudo que mudou é do painel.
- **Tentativas:** duas. Nas duas, o GitHub desistiu depois de 15 minutos sem achar uma máquina livre, e nenhum teste chegou a rodar.
- **E-mails:** as falhas do `mac-apple-silicon` desta noite são essas, não um defeito do código.
- **Solução:** ele roda sozinho no próximo envio de código ao `main`. Não precisa de você.

Ficou como está, por não valer a mudança: a página das versões da BIOS leva 329 ms, e a lista de execuções rola para o lado no celular.

## 9. Como testar as novidades

1. No topo, digitar `duplicados`, `senha` e o nome de um computador.
2. Abrir *Inventário › Programas instalados* duas vezes: a segunda é imediata.
3. Abrir *Alertas*, buscar um prédio e reconhecer um alerta.
4. Em *Campanhas*, pesquisar um prédio no meio do preenchimento: nada se apaga.
5. Em *Padronização*, abrir um grupo e colar três nomes.

## 10. Próximos passos

| O que | Prioridade | Impacto | Esforço |
| --- | --- | --- | --- |
| Publicar uma versão e atualizar o servidor | Alta | Nada disto aparece antes | Baixo |
| Olhar *Configuração › Saúde do servidor* um dia depois | Média | Confirma o ganho no servidor de verdade | Baixo |

## 11. Estado final

- **Branch:** `main`, igual ao do GitHub. Nenhuma alteração pendente.
- **Serviços locais:** nenhum em execução ao final.
- **Riscos:** nenhuma mudança no banco nem no protocolo dos agentes; dá para voltar à versão anterior.
- **Precisa de você:** publicar a versão, quando quiser.

## 12. O que eu preciso saber ao acordar

O painel ficou mais rápido e mais curto, e a busca do topo agora leva a qualquer tela. O defeito mais sério que achei era das campanhas: a sincronização do catálogo podia segurá-las, e a pausada sumia da lista. Os dois estão corrigidos. Nada foi implantado: para valer no seu servidor, falta publicar uma versão.
