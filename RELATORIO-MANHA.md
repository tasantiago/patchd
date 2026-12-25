# Relatório da manhã: pôr o agente em todos os computadores (25/12/2026)

**Instalar virou um arquivo só, em qualquer sistema, e o painel agora diz quem ficou de fora e por quê.** Um token vencido se renova com um botão, sem
trocar o arquivo da GPO. O mesmo token vale dentro da rede e pelo relé, como você pediu. E, se o antivírus tirar a Central de um computador, o painel
e o canal avisam.

Nada foi instalado em produção, e o `.env` não foi tocado: tudo vale depois que você atualizar o servidor e publicar a versão nova do agente.

**Trabalhei menos do que a noite permitia.** Fiquei parado das 2h10 às 9h18 (horário de Brasília), por um erro meu: encerrei a vez no meio do plano. Só
três entregas entraram de madrugada; as outras são desta manhã.

## O que você precisa fazer

1. **Atualizar o servidor, e depois publicar a versão nova do agente.** As migrações do banco (0141 a 0144) rodam sozinhas na partida. O botão do `.msi`
   só aparece com o agente novo publicado. E o antivírus ClamAV ainda toma o agente antigo do **Linux** por um vírus; o novo, não.
2. **Rever os tokens antigos.** Todos passam a valer também de fora da rede, pelo relé. Se há um **sem vencimento** com o instalador espalhado,
   revogue-o em Configuração › Agente: revogar não mexe em quem já se registrou.
3. **Trocar o script da GPO.** Em Configuração › Agente, crie um token de 30 dias com *Máquinas: 0*, baixe o `.msi` e siga
   [docs/instalar-no-windows.md](docs/instalar-no-windows.md). Quando estiver para vencer, o patchd avisa.
4. **Começar por um grupo pequeno, e olhar a console do Apex One no dia seguinte.** Eu não tenho como testar com ele.
5. **Colar a lista de computadores do AD** em Computadores › Inventário e programas › **Sem o agente**. O comando que a exporta está na página.
6. **Se a lista de avisos do canal estiver no `.env`**, acrescentar `aprovacoes` e `registros`. Quem escolheu os avisos pela tela já os recebe. No e-mail,
   os dois se ligam em Parâmetros › Notificações.

## O que mudou

| Antes | Agora |
|---|---|
| Instalar no Windows pedia copiar três arquivos e rodar um comando | Um `.msi`: dois cliques, ou `/qn` pela GPO, pelo Intune ou pela ferramenta que vocês usam |
| Um token para dentro da rede, outro para o relé e um terceiro para os dois | Um só, para qualquer lado |
| O token da GPO vencia, e ninguém percebia | O painel, o canal e o robô (`/registros`) dizem quem tentou e não entrou. **Renovar o token** resolve sem trocar o arquivo |
| Não dava para saber em que computadores faltava o agente | **Sem o agente**: quem a Trend ou a rede viram sem ele, quem está na lista do AD e não tem, e a cobertura em porcentagem |
| O computador ligado com o agente parado parecia desligado | Aparece à parte, com quem o viu ligado e o que fazer |
| No Linux e no Mac, com o token vencido ou sem rede, a instalação falhava | O agente fica instalado e entra sozinho depois, como no Windows |
| O antivírus tirava a Central, e ninguém sabia de quais computadores | O painel diz de quais e desde quando, e o canal avisa se forem três ou mais |
| O agente punha a Central de volta a cada partida, e o antivírus acusava de novo | No máximo uma vez por dia |
| O canal não dizia quem aprovou | Diz quem aprovou, recusou ou revogou o quê |
| O openSUSE ficava sem atualização | Inventário, busca, correções e programas, como nos outros |

## O que estava quebrado, e foi consertado

- **A instalação automática pela Descoberta (WinRM) nunca tinha funcionado.** Agora termina, e leva o `.msi`.
- A imagem preparada sem rede não instalava o serviço no Linux nem no Mac.
- Vários pedidos seguidos ao mesmo computador ficavam presos em *entregue*, do quarto em diante.
- *Reparar o Windows Update* falhava sem dizer quem segurava a pasta.
- Dois textos do agente casavam com assinaturas de vírus: uma do ClamAV e uma regra pública, a do ataque EternalRomance. O CI agora passa os arquivos
  pelo ClamAV, pelas regras do YARA e pelo Defender a cada mudança.
- **Na página de um computador, podiam aparecer as vulnerabilidades de outro.** O patchd ligava pelo endereço o registro da Trend que não achava pelo
  nome, e dois notebooks em casa costumam ter o mesmo (192.168.0.x).
- **A Descoberta escondia computadores sem o agente**, quando tinham herdado o endereço de outro, ou o nome dele no DNS. E o comando para instalar podia
  sair com o nome do outro.
- O CI rodava só parte dos testes do que o agente lê do computador, e alguns falhavam de vez em quando no Windows. Nenhum computador era afetado.

## Como foi testado

- **Cerca de 120 testes novos.** Cada entrega passou pela verificação completa aqui, com PostgreSQL, e pelo CI no Linux, no Windows e no Mac.
- **Instalação de verdade nos três sistemas**, em máquinas do CI: o `.msi`, o `.pkg` e o `.deb` baixados do painel, com o agente e o serviço de verdade. No
  Linux e no Mac, também com o token gasto: o agente espera, alguém renova, e o computador entra.
- **A página Sem o agente** foi conferida contra parques inteiros sorteados, com o que confunde na vida real: o DHCP que dá o endereço de um a outro, o
  DNS que guarda o nome antigo, casas com o mesmo endereço, a base de rede que muda de mesa. No caminho, achei e corrigi cinco enganos dela.

## O que não foi testado de verdade

- **O Apex One**, nem outro antivírus tirando a Central: o teste apaga o arquivo no lugar dele.
- **Alguém clicando** em *Sim* na pergunta do Windows ou no aviso do SmartScreen, e a instalação pelo Intune e pelo SCCM.
- **O `.rpm` com o token vencido.** Usa o mesmo script do `.deb`, mas não o instalei num Fedora nem num RHEL desta vez.
- O SUSE Linux Enterprise e o openSUSE com área de trabalho.

## Escolhas que fiz sozinho

- **O token não vai por parâmetro**, e sim dentro do arquivo: na linha de comando, ele ficaria no histórico e na lista de processos.
- **Um token só tem um preço:** enquanto valer, quem tiver o instalador registra um computador de qualquer lugar da internet. Isso não dá acesso ao
  painel nem aos outros computadores. A página do token e [docs/rele.md](docs/rele.md) dizem isso.
- **O patchd não lê o AD nem varre a rede a mais.** Quem exporta a lista é uma pessoa; o antivírus estranharia o contrário, e com razão.
- **Dispensar** existe para os servidores que não devem ter o agente: sem isso, a cobertura nunca chegaria a 100%.
- Apaguei, duas vezes, partes antigas do cache de compilação do Go **desta máquina de trabalho**, para não faltar disco. Nenhum arquivo seu.

## Ficou para você decidir

- **Assinar os executáveis** com um certificado de assinatura de código. É o que mais reduziria alarme falso e o aviso do SmartScreen, e custa dinheiro.
- **Quatro ramos de teste no GitHub** (`inst/sonda`, `inst/sonda-arm`, `av/sonda` e `linux/sonda`) podem ser apagados. Não apaguei, pela sua regra.

As entregas são as PRs #208 a #219. O plano está na fase 18 do [PLANO.md](PLANO.md); os guias, em
[docs/cobertura.md](docs/cobertura.md), [docs/registros-recusados.md](docs/registros-recusados.md), [docs/antivirus.md](docs/antivirus.md) e
[docs/instalar-no-windows.md](docs/instalar-no-windows.md).
