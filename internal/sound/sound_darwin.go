package sound

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

const (
	osascript = "/usr/bin/osascript"
	profiler  = "/usr/sbin/system_profiler"
	opener    = "/usr/bin/open"
)

var settings = map[string]string{Out: "x-apple.systempreferences:com.apple.Sound-Settings.extension", Mic: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone",
	Cam: "x-apple.systempreferences:com.apple.preference.security?Privacy_Camera"}

var run platform.Runner = platform.ExecRunner{Timeout: 12 * time.Second}

type spAudio struct {
	Audio []struct {
		Items []struct {
			Name string `json:"_name"`
			Out  string `json:"coreaudio_default_audio_output_device"`
			In   string `json:"coreaudio_default_audio_input_device"`
			Outs int    `json:"coreaudio_device_output"`
		} `json:"_items"`
	} `json:"SPAudioDataType"`
	Camera []struct {
		Name string `json:"_name"`
	} `json:"SPCameraDataType"`
}

func read(ctx context.Context) State {
	s := State{Settings: true}
	var names spAudio
	out, err := run.Run(ctx, profiler, "-json", "SPAudioDataType", "SPCameraDataType")
	if err != nil || json.Unmarshal(out, &names) != nil {
		return s
	}
	s.CamRead = true
	for _, c := range names.Camera {
		if len(s.Cameras) < maxListed {
			s.Cameras = append(s.Cameras, Camera{Name: c.Name})
		}
	}
	vol, err := run.Run(ctx, osascript, "-e", "get volume settings")
	o, i, muted, ok := parseVolumeSettings(string(vol))
	if err != nil || !ok {
		return s
	}
	s.OutRead, s.MicRead = true, true
	for _, g := range names.Audio {
		for _, d := range g.Items {
			if d.Out == "spaudio_yes" {
				s.Out = &Device{Name: d.Name, Volume: o, Muted: muted}
			} else if d.Outs > 0 && len(s.Others) < maxListed {
				s.Others = append(s.Others, d.Name)
			}
			if d.In == "spaudio_yes" {
				s.Mic = &Device{Name: d.Name, Volume: i, Muted: i == 0}
			}
		}
	}
	return s
}

func unmute(ctx context.Context, side string) error {
	script := "set volume output muted false\nif output volume of (get volume settings) < %d then set volume output volume 50"
	if side == Mic {
		script = "if input volume of (get volume settings) < %d then set volume input volume 70"
	}
	_, err := run.Run(ctx, osascript, "-e", fmt.Sprintf(script, Audible))
	return err
}

func open(ctx context.Context, page string) error {
	_, err := run.Run(ctx, opener, page)
	return err
}
