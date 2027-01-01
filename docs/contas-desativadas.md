# Contas desativadas no AD

Enquanto a conta de uma pessoa da equipe estiver **desativada** no AD, ela fica sem o patchd. Reativada, **volta sozinha**: nada é
apagado, e ela não precisa vincular o Telegram nem cadastrar o autenticador de novo.

| A conta no AD | O robô do Telegram | O painel |
|---|---|---|
| Desativada, ou com a data de vencimento passada | Não atende, não manda resultado nem aviso particular | A sessão aberta acaba; o AD já recusa o login |
| Reativada | Volta em até 5 minutos, com o mesmo vínculo | Entra normalmente |
| Apagada | Não atende | A sessão acaba |
| Travada por senha errada | **Continua**: é passageiro, e qualquer um poderia travar a conta de outro | Não muda |
| Tirada só do grupo, ainda ativa | **Continua** com o perfil do último login, por até 90 dias: desvincule em Configuração › Telegram | O próximo login é recusado |

Vale para quem entra pelo AD e, com o mesmo nome de usuário, para quem entra pelo RHBK. Conta local não depende do AD.

## Por que precisa de uma conta de leitura

O login do painel usa a senha da própria pessoa, na hora: o servidor não guarda senha nenhuma do AD. Para perguntar por alguém que não
está entrando, ele precisa de uma conta. Vem desligado; sem ela, tudo continua como antes.

## Como ligar

1. No AD, crie uma conta comum (ex.: `svc.patchd.leitura`), só para isto:
   - **sem grupo nenhum** além de *Usuários do Domínio*;
   - senha longa, sorteada. Se a senha vencer, a conferência para (o painel avisa);
   - se puder, negue o logon interativo e o por Área de Trabalho Remota.
2. No servidor, com o usuário do serviço e na pasta do repositório, grave a senha. Ela não aparece na tela nem no histórico:

   ```bash
   ( umask 077; read -rsp 'Senha: ' S; echo; printf '%s' "$S" > deploy/secrets/ldap_service_password )
   ```

   No Docker (compose), dê a leitura ao servidor: `sudo setfacl -m u:65532:r deploy/secrets/ldap_service_password`. No Podman, não precisa.
3. Reinicie o servidor: `systemctl --user restart patchd-server` (Podman) ou `./deploy/compose.sh up -d --no-deps --force-recreate server` (Docker).
4. No painel, **Configuração › Parâmetros › Acesso › Conta de leitura do AD**: o nome da conta, sem o domínio.
5. Em **Configuração › Acesso**, no cartão do AD, toque em **Conferir agora**. Tem de aparecer *Última conferência em…*, com o número de contas.

Para desligar, esvazie o parâmetro. Quem estava bloqueado continua assim até entrar no painel, o que o AD só deixa com a conta ativa.

## Desativaram por engano

Reative no AD e espere até 5 minutos, ou toque em **Conferir agora**. Com mais de um controlador de domínio, a reativação pode levar mais
alguns minutos para chegar ao que o patchd consulta.

## O que a tela pode dizer

| Mensagem | O que fazer |
|---|---|
| *O AD recusou a conta de leitura (senha vencida…)* | Troque a senha no AD e no arquivo, e reinicie o servidor. A mesma senha só é tentada de novo depois de uma hora, para não travar a conta |
| *A conta de leitura não enxerga a situação de…* | Em domínios mais fechados, um usuário comum não lê `userAccountControl`. Delegue a leitura desse atributo e do `accountExpires` à conta. Até lá, essas pessoas não são bloqueadas |
| *Não achadas no AD pela conta de leitura…* | A pessoa está fora da base de busca (`PATCHD_LDAP_BASE_DN`), ou a conta não enxerga a unidade dela. Não bloqueia |
| *Nenhuma conta achada na base de busca* | A base está errada. Ninguém é bloqueado por isso |

**Com o AD fora do ar, nada muda:** quem estava bloqueado continua, e quem estava ativo também. O patchd só age com uma resposta clara.

## O que fica registrado

Na auditoria e no SIEM: `conta.bloqueada`, `conta.liberada` e as sessões encerradas. Quem está bloqueado aparece em Configuração ›
Telegram, com a data. A conta de leitura só faz buscas: o patchd não escreve no AD.
