package nes

import (
	"encoding/binary"
	"math"
	"testing"
)

// TestDefaultSoundSet checks that the default design sounds like the
// console: its pulses at every duty and its triangle have the console's
// harmonics, up to the 16 it keeps.
func TestDefaultSoundSet(t *testing.T) {
	for duty := range 4 {
		setup := func(c *Console) {
			cpuWrite(c, 0x4015, 0x01)
			cpuWrite(c, 0x4000, byte(duty)<<6|0x3F)
			cpuWrite(c, 0x4002, 0xFB) // period 251: 445 Hz
			cpuWrite(c, 0x4003, 0xF8)
		}
		f := CPUFrequency / (16 * 252.0)
		orig := playVoices(t, Voices{}, 1<<14, setup)
		custom := playVoices(t, Voices{Pulse: PulseCustom}, 1<<14, setup)
		for _, h := range []float64{1, 2, 3, 5} {
			a, b := amplitude(orig, h*f), amplitude(custom, h*f)
			if a < 1e-3 { // a harmonic this duty doesn't have
				continue
			}
			// 16 harmonics overshoot the pulse's edges a little, and the
			// wave is scaled to fit its overshoot: about 1.5 dB quieter
			if d := dB(b / a); math.Abs(d) > 2 {
				t.Errorf("duty %d, harmonic %.0f: %+.1f dB against the console", duty, h, d)
			}
		}
	}
	orig := playVoices(t, Voices{Triangle: TriangleSmooth}, 1<<14, playTriangle(200))
	custom := playVoices(t, Voices{Triangle: TriangleCustom}, 1<<14, playTriangle(200))
	f := CPUFrequency / (32 * 201.0)
	for _, h := range []float64{1, 3, 5} {
		if d := dB(amplitude(custom, h*f) / amplitude(orig, h*f)); math.Abs(d) > 1 {
			t.Errorf("triangle harmonic %.0f: %+.1f dB against the smooth triangle", h, d)
		}
	}
}

// TestSoundSetBandLimited checks that a bright design on a high note
// keeps its harmonics below the Nyquist frequency.
func TestSoundSetBandLimited(t *testing.T) {
	set := DefaultSoundSet()
	for _, p := range SoundPresets() {
		if p.Name == "Sawtooth" {
			set.Pulse[2] = p.Wave
		}
	}
	setup := func(c *Console) {
		c.SetSoundSet(set)
		cpuWrite(c, 0x4015, 0x01)
		cpuWrite(c, 0x4000, 0xBF) // 50% duty: the sawtooth
		cpuWrite(c, 0x4002, 50)   // 2193 Hz: harmonics 11-16 are above 24 kHz
		cpuWrite(c, 0x4003, 0xF8)
	}
	w := playVoices(t, Voices{Pulse: PulseCustom}, 1<<15, setup)
	f := CPUFrequency / (16 * 51.0)
	// the waves are band-limited; what remains is the console's
	// non-linear mixer, which here runs after band-limiting (about -55 dB;
	// below -60 with the mixer's compression held constant)
	if a := aliasing(w, voiceRate, f); a > -50 {
		t.Errorf("aliasing %.1f dB, want below -50", a)
	}
}

// TestSoundSmoothing checks that a pulse's volume steps are rounded off
// over about the smoothing time.
func TestSoundSmoothing(t *testing.T) {
	set := DefaultSoundSet()
	set.Pulse[2] = SoundPresets()[0].Wave // a sine, to read the level easily
	set.Smoothing = 0.02
	c := loadROM(t, cartImage(0))
	ch := make(chan [2]float32, 1<<17)
	c.SetAudioChannel(ch)
	c.SetAudioSampleRate(voiceRate)
	c.SetSoundSet(set)
	c.SetVoices(Voices{Pulse: PulseCustom})
	cpuWrite(c, 0x4015, 0x01)
	cpuWrite(c, 0x4000, 0xBF)
	cpuWrite(c, 0x4002, 0xFB)
	cpuWrite(c, 0x4003, 0xF8)
	for range 35795 { // 20 ms: one time constant
		c.APU.Step()
	}
	if v := c.APU.voice.pulseVolume[0]; math.Abs(float64(v)-15*(1-1/math.E)) > 0.5 {
		t.Errorf("after one smoothing time the volume is %.2f, want %.2f", v, 15*(1-1/math.E))
	}
}

func TestSoundPresets(t *testing.T) {
	for _, p := range SoundPresets() {
		peak := float32(0)
		for _, a := range p.Wave.Amp {
			peak = max(peak, a)
		}
		if p.Name == "" || peak != 1 {
			t.Errorf("preset %q: largest harmonic %v, want 1", p.Name, peak)
		}
	}
}

func TestRenderTestNote(t *testing.T) {
	set := DefaultSoundSet()
	for channel, v := range []Voices{{Triangle: TriangleCustom}, {Pulse: PulseCustom}, {Noise: NoiseCustom}} {
		wav := RenderTestNote(set, v, channel, 2, 48000)
		if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			t.Fatalf("channel %d: not a WAV file", channel)
		}
		n := binary.LittleEndian.Uint32(wav[40:44]) / 2
		loud := 0
		for i := range int(n) {
			if s := int16(binary.LittleEndian.Uint16(wav[44+2*i:])); s > 1000 || s < -1000 {
				loud++
			}
		}
		if seconds := float64(n) / 48000; seconds < 1 || loud < int(n)/10 {
			t.Errorf("channel %d: %.1f s, %d of %d samples audible", channel, seconds, loud, n)
		}
	}
}
