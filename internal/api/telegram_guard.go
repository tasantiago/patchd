package api

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/telegram"
)

// O que protege o robô de quem não é da equipe, e das mensagens que chegam duas vezes ou tarde demais
// (docs/telegram.md, "Quem tenta atacar o robô"). Qualquer pessoa do Telegram pode escrever para um robô.

const (
	// Quem não tem vínculo recebe até tgStrangerMax respostas por tgStrangerFor; todos eles juntos, tgStrangersAll
	// por minuto. O resto é ignorado: responder custaria ao servidor, e o Telegram limita o que um robô manda.
	tgStrangerMax  = 10
	tgStrangerFor  = 15 * time.Minute
	tgStrangerKeep = 5000 // quantos lembrar
	// tgTeamFor: por quanto tempo lembrar que um Telegram tem vínculo, sem perguntar ao banco a cada mensagem. Só
	// vale para o limite acima: a conta e o perfil são conferidos em cada pedido (tgAccount).
	tgTeamFor = time.Hour
	// tgStaleAfter: depois disso, um comando do terminal que ficou na fila do Telegram não roda mais.
	tgStaleAfter = 5 * time.Minute
)

// tgStrangersAll: var, para os ataques dos testes não esbarrarem no limite.
var tgStrangersAll = 60

// tgHelpStranger: o /ajuda de quem não está vinculado.
const tgHelpStranger telegram.HTML = "🔒 Este robô só atende a equipe de TI, com a conta vinculada.\n\n/vincular <i>código</i> — vincula este Telegram (o código sai no painel, em Meu Telegram)"

// tgStrangers conta as respostas a quem não tem vínculo. O valor zero está pronto.
type tgStrangers struct {
	mu   sync.Mutex
	each map[int64]tgCodeTries
	team map[int64]time.Time // quem tem vínculo, e até quando lembrar
	all  tgCodeTries
}

// allow diz se ainda responde a este estranho; last, se é a última vez (para o log dizer uma vez só). linking: um
// /vincular não entra na conta de todos juntos, para uma enxurrada não impedir a equipe de se vincular.
func (s *tgStrangers) allow(id int64, linking bool, now time.Time) (ok, last bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.After(s.all.until) {
		s.all = tgCodeTries{until: now.Add(time.Minute)}
	}
	t := s.each[id]
	if now.After(t.until) {
		t = tgCodeTries{until: now.Add(tgStrangerFor)}
	}
	if t.n >= tgStrangerMax || !linking && s.all.n >= tgStrangersAll {
		return false, false
	}
	if s.each == nil {
		s.each = map[int64]tgCodeTries{}
	}
	if _, known := s.each[id]; !known && len(s.each) >= tgStrangerKeep {
		for k, v := range s.each {
			if now.After(v.until) {
				delete(s.each, k)
			}
		}
		if len(s.each) >= tgStrangerKeep {
			clear(s.each)
		}
	}
	t.n++
	s.each[id] = t
	if !linking {
		s.all.n++
	}
	return true, t.n == tgStrangerMax
}

func (s *tgStrangers) isTeam(id int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.team[id])
}

func (s *tgStrangers) setTeam(id int64, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.team == nil {
		s.team = map[int64]time.Time{}
	}
	s.team[id] = now.Add(tgTeamFor)
	delete(s.each, id)
}

// tgHears diz se o robô trata o que veio deste Telegram: quem tem vínculo, sempre; quem não tem, até o limite.
func (a *api) tgHears(ctx context.Context, id int64, linking bool) bool {
	s, now := &a.tgStateNow().strangers, a.now()
	if s.isTeam(id, now) {
		return true
	}
	switch _, linked, err := a.store.TelegramLinkByID(ctx, id); {
	case err != nil:
		return true // sem o banco, quem trata a mensagem responde que não deu para conferir
	case linked:
		s.setTeam(id, now)
		return true
	}
	ok, last := s.allow(id, linking, now)
	if last {
		a.logger.Warn("Telegram: alguém sem vínculo insiste; paro de responder por um tempo", "telegram_id", id, "minutos", int(tgStrangerFor/time.Minute))
	}
	return ok
}

// resume: de onde o robô deste cliente continua a ler (0: o que o Telegram tiver).
func (s *tgState) resume(c *telegram.Client) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reader != c {
		s.reader, s.offset = c, 0
	}
	return s.offset
}

func (s *tgState) read(c *telegram.Client, offset int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reader == c {
		s.offset = offset
	}
}

// tgStale: por que um comando que ficou parado na fila do Telegram (o servidor fora do ar, a rede caída) não roda
// mais ("" = roda).
func tgStale(m telegram.Message, now time.Time) string {
	if now.Sub(time.Unix(m.Date, 0)) <= tgStaleAfter {
		return ""
	}
	return fmt.Sprintf("Nada foi enviado: o comando ficou mais de %d minutos na fila, com o servidor fora do ar ou sem rede. Se ainda quiser, mande de novo.", int(tgStaleAfter/time.Minute))
}

// tgFirstTime guarda a mensagem e diz se é a primeira vez que ela chega. Guarda antes de agir: na dúvida, o comando
// não roda, e a pessoa manda de novo.
func (a *api) tgFirstTime(ctx context.Context, m telegram.Message, now time.Time) (bool, error) {
	key := fmt.Sprintf("telegram:comando:%d:%d:%d", m.Chat.ID, m.MessageID, m.Date)
	seen, err := a.store.NotificationsSent(ctx, []string{key})
	if err != nil || seen[key] {
		return false, err
	}
	return true, a.store.MarkNotificationsSent(ctx, []string{key}, now)
}

// tgChannelPublic confere se o canal dos avisos é público, e guarda para o painel avisar.
func (a *api) tgChannelPublic(ctx context.Context, c *telegram.Client, chat string) {
	if chat == "" {
		return
	}
	got, err := c.GetChat(ctx, chat)
	public := err == nil && got.Username != ""
	st := a.tgStateNow()
	st.mu.Lock()
	st.public = public
	st.mu.Unlock()
	if public {
		a.logger.Warn("Telegram: o canal dos avisos é público: qualquer pessoa lê os nomes dos computadores e o que falta corrigir neles", "canal", chat)
	}
}

func (a *api) tgIsPublic() bool {
	st := a.tgStateNow()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.public || strings.HasPrefix(a.tg.Chat(), "@")
}
