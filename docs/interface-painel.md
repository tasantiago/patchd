# Interface administrativa do PatchD

A apresentação do servidor usa templates Go e CSS local, sem JavaScript ou CDN.
A camada panelUXCSS preserva a navegação, ações e estados semânticos existentes.

- O tema compartilhado da interface administrativa melhora contraste, espaçamento,
  foco de teclado, legibilidade de tabelas e destaque da aba ativa.
- Início e Shield apresentam cabeçalhos de contexto, indicadores com hierarquia e
  estados explícitos. Rankings distinguem posições e mostram barras com números.
- Localizações mostra quantidade de faixas e máquinas por prédio, campos de
  edição associados à faixa e ação de gravação por prédio.
- Nenhuma ação nova de segurança é executada pela interface.

## Navegação por tarefa

A lateral organiza as telas por assunto. Em **Visão geral** ficam Início, Ao vivo,
Alertas, Sistemas, Resumo e planilhas e Relatório do mês. **Parque** reúne
Computadores, Proteção e Descoberta de rede. **Atendimento** reúne pessoas,
pedidos, códigos de erro e ajuda. Em **Gerenciar** ficam as atualizações,
campanhas, execuções, prédios, provisionamento e padronização.

As opções dependem do perfil e das integrações habilitadas. O administrador
encontra **Configuração** no rodapé do menu.

Em telas largas, use o botão de menu para recolher a lateral. Passe o ponteiro
sobre os ícones ou use Tab para voltar a ler os nomes. No celular, o mesmo botão
abre a navegação e a busca. Toque no X ou fora do menu para fechar.

Abra a conta no canto superior direito para consultar as versões publicadas do
servidor e do agente, configurar o segundo fator ou acessar **Meu Telegram**
quando disponível.

| Entrada | O que encontrar |
| --- | --- |
| Computadores | Todos os sistemas reúne Situação do parque, Inventário e programas e Servidores e VMs. Por sistema oferece Windows, Macs e Linux. Manutenção reúne lentidão, visita ao prédio, renovação, BIOS, exceções e aposentadas. Macs e Linux aparecem quando detectados no parque. |
| Resumo e planilhas | Indicadores por assunto e listas para baixar em Excel ou CSV. |
| Alertas | Desempenho e antivírus. A aba Antivírus separa ausência de instalação, serviço parado e falta de leitura. |
| Ao vivo | O parque agora: mostradores (online agora, em dia, CPU e memória médias, disco crítico), números (jobs em execução, alertas, Tela remota, pedidos), gráficos da última hora e das últimas 24 h, a grade **Por prédio** (online e em dia de cada prédio do patrimônio, os piores primeiro), os alertas abertos agora, os jobs que acabaram de terminar e, para o admin, a saúde do servidor; **Personalizar** esconde os blocos que a conta não quer ver. A página se recarrega sozinha a cada 15, 30 ou 60 segundos, ou fica pausada; o **modo TV** (`/painel/ao-vivo?tv=1`) tira o menu, para uma tela da equipe. |
| Atualizações | Visão geral, sistema operacional, programas de terceiros e falhas na busca. Os contadores no menu abrem as respectivas listas. |
| Campanhas | Distribuição de tarefas, piloto, destinos e horários. |
| Execuções | A lista de tarefas enviadas aos agentes, antes chamada Jobs; o endereço continua `/painel/jobs`. |
| Pedidos de software | Solicitações e sugestões de programa feitas pela Central e as respostas da TI, antes sob o nome Autoatendimento. |
| Ferramentas avançadas | Pacotes de scripts e perguntas ao parque, somente para administradores. O grupo abre ao acessar uma dessas ferramentas. |
| Configuração | Preferências, agentes, prédios e acesso; integrações, histórico, saúde e BIOS ficam em Mais configurações. |
| Ajuda e primeiros passos | Instruções por tarefa, com busca por termos comuns e técnicos. |

Em **Computadores › Windows**, os indicadores, a busca, o CSV e as etiquetas
consideram apenas equipamentos identificados como Windows. A página também dá
acesso aos programas e às atualizações do Windows. Use **Todos os sistemas**
para voltar ao inventário completo, inclusive aos equipamentos sem sistema identificado.

Quando há pendências, **Atualizações** mostra dois atalhos independentes.

- **Falhas na busca** conta uma vez cada computador com erro em uma fonte
  principal. Procure por computador, fonte ou erro. As falhas do catálogo offline
  e da fonte de reserva aparecem separadamente em **Fontes auxiliares**.
- **Instaladores** conta os programas de terceiros com uma versão para baixar ou
  um instalador aguardando aprovação. Um programa que exige as duas ações conta
  uma vez. Abra o programa para revisar a versão. Instaladores sem instalações
  no parque ficam visíveis para revisão individual e fora da aprovação em lote.

Auditoria e instalação em rede deixam de ocupar entradas próprias na barra
lateral e continuam acessíveis em Configuração. O histórico da Central fica em
Pedidos de software; a oferta de aplicativos fica em Configuração › Mais
configurações › Catálogo da Central.

## Voltar ao lugar depois de entrar

A sessão vence com 30 minutos parada, e os avisos do Telegram e do e-mail trazem links para dentro do
painel. Quem entra volta para a página em que estava, ou para a do link, com os filtros: vale na senha, no
segundo fator e no RHBK.

- **A sessão venceu com uma resposta escrita?** O texto não foi enviado, mas aparece na página de entrar,
  para copiar. Só os campos de texto voltam: senha e código, nunca.
- **Link aberto pelo Telegram Web:** o navegador não manda a sessão num pedido que vem de outro site (é
  uma proteção). A página de entrar mostra *Já entrou neste navegador? Abrir a página do link*.
- O lugar fica 15 minutos num cookie do navegador, e só páginas do próprio painel são aceitas: um link
  montado por alguém não leva para outro site depois do login.

## A busca do topo

Um campo só, em qualquer página. O que ela entende, nesta ordem:

- **um computador:** nome, IP, série, tombo, quem usa ou o começo do ID. Um resultado só abre direto; vários abrem a lista;
- **uma tela do painel:** o nome abre a tela (`senha da BIOS em lote`, `campanhas`, `duplicados`). Um pedaço do nome, ou outro jeito de chamá-la (`senha`, `wsus`, `roubado`), mostra as telas e os assuntos da ajuda acima da lista de computadores. Só aparecem as que o perfil abre;
- **uma pessoa**, para quem atende;
- **um código de erro:** `1603`, `0x80070005`, `erro 691`.

Nenhuma busca do painel olha maiúsculas nem acentos: `joao` acha João, e `predio` acha Prédio.

Para quem desenvolve: a lista das telas está em `internal/api/screens.go`. O `TestTodaTelaEstaNaBusca` reprova a tela nova que ficou de fora.

Endereço que não existe, página já apagada ou formulário recusado abrem uma página que diz o que houve, com a busca e a volta (`internal/api/errorpage.go`).

## Ajuda dentro do servidor

`/painel/ajuda` exige uma sessão do painel e funciona sem consultar uma wiki ou
carregar recursos da internet. A busca ignora maiúsculas e acentos e reconhece
termos antigos, como jobs e patch. Os assuntos administrativos são oferecidos
somente ao perfil Administrador.

Use **Ajuda** no topo para abrir instruções da tela atual. Selecione **Abrir a
ajuda completa** para chegar ao assunto correspondente. Nas páginas sem
instruções específicas, **Ajuda** abre a busca diretamente. A ajuda explica diferenças como
aprovar versus instalar, reconhecer versus encerrar um alerta, e reenviar versus
retomar uma campanha. Ausência de contato ou de evidência não é apresentada como
confirmação de máquina desligada ou protegida.

A página Geral da Configuração apresenta cartões por tarefa. Diagnóstico e
versão do servidor ficam recolhidos. Em Preferências, o valor, a ajuda e os erros
do campo continuam visíveis; a origem técnica e a restauração ficam em **Origem
e restauração**. As ações de salvar, restaurar e confirmar mantêm suas regras.

As alterações são exclusivas do painel do servidor: não mudam a Central de
software, o agente, o protocolo, os dados ou as permissões. Para disponibilizá-las,
atualize a imagem do servidor; não é necessária uma nova versão do agente.

## Modo escuro

Em Configuração › Parâmetros › Aparência, **Modo escuro** (`PATCHD_MODO_ESCURO`): *sempre claro*, que é o
padrão, ou *segue o sistema de cada pessoa*. Ligado, o painel e a Central ficam escuros para quem usa o Windows,
o Mac ou o Linux no modo escuro. Para os outros, nada muda. Não há botão na página: a escolha é a do sistema.

Não existe uma segunda folha de estilo para manter. O servidor gera o escuro a partir do próprio CSS
(`internal/ui/dark.go`): fundo claro vira escuro, texto escuro vira claro, e o menu, os botões e os gráficos
ficam como são. Uma tela nova já nasce com os dois modos. Os testes `TestEscuroLegivel` (painel) e
`TestCentralNoEscuro` recusam uma regra em que o texto e o fundo tenham menos contraste que 4,5 para 1.

O QR code continua preto no branco, para a câmera ler. O logotipo enviado aparece como é.

## Homologação visual

Conferir com dados de homologação e com listas vazias: Início, Parque,
Inventário, Patch, Jobs, Campanhas, Shield (todas as abas), Configuração e
Localizações. Conferir desktop, janela estreita, zoom a 200%, teclado,
abas ativas, os dois modos (claro e escuro), formulários longos, mensagens de erro e estados desabilitados.
Não confundir pontuação de segurança com posição de ranking. Nenhum dado
simulado deve ser inserido em produção.
