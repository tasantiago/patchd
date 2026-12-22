//go:build !windows

package telaremota

import "image"

// CaptureMonitor: nil fora do Windows (a pessoa escolhe um arquivo de imagem).
var CaptureMonitor func() (image.Image, error)
