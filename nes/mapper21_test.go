package nes

import "testing"

// newVRCConsole builds a cartridge like newCartConsole's (every 8 KiB PRG
// and 1 KiB CHR bank filled with its number), with a NES 2.0 header if
// submapper >= 0, and battery RAM if battery is set.
func newVRCConsole(t *testing.T, mapper, submapper int, battery bool) *Console {
	t.Helper()
	data := cartImage(mapper)
	if battery {
		data[6] |= 2
	}
	if submapper >= 0 {
		data[7] |= 0x08 // NES 2.0
		data[8] = byte(submapper) << 4
		data[10] = 0x07 // 8 KiB PRG RAM
		if battery {
			data[10] = 0x70 // 8 KiB battery RAM
		}
	}
	return loadROM(t, data)
}

// vrcAddress returns the CPU address of chip register r in the $x000 page
// for a board wiring CPU lines l0 and l1 to the chip's A0 and A1.
func vrcAddress(page uint16, r int, l0, l1 uint) uint16 {
	return page | uint16(r&1)<<l0 | uint16(r>>1)<<l1
}

func TestVRC4Wirings(t *testing.T) {
	for _, tc := range []struct {
		name              string
		mapper, submapper int
		l0, l1            uint
	}{
		{"VRC4a", 21, 1, 1, 2},
		{"VRC4c", 21, 2, 6, 7},
		{"VRC4a iNES", 21, -1, 1, 2},
		{"VRC4c iNES", 21, -1, 6, 7},
		{"VRC4f", 23, 1, 0, 1},
		{"VRC4e", 23, 2, 2, 3},
		{"VRC4f iNES", 23, -1, 0, 1},
		{"VRC4e iNES", 23, -1, 2, 3},
		{"VRC4b", 25, 1, 1, 0},
		{"VRC4d", 25, 2, 3, 2},
		{"VRC4b iNES", 25, -1, 1, 0},
		{"VRC4d iNES", 25, -1, 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newVRCConsole(t, tc.mapper, tc.submapper, false)
			m := c.Mapper.(*Mapper21)
			at := func(page uint16, r int) uint16 { return vrcAddress(page, r, tc.l0, tc.l1) }
			cpuWrite(c, at(0x8000, 0), 3)
			cpuWrite(c, at(0xA000, 0), 5)
			// CHR bank 1 ($0400) = $25: low nibble at register 2, high at 3
			cpuWrite(c, at(0xB000, 2), 0x05)
			cpuWrite(c, at(0xB000, 3), 0x02)
			// CHR bank 6 ($1800) = $17
			cpuWrite(c, at(0xE000, 0), 0x07)
			cpuWrite(c, at(0xE000, 1), 0x01)
			cpuWrite(c, at(0x9000, 0), 1) // horizontal
			for _, x := range []struct {
				address uint16
				want    byte
			}{{0x8000, 3}, {0xA000, 5}, {0xC000, 14}, {0xF000, 15}} {
				if got := cpuRead(c, x.address); got != x.want {
					t.Errorf("$%04X reads bank %d, want %d", x.address, got, x.want)
				}
			}
			if got := m.Read(0x0400); got != 0x25 {
				t.Errorf("PPU $0400 reads bank $%02X, want $25", got)
			}
			if got := m.Read(0x1800); got != 0x17 {
				t.Errorf("PPU $1800 reads bank $%02X, want $17", got)
			}
			if m.Mirror != MirrorHorizontal {
				t.Errorf("mirroring %d, want horizontal", m.Mirror)
			}
			// PRG swap mode: $8000's bank moves to $C000
			cpuWrite(c, at(0x9000, 2), 2)
			if a, b := cpuRead(c, 0x8000), cpuRead(c, 0xC000); a != 14 || b != 3 {
				t.Errorf("swap mode: $8000 bank %d, $C000 bank %d, want 14 and 3", a, b)
			}
			// IRQ: latch $FD from two nibbles, cycle mode
			cpuWrite(c, at(0xF000, 0), 0x0D)
			cpuWrite(c, at(0xF000, 1), 0x0F)
			cpuWrite(c, at(0xF000, 2), 0x06)
			for i := 1; i <= 3; i++ {
				m.cpuCycle()
				if got, want := c.CPU.mapperIRQ, i == 3; got != want {
					t.Fatalf("IRQ %v after %d cycles, want %v", got, i, want)
				}
			}
			cpuWrite(c, at(0xF000, 3), 0) // acknowledge
			if c.CPU.mapperIRQ {
				t.Error("acknowledge did not clear the IRQ")
			}
		})
	}
}

func TestVRC2(t *testing.T) {
	// VRC2a (mapper 22): A1, A0, CHR banks ignore their low bit
	c := newVRCConsole(t, 22, -1, false)
	m := c.Mapper.(*Mapper21)
	cpuWrite(c, 0xB000, 0x0A) // bank 0 low nibble
	cpuWrite(c, 0xB002, 0x01) // bank 0 high bits (register 1 is at $x002)
	if got := m.Read(0x0000); got != 0x1A>>1 {
		t.Errorf("VRC2a PPU $0000 reads bank $%02X, want $%02X", got, 0x1A>>1)
	}
	// VRC2b (mapper 23, submapper 3): no PRG swap mode; $9002 is mirroring
	c = newVRCConsole(t, 23, 3, false)
	m = c.Mapper.(*Mapper21)
	cpuWrite(c, 0x8000, 4)
	cpuWrite(c, 0x9002, 3)
	if got := cpuRead(c, 0x8000); got != 4 {
		t.Errorf("VRC2b $8000 reads bank %d, want 4", got)
	}
	if m.Mirror != MirrorHorizontal {
		t.Errorf("VRC2b mirroring %d after writing 3, want horizontal", m.Mirror)
	}
	// the latch at $6000-$6FFF: bit 0, open bus above
	cpuWrite(c, 0x6000, 0xFF)
	if got := c.CPU.Memory.Read(0x6100); got&1 != 1 {
		t.Errorf("latch reads %02X, want bit 0 set", got)
	}
	cpuWrite(c, 0x6000, 0x00)
	if got := c.CPU.Memory.Read(0x6100); got&1 != 0 {
		t.Errorf("latch reads %02X, want bit 0 clear", got)
	}
	// with battery RAM, $6000 is RAM
	c = newVRCConsole(t, 23, -1, true)
	cpuWrite(c, 0x6000, 0x42)
	if got := cpuRead(c, 0x6000); got != 0x42 {
		t.Errorf("battery RAM reads %02X, want 42", got)
	}
	// Wai Wai World writes $FF to the mirroring register: horizontal
	c = newVRCConsole(t, 23, -1, false)
	cpuWrite(c, 0x9000, 0xFF)
	if got := c.Mapper.(*Mapper21).Mirror; got != MirrorHorizontal {
		t.Errorf("mirroring %d after $FF, want horizontal", got)
	}
}
