package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O atendimento (N1) no robô (docs/telegram.md, docs/perfis.md): com o parâmetro ligado, quem tem o
// perfil atende pelo celular com os mesmos limites do painel. Nasce desligado.

// TelegramSupportKey: o robô atende o perfil atendimento ("1") ou só o admin ("0").
const TelegramSupportKey = "PATCHD_TELEGRAM_N1"

// tgSupportKinds: o que o atendimento faz pelo robô. O resto é do admin: nega por padrão.
var tgSupportKinds = []string{tgShow, tgDiagnose, tgFixMenu, tgQuickFix, tgSecurity, tgRescan, tgMessageAct, tgMachineNote,
	tgMissingPick, tgMissingOpen, tgMissingClose, tgHelpShow, tgHelpNow, tgHelpText, tgReturnOn, tgReturnOff, tgWake, tgPhonePick, tgPhoneNew, tgTicketText, tgPerson,
	tgCampShow, tgCampPlaces, tgCampFails, tgCampRepeat,
	tgProvShow, tgProvAuth, tgProvRevoke, tgProvDeliver} // autorizar, só com o parâmetro ligado (tgProvExecute)

func (a *api) tgSupportOn() bool { return a.params != nil && a.params.Value(TelegramSupportKey) == "1" }

// tgMayUse: o perfil usa o robô.
func (a *api) tgMayUse(role string) bool {
	return role == panel.RoleAdmin || role == panel.RoleSupport && a.tgSupportOn()
}

// tgMay diz se o perfil faz a ação pelo robô.
func tgMay(role string, act tgAction) bool {
	if role == panel.RoleAdmin {
		return true
	}
	if role != panel.RoleSupport || !slices.Contains(tgSupportKinds, act.Kind) {
		return false
	}
	if act.Kind == tgQuickFix { // as correções de segurança são do admin, como no painel
		q, ok := jobs.QuickFixByID(act.B)
		return ok && q.Check == ""
	}
	return true
}

// tgHelpSupport: o /ajuda do atendimento, só com o que ele pode.
const tgHelpSupport telegram.HTML = `🤖 <b>Robô do patchd</b>

<b>Atendimento</b>
/atendimentos — os pedidos de ajuda abertos: assumir, responder, resolver, encaminhar ao N2
/meus — os que estão com você: retornos, quem respondeu e o resto
/pedido <i>nome</i> — alguém pediu ajuda a você: abre o pedido por ela

<b>Máquinas</b>
/maquina <i>nome</i> — pelo nome, IP, usuário ou começo do ID: situação, correções rápidas, recado na tela, anotação
/pessoa <i>nome</i> — quem está ligando: onde está agora, a conta e os computadores dela
/diagnostico <i>nome</i> — o que está errado na máquina e o que fazer (só leitura)
/seguranca — os computadores expostos do parque; com o <i>nome</i>, o que está fora do lugar num deles
/fichas — os computadores para formatar e entregar; com o <i>tombo</i>, um deles
/campanhas — as campanhas em andamento, e como cada uma vai
/resumo — o parque agora, numa mensagem
/sistemas — os sistemas da instituição estão no ar?

<b>Conta</b>
/cancelar — desiste do que está em andamento
/desvincular — desfaz o vínculo
/ajuda — esta mensagem

🔐 O que muda alguma coisa pede o <b>código de 6 dígitos</b> do autenticador (a mensagem é apagada). <b>Nunca envie códigos em grupo.</b> Aprovar, instalar, reiniciar e o terminal são do administrador.`

const tgAdminOnly = "Só um administrador faz isto."

// tgOnlyMine tira do teclado os botões que a conta desta conversa não pode usar. Um lugar só para
// todas as mensagens: quem recusa é a ação (tgMay), e o botão que só recusa não ajuda ninguém.
func (a *api) tgOnlyMine(ctx context.Context, chat int64, kb telegram.Keyboard) telegram.Keyboard {
	l, refusal, err := a.tgAccount(ctx, chat)
	if err != nil || refusal != "" || l.Role == panel.RoleAdmin {
		return kb // sem conta válida, todo botão já é recusado no toque
	}
	st, now := a.tgStateNow(), a.now()
	var out telegram.Keyboard
	for _, row := range kb {
		row = slices.DeleteFunc(slices.Clone(row), func(b telegram.Button) bool {
			_, tok, ok := strings.Cut(b.Data, ":")
			if !ok {
				return false
			}
			act, known := st.get(tok, now)
			return known && !tgMay(l.Role, act)
		})
		if len(row) > 0 {
			out = append(out, row)
		}
	}
	return out
}

// tgAdminAccount é a tgAccount das conversas que são só do admin.
func (a *api) tgAdminAccount(ctx context.Context, id int64) (store.TelegramLink, string, error) {
	l, refusal, err := a.tgAccount(ctx, id)
	if err == nil && refusal == "" && l.Role != panel.RoleAdmin {
		refusal = tgAdminOnly
	}
	return l, refusal, err
}

// --- No painel ---------------------------------------------------------------------------

type myTelegramView struct {
	pageBase
	Telegram *telegramView
}

// myTelegramPage: GET /painel/telegram, o vínculo de quem não vê a Configuração.
func (a *api) myTelegramPage(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	if s.Role == panel.RoleAdmin {
		http.Redirect(w, r, "/painel/configuracao?aba=telegram", http.StatusSeeOther)
		return
	}
	a.renderMyTelegram(w, r, s, http.StatusOK, nil)
}

func (a *api) renderMyTelegram(w http.ResponseWriter, r *http.Request, s panel.Session, status int, edit func(*telegramView)) {
	w.Header().Set("Cache-Control", "no-store")
	v := settingsView{}
	telegramFlash(r.URL.Query(), &v)
	if err := a.telegramTab(r, s, &v); err != nil {
		a.internalError(w, r, "montar o Meu Telegram", err)
		return
	}
	v.Telegram.Rows, v.Telegram.Channel = nil, nil // só a própria conta
	if edit != nil {
		edit(v.Telegram)
	}
	base := a.baseFor(r.Context(), s, "Meu Telegram", "")
	base.Flash, base.Error = v.Flash, v.Error
	a.render(w, r, status, "meu-telegram", myTelegramView{base, v.Telegram})
}

// telegramGate: o atendimento só mexe no próprio vínculo, e só com o parâmetro ligado. false: já
// respondeu.
func (a *api) telegramGate(w http.ResponseWriter, r *http.Request, s panel.Session) bool {
	if a.tgMayUse(s.Role) {
		return true
	}
	http.Redirect(w, r, telegramBack(s, "telegram-erro=n1-desligado"), http.StatusSeeOther)
	return false
}

const myTelegramTemplate = `{{define "meu-telegram"}}{{template "topo" .}}
<h1>Meu Telegram</h1>
<p class="muted">Pelo robô, na conversa privada, você atende os pedidos de ajuda, faz o diagnóstico, as correções rápidas, os recados e as anotações, com os mesmos limites do painel. O que muda alguma coisa pede o código do autenticador.</p>
{{with .Telegram}}{{if $.TelegramMine}}{{if not .BotOn}}<p class="aviso atencao">O robô está desligado neste servidor.</p>{{end}}
{{template "telegram-codigo" .}}{{template "telegram-minha-conta" .}}
{{if .Mine.HasTOTP}}<form class="inline" method="post" action="/painel/telegram/desvincular"><input type="hidden" name="source" value="{{.Mine.Source}}"><input type="hidden" name="usuario" value="{{.Mine.Username}}"><button class="perigo" type="submit">Desvincular</button> <span class="muted">Celular perdido ou trocado: desvincule já. O robô deixa de atender na hora.</span></form>{{end}}
{{else if not $.Support}}<div class="vazio"><strong>O robô é de quem atende.</strong>O perfil leitura não usa.</div>
{{else}}<div class="vazio"><strong>O robô ainda não atende o perfil atendimento.</strong>Um administrador liga em Configuração › Parâmetros › Telegram.</div>{{end}}{{end}}
{{template "fim"}}{{end}}`

// telegramMineTemplate: o autenticador e o vínculo da própria conta (a aba do admin e o Meu Telegram).
const telegramMineTemplate = `{{define "telegram-codigo"}}{{if .Code}}<div class="aviso ok" role="status"><p><strong>Código de vínculo gerado.</strong> Na conversa privada com o robô, envie em até {{.CodeMinutes}} minutos (vale uma vez; o robô apaga a mensagem):</p><pre class="comando">/vincular {{.Code}}</pre><p class="muted">O código não aparece de novo: se vencer, gere outro.</p></div>{{end}}{{end}}
{{define "telegram-minha-conta"}}<div class="card" id="meu-telegram"><div class="card-cab"><h2>Minha conta</h2><span class="muted">{{.Mine.Username}}</span></div>
<p>{{if .Mine.Linked}}{{if .Mine.Expired}}<span class="nivel-atencao">Vínculo vencido em {{.Mine.Expires}}: gere um código novo.</span>{{else}}Vinculada a <strong>{{.Mine.Telegram}}</strong> desde {{.Mine.LinkedAt}} (vale até {{.Mine.Expires}}).{{end}}{{else if .Mine.Pending}}Código gerado, esperando o <code>/vincular</code> no robô.{{else}}<span class="muted">Sem vínculo.</span>{{end}}
{{if .Mine.LockedUntil}} <span class="nivel-atencao">Travada por código errado até {{.Mine.LockedUntil}}; cadastrar o autenticador de novo destrava.</span>{{end}}</p>
<h3>{{if .Mine.HasTOTP}}Autenticador{{else}}1. Cadastrar o autenticador{{end}}</h3>
{{if .Mine.HasTOTP}}<p>Cadastrado em {{.Mine.TOTPAt}}. Celular novo ou perdido: cadastre de novo (o anterior deixa de valer).</p>{{end}}
{{if not .KeyOn}}<p class="aviso atencao">O servidor está sem a chave mestra das integrações (<code>PATCHD_INTEGRATIONS_KEY_FILE</code>, a mesma do Vision One e do Apple Business): sem ela, o segredo do autenticador não é guardado.{{if .KeyProblem}} Motivo: {{.KeyProblem}}{{end}}</p>
{{else if .Setup}}<div class="totp-cadastro" id="cadastro-autenticador">
<div class="totp-qr">{{.Setup.QR}}</div>
<div><ol><li>No celular, abra o Google Authenticator (ou o Microsoft Authenticator, o FreeOTP...) e toque em <strong>+</strong> › <strong>Ler código QR</strong>.</li>
<li>Sem câmera? Escolha <strong>Inserir chave de configuração</strong>: conta <code>{{.Setup.Account}}</code>, chave <code class="totp-chave">{{.Setup.Text}}</code>, baseada em tempo.</li>
<li>Digite abaixo o código de 6 dígitos que aparece no aplicativo.</li></ol>
{{if .Setup.Error}}<p class="aviso erro" role="alert">{{.Setup.Error}}</p>{{end}}
<form class="inline" method="post" action="/painel/telegram/autenticador" autocomplete="off"><input type="hidden" name="selado" value="{{.Setup.Sealed}}">
<label for="tg-totp">Código</label> <input id="tg-totp" name="codigo" inputmode="numeric" pattern="[0-9 ]{6,7}" maxlength="7" required autocomplete="one-time-code" autofocus> <button type="submit">Confirmar</button></form>
<p class="muted">O QR vale 10 minutos e não aparece de novo depois de confirmado. Não fotografe nem compartilhe.</p></div></div>
{{else}}<form class="inline" method="post" action="/painel/telegram/autenticador/novo"><button type="submit">{{if .Mine.HasTOTP}}Cadastrar de novo{{else}}Mostrar o QR{{end}}</button> <span class="muted">Cinco códigos errados no robô travam o vínculo por 15 minutos.</span></form>{{end}}
{{if .Mine.HasTOTP}}<h3>{{if .Mine.Linked}}Vincular de novo{{else}}2. Vincular o Telegram{{end}}</h3>
<form class="inline" method="post" action="/painel/telegram/codigo"><button type="submit"{{if not .BotOn}} disabled{{end}}>Gerar código de vínculo</button> <span class="muted">Vale {{.CodeMinutes}} minutos, uma vez. Um código novo anula o anterior.</span></form>{{end}}
</div>{{end}}`
