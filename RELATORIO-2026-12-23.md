# Relatório da noite: testes de segurança pela OWASP (22 para 23/12/2026)

**Foram 23 falhas achadas e corrigidas: 4 altas, 14 médias e 5 baixas.** Nenhuma permitia entrar no painel sem senha. Nada foi
instalado em produção: as correções só valem depois que você atualizar o servidor e os agentes.

O detalhe de cada uma, com o teste, está em [docs/seguranca-owasp.md](docs/seguranca-owasp.md).

## O que você precisa fazer

1. **Conferir máquinas que sumiram depois de uma instalação automática pela Descoberta.** Se o servidor usa CA própria, o
   agente instalado assim não subia mais depois de reiniciar (W21). Nas que já pararam, rode o `install` de novo. As que
   ainda funcionam se corrigem na próxima atualização do agente.
2. **Proteger a branch `main` no GitHub** (Settings › Branches): exigir PR com o CI verde e proibir push forçado. Hoje qualquer
   credencial com escrita empurra direto.
3. **Ligar os alertas do Dependabot** (Settings › Code security).
4. **Marcar o aviso `seguranca`** em Parâmetros › Notificações e no Telegram. Ele leva o alerta novo de ataque de senha, e vem desligado.
5. Avisar a equipe: depois de atualizar o servidor, **todos entram de novo no painel uma vez** (o cookie da sessão mudou de nome).

## As quatro altas

| | O que dava para fazer | Agora |
|---|---|---|
| W1 | Testar dezenas de senhas de uma vez, passando do limite de 5 | A tentativa é reservada antes da conferência |
| W6 | Quem tem perfil de leitura via as respostas das Perguntas ao parque, que são só do administrador | A resposta só aparece para o administrador |
| W8 | Um usuário comum trocava o desinstalador de um programa em pasta aberta, e o agente o rodava como SYSTEM | O agente confere as permissões e recusa, dizendo onde |
| W12 | Um defeito causado pelo dado de uma máquina derrubaria o servidor inteiro (não achei um dado que cause isso hoje) | A tarefa se recupera, e só aquela máquina fica de fora |

## As médias e baixas, por assunto

- **Entrada e sessão:** IPv6 fugia do limite; trocar o autenticador não encerrava as outras sessões; QR antigo ainda valia; conta
  local recriada herdava o Telegram; outro site do domínio podia plantar a sessão; senha local fácil era aceita.
- **Servidor:** buscava endereços dele mesmo (SSRF); dava para encher a auditoria sem senha; ninguém era avisado de ataque de
  senha; uma imagem da Tela remota gastava mais de 1 GB; número grande no endereço dava erro 500.
- **Agente:** um pedido malicioso podia parar o serviço; um comando que deixava um serviço em segundo plano o prendia; uma queda de
  energia podia deixar o administrador temporário sem prazo; o certificado da CA ficava em pasta de passagem.
- **Instalação e Central:** o comando da Descoberta usava nomes fixos em pastas de todos; no Linux, outro usuário da mesma máquina
  podia usar a Central de alguém.
- **Fora da conta:** na foto da tela do *Pedir ajuda*, quem desistia durante a contagem ainda tinha a tela fotografada. A foto era
  jogada fora e nunca saía do computador; agora nem é tirada.
- **CI e contêiner:** ações do GitHub sem versão presa; contêiner do banco com permissões de fábrica.

## O que foi atacado

| Ataque | Tamanho | Resultado |
|---|---|---|
| OWASP ZAP, com sessão de administrador | perto de 80 mil pedidos em 696 endereços | um achado (o erro 500), os outros eram alarme falso |
| Varredura própria com nomes maliciosos nas máquinas | 4.180 páginas, com os três perfis | nada |
| Formulários com valores maliciosos | mais de 6 mil envios | nada |
| Fuzz de tudo o que lê dado de fora | 48 alvos, 12 segundos cada | nada |
| Leitura do código | SQL, comandos, LDAP, e-mail, criptografia, atualização, canal local, arquivos mexidos como SYSTEM | os achados acima |

Seguraram: SQL, assinatura dos jobs e das atualizações, uma máquina no lugar de outra, TLS, as portas, os pacotes compactados e o
limite de pedidos por máquina.

## O que não foi testado de verdade

- **Windows e macOS só pelo CI.** Os comandos novos de PowerShell e PsExec e a instalação com CA própria não rodaram num Windows real.
- **Queda de energia** não foi simulada: só a gravação foi testada.
- **Podman:** o contêiner do banco foi endurecido só no compose.
- **Restam dois limites conhecidos:** uma máquina tomada pode dizer que é outra pessoa do domínio nos pedidos de ajuda (a fila vem
  desligada); no Mac, o endereço da Central aparece por uma fração de segundo na lista de processos.

## Escolhas que fiz sozinho

- O desinstalador em pasta aberta é **recusado**, não avisado: esses programas não saem pelo patchd até alguém corrigir a permissão.
- Fora do administrador, a resposta das Perguntas some também de *Execuções* e do resumo para o chamado.
- A regra de senha fácil vale só para senha nova: as atuais continuam entrando.
- Tirei das docs e dos testes a sigla que lembrava uma instituição real.

As entregas são as PRs a partir da #134, cada uma com o CI verde antes de entrar na `main`.
