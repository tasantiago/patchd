package applebusiness

import "errors"

// ValidationError only contains messages authored locally. Response bodies and
// database/transport diagnostics must never be converted to this type.
type ValidationError struct{ message string }

func (e *ValidationError) Error() string { return e.message }
func userError(message string) error     { return &ValidationError{message: message} }

// UserError: uma recusa com o motivo que a pessoa precisa ler (o banco também recusa).
func UserError(message string) error { return userError(message) }

// Refused diz se err é uma recusa explicada (da validação ou da Apple). O resto é falha interna:
// vai para o log, e a tela só diz que não deu.
func Refused(err error) bool {
	var validation *ValidationError
	var remote *APIError
	return errors.As(err, &validation) || errors.As(err, &remote)
}

func PublicMessage(err error) string {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return validation.Error()
	}
	var remote *APIError
	if errors.As(err, &remote) {
		return remote.Error()
	}
	return "Não foi possível concluir. Confira os dados e o histórico de sincronização."
}
