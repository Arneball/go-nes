package nes

import (
	"bytes"
	"encoding/binary"
	"math"
)

// A sound set is a user-designed sound for the APU's channels: a waveform
// for the triangle and for each pulse duty, built from its harmonics, and
// tone controls for the noise. Games still choose the notes, their timing
// and their volume; the sound set chooses what each note sounds like. It
// is played when a channel's voice is Custom.

// Harmonics is how many harmonics a designed wave has.
const Harmonics = 16

// Wave is one cycle of a waveform, as the amplitude (0 to 1) and phase (in
// radians) of each harmonic: wave(x) = sum of Amp[k] sin(2 pi (k+1) x +
// Phase[k]), x in cycles.
type Wave struct {
	Amp   [Harmonics]float32 `json:"amp"`
	Phase [Harmonics]float32 `json:"phase"`
}

// SoundSet is a design for every channel.
type SoundSet struct {
	Triangle Wave `json:"triangle"`
	// Pulse is a wave per duty (12.5%, 25%, 50%, 75%): games switch duty
	// for expression, so each can sound different
	Pulse [4]Wave `json:"pulse"`
	// Smoothing rounds off the pulses' volume steps, in seconds: higher
	// gives softer attacks and fades
	Smoothing float32 `json:"smoothing"`
	// NoiseTone is the noise's brightness, 0 (dull) to 1 (as bright as
	// the console); NoiseLevel scales its volume, 1 as on the console
	NoiseTone  float32 `json:"noise_tone"`
	NoiseLevel float32 `json:"noise_level"`
}

// Custom voices play the sound set.
const (
	TriangleCustom TriangleVoice = 3
	PulseCustom    PulseVoice    = 3
	NoiseCustom    NoiseVoice    = 2
)

// NamedWave is a starting point for a design.
type NamedWave struct {
	Name string `json:"name"`
	Wave Wave   `json:"wave"`
}

// waveFrom builds a wave from harmonic amplitudes (scaled to a largest of
// 1) and a phase for every harmonic.
func waveFrom(amp []float64, phase func(k int) float64) Wave {
	var w Wave
	peak := 0.0
	for _, a := range amp {
		peak = math.Max(peak, math.Abs(a))
	}
	for k := range min(len(amp), Harmonics) {
		if peak > 0 {
			w.Amp[k] = float32(math.Abs(amp[k]) / peak)
		}
		p := phase(k + 1)
		if amp[k] < 0 {
			p += math.Pi
		}
		w.Phase[k] = float32(math.Remainder(p, 2*math.Pi))
	}
	return w
}

// series returns Harmonics amplitudes from f(k), k from 1.
func series(f func(k int) float64) []float64 {
	a := make([]float64, Harmonics)
	for k := range a {
		a[k] = f(k + 1)
	}
	return a
}

func odd(k int) bool { return k%2 == 1 }

// TriangleWave is the console's triangle, as smooth as 16 harmonics allow,
// in step with its sequencer (it peaks at the start of the cycle).
func TriangleWave() Wave {
	return waveFrom(series(func(k int) float64 {
		if !odd(k) {
			return 0
		}
		return 1 / float64(k*k)
	}), func(int) float64 { return math.Pi / 2 })
}

// PulseWave is the console's pulse at a duty (0-3), in step with its
// sequencer: high from step s for a fraction d of the cycle.
func PulseWave(duty int) Wave {
	s, d := 1.0/8, []float64{1.0 / 8, 2.0 / 8, 4.0 / 8, 6.0 / 8}[duty&3]
	if duty&3 == 3 {
		s = 3.0 / 8
	}
	return waveFrom(series(func(k int) float64 {
		return math.Sin(math.Pi*float64(k)*d) / float64(k)
	}), func(k int) float64 {
		return math.Pi/2 - 2*math.Pi*float64(k)*(s+d/2)
	})
}

// DefaultSoundSet sounds like the console, as smooth as 16 harmonics allow.
func DefaultSoundSet() SoundSet {
	s := SoundSet{Triangle: TriangleWave(), Smoothing: 0.002, NoiseTone: 0.7, NoiseLevel: 1}
	for d := range s.Pulse {
		s.Pulse[d] = PulseWave(d)
	}
	return s
}

// SoundPresets are starting points for a design.
func SoundPresets() []NamedWave {
	sinePhase := func(int) float64 { return 0 }
	list := func(a ...float64) []float64 { return a }
	return []NamedWave{
		{"Sine", waveFrom(list(1), sinePhase)},
		{"NES triangle", TriangleWave()},
		{"NES pulse 12.5%", PulseWave(0)},
		{"NES pulse 25%", PulseWave(1)},
		{"NES pulse 50%", PulseWave(2)},
		{"Sawtooth", waveFrom(series(func(k int) float64 { return 1 / float64(k) }), sinePhase)},
		{"Square", waveFrom(series(func(k int) float64 {
			if odd(k) {
				return 1 / float64(k)
			}
			return 0
		}), sinePhase)},
		{"Hollow", waveFrom(list(1, 0, 0.33, 0, 0.2), sinePhase)},
		{"Flute", waveFrom(list(1, 0.3, 0.12, 0.05), sinePhase)},
		{"Clarinet", waveFrom(list(1, 0, 0.75, 0, 0.5, 0, 0.14, 0, 0.5, 0, 0.12, 0, 0.17), sinePhase)},
		{"Organ", waveFrom(list(1, 0.8, 0.6, 0.5, 0, 0.4, 0, 0.3), sinePhase)},
		{"Brass", waveFrom(list(1, 0.9, 0.8, 0.7, 0.55, 0.45, 0.35, 0.25, 0.18, 0.12, 0.08, 0.05), sinePhase)},
		{"Bell", waveFrom(list(1, 0, 0.5, 0, 0.35, 0, 0, 0, 0.25, 0, 0, 0, 0.15), sinePhase)},
	}
}

// waveTables holds a wave sampled with its first n harmonics, for each n:
// a note is played with as many harmonics as stay below the output's
// Nyquist frequency, so high notes don't alias.
type waveTables struct {
	wave   Wave
	tables [Harmonics][waveTableSize]float32
}

const waveTableSize = 1024

func newWaveTables(w Wave) *waveTables {
	t := &waveTables{wave: w}
	var sum [waveTableSize]float64
	for k := range Harmonics {
		if a := float64(w.Amp[k]); a != 0 {
			for i := range sum {
				x := 2*math.Pi*float64((k+1)*i)/waveTableSize + float64(w.Phase[k])
				sum[i] += a * math.Sin(x)
			}
		}
		for i, v := range sum {
			t.tables[k][i] = float32(v)
		}
	}
	// scale every table to the full wave's range, 0 to 1, as the
	// channel's level spans 0 to its volume (the same for every table, so
	// a note's level doesn't change with how many harmonics it gets)
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, v := range t.tables[Harmonics-1] {
		lo, hi = min(lo, v), max(hi, v)
	}
	if hi > lo {
		for k := range t.tables {
			for i := range t.tables[k] {
				t.tables[k][i] = (t.tables[k][i] - lo) / (hi - lo)
			}
		}
	}
	return t
}

// at returns the wave at x (cycles) for a note of frequency f, from 0 to
// about 1.
func (t *waveTables) at(x, f, rate float64) float32 {
	n := min(max(int(0.45*rate/f), 1), Harmonics)
	table := &t.tables[n-1]
	x = (x - math.Floor(x)) * waveTableSize
	i := int(x)
	a := float32(x - float64(i))
	return table[i%waveTableSize]*(1-a) + table[(i+1)%waveTableSize]*a
}

// setSoundSet changes the design, rebuilding only the waves that changed.
func (apu *APU) setSoundSet(s SoundSet) {
	p := &apu.voice
	p.sound = s
	if p.triangleWave == nil || p.triangleWave.wave != s.Triangle {
		p.triangleWave = newWaveTables(s.Triangle)
	}
	for d, w := range s.Pulse {
		if p.pulseWaves[d] == nil || p.pulseWaves[d].wave != w {
			p.pulseWaves[d] = newWaveTables(w)
		}
	}
}

// oscillator follows a channel's sequencer smoothly. The sequencer only
// moves when its timer ticks, so reading it at sample times jitters by up
// to a tick, which high notes hear as noise; the oscillator runs at the
// note's frequency and is pulled gently toward the sequencer, and jumps
// to it when the game restarts the note.
func oscillator(phase *float64, sequencer, f, rate float64) float64 {
	*phase += f / rate
	e := math.Remainder(sequencer-*phase, 1)
	if math.Abs(e) > 0.1 {
		*phase = sequencer
	} else {
		*phase += 0.02 * e
	}
	*phase -= math.Floor(*phase)
	return *phase
}

// customTriangle is the triangle's level (0 to 15) played with the
// designed wave, following the sequencer.
func (apu *APU) customTriangle(rate float64) float32 {
	t := &apu.triangle
	f := 0.0
	if t.lengthValue > 0 && t.counterValue > 0 {
		f = apu.timing.cpuFrequency / (32 * float64(t.timerPeriod+1))
	}
	x := oscillator(&apu.voice.phase[2], apu.trianglePosition()/32, f, rate)
	return 15 * apu.voice.triangleWave.at(x, max(f, 1), rate)
}

// customPulse is a pulse's level (0 to its volume) played with the wave
// for its duty, following its sequencer, with its volume steps smoothed.
func (apu *APU) customPulse(k int, rate float64) float32 {
	p := &apu.voice
	pulse := [2]*Pulse{&apu.pulse1, &apu.pulse2}[k]
	volume := float32(0)
	if pulse.enabled && pulse.lengthValue > 0 && pulse.timerPeriod >= 8 && pulse.timerPeriod <= 0x7FF {
		volume = float32(pulse.constantVolume)
		if pulse.envelopeEnabled {
			volume = float32(pulse.envelopeVolume)
		}
	}
	smoothing := math.Max(float64(p.sound.Smoothing), 0.0003)
	p.pulseVolume[k] += (volume - p.pulseVolume[k]) * float32(1-math.Exp(-1/(smoothing*rate)))
	period := float64(pulse.timerPeriod) + 1
	sequencer := (float64(pulse.dutyValue) + (period-1-float64(pulse.timerValue))/period) / 8
	f := apu.timing.cpuFrequency / (16 * period)
	x := oscillator(&p.phase[k], sequencer, f, rate)
	return p.pulseVolume[k] * p.pulseWaves[pulse.dutyMode&3].at(x, f, rate)
}

// customNoise is the noise's level through the designed tone and level.
func (apu *APU) customNoise(level float32, rate float64) float32 {
	s := &apu.voice.sound
	cutoff := 300 * math.Pow(20000.0/300, float64(min(max(s.NoiseTone, 0), 1)))
	return lowpass(&apu.voice.lowpass[2], level, cutoff, rate) * s.NoiseLevel
}

// Test notes: a short phrase on one channel, to hear a design.
const (
	TestTriangle = iota
	TestPulse
	TestNoise
)

// RenderTestNote plays a short phrase on a channel (TestTriangle,
// TestPulse at a duty, TestNoise) with the given voices and design, and
// returns it as a 16-bit mono WAV file.
func RenderTestNote(set SoundSet, voices Voices, channel, duty int, sampleRate float64) []byte {
	apu := NewAPU(&Console{})
	apu.channel = make(chan [2]float32, int(sampleRate*3))
	apu.startSamples(CPUFrequency/sampleRate, sampleRate)
	apu.setSoundSet(set)
	apu.setVoices(voices)
	var samples []float32
	run := func(seconds float64) {
		for range int(seconds * CPUFrequency) {
			apu.Step()
		}
		for len(apu.channel) > 0 {
			samples = append(samples, (<-apu.channel)[0])
		}
	}
	notes := []float64{0, 4, 7, 12} // a major arpeggio, in semitones
	switch channel {
	case TestTriangle:
		apu.writeRegister(0x4015, 0x04)
		apu.writeRegister(0x4008, 0xFF) // held on
		for _, n := range notes {
			period := uint16(CPUFrequency/(32*65.41*math.Exp2(n/12)) - 1) // from C2
			apu.writeRegister(0x400A, byte(period))
			apu.writeRegister(0x400B, byte(period>>8)|0xF8)
			run(0.35)
		}
		apu.writeRegister(0x4008, 0x00) // stop
	case TestPulse:
		apu.writeRegister(0x4015, 0x01)
		for i, n := range notes {
			// steady notes, then the last one fading out
			control := byte(duty&3)<<6 | 0x30 | 10
			if i == len(notes)-1 {
				control = byte(duty&3)<<6 | 0x20 | 4 // envelope decay
			}
			apu.writeRegister(0x4000, control)
			period := uint16(CPUFrequency/(16*261.63*math.Exp2(n/12)) - 1) // from C4
			apu.writeRegister(0x4002, byte(period))
			apu.writeRegister(0x4003, byte(period>>8)|0xF8)
			run(0.3)
		}
		run(0.3)
	case TestNoise:
		apu.writeRegister(0x4015, 0x08)
		for _, rate := range []byte{0x03, 0x06, 0x0A, 0x83} { // hi-hat, snare, rumble, metallic
			apu.writeRegister(0x400C, 0x02) // decaying envelope
			apu.writeRegister(0x400E, rate)
			apu.writeRegister(0x400F, 0x08)
			run(0.25)
		}
	}
	run(0.3)
	return encodeWAV(samples, sampleRate)
}

// encodeWAV makes a 16-bit mono WAV file of samples (about -1 to 1).
func encodeWAV(samples []float32, rate float64) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	n := uint32(len(samples) * 2)
	b.WriteString("RIFF")
	w(36 + n)
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(1)) // mono
	w(uint32(rate))
	w(uint32(rate) * 2)
	w(uint16(2))
	w(uint16(16))
	b.WriteString("data")
	w(n)
	for _, s := range samples {
		// the APU's output peaks below 1: make the phrase loud enough
		w(int16(min(max(s*2.5, -1), 1) * 32767))
	}
	return b.Bytes()
}
