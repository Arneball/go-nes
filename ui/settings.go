package ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/fogleman/nes/nes"
)

// Upscalers
const (
	UpscalerSharp = iota
	UpscalerSmooth
	numUpscalers
)

// Effects
const (
	EffectNone = iota
	EffectScanlines
	EffectCRT
	EffectLCD
	numEffects
)

var upscalerNames = [numUpscalers]string{"Sharp", "Smooth"}
var effectNames = [numEffects]string{"None", "Scanlines", "CRT", "LCD"}

// Settings are the user's display and sound preferences, kept between
// launches in ~/.nes/settings.json.
type Settings struct {
	Upscaler int     `json:"upscaler"`
	Effect   int     `json:"effect"`
	Colorize bool    `json:"colorize"`
	Volume   float64 `json:"volume"`
	// how far apart the sound channels are placed: 0 mono, 1 widest
	Stereo float64 `json:"stereo"`
	// smooth bass, soft melody and drums (nes.Voices), instead of the
	// console's own sound
	EnhancedVoices bool `json:"enhanced_voices"`
	// CropOverscan hides the top and bottom 8 rows, which a TV cut off.
	CropOverscan bool `json:"crop_overscan"`
	// Keys are the keyboard bindings of players 1 and 2.
	Keys [2]KeyBindings `json:"keys"`
}

func settingsPath() string {
	return filepath.Join(homeDir, ".nes", "settings.json")
}

func defaultSettings() *Settings {
	return &Settings{Upscaler: UpscalerSharp, Effect: EffectNone, Volume: 1, Stereo: 0.5, CropOverscan: true,
		Keys: defaultKeys}
}

// LoadSettings reads saved settings, falling back to defaults for a
// missing or unreadable file and for out-of-range values.
func LoadSettings() *Settings {
	s := defaultSettings()
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		return s
	}
	if err := json.Unmarshal(data, s); err != nil {
		return defaultSettings()
	}
	if s.Upscaler < 0 || s.Upscaler >= numUpscalers {
		s.Upscaler = UpscalerSharp
	}
	if s.Effect < 0 || s.Effect >= numEffects {
		s.Effect = EffectNone
	}
	s.Volume = min(max(s.Volume, 0), 1)
	s.Stereo = min(max(s.Stereo, 0), 1)
	return s
}

func (s *Settings) Save() error {
	path := settingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// voices returns the sound voices the settings choose.
func (s *Settings) voices() nes.Voices {
	if s.EnhancedVoices {
		return nes.Voices{Triangle: nes.TriangleSmooth, Pulse: nes.PulseSoft, Noise: nes.NoiseSoft}
	}
	return nes.Voices{}
}
