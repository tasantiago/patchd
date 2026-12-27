package provision

import (
	"errors"
	"fmt"
	"slices"

	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/patrimonio"
)

// MaxBatch: quantos computadores se preparam de uma vez.
const MaxBatch = 200

// BatchRow é um computador da planilha. O que ficar vazio, o patchd completa com o que sabe.
type BatchRow struct {
	Line                                                                 int
	Any                                                                  string // sem cabeçalho: o tombo, a série ou o nome
	Tombo, Serial, Hostname, Building, Room, Unit, Person, Ticket, Image string
	Replaces                                                             string // o computador antigo, na troca
}

var batchColumns = []struct {
	names []string
	field func(*BatchRow) *string
}{
	{[]string{"tombo", "patrimonio", "numerodepatrimonio", "npatrimonio", "ndepatrimonio", "numerodotombo", "tombamento", "assettag"}, func(r *BatchRow) *string { return &r.Tombo }},
	{[]string{"serie", "serial", "serialnumber", "numerodeserie", "nserie", "ndeserie", "numeroserie", "sn", "servicetag"}, func(r *BatchRow) *string { return &r.Serial }},
	{[]string{"nome", "computador", "nomedocomputador", "nomenarede", "hostname", "nomenovo", "maquina"}, func(r *BatchRow) *string { return &r.Hostname }},
	{[]string{"predio", "edificio", "local", "unidade"}, func(r *BatchRow) *string { return &r.Building }},
	{[]string{"sala", "ambiente"}, func(r *BatchRow) *string { return &r.Room }},
	{[]string{"setor", "departamento", "lotacao", "destino"}, func(r *BatchRow) *string { return &r.Unit }},
	{[]string{"pessoa", "usuario", "quemvaiusar", "responsavel", "servidor"}, func(r *BatchRow) *string { return &r.Person }},
	{[]string{"chamado", "ticket", "protocolo"}, func(r *BatchRow) *string { return &r.Ticket }},
	{[]string{"antigo", "computadorantigo", "nolugarde", "nolugardo", "substitui", "troca", "tomboantigo"}, func(r *BatchRow) *string { return &r.Replaces }},
	{[]string{"imagem", "sistema"}, func(r *BatchRow) *string { return &r.Image }},
}

// ParseBatch lê a planilha colada: com cabeçalho, as colunas que ele diz; sem, um computador por linha, pelo tombo, pela série ou pelo nome.
func ParseBatch(text string) ([]BatchRow, error) {
	rows, err := coverage.Rows(text)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("a lista está vazia")
	}
	at := make([]int, len(batchColumns))
	found := false
	for i, c := range batchColumns {
		at[i] = slices.IndexFunc(rows[0], func(h string) bool { return slices.Contains(c.names, coverage.Fold(h)) })
		found = found || at[i] >= 0
	}
	first := 1
	if found {
		if at[0] < 0 && at[1] < 0 && at[2] < 0 {
			return nil, errors.New("falta dizer qual é o computador: a primeira linha precisa ter a coluna Tombo, Série ou Nome")
		}
		rows, first = rows[1:], 2
	} else if len(rows[0]) > 1 {
		return nil, errors.New("com mais de uma coluna, a primeira linha precisa dizer o que é cada uma: Tombo, Série, Nome, Setor, Sala, Prédio, Pessoa, Chamado, Imagem")
	}
	var out []BatchRow
	for n, rec := range rows {
		r := BatchRow{Line: first + n}
		if !found {
			r.Any = Line(rec[0])
		}
		for i, c := range batchColumns {
			if at[i] >= 0 && at[i] < len(rec) {
				*c.field(&r) = Line(rec[at[i]])
			}
		}
		if r.Any == "" && r.Tombo == "" && r.Serial == "" && r.Hostname == "" {
			continue
		}
		if r.Tombo != "" && patrimonio.Normalize(r.Tombo) != "" {
			r.Tombo = patrimonio.Normalize(r.Tombo)
		}
		if len(out) == MaxBatch {
			return nil, fmt.Errorf("a lista passa de %d computadores: divida em partes", MaxBatch)
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, errors.New("nenhuma linha diz o tombo, a série ou o nome de um computador")
	}
	return out, nil
}
