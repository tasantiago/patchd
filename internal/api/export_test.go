package api

// TelegramCodeHash: o hash do código de vínculo, para os testes de fora do pacote.
var TelegramCodeHash = telegramCodeHash

// SealTOTP sela o segredo do autenticador como o painel grava (para os testes do robô).
func SealTOTP(key []byte, source, username string, secret []byte) ([]byte, error) {
	return (&api{tgKey: key}).sealTOTP(source, username, secret)
}
