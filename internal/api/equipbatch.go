package api

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// O filtro do Inventário em palavras (auditoria dos lotes) e os avisos dos lotes.

// describeEquipFilter: o filtro em palavras, para a auditoria e o log.
func describeEquipFilter(q equipQuery) string {
	var parts []string
	if q.OS != "" {
		parts = append(parts, "sistema "+q.OS)
	}
	if r, ok := q.ipRange(); ok {
		parts = append(parts, fmt.Sprintf("IP de %s a %s", r.lo, r.hi))
	} else if q.Q != "" {
		field := q.Field
		for _, f := range searchFields {
			if f.Key == q.Field {
				field = strings.ToLower(f.Label)
			}
		}
		parts = append(parts, fmt.Sprintf("%s contém %q", field, q.Q))
	}
	if q.Building != "" {
		parts = append(parts, "prédio "+q.Building)
	}
	if q.Status != "" {
		parts = append(parts, "status "+q.Status)
	}
	if q.Firmware != "" {
		parts = append(parts, "firmware "+q.Firmware)
	}
	return strings.Join(parts, "; ")
}

// equipBatchFlash: os avisos dos lotes do Inventário.
func equipBatchFlash(q url.Values, b *pageBase) {
	switch q.Get("erro") {
	case "lote-filtro":
		b.Error = "Filtre a lista antes (faixa de IP, prédio, sistema...): o lote não move o parque inteiro."
	case "motivo-lote":
		b.Error = fmt.Sprintf("Diga o motivo de aposentar (de %d a %d caracteres): ele fica na auditoria e na lista das aposentadas.", minReasonLength, maxReasonLength)
	case "lote-mudou":
		antes, _ := strconv.Atoi(q.Get("antes"))
		agora, _ := strconv.Atoi(q.Get("agora"))
		b.Error = fmt.Sprintf("A lista mudou entre a página e o pedido (eram %d, agora são %d): nada mudou. Confira a lista e peça de novo.", antes, agora)
	}
	if q.Has("aposentadas") {
		b.Flash = fmt.Sprintf("%s máquina(s) aposentada(s): saíram do parque, e a credencial delas deixou de valer. Para excluir de vez, vá em Aposentadas.", q.Get("aposentadas"))
		if n := q.Get("online"); n != "" && n != "0" {
			b.Flash += fmt.Sprintf(" %s estava(m) online e ficou(aram).", n)
		}
		if n := q.Get("desaparecidas"); n != "" && n != "0" {
			b.Flash += fmt.Sprintf(" %s marcada(s) como desaparecida(s) ficou(aram): aposentada, ela não daria mais sinal.", n)
		}
	}
}
