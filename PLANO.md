# Plano de trabalho autônomo (10 e 11/12/2026)

Criado sem o dono por perto (ele está viajando). Regras: uma tarefa por vez, testar e commitar;
nada de perguntas (na dúvida, o caminho mais seguro, anotado aqui); três tentativas e, se não
der, desfazer e pular; não apagar arquivo, não mexer em `.env`, não publicar nada.

**Onde fica:** branch `autonomo-2026-12-10` (não o `main`), para nada chegar ao servidor por um
`git pull` antes da revisão. O resumo da manhã fica em `RELATORIO-MANHA.md`.

**Referências de mercado consultadas** (ITOM e gestão de endpoints: ManageEngine Endpoint
Central e ITOM, NinjaOne, Automox, Tanium): perfis de acesso, segundo fator, aprovação por
duas pessoas em ações privilegiadas, auditoria de tudo e à prova de adulteração, avisos de
ações sensíveis, visão da frota por recurso. O patchd já tem perfis (admin e leitura),
sessão com prazo de inatividade, auditoria e CSP estrita; as tarefas abaixo fecham o que falta
sem mudar o protocolo dos agentes nem a assinatura dos jobs.

## Tarefas

| # | Tarefa | Tipo | Situação |
|---|---|---|---|
| 1 | Auditoria à prova de adulteração: cada evento leva o hash do anterior; conferência no painel e na linha de comando | segurança | **feito** |
| 2 | Aviso por e-mail das ações sensíveis (senha temporária do RustDesk, senha da BIOS revelada, terminal, usuários, tokens, parâmetros...): tipo novo `seguranca` | segurança | **feito** (fora do padrão: marcar em Parâmetros) |
| 3 | Limite de senhas temporárias do RustDesk por admin (por hora), contra abuso de uma sessão roubada | segurança | **feito** (5 por hora) |
| 4 | Acesso remoto na frota: uma página com o RustDesk de todas as máquinas (pronto, não instalado, com erro, senha temporária aberta) | uso | **feito** (Inventário › Acesso remoto) |
| 5 | Shield: opção de mostrar só as 3 primeiras e o lugar da pessoa também nos rankings de andares e prédios (padrão: como hoje) | uso/privacidade | **feito** (desmarcada por padrão) |
| 6 | Caça a bugs e testes que faltam | qualidade | **feito** (37 rótulos da auditoria com teste; bug da senha sem confirmação no agente; testes do acesso remoto) |
| 7 | `RELATORIO-MANHA.md` | — | **feito** |

## Decisões anotadas

- Branch separado em vez do `main` (acima).
- Nada que mude o comportamento atual sem opção: o que muda o que as pessoas veem entra
  desligado por padrão (tarefa 5).
