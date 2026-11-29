package applebusiness

import "errors"

// ValidationError only contains messages authored locally. Response bodies and
// database/transport diagnostics must never be converted to this type.
type ValidationError struct{ message string }

func (e *ValidationError) Error() string { return e.message }
func userError(message string) error     { return &ValidationError{message: message} }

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
