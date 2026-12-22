package nes

import "math"

// The VRC7's sound chip: a Yamaha YM2413 (OPLL) cut down to six FM
// channels of two operators each (a modulator, which can feed back on
// itself, modulating a carrier), with 15 built-in instruments and one
// programmable one. Written from the NESdev wiki and Yamaha's YM2413
// application manual:
// https://www.nesdev.org/wiki/VRC7_audio
//
// The chip makes a sample every 72 cycles of its 3.58 MHz clock: 49716 Hz,
// every 36 NTSC CPU cycles. It works in attenuation: the envelope, total
// level, volume and key scaling add up in units of 0.375 dB (the
// envelope's 7-bit resolution: 127 is 47.6 dB, about silent).

const (
	vrc7CyclesPerSample = 36
	vrc7SampleRate      = 49716.0
	// One channel at full volume, relative to the APU (whose single pulse
	// channel at full volume gives about 0.149). The FM output swings
	// both ways, so its peak is set a little below that.
	vrc7Level = 0.12
	// How far the modulator's full output moves the carrier's phase. The
	// manual gives the feedback indexes (up to 4π for the average of the
	// modulator's last two outputs, shifted down by one); the same scale
	// unshifted makes 8π for the modulator-to-carrier connection, as on
	// Yamaha's OPL chips.
	vrc7ModIndex = 8 * math.Pi
)

// vrc7Patches are the built-in instruments, bytes $00-$07 each; 0 is the
// custom instrument from registers $00-$07.
var vrc7Patches = [16][8]byte{
	{},
	{0x03, 0x21, 0x05, 0x06, 0xE8, 0x81, 0x42, 0x27}, // buzzy bell
	{0x13, 0x41, 0x14, 0x0D, 0xD8, 0xF6, 0x23, 0x12}, // guitar
	{0x11, 0x11, 0x08, 0x08, 0xFA, 0xB2, 0x20, 0x12}, // wurly
	{0x31, 0x61, 0x0C, 0x07, 0xA8, 0x64, 0x61, 0x27}, // flute
	{0x32, 0x21, 0x1E, 0x06, 0xE1, 0x76, 0x01, 0x28}, // clarinet
	{0x02, 0x01, 0x06, 0x00, 0xA3, 0xE2, 0xF4, 0xF4}, // synth
	{0x21, 0x61, 0x1D, 0x07, 0x82, 0x81, 0x11, 0x07}, // trumpet
	{0x23, 0x21, 0x22, 0x17, 0xA2, 0x72, 0x01, 0x17}, // organ
	{0x35, 0x11, 0x25, 0x00, 0x40, 0x73, 0x72, 0x01}, // bells
	{0xB5, 0x01, 0x0F, 0x0F, 0xA8, 0xA5, 0x51, 0x02}, // vibes
	{0x17, 0xC1, 0x24, 0x07, 0xF8, 0xF8, 0x22, 0x12}, // vibraphone
	{0x71, 0x23, 0x11, 0x06, 0x65, 0x74, 0x18, 0x16}, // tutti
	{0x01, 0x02, 0xD3, 0x05, 0xC9, 0x95, 0x03, 0x02}, // fretless
	{0x61, 0x63, 0x0C, 0x00, 0x94, 0xC0, 0x33, 0xF6}, // synth bass
	{0x21, 0x72, 0x0D, 0x00, 0xC1, 0xD5, 0x56, 0x06}, // sweep
}

var (
	// frequency multipliers, by the patch's MULT
	vrc7Mult = [16]float64{0.5, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 10, 12, 12, 15, 15}
	// feedback modulation indexes, by FB
	vrc7Feedback = [8]float64{0, math.Pi / 16, math.Pi / 8, math.Pi / 4, math.Pi / 2, math.Pi, 2 * math.Pi, 4 * math.Pi}
	// key scale level at 3 dB/octave in block 7, by the F-number's top 4
	// bits, in 0.375 dB units (the manual's table III-5); each lower block
	// is 3 dB (8 units) less
	vrc7KSL = [16]int{0, 24, 32, 37, 40, 43, 45, 47, 48, 50, 51, 52, 53, 54, 55, 56}
)

// sine and amplitude tables
const (
	vrc7SineSize = 4096
	vrc7AttSteps = 16  // table entries per 0.375 dB unit
	vrc7AttMax   = 256 // units covered by the table; beyond is silent
)

var (
	vrc7Sine [vrc7SineSize]float64
	vrc7Amp  [vrc7AttMax * vrc7AttSteps]float64
)

func init() {
	for i := range vrc7Sine {
		vrc7Sine[i] = math.Sin(2 * math.Pi * float64(i) / vrc7SineSize)
	}
	for i := range vrc7Amp {
		vrc7Amp[i] = math.Pow(10, -float64(i)/vrc7AttSteps*0.375/20)
	}
}

// envelope stages
const (
	vrc7Attack byte = iota
	vrc7Decay
	vrc7Sustain
	vrc7Release
	vrc7Off
)

// vrc7Operator is one of a channel's two operators.
type vrc7Operator struct {
	Phase float64    // position in the waveform, in cycles (0-1)
	Env   float64    // envelope attenuation, 0.375 dB units: 0 loudest, 127 silent
	Stage byte       // envelope stage
	Out   [2]float64 // the last two outputs (the modulator feeds them back)
}

type vrc7Channel struct {
	FNum    uint16 // 9 bits
	Block   byte   // octave
	Key     bool
	Sustain bool // $2X bit 5: release at rate 5
	Inst    byte
	Volume  byte // 0 loudest, 15 quietest (3 dB steps)
	Mod     vrc7Operator
	Car     vrc7Operator
}

type vrc7Audio struct {
	Select   byte
	Custom   [8]byte // the custom instrument, registers $00-$07
	Channels [6]vrc7Channel
	Cycles   int    // CPU cycles toward the next sample
	Samples  uint32 // samples made, for the LFOs
	Output   float32
	Silenced bool // $E000 bit 6
}

func newVRC7Audio() vrc7Audio {
	var a vrc7Audio
	for i := range a.Channels {
		a.Channels[i].Mod.Stage, a.Channels[i].Car.Stage = vrc7Off, vrc7Off
		a.Channels[i].Mod.Env, a.Channels[i].Car.Env = 127, 127
	}
	return a
}

// write handles a write to the chip's data port ($9030).
func (a *vrc7Audio) write(value byte) {
	r := a.Select
	switch {
	case r < 8:
		a.Custom[r] = value
	case r >= 0x10 && r <= 0x15:
		c := &a.Channels[r-0x10]
		c.FNum = c.FNum&0x100 | uint16(value)
	case r >= 0x20 && r <= 0x25:
		c := &a.Channels[r-0x20]
		c.FNum = c.FNum&0xFF | uint16(value&1)<<8
		c.Block = value >> 1 & 7
		c.Sustain = value&0x20 != 0
		key := value&0x10 != 0
		if key && !c.Key {
			a.keyOn(c)
		} else if !key && c.Key {
			a.keyOff(c)
		}
		c.Key = key
	case r >= 0x30 && r <= 0x35:
		c := &a.Channels[r-0x30]
		c.Inst = value >> 4
		c.Volume = value & 0x0F
	}
}

func (a *vrc7Audio) patch(c *vrc7Channel) *[8]byte {
	if c.Inst == 0 {
		return &a.Custom
	}
	return &vrc7Patches[c.Inst]
}

// keyOn starts a note: both operators restart their waveform and attack
// from their current level.
func (a *vrc7Audio) keyOn(c *vrc7Channel) {
	for _, op := range []*vrc7Operator{&c.Mod, &c.Car} {
		op.Phase = 0
		op.Stage = vrc7Attack
	}
}

// keyOff releases a note. A modulator with a sustained envelope type
// keeps sustaining; the carrier always releases.
func (a *vrc7Audio) keyOff(c *vrc7Channel) {
	if a.patch(c)[0]&0x20 == 0 && c.Mod.Stage != vrc7Off {
		c.Mod.Stage = vrc7Release
	}
	if c.Car.Stage != vrc7Off {
		c.Car.Stage = vrc7Release
	}
}

// reset silences the chip and clears its registers ($E000 bit 6).
func (a *vrc7Audio) reset() {
	silenced := a.Silenced
	*a = newVRC7Audio()
	a.Silenced = silenced
}

// clock runs one CPU cycle.
func (a *vrc7Audio) clock() {
	a.Cycles++
	if a.Cycles < vrc7CyclesPerSample {
		return
	}
	a.Cycles = 0
	a.sample()
}

// envelopeStep returns how far, in 0.375 dB units per sample, an envelope
// moves at a 4-bit rate R: the rate is 4R plus the key scale offset, and
// decay at rate 4 (R=1) takes 20.9 s from 0 to 48 dB, halving every 4,
// down to 1.27 ms (manual table III-7). Rate 0 does not move.
func envelopeStep(r byte, rks int) float64 {
	if r == 0 {
		return 0
	}
	rate := min(4*int(r)+rks, 63)
	rm, rl := rate>>2, rate&3
	if rm >= 15 {
		return 2
	}
	return float64(4+rl) / 8 * math.Exp2(float64(rm-13))
}

// vrc7AttackRatio is how much faster attack is than decay at the same
// rate (manual table III-7: 1730 ms against 20927 ms at rate 4).
const vrc7AttackRatio = 1730.15 / 20926.66

// envelope advances an operator's envelope by one sample.
func envelope(op *vrc7Operator, ar, dr, sl, rr byte, sustained, chanSustain bool, rks int) {
	switch op.Stage {
	case vrc7Attack:
		if ar == 15 || 4*int(ar)+rks >= 60 {
			op.Env = 0 // instant
		} else if d := envelopeStep(ar, rks); d > 0 {
			// exponential, from 47.6 dB to 0 dB in the manual's time
			k := math.Ln2 * 7 * d / (vrc7AttackRatio * 127)
			op.Env = (op.Env+1)*math.Exp(-k) - 1
		}
		if op.Env <= 0 {
			op.Env = 0
			op.Stage = vrc7Decay
		}
	case vrc7Decay:
		op.Env += envelopeStep(dr, rks)
		if level := float64(sl) * 8; op.Env >= level {
			op.Env = level
			op.Stage = vrc7Sustain
		}
	case vrc7Sustain:
		if !sustained {
			// a percussive tone keeps fading at the release rate
			op.Env += envelopeStep(rr, rks)
		}
	case vrc7Release:
		rate := byte(7) // percussive tones release at rate 7
		switch {
		case chanSustain:
			rate = 5
		case sustained:
			rate = rr
		}
		op.Env += envelopeStep(rate, rks)
	}
	if op.Env >= 127 && op.Stage != vrc7Attack {
		op.Env = 127
		if op.Stage == vrc7Release || op.Stage == vrc7Sustain && !sustained {
			op.Stage = vrc7Off
		}
	}
}

// sample computes the next output sample.
func (a *vrc7Audio) sample() {
	a.Samples++
	// tremolo: 3.7 Hz, 4.8 dB deep; vibrato: 6.4 Hz, ±14 cents
	am := triangle(float64(a.Samples)*3.7/vrc7SampleRate) * 12.8
	vib := math.Exp2((triangle(float64(a.Samples)*6.4/vrc7SampleRate)*2 - 1) * 14 / 1200)
	var out float64
	for i := range a.Channels {
		c := &a.Channels[i]
		p := a.patch(c)
		// key scale offset for rates, and key scale level
		keyCode := int(c.Block)<<1 | int(c.FNum>>8)
		ksl := max(vrc7KSL[c.FNum>>5]-8*(7-int(c.Block)), 0)
		mod := a.operator(c, &c.Mod, p, 0, am, vib, keyCode, ksl,
			float64(p[2]&0x3F)*2, // total level: 0.75 dB steps
			vrc7Feedback[p[3]&7]*(c.Mod.Out[0]+c.Mod.Out[1])/2)
		c.Mod.Out[1], c.Mod.Out[0] = c.Mod.Out[0], mod
		car := a.operator(c, &c.Car, p, 1, am, vib, keyCode, ksl,
			float64(c.Volume)*8, // volume: 3 dB steps
			vrc7ModIndex*mod)
		out += car
	}
	if a.Silenced {
		out = 0
	}
	a.Output = float32(out * vrc7Level)
}

// triangle maps x (in cycles) to a triangle wave between 0 and 1.
func triangle(x float64) float64 {
	x -= math.Floor(x)
	if x < 0.5 {
		return 2 * x
	}
	return 2 - 2*x
}

// operator runs one operator (o: 0 modulator, 1 carrier) for a sample and
// returns its output, between -1 and 1. modulation is a phase offset in
// radians.
func (a *vrc7Audio) operator(c *vrc7Channel, op *vrc7Operator, p *[8]byte, o int,
	am, vib float64, keyCode, ksl int, level, modulation float64) float64 {
	flags := p[o]
	rks := keyCode >> 2
	if flags&0x10 != 0 {
		rks = keyCode
	}
	envelope(op, p[4+o]>>4, p[4+o]&0x0F, p[6+o]>>4, p[6+o]&0x0F, flags&0x20 != 0, c.Sustain, rks)
	// phase: F = 49716 Hz * fnum * multiplier / 2^(19 - block)
	step := float64(uint32(c.FNum)<<c.Block) * vrc7Mult[flags&0x0F] / (1 << 19)
	if flags&0x40 != 0 {
		step *= vib
	}
	op.Phase += step
	op.Phase -= math.Floor(op.Phase)
	if op.Stage == vrc7Off {
		return 0
	}
	// attenuation: envelope, level, key scaling (KSL bits: 0, 3, 1.5 or
	// 6 dB per octave), tremolo
	att := op.Env + level
	switch p[2+o] >> 6 {
	case 1:
		att += float64(ksl)
	case 2:
		att += float64(ksl) / 2
	case 3:
		att += float64(ksl) * 2
	}
	if flags&0x80 != 0 {
		att += am
	}
	index := int(att * vrc7AttSteps)
	if index >= len(vrc7Amp) {
		return 0
	}
	x := op.Phase + modulation/(2*math.Pi)
	s := vrc7Sine[int((x-math.Floor(x))*vrc7SineSize)&(vrc7SineSize-1)]
	// half-wave rectified waveform: $03 bit 3 (modulator), bit 4 (carrier)
	if s < 0 && p[3]&(8<<o) != 0 {
		s = 0
	}
	return s * vrc7Amp[index]
}
