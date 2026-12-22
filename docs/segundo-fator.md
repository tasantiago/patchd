# Segundo fator no login do painel

O painel aprova atualizações, abre terminal e isola computadores do parque inteiro. Uma senha de
administrador roubada valeria tudo isso. Com o segundo fator, o login pede também o **código de 6 dígitos** do
aplicativo autenticador do celular da pessoa (Google Authenticator, Microsoft Authenticator, FreeOTP).

## Ligar

Configuração › Parâmetros › Acesso › **Segundo fator no login** (`PATCHD_SEGUNDO_FATOR`):

| Valor | |
|---|---|
| `opcional` (padrão) | cadastra quem quiser, em **Segundo fator**, no menu do próprio nome |
| `admin` | exigido dos administradores |
| `todos` | exigido de todos os perfis |

**A ordem segura:** cadastre o seu, saia, entre de novo com o código, guarde os códigos de reserva; só então mude
o parâmetro para `admin`. Quem é exigido e ainda não tem cadastra **no próximo login**, ali mesmo, lendo o QR.
Quem já está dentro continua até sair.

Precisa da **chave mestra das integrações** (`PATCHD_INTEGRATIONS_KEY_FILE`), a mesma do Vision One e do robô do
Telegram: é ela que cifra o segredo de cada autenticador. Sem a chave, não há cadastro, e o segundo fator **não é
exigido de ninguém** (o log diz): exigir trancaria todo mundo do lado de fora.

## Códigos de reserva

No fim do cadastro aparecem dez códigos, **uma única vez**. Cada um entra uma vez no lugar do código do
aplicativo. Imprima ou guarde num cofre de senhas, fora do celular. A página **Segundo fator** diz quantos restam
e gera outros.

## Perdi o celular

1. Entre com um **código de reserva** e cadastre o autenticador no celular novo.
2. Sem os códigos: outro administrador abre **Segundo fator › Quem já tem** e remove o da conta. **Confirme quem é a
   pessoa** por um caminho que não seja o pedido dela: quem pede pode ser quem roubou a senha.
3. Era o único administrador: no servidor, `patchd-server user factor-reset -name NOME` (conta do AD: `-source ad`).

## O que protege, e o que não

- Vale para a **conta local** e a do **AD**. No login pelo **RHBK**, o segundo fator é o de lá: exija-o no RHBK.
- Um código não vale duas vezes. **Cinco errados** do mesmo endereço, ou vinte de vários, travam a conta por 15
  minutos, mesmo com a senha certa.
- **Alguém com a senha certa e o código errado cinco vezes** vira aviso no canal e no e-mail (com os avisos de
  segurança ligados): a senha dessa conta provavelmente vazou. Também avisam: um cadastro novo, um login com código
  de reserva e a remoção do segundo fator de outra conta.
- Trocar de aplicativo, gerar códigos e desligar pedem o código: uma sessão esquecida aberta não basta.
- Cadastrar, trocar ou desligar o segundo fator **encerra as outras sessões** da conta, e a tela diz quantas. O mesmo
  quando um administrador zera o de outra pessoa.
- **Não protege** de um site falso que peça a senha e o código e os use na hora. Confira o endereço do painel.
- O autenticador do **robô do Telegram** é outro cadastro (docs/telegram.md): um não vale pelo outro.

## Como funciona

Entre a senha e o código não existe sessão: a página leva um bilhete cifrado pelo servidor (AES-256-GCM), que
vale 5 minutos e só serve para a segunda etapa. O banco guarda o segredo cifrado e preso à conta, e dos códigos
de reserva só o hash (`panel_factors`, migração 0124). Se a chave mestra for trocada, os autenticadores param de
funcionar e os códigos de reserva continuam: cada pessoa entra com um e cadastra de novo.
