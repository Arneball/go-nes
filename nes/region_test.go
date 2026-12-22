package nes

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestRegionFromName(t *testing.T) {
	for name, want := range map[string]Region{
		"Castlevania III - Dracula's Curse (Europe).nes":   PAL,
		"Castlevania III - Dracula's Curse (USA).nes":      NTSC,
		"Mike Tyson's Punch-Out!! (Europe) (Rev 1).nes":    PAL,
		"Ice Climber (USA, Europe, Korea).nes":             NTSC,
		"Super Mario Bros. (World).nes":                    NTSC,
		"Kirby's Adventure (Germany).nes":                  PAL,
		"Elite (Europe) (En,Fr,De).nes":                    PAL,
		"Gimmick! (Japan).nes":                             NTSC,
		"Teenage Mutant Hero Turtles (E) [!].nes":          PAL,
		"Teenage Mutant Ninja Turtles (U) [!].nes":         NTSC,
		"Super Mario Bros. 3 (USA) (Rev 1).nes":            NTSC,
		"homebrew.nes":                                     NTSC,
		"/Users/someone/Europe (fan game) (Australia).nes": PAL,
	} {
		if got := regionFromName(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// writeROM writes a small NROM file with the given header bytes 7-15.
func writeROM(t *testing.T, name string, tail [9]byte) string {
	t.Helper()
	data := append([]byte{'N', 'E', 'S', 0x1A, 1, 1, 0}, tail[:]...)
	data = append(data, make([]byte, 0x4000+0x2000)...)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRegionFromHeader(t *testing.T) {
	for _, tc := range []struct {
		name string
		tail [9]byte // bytes 7-15
		want Region
	}{
		{"a (USA).nes", [9]byte{0x08, 0, 0, 0, 0, 1}, PAL},     // NES 2.0 timing PAL beats the name
		{"a (Europe).nes", [9]byte{0x08, 0, 0, 0, 0, 0}, NTSC}, // NES 2.0 timing NTSC
		{"a (Europe).nes", [9]byte{0x08, 0, 0, 0, 0, 2}, NTSC}, // multi-region
		{"a.nes", [9]byte{0x08, 0, 0, 0, 0, 3}, Dendy},         // NES 2.0 Dendy
		{"a.nes", [9]byte{0, 0, 1}, PAL},                       // iNES byte 9 bit 0
		{"a.nes", [9]byte{'D', 'i', 's', 'k', 'D', 'u', 'd', 'e', '!'}, NTSC},
		{"a (Europe).nes", [9]byte{}, PAL}, // no header region: the name
	} {
		c, err := NewConsole(writeROM(t, tc.name, tc.tail))
		if err != nil {
			t.Fatal(err)
		}
		if c.Region() != tc.want {
			t.Errorf("%s % X: %v, want %v", tc.name, tc.tail, c.Region(), tc.want)
		}
	}
}

// TestPALFrame checks a PAL frame: 312 lines of 341 dots, no skipped dot,
// at 3.2 dots per CPU cycle, so frames alternate between 33247 and 33248
// CPU cycles, and vblank (NMI) comes 50 times per emulated second.
func TestPALFrame(t *testing.T) {
	c, err := NewConsole(writeROM(t, "a (Europe).nes", [9]byte{}))
	if err != nil {
		t.Fatal(err)
	}
	cpu := c.CPU
	c.StepFrame()
	start, frames := cpu.Cycles, 100
	for range frames {
		c.StepFrame()
	}
	perFrame := float64(cpu.Cycles-start) / float64(frames)
	if math.Abs(perFrame-33247.5) > 1 {
		t.Errorf("%.1f CPU cycles a frame, want 33247.5", perFrame)
	}
	if rate := c.FrameRate(); math.Abs(rate-50.007) > 0.001 {
		t.Errorf("frame rate %.4f, want 50.007", rate)
	}
	if got := c.CPUFrequency(); got != 1662607 {
		t.Errorf("CPU %v Hz, want 1662607", got)
	}
	// NTSC is unchanged: 29780.5 cycles a frame (rendering is off here, so
	// no dot is skipped: 29780 2/3)
	n, _ := NewConsole(writeROM(t, "a (USA).nes", [9]byte{}))
	n.StepFrame()
	start = n.CPU.Cycles
	for range frames {
		n.StepFrame()
	}
	if perFrame := float64(n.CPU.Cycles-start) / float64(frames); math.Abs(perFrame-29780.67) > 1 {
		t.Errorf("NTSC: %.1f CPU cycles a frame, want 29780.67", perFrame)
	}
}

// TestDendyFrame checks the Dendy's frame: PAL's 312 lines at NTSC's 3
// dots per CPU cycle (35464 cycles a frame), with vblank starting on line
// 291, 20 lines before the pre-render line as on NTSC.
func TestDendyFrame(t *testing.T) {
	c, err := NewConsole(writeROM(t, "a.nes", [9]byte{0x08, 0, 0, 0, 0, 3}))
	if err != nil {
		t.Fatal(err)
	}
	cpu, ppu := c.CPU, c.PPU
	c.StepFrame()
	start, frames := cpu.Cycles, 100
	for range frames {
		c.StepFrame()
	}
	if perFrame := float64(cpu.Cycles-start) / float64(frames); math.Abs(perFrame-35464) > 1 {
		t.Errorf("%.1f CPU cycles a frame, want 35464", perFrame)
	}
	if rate := c.FrameRate(); math.Abs(rate-50.007) > 0.001 {
		t.Errorf("frame rate %.4f, want 50.007", rate)
	}
	// vblank is clear through line 290 and set from line 291
	for ppu.ScanLine != 290 {
		c.Step()
	}
	if ppu.nmiOccurred {
		t.Error("vblank set on line 290")
	}
	for ppu.ScanLine != 292 {
		c.Step()
	}
	if !ppu.nmiOccurred {
		t.Error("vblank not set by line 292")
	}
}
