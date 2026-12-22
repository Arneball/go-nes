package nes

import "encoding/gob"

// Mapper21 is Konami's VRC2 and VRC4 (mappers 21, 22, 23 and 25): two
// switchable 8 KiB PRG banks, eight 1 KiB CHR banks, mirroring control
// and, on the VRC4, a PRG swap mode, PRG RAM enable and the VRC IRQ
// counter. The boards wire different CPU address lines to the chip's two
// register lines; each iNES mapper number covers two wirings that do not
// overlap, which NES 2.0 submappers tell apart.
// https://www.nesdev.org/wiki/VRC2_and_VRC4
type Mapper21 struct {
	board
	lines   [2][2]uint // CPU address lines (two candidates) for the chip's A0 and A1
	vrc2    bool       // a VRC2: no IRQ, PRG mode or RAM enable
	chrHalf bool       // VRC2a (mapper 22): CHR bank numbers ignore their low bit
	s       vrc4State
}

// vrc4State is the VRC2/4's registers, for save states (exported for gob).
type vrc4State struct {
	PRG       [2]byte // $8000, $A000
	CHR       [8]uint16
	Mirroring byte
	Control   byte // $9002 (VRC4): bit 0 PRG RAM enable, bit 1 PRG swap mode
	Latch     byte // VRC2: the 1-bit latch at $6000-$6FFF
	IRQ       vrcIRQ
}

func NewMapper21(console *Console) Mapper {
	cart := console.Cartridge
	m := &Mapper21{board: newBoard(console)}
	sub := cart.Submapper
	if !cart.NES2 {
		sub = 0
	}
	both := func(a0, a1, b0, b1 uint) [2][2]uint { return [2][2]uint{{a0, b0}, {a1, b1}} }
	one := func(a0, a1 uint) [2][2]uint { return both(a0, a1, a0, a1) }
	switch cart.Mapper {
	case 21: // VRC4a (A1, A2), VRC4c (A6, A7)
		switch sub {
		case 1:
			m.lines = one(1, 2)
		case 2:
			m.lines = one(6, 7)
		default:
			m.lines = both(1, 2, 6, 7)
		}
	case 22: // VRC2a: A1, A0
		m.lines = one(1, 0)
		m.vrc2, m.chrHalf = true, true
	case 23: // VRC2b and VRC4f (A0, A1), VRC4e (A2, A3)
		switch sub {
		case 1, 3:
			m.lines = one(0, 1)
		case 2:
			m.lines = one(2, 3)
		default:
			m.lines = both(0, 1, 2, 3)
		}
		m.vrc2 = sub == 3
	case 25: // VRC2c and VRC4b (A1, A0), VRC4d (A3, A2)
		switch sub {
		case 1, 3:
			m.lines = one(1, 0)
		case 2:
			m.lines = one(3, 2)
		default:
			m.lines = both(1, 0, 3, 2)
		}
		m.vrc2 = sub == 3
	}
	m.update()
	return m
}

func (m *Mapper21) Save(encoder *gob.Encoder) error {
	m.board.Save(encoder)
	return encoder.Encode(m.s)
}

func (m *Mapper21) Load(decoder *gob.Decoder) error {
	m.board.Load(decoder)
	// gob leaves out zero fields: start from a clean state
	m.s = vrc4State{}
	err := decoder.Decode(&m.s)
	m.update()
	return err
}

// register returns the chip register (0-3) an address selects.
func (m *Mapper21) register(address uint16) uint16 {
	bit := func(i int) uint16 {
		return (address>>m.lines[i][0] | address>>m.lines[i][1]) & 1
	}
	return bit(1)<<1 | bit(0)
}

// update maps the banks and sets the mirroring from the registers.
func (m *Mapper21) update() {
	s := &m.s
	if s.Control&2 != 0 && !m.vrc2 {
		m.setPRG8(0, -2)
		m.setPRG8(2, int(s.PRG[0]&0x1F))
	} else {
		m.setPRG8(0, int(s.PRG[0]&0x1F))
		m.setPRG8(2, -2)
	}
	m.setPRG8(1, int(s.PRG[1]&0x1F))
	m.setPRG8(3, -1)
	for i, bank := range s.CHR {
		if m.chrHalf {
			bank >>= 1
		}
		m.setCHR1(i, int(bank))
	}
	mode := s.Mirroring & 3
	if m.vrc2 || s.Mirroring&0xFC != 0 {
		// the VRC2 has only bit 0; VRC2 games (Wai Wai World) sometimes
		// write $FF, which a VRC4 game never does
		mode = s.Mirroring & 1
	}
	m.setMirror([4]byte{MirrorVertical, MirrorHorizontal, MirrorSingle0, MirrorSingle1}[mode])
}

// ramEnabled reports whether PRG RAM is mapped at $6000-$7FFF: on a VRC4
// when $9002 bit 0 enables it; on a VRC2, which cannot disable it, when
// the cartridge has battery-backed RAM.
func (m *Mapper21) ramEnabled() bool {
	return m.s.Control&1 != 0 || m.Battery != 0
}

func (m *Mapper21) Read(address uint16) byte {
	if address >= 0x6000 && address < 0x8000 && !m.ramEnabled() {
		if address < 0x7000 {
			// the VRC2's latch: bit 0, with open bus above (Contra and
			// Ganbare Goemon 2 read it back)
			return m.openBus()&0xFE | m.s.Latch
		}
		return m.openBus()
	}
	return m.board.Read(address)
}

func (m *Mapper21) Write(address uint16, value byte) {
	if address < 0x8000 {
		if address >= 0x6000 && !m.ramEnabled() {
			if address < 0x7000 {
				m.s.Latch = value & 1
			}
			return
		}
		m.board.Write(address, value)
		return
	}
	s := &m.s
	r := m.register(address)
	switch address & 0xF000 {
	case 0x8000:
		s.PRG[0] = value
	case 0x9000:
		switch {
		case m.vrc2 || r < 2:
			s.Mirroring = value
		case r == 2:
			s.Control = value
		}
	case 0xA000:
		s.PRG[1] = value
	case 0xB000, 0xC000, 0xD000, 0xE000:
		// two banks per $1000: low nibble, then high bits
		i := int(address>>12-0xB)*2 + int(r>>1)
		if r&1 == 0 {
			s.CHR[i] = s.CHR[i]&^0x0F | uint16(value&0x0F)
		} else {
			s.CHR[i] = s.CHR[i]&0x0F | uint16(value&0x1F)<<4
		}
	case 0xF000:
		if m.vrc2 {
			return
		}
		switch r {
		case 0:
			s.IRQ.Latch = s.IRQ.Latch&0xF0 | value&0x0F
		case 1:
			s.IRQ.Latch = s.IRQ.Latch&0x0F | value<<4
		default:
			s.IRQ.write(m.console.CPU, r-1, value) // control, acknowledge
		}
		return
	}
	m.update()
}

func (m *Mapper21) cpuCycle() {
	m.s.IRQ.clock(m.console.CPU)
}
