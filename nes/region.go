package nes

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Region is the TV system a console was built for. NTSC consoles (North
// America, Japan) run at 60 frames per second, PAL consoles (Europe,
// Australia) at 50, with a slower CPU, a longer vertical blank and
// different APU timing. The Dendy, a Famicom clone sold in Russia, makes
// a 50 Hz PAL picture from NTSC-like timing: a faster CPU than PAL's at 3
// PPU dots a cycle, the PAL frame's 312 lines, but vblank starting 50 lines
// late so that NTSC games keep their 20 lines of vblank, and the NTSC APU.
// https://www.nesdev.org/wiki/Cycle_reference_chart
type Region int

const (
	NTSC Region = iota
	PAL
	Dendy
)

func (r Region) String() string {
	return [...]string{"NTSC", "PAL", "Dendy"}[r]
}

// regionTiming holds what differs between the regions.
type regionTiming struct {
	cpuFrequency float64 // Hz
	vblankLine   int     // the scanline vblank (and NMI) starts on
	preLine      int     // the pre-render scanline; the last of the frame
	oddFrameSkip bool    // the pre-render line is a dot shorter on odd frames
	fifthDot     bool    // the PPU runs 16 dots per 5 CPU cycles, not 15
	noise        []uint16
	dmc          []uint16
	// frame sequencer steps, in CPU cycles since it was reset
	frameStep1, frameStep2, frameStep3, frameStep4, frameStep5 int
	frameLength4, frameLength5                                 int
}

var ntscTiming = regionTiming{
	cpuFrequency: CPUFrequency,
	vblankLine:   241,
	preLine:      261,
	oddFrameSkip: true,
	noise:        noiseTable,
	dmc:          dmcTable,
	frameStep1:   frameStep1, frameStep2: frameStep2, frameStep3: frameStep3,
	frameStep4: frameStep4, frameStep5: frameStep5,
	frameLength4: frameLength4, frameLength5: frameLength5,
}

// PALCPUFrequency is the PAL console's CPU clock in Hz.
const PALCPUFrequency = 1662607

var palTiming = regionTiming{
	cpuFrequency: PALCPUFrequency,
	vblankLine:   241,
	preLine:      311,
	fifthDot:     true,
	noise: []uint16{
		4, 8, 14, 30, 60, 88, 118, 148, 188, 236, 354, 472, 708, 944, 1890, 3778,
	},
	dmc: []uint16{
		398, 354, 316, 298, 276, 236, 210, 198, 176, 148, 132, 118, 98, 78, 66, 50,
	},
	frameStep1: 8313, frameStep2: 16627, frameStep3: 24939,
	frameStep4: 33253, frameStep5: 41565,
	frameLength4: 33254, frameLength5: 41566,
}

// DendyCPUFrequency is the Dendy's CPU clock in Hz: the PAL crystal
// divided by 15 (PAL divides by 16).
const DendyCPUFrequency = 1773448

var dendyTiming = func() regionTiming {
	t := ntscTiming // the NTSC APU
	t.cpuFrequency = DendyCPUFrequency
	t.vblankLine = 291
	t.preLine = 311
	t.oddFrameSkip = false
	return t
}()

func (r Region) timing() *regionTiming {
	switch r {
	case PAL:
		return &palTiming
	case Dendy:
		return &dendyTiming
	}
	return &ntscTiming
}

// FrameRate is the region's frames per second: 60.0988 (NTSC: 341 x 262
// dots, less one on odd frames, 3 a CPU cycle), 50.0070 (PAL: 341 x 312
// dots, 3.2 a CPU cycle) or 50.0070 (Dendy: 341 x 312 dots, 3 a CPU cycle,
// a CPU clock 16/15 of PAL's).
func (r Region) FrameRate() float64 {
	switch r {
	case PAL:
		return PALCPUFrequency * 3.2 / (341 * 312)
	case Dendy:
		return DendyCPUFrequency * 3.0 / (341 * 312)
	}
	return CPUFrequency * 3 / (341*262 - 0.5)
}

// palRegions and ntscRegions are the region names in No-Intro file names,
// "Game (Europe).nes", and GoodNES codes, "Game (E).nes".
var (
	palRegions = map[string]bool{
		"europe": true, "australia": true, "germany": true, "france": true,
		"spain": true, "italy": true, "sweden": true, "netherlands": true,
		"uk": true, "scandinavia": true, "nordic": true, "denmark": true,
		"finland": true, "norway": true, "e": true, "eu": true, "pal": true,
		"a": true, "g": true, "f": true, "s": true, "i": true, "sw": true,
	}
	ntscRegions = map[string]bool{
		"usa": true, "japan": true, "korea": true, "world": true, "asia": true,
		"canada": true, "brazil": true, "u": true, "j": true, "jue": true,
		"ue": true, "ju": true, "w": true, "k": true, "ntsc": true,
	}
	parenthesized = regexp.MustCompile(`\(([^)]*)\)`)
)

// regionFromName guesses the region from a ROM's file name. A name that
// lists only PAL regions is PAL; one that also lists an NTSC region (as in
// "(USA, Europe)") or none is NTSC.
func regionFromName(path string) Region {
	name := strings.ToLower(filepath.Base(path))
	pal := false
	for _, m := range parenthesized.FindAllStringSubmatch(name, -1) {
		for _, part := range strings.Split(m[1], ",") {
			part = strings.TrimSpace(part)
			if ntscRegions[part] {
				return NTSC
			}
			if palRegions[part] {
				pal = true
			}
		}
	}
	if pal {
		return PAL
	}
	return NTSC
}

// detectRegion returns the region a cartridge was made for: from a NES
// 2.0 header, from the rarely set iNES PAL bit, or else from the file name.
func detectRegion(c *Cartridge, path string) Region {
	if c.timingKnown {
		return c.timing
	}
	return regionFromName(path)
}
