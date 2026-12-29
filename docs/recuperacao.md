# O agente que volta sozinho

O agente parou, foi desativado, alguém apagou o programa, o antivírus o levou, a versão nova não ficou de pé. Em cada computador, uma segunda peça pequena, a **recuperação**, confere se o
agente está funcionando e o põe de volta. O que houve aparece no painel, e o canal só avisa quando falta uma pessoa.

Só nos agentes desta versão em diante. Ninguém precisa instalar nada: o agente que se atualiza cria a recuperação na primeira partida.

## O que ela resolve

| O que houve | O que acontece |
|---|---|
| O processo caiu ou foi encerrado | O próprio sistema (Windows, systemd, launchd) o abre de novo, em segundos |
| Alguém parou ou desativou o serviço | Ela espera 5 minutos, liga e inicia |
| O serviço foi apagado | Ela o cria de novo |
| O programa principal foi apagado | Ela o põe de volta, da cópia guardada, no máximo **uma vez por dia** |
| O agente está aberto, mas não anda | Depois de 30 minutos sem sinal de vida, ela o encerra e inicia |
| Uma atualização parou no meio | O mesmo que as linhas de cima, conforme o que faltou |
| A versão nova não fica de pé | O agente volta para a última versão que falou com o servidor, e não aceita aquela de novo por 7 dias |

Se a primeira tentativa não resolve, ela tenta depois de 15 minutos, 1 hora e, daí em diante, a cada 6 horas. Se o servidor está atualizando o agente, ela espera.

## O que nada no computador resolve

- **Sumiram o agente e a recuperação.** O antivírus que acusa um arquivo pelo resumo (SHA-256) leva os dois, porque são o mesmo arquivo. É de propósito: uma cópia disfarçada para escapar
  dele é o que um vírus faz.
- **Sumiu ou se estragou a credencial**, em `C:\ProgramData\patchd`. A estragada sai do caminho com o nome `credential.json.estragada`; nada é apagado.

Nos dois casos, **a GPO conserta na próxima partida do Windows**, se a linha dela for a nova.

### A GPO que conserta

O exemplo antigo pulava quem já tinha a credencial, mesmo sem o programa. Troque o `instalar.cmd` por este, com o caminho do seu instalador:

```bat
if exist "%ProgramData%\patchd\credential.json" if exist "%ProgramFiles%\patchd\patchd-agent.exe" sc query patchd-agent >nul 2>&1 && exit /b 0
msiexec /i "\\servidor\pasta\patchd-agente-0.90.0.msi" /qn
```

Onde o agente está inteiro, ele sai na primeira linha, sem abrir o arquivo da rede. Onde falta algo, instala por cima: quem tem a credencial continua o mesmo computador, e nem usa o token.
Quem a perdeu se registra com o token do instalador, que precisa estar valendo, e o servidor o reconhece pelo equipamento.

- O serviço que só está **parado** não entra na conta: disso cuida a recuperação.
- Quem desinstalar o agente de propósito num computador dessa GPO **o terá de volta** na próxima partida. Tire o computador da OU antes.
- No Linux e no Mac não há GPO: rode o instalador de novo, pela ferramenta que vocês usam.

## Se foi o antivírus

1. Veja na console dele o que foi acusado, e compare o SHA-256 com o publicado ([antivirus.md](antivirus.md#o-antivírus-acusou-e-agora)). Se for diferente, não é o nosso arquivo: isole o computador.
2. Se for igual, é alarme falso, e a exceção é da equipe de segurança. A da pasta `C:\Program Files\patchd\` cobre também a cópia guardada, que fica dentro dela.
3. Se foi depois de publicar uma versão, **não publique para mais gente** até resolver.

## Parar de propósito

Para a recuperação não ligar o agente de volta, diga a ela, como administrador:

```
patchd-agent service pause 8h     # 30m, 8h, 3d; até 30 dias; sem o tempo, 2 horas
patchd-agent service resume
```

Para tirar tudo do computador, `patchd-agent service uninstall`: a recuperação sai primeiro. Quem só apaga o serviço `patchd-recovery` consegue, mas o agente o cria de novo no dia seguinte.

Para o parque inteiro: **Configuração › Parâmetros › Agentes › Recuperação automática do agente** (`PATCHD_AGENT_RECOVERY`). Desligada, ela sai de cada computador no próximo contato.

## Onde ver

- **Computadores › Inventário e programas › Sem o agente › Agente que parou**: o que houve em 30 dias, com o motivo que o sistema deu, se voltou e em quanto tempo. Na frente, quem precisa de
  alguém. O CSV leva os mesmos.
- **Na página do computador**, um aviso quando ele não voltou ou parou 3 vezes em 7 dias; na **linha do tempo**, todas as vezes.
- **No robô**, em `/maquina` e `/resumo`.
- **No SIEM**, o evento `maquina.agente_parado`, quando o agente é parado, desativado ou apagado ([siem.md](siem.md)). O que travou ou a versão que não ficou de pé não vai: não é segurança.

O canal e o e-mail (aviso `registros`) falam só em quatro casos, cada um no máximo uma vez por dia:

| Aviso | Quer dizer |
|---|---|
| O agente não consegue voltar | Passou de 30 minutos e as tentativas falharam |
| O programa do agente sumiu de 3 ou mais computadores em uma semana | Quase sempre é o antivírus |
| A versão nova não ficou de pé | Pare a publicação e veja o log desses computadores |
| O agente para a toda hora | 3 vezes ou mais em 7 dias: alguém, uma ferramenta de limpeza ou um defeito |

O computador que perdeu tudo não tem como contar. Ele aparece em [Agente sem contato](cobertura.md), se a Trend ou um vizinho o viu.

## O que fica no computador

| | Windows | Linux | Mac |
|---|---|---|---|
| Quem vigia | o serviço *patchd recovery* (`patchd-recovery`) | `patchd-recovery.timer` | `io.github.tasantiago.patchd.recovery` |
| Olha a cada | 1 minuto | 5 minutos | 5 minutos |
| A cópia guardada | `C:\Program Files\patchd\recuperacao\patchd-agent.exe` | `/usr/local/sbin/patchd-recovery` | `/usr/local/sbin/patchd-recovery` |
| O log | `logs\recovery.log`, na pasta de dados | `journalctl -u patchd-recovery` | `logs/recovery.log`, na pasta de dados |

- A cópia é o **mesmo arquivo publicado**, com o nome e a descrição às claras. Só é trocada depois que a versão nova fala com o servidor: por isso ela é sempre a última que funcionou.
- Nada se esconde nem tira permissão de administrador. Quem é administrador consegue parar e remover, e isso fica registrado.
- Custa o espaço de uma segunda cópia do agente e, no Windows, um segundo processo quase sempre parado.
- No Mac, o sistema mostra uma vez o aviso de *item adicionado em segundo plano*.
- A recuperação só existe depois que o computador se registrou.

## Antes de publicar para todos

Publique primeiro para um grupo pequeno e olhe, no dia seguinte, a console do antivírus: um serviço novo que inicia outro é algo que ele pode querer olhar. **O Apex One não foi testado:** só a
instituição tem um.
