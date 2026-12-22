package nes

import "math"

// Band-limited resampling. The APU's output is a staircase that can step
// on any CPU cycle, about 37 times per output sample. Taking every 37th
// value (point sampling) folds everything above half the sample rate back
// down as inharmonic tones: high notes whistle and noise sounds gritty.
//
// Instead, each step in the output is drawn as a band-limited step: a
// step with its frequencies above about 20 kHz removed, placed at the
// exact (fractional) sample time it happened. The steps are stored as
// their differences (a short windowed-sinc impulse per step) and summed
// back up as samples are taken out.

const (
	blWidth  = 16   // impulse length, in output samples
	blPhases = 1024 // positions within a sample: 64 leaves timing noise at -46 dB
	blCutoff = 0.42 // cutoff, as a fraction of the output sample rate
	blSize   = 64   // ring buffer size, at least blWidth+1 (a power of 2)
)

// blKernel[p] is the impulse for a step p/blPhases of a sample after a
// sample time: the differences of a band-limited step at the samples
// that follow, summing to 1.
var blKernel [blPhases][blWidth + 1]float32

func init() {
	// the band-limited step's slope: a sinc with a Blackman window
	half := float64(blWidth) / 2
	impulse := func(x float64) float64 {
		if math.Abs(x) >= half {
			return 0
		}
		w := 0.42 + 0.5*math.Cos(math.Pi*x/half) + 0.08*math.Cos(2*math.Pi*x/half)
		s := 2 * blCutoff
		if x != 0 {
			s = math.Sin(2*math.Pi*blCutoff*x) / (math.Pi * x)
		}
		return s * w
	}
	// integrate it over each sample interval (Simpson's rule)
	integral := func(a, b float64) float64 {
		const n = 32
		h := (b - a) / n
		sum := impulse(a) + impulse(b)
		for i := 1; i < n; i++ {
			c := 2.0
			if i%2 == 1 {
				c = 4
			}
			sum += c * impulse(a+float64(i)*h)
		}
		return sum * h / 3
	}
	for p := range blKernel {
		f := float64(p) / blPhases
		var taps [blWidth + 1]float64
		total := 0.0
		for k := range taps {
			// sample k after the step's sample, centred blWidth/2 later
			x := float64(k) - f - half
			taps[k] = integral(x-1, x)
			total += taps[k]
		}
		for k := range taps {
			blKernel[p][k] = float32(taps[k] / total)
		}
	}
}

// bandLimiter turns a signal that steps at arbitrary times into samples.
type bandLimiter struct {
	buf   [blSize]float32 // pending impulses, by output sample
	level float32         // the input's current value
	sum   float32         // the running sum: the output level so far
}

// set changes the input to level at time t, in output samples (sample
// floor(t) and those after it are affected).
func (b *bandLimiter) set(t float64, level float32) {
	delta := level - b.level
	if delta == 0 {
		return
	}
	b.level = level
	i := int64(t)
	kernel := &blKernel[int((t-float64(i))*blPhases)]
	for k, v := range kernel {
		b.buf[(i+int64(k))&(blSize-1)] += delta * v
	}
}

// take returns sample i, which no later step can affect any more, and
// clears its slot for reuse.
func (b *bandLimiter) take(i int64) float32 {
	slot := &b.buf[i&(blSize-1)]
	b.sum += *slot
	*slot = 0
	return b.sum
}
