# Macs sem o Apple Business

O patchd cuida dos Macs só com o agente dele. Não é preciso conta na Apple, perfil de configuração nem MDM. O módulo do
[Apple Business](apple-business.md) continua existindo, opcional, para quem já usa o MDM da Apple.

## Atualizar o macOS

Na página do Mac, aba **Pendências › Atualizações do macOS**: o que a Apple oferece àquele Mac, quantas CVEs de cada
versão já foram aprovadas em [Patch](operacao.md) e o que a segura. Marque, escolha quando e peça. Para o parque, a campanha
**Todas as atualizações do sistema** leva os Macs junto com o Windows e o Linux.

O pedido é uma **encomenda**: o Mac a guarda e cuida dela, mesmo desligando no meio e sem falar com o servidor.

| O quê | Quem faz |
|---|---|
| Safari, ferramentas de linha de comando e o mais que não reinicia | o agente instala na hora |
| Versão nova do macOS, Mac com **Intel** | o agente baixa. Com permissão sua (na janela do prédio, ou marcando a caixa), instala e reinicia se **ninguém** estiver com a sessão aberta. Senão, a pessoa escolhe a hora |
| Versão nova do macOS, **Apple Silicon** | o agente baixa antes. A pessoa escolhe a hora e digita a senha dela **na janela do próprio macOS** |
| Outra versão principal (do 26 para o 27) | ninguém: o patchd só mostra que existe |

A senha é exigência da Apple: no Apple Silicon, só um *dono do volume* autoriza a atualização, e nem o root nem o
administrador passam por cima disso. Qualquer conta com o *token seguro* serve; não precisa ser administradora. O cartão diz
quais contas daquele Mac podem.

### O que segura a encomenda

| Aparece | Quer dizer |
|---|---|
| a janela de manutenção | espera a hora; o Mac de mesa acorda sozinho para ela |
| o Mac na tomada | na bateria, o agente não baixa nem instala |
| espaço no disco | precisa de 15 GiB livres, ou mais, conforme o tamanho da versão |
| uma rede que não seja a do celular | a internet vem do Acesso Pessoal de um iPhone: o agente não gasta a franquia da pessoa |
| ninguém com a sessão aberta | só no Intel, na janela em que ele pode reiniciar sozinho. Sessão bloqueada conta como aberta |
| uma conta que possa autorizar | nenhuma conta do Mac tem o token seguro: veja abaixo |

Baixar antes é só um adianto. Se falhar quatro vezes, ou se o Mac passar um dia sem condição, a vez passa para a pessoa do
mesmo jeito, e o macOS baixa na hora.

O prazo da pessoa é de 7 dias (Configuração › Parâmetros › Agentes, `PATCHD_MAC_PRAZO_DIAS`). **Depois dele nada é forçado**:
o Mac aparece como atrasado, para alguém procurar a pessoa.

### Nenhuma conta pode autorizar

Acontece quando as contas foram criadas por script ou por um domínio, sem passar por alguém que já tivesse o token. Num
Terminal daquele Mac, com uma conta que o tenha:

```bash
sudo sysadminctl -secureTokenOn CONTA -password - -adminUser QUEM_TEM -adminPassword -
```

Os traços fazem o macOS perguntar as senhas, em vez de deixá-las no histórico. Se nenhuma conta do Mac tem o token, siga o
[guia da Apple](https://support.apple.com/pt-br/guide/deployment/dep24dbdcf9e/web).

## O que o patchd não faz, com ou sem MDM

- **Não pede senha de ninguém.** Uma tela do patchd pedindo a senha do Mac é golpe.
- **Não reinicia um Mac em uso**, nem fecha o que está aberto.
- **Não troca a versão principal** do macOS.

## Conferido num Mac de verdade

Num Mac descartável do CI (Apple Silicon, macOS 26.7.3, em 23/12/2026), com o serviço rodando como o agente roda:

- `softwareupdate --list` e `--download` funcionam a partir do serviço, sem terminal. O programa escreve *Password:* e segue sem
  ela. O download foi até 100% e parou na etapa final, que a máquina virtual não tem como fazer (falta o volume de
  recuperação). **Falta conferir num Mac físico** que essa etapa termina sem a senha; se não terminar, vale o que está
  acima: a pessoa atualiza e o macOS baixa na hora.
- A janela **Atualização de Software** abre dizendo "O Mac está atualizado" mesmo com uma versão nova disponível: é preciso
  clicar em *Buscar Atualizações*.

Para ver o que o agente lê num Mac: `sudo patchd-agent -state`, no fim da saída, em `mac`.
