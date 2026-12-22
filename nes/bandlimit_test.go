package nes

import (
	"math"
	"math/cmplx"
	"testing"
)

// fft returns the discrete Fourier transform of x (its length a power of 2).
func fft(x []complex128) []complex128 {
	n := len(x)
	if n == 1 {
		return []complex128{x[0]}
	}
	even, odd := make([]complex128, n/2), make([]complex128, n/2)
	for i := range n / 2 {
		even[i], odd[i] = x[2*i], x[2*i+1]
	}
	e, o := fft(even), fft(odd)
	out := make([]complex128, n)
	for k := range n / 2 {
		t := cmplx.Rect(1, -2*math.Pi*float64(k)/float64(n)) * o[k]
		out[k], out[k+n/2] = e[k]+t, e[k]-t
	}
	return out
}

// aliasing returns how much of a signal's power, in dB, lies away from
// the harmonics of freq (Hz) at rate samples per second.
func aliasing(samples []float32, rate, freq float64) float64 {
	n := 1 << 15
	x := make([]complex128, n)
	for i := range n {
		// Blackman-Harris window: its leakage is below -92 dB
		a := 2 * math.Pi * float64(i) / float64(n)
		w := 0.35875 - 0.48829*math.Cos(a) + 0.14128*math.Cos(2*a) - 0.01168*math.Cos(3*a)
		x[i] = complex(float64(samples[len(samples)-n+i])*w, 0)
	}
	spectrum := fft(x)
	var harmonic, other float64
	for k := 4; k < n/2; k++ { // skip DC
		p := real(spectrum[k] * cmplx.Conj(spectrum[k]))
		f := float64(k) * rate / float64(n)
		h := f / freq
		if math.Abs(h-math.Round(h))*freq < 6*rate/float64(n) {
			harmonic += p
		} else {
			other += p
		}
	}
	return 10 * math.Log10(other/harmonic)
}

// TestBandLimitedAliasing plays a high pulse note (3608 Hz, 12.5% duty,
// rich in harmonics above the Nyquist frequency) and checks that the
// sound between its harmonics, where aliasing falls, is far below the
// note itself, and far below what taking every 37th value gives.
func TestBandLimitedAliasing(t *testing.T) {
	const rate = 48000.0
	c := loadROM(t, cartImage(0))
	ch := make(chan [2]float32, 1<<16)
	c.SetAudioChannel(ch)
	c.SetAudioSampleRate(rate)
	cpuWrite(c, 0x4015, 0x01)
	cpuWrite(c, 0x4000, 0x3F) // 12.5% duty, constant volume 15
	cpuWrite(c, 0x4002, 30)   // period 30: 1789773 / (16 * 31) Hz
	cpuWrite(c, 0x4003, 0x08)
	freq := c.CPUFrequency() / (16 * 31)
	var limited, pointSampled []float32
	clock := 0.0
	for len(ch) < 40000 {
		c.APU.Step()
		// the old way: every 37.29th value
		if clock++; clock >= c.APU.sampleRate {
			clock -= c.APU.sampleRate
			pointSampled = append(pointSampled, c.APU.output())
		}
	}
	for len(ch) > 0 {
		s := <-ch
		limited = append(limited, s[0])
	}
	got, old := aliasing(limited, rate, freq), aliasing(pointSampled, rate, freq)
	t.Logf("aliasing: %.1f dB band-limited, %.1f dB point sampled", got, old)
	if got > -60 || got > old-30 {
		t.Errorf("aliasing %.1f dB, want below -60 dB and 30 dB below point sampling (%.1f dB)", got, old)
	}
}

// TestStereoMix checks that the stereo mix is the console's mono mix
// when nothing is panned, and that panning moves the pulses apart while
// keeping the centre channels centred.
func TestStereoMix(t *testing.T) {
	var m mixer
	m.setWidth(0)
	for _, levels := range [][5]byte{{15, 0, 0, 0, 0}, {8, 15, 7, 3, 64}, {0, 0, 15, 15, 127}} {
		l, r := m.mix(levels, 0.1)
		mono := pulseTable[levels[0]+levels[1]] + tndTable[3*int(levels[2])+2*int(levels[3])+int(levels[4])] + 0.1
		if l != mono || r != mono {
			t.Errorf("mono %v: %v %v, want %v", levels, l, r, mono)
		}
	}
	m.setWidth(1)
	l, r := m.mix([5]byte{15, 0, 0, 0, 0}, 0) // pulse 1 alone
	if want := pulseTable[15]; l != want || math.Abs(float64(r-0.4*want)) > 1e-6 {
		t.Errorf("pulse 1: %v %v, want %v left and %v right", l, r, want, 0.4*want)
	}
	l, r = m.mix([5]byte{0, 15, 0, 0, 0}, 0) // pulse 2 alone
	if want := pulseTable[15]; r != want || math.Abs(float64(l-0.4*want)) > 1e-6 {
		t.Errorf("pulse 2: %v %v, want %v right and %v left", l, r, want, 0.4*want)
	}
	l, r = m.mix([5]byte{0, 0, 15, 0, 0}, 0.2) // triangle and expansion
	if want := tndTable[45] + 0.2; l != want || r != want {
		t.Errorf("triangle: %v %v, want %v on both sides", l, r, want)
	}
	// both pulses together keep the non-linear total between the sides
	l, r = m.mix([5]byte{15, 15, 0, 0, 0}, 0)
	if total := pulseTable[30]; math.Abs(float64(l+r)-2*0.7*float64(total)) > 1e-6 || l != r {
		t.Errorf("both pulses: %v %v, want %v each", l, r, 0.7*total)
	}
}

// TestBandLimiterStep checks that a step settles at its new level and
// that a constant signal stays constant.
func TestBandLimiterStep(t *testing.T) {
	var b bandLimiter
	b.set(10.3, 1)
	for i := range int64(40) {
		v := b.take(i)
		if i < 10 && v != 0 {
			t.Fatalf("sample %d is %v before the step", i, v)
		}
		if i >= 10+blWidth && math.Abs(float64(v-1)) > 1e-6 {
			t.Fatalf("sample %d is %v after the step, want 1", i, v)
		}
	}
}
