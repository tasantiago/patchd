package main

import "github.com/tasantiago/patchd/internal/jobs"

// messageTitle: o título da janela do recado, igual nos três sistemas. Fixo: quem manda não o escolhe.
const messageTitle = "Recado da equipe de TI"

// messageText: o recado com quem mandou, e o lembrete que protege do golpe.
func messageText(p jobs.MessageParams) string {
	return p.Text + "\n\n— " + p.By + ", equipe de TI\n(a TI nunca pede sua senha por aqui)"
}
