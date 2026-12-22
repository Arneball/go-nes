package nes

import (
	"math"
	"testing"
)

// pureTone sets up channel 0 as a sine at the carrier: the custom
// instrument with the modulator silent, the carrier at full volume with an
// instant attack, no decay and a sustained envelope.
func pureTone(a *vrc7Audio, fnum uint16, block, volume byte) {
	regs := map[byte]byte{
		0x00: 0x01, 0x01: 0x21, // multiplier 1; carrier sustained
		0x02: 0x3F, 0x03: 0x00, // modulator at 47 dB, no feedback
		0x04: 0xF0, 0x05: 0xF0, // instant attack, no decay
		0x06: 0x00, 0x07: 0x00,
		0x10: byte(fnum), 0x30: volume,
		0x20: 0x10 | block<<1 | byte(fnum>>8), // key on
	}
	for _, r := range []byte{0, 1, 2, 3, 4, 5, 6, 7, 0x10, 0x30, 0x20} {
		a.Select = r
		a.write(regs[r])
	}
}

// samples runs the chip for n samples and returns them.
func samples(a *vrc7Audio, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		a.sample()
		out[i] = float64(a.Output)
	}
	return out
}

func peak(w []float64) float64 {
	p := 0.0
	for _, v := range w {
		p = math.Max(p, math.Abs(v))
	}
	return p
}

func TestVRC7Pitch(t *testing.T) {
	for _, tc := range []struct {
		fnum  uint16
		block byte
	}{{288, 4}, {343, 4}, {172, 5}, {457, 3}} {
		a := newVRC7Audio()
		pureTone(&a, tc.fnum, tc.block, 0)
		w := samples(&a, 49716)
		crossings := 0
		for i := 1; i < len(w); i++ {
			if w[i-1] < 0 && w[i] >= 0 {
				crossings++
			}
		}
		want := vrc7SampleRate * float64(tc.fnum) * math.Exp2(float64(tc.block)) / (1 << 19)
		if math.Abs(float64(crossings)-want) > 1.5 {
			t.Errorf("fnum %d block %d: %d Hz, want %.1f", tc.fnum, tc.block, crossings, want)
		}
	}
}

func TestVRC7Volume(t *testing.T) {
	loud := newVRC7Audio()
	pureTone(&loud, 288, 4, 0)
	quiet := newVRC7Audio()
	pureTone(&quiet, 288, 4, 4) // 4 steps of 3 dB
	ratio := peak(samples(&quiet, 2000)) / peak(samples(&loud, 2000))
	if want := math.Pow(10, -12.0/20); math.Abs(ratio-want) > 0.01 {
		t.Errorf("volume 4 is %.3f of volume 0, want %.3f (12 dB)", ratio, want)
	}
	if p := peak(samples(&loud, 100)); math.Abs(p-vrc7Level) > 0.001 {
		t.Errorf("full volume peak %.4f, want %.4f", p, vrc7Level)
	}
}

// TestVRC7EnvelopeTimes checks attack and decay times against the YM2413
// manual's table III-7 (0 to 48 dB, in ms).
func TestVRC7EnvelopeTimes(t *testing.T) {
	for _, tc := range []struct {
		rate   byte // 4-bit rate (key scale offset 0)
		decay  float64
		attack float64
	}{{1, 20926.66, 1730.15}, {4, 2615.82, 216.27}, {8, 163.49, 13.52}, {12, 10.22, 0.84}} {
		// decay to the lowest sustain level, 45 dB (120 units), and scale
		// the time to 48 dB
		op := vrc7Operator{Stage: vrc7Decay}
		n := 0
		for op.Stage == vrc7Decay && n < 2e7 {
			envelope(&op, 0, tc.rate, 15, 0, true, false, 0)
			n++
		}
		got := float64(n) / 120 * 128 / vrc7SampleRate * 1000
		if math.Abs(got-tc.decay)/tc.decay > 0.02 {
			t.Errorf("rate %d: decay %.2f ms, want %.2f", tc.rate, got, tc.decay)
		}
		op = vrc7Operator{Stage: vrc7Attack, Env: 127}
		n = 0
		for op.Stage == vrc7Attack && n < 2e7 {
			envelope(&op, tc.rate, 0, 0, 0, true, false, 0)
			n++
		}
		got = float64(n) / vrc7SampleRate * 1000
		if math.Abs(got-tc.attack)/tc.attack > 0.05 && math.Abs(got-tc.attack) > 0.1 {
			t.Errorf("rate %d: attack %.2f ms, want %.2f", tc.rate, got, tc.attack)
		}
	}
}

func BenchmarkVRC7Second(b *testing.B) {
	a := newVRC7Audio()
	for i := range 6 {
		a.Select = byte(0x30 + i)
		a.write(byte(i+1) << 4)
		a.Select = byte(0x10 + i)
		a.write(0x80)
		a.Select = byte(0x20 + i)
		a.write(0x19)
	}
	for b.Loop() {
		for range 49716 {
			a.sample()
		}
	}
}

func TestVRC7Release(t *testing.T) {
	a := newVRC7Audio()
	pureTone(&a, 288, 4, 0)
	a.Custom[7] = 0x0F // carrier release rate 15
	samples(&a, 100)
	a.Select = 0x20
	a.write(0x08 | 4<<1) // key off
	samples(&a, 200)     // about 4 ms: 127 units at 2 a sample
	if a.Channels[0].Car.Stage != vrc7Off || a.Output != 0 {
		t.Errorf("stage %d, output %v after release, want off and silent", a.Channels[0].Car.Stage, a.Output)
	}
	// a percussive instrument fades out while the key is held
	a = newVRC7Audio()
	pureTone(&a, 288, 4, 0)
	a.Custom[1] = 0x01 // carrier percussive
	a.Custom[5] = 0xFF // fast decay
	a.Custom[7] = 0x0F // and release
	samples(&a, 1000)
	if a.Channels[0].Car.Stage != vrc7Off {
		t.Errorf("percussive tone in stage %d, want off", a.Channels[0].Car.Stage)
	}
}

func TestVRC7Mapper(t *testing.T) {
	for _, tc := range []struct {
		name      string
		submapper int
		line      uint
	}{{"VRC7a", 2, 4}, {"VRC7b", 1, 3}, {"VRC7a iNES", -1, 4}, {"VRC7b iNES", -1, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			c := newVRCConsole(t, 85, tc.submapper, false)
			m := c.Mapper.(*Mapper85)
			second := uint16(1) << tc.line
			cpuWrite(c, 0x8000, 3)
			cpuWrite(c, 0x8000|second, 5)
			cpuWrite(c, 0x9000, 7)
			cpuWrite(c, 0xA000|second, 0x21) // CHR $0400
			cpuWrite(c, 0xD000|second, 0x33) // CHR $1C00
			cpuWrite(c, 0xE000, 0x81)        // horizontal, PRG RAM on
			for _, x := range []struct {
				address uint16
				want    byte
			}{{0x8000, 3}, {0xA000, 5}, {0xC000, 7}, {0xF000, 15}} {
				if got := cpuRead(c, x.address); got != x.want {
					t.Errorf("$%04X reads bank %d, want %d", x.address, got, x.want)
				}
			}
			if got := m.Read(0x0400); got != 0x21 {
				t.Errorf("PPU $0400 reads bank $%02X, want $21", got)
			}
			if got := m.Read(0x1C00); got != 0x33 {
				t.Errorf("PPU $1C00 reads bank $%02X, want $33", got)
			}
			if m.Mirror != MirrorHorizontal {
				t.Errorf("mirroring %d, want horizontal", m.Mirror)
			}
			cpuWrite(c, 0x6000, 0x42)
			if got := cpuRead(c, 0x6000); got != 0x42 {
				t.Errorf("PRG RAM reads %02X, want 42", got)
			}
			// IRQ: latch $FE, cycle mode: fires after 2 cycles
			cpuWrite(c, 0xE000|second, 0xFE)
			cpuWrite(c, 0xF000, 0x06)
			m.cpuCycle()
			if c.CPU.mapperIRQ {
				t.Fatal("IRQ after 1 cycle")
			}
			m.cpuCycle()
			if !c.CPU.mapperIRQ {
				t.Fatal("no IRQ after 2 cycles")
			}
			cpuWrite(c, 0xF000|second, 0)
			if c.CPU.mapperIRQ {
				t.Error("acknowledge did not clear the IRQ")
			}
			// the sound ports: select at $9010 ($9008 on the VRC7b), data
			// at $9030
			cpuWrite(c, 0x9000|second, 0x30)
			cpuWrite(c, 0x9030, 0x5A)
			if ch := m.s.Audio.Channels[0]; ch.Inst != 5 || ch.Volume != 0x0A {
				t.Errorf("channel 0 instrument %d volume %d, want 5 and 10", ch.Inst, ch.Volume)
			}
			// $E000 bit 6 silences and clears the sound
			cpuWrite(c, 0xE000, 0x40)
			if ch := m.s.Audio.Channels[0]; ch.Inst != 0 || !m.s.Audio.Silenced {
				t.Error("$E000 bit 6 did not reset the sound")
			}
		})
	}
}
