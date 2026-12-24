package selfservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// As atualizações do sistema no Linux, pela Central: os pacotes que a TI já aprovou em Patch e que a busca do computador mostra pendentes, no
// mesmo job do botão da aba Pendências da máquina. A pessoa escolhe quando; o que instalar, o servidor decide na hora.

// LinuxDesktop: o computador é um Linux com área de trabalho. Sem ela é um servidor, e quem atualiza e reinicia é a TI.
func LinuxDesktop(h store.HostState) bool {
	return h.State != nil && h.State.Linux != nil && h.State.Linux.Desktop != ""
}

func packageCount(n int) string {
	if n == 1 {
		return "1 pacote"
	}
	return fmt.Sprintf("%d pacotes", n)
}

// osState: a seção do sistema na Central (nil: desligado, outro sistema, servidor ou sem busca).
func (s *Service) osState(ctx context.Context, machineID string) (*protocol.SelfServiceOSState, error) {
	if s.OS == nil {
		return nil, nil
	}
	plan, err := s.OS(ctx, machineID)
	if err != nil || plan == nil {
		return nil, err
	}
	st := plan.State
	if st.JobID, err = s.openOfType(ctx, machineID, jobs.TypeUpdate); err != nil {
		return nil, err
	}
	st.Total = len(st.Updates)
	st.Updates = st.Updates[:min(len(st.Updates), protocol.MaxSelfServiceOSUpdates)]
	return &st, nil
}

// updateOS atende o "instalar as atualizações do sistema". Sem reinício: ele continua sendo o da aba Reinício.
func (s *Service) updateOS(ctx context.Context, machineID string, req protocol.SelfServiceRequest, o Outcome) (Outcome, error) {
	refuse := func(why, msg string) (Outcome, error) {
		o.Why = why
		o.Response = protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: msg}
		return o, nil
	}
	if req.App != "" || req.RebootAt != nil || req.Close {
		return refuse("sistema com programa, hora ou fechar", "Pedido inválido.")
	}
	var plan *OSPlan
	var err error
	if s.OS != nil {
		plan, err = s.OS(ctx, machineID)
	}
	if err != nil {
		return o, err
	}
	if plan == nil {
		return refuse("sistema desligado ou sem busca", "As atualizações do sistema não estão disponíveis por aqui.")
	}
	open, err := s.openOfType(ctx, machineID, jobs.TypeUpdate)
	if err != nil {
		return o, err
	}
	switch {
	case open > 0:
		o.Why = fmt.Sprintf("update %d em aberto", open)
		o.Response = protocol.SelfServiceResponse{Status: protocol.SelfServiceWait, JobID: open,
			Message: "Já há uma instalação de atualizações em andamento neste computador."}
		return o, nil
	case plan.State.Problem != "":
		return refuse("gerenciador de pacotes quebrado", "O instalador de programas deste computador precisa de conserto. A equipe de TI vê isso no painel.")
	case len(plan.Params.Packages) == 0:
		return refuse("nada aprovado e pendente", "Não há atualização do sistema liberada pela TI para instalar agora.")
	}
	if err := plan.Params.Validate(); err != nil {
		return refuse("sistema: "+err.Error(), "Pedido inválido.")
	}
	raw, err := json.Marshal(plan.Params)
	if err != nil {
		return o, err
	}
	rec, err := jobs.Issue(ctx, s.Store, s.Key, jobs.Request{MachineID: machineID, Type: jobs.TypeUpdate, TTL: JobTTL, By: Author(req.Account), Params: raw}, s.Now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return refuse("máquina aposentada", "Esta máquina não está mais no parque.")
	}
	if err != nil {
		return o, err
	}
	o.Job, o.Version = &rec, packageCount(len(plan.Params.Packages))
	o.Response = protocol.SelfServiceResponse{Status: protocol.SelfServiceCreated, JobID: rec.ID,
		Message: "Pedido aceito: " + o.Version + " do sistema. A instalação roda em segundo plano; você pode continuar trabalhando. O computador não reinicia sozinho: se precisar, a Central avisa."}
	return o, nil
}
