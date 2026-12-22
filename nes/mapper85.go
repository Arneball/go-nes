package nes

import "encoding/gob"

// Mapper85 is Konami's VRC7: three switchable 8 KiB PRG banks, eight 1 KiB
// CHR banks, mirroring control, the VRC IRQ counter and an FM sound chip.
// The VRC7a (Lagrange Point) selects the second register of each pair
// with A4 ($x010), the VRC7b (Tiny Toon Adventures 2) with A3 ($x008),
// and has no sound.
// https://www.nesdev.org/wiki/VRC7
type Mapper85 struct {
	board
	lines [2]uint // CPU address lines that select the second register
	s     vrc7State
}

// vrc7State is the VRC7's registers, for save states (exported for gob).
type vrc7State struct {
	PRG     [3]byte
	CHR     [8]byte
	Control byte // $E000: bits 0-1 mirroring, 6 sound off, 7 PRG RAM enable
	IRQ     vrcIRQ
	Audio   vrc7Audio
}

func NewMapper85(console *Console) Mapper {
	cart := console.Cartridge
	m := &Mapper85{board: newBoard(console)}
	switch {
	case cart.NES2 && cart.Submapper == 1:
		m.lines = [2]uint{3, 3}
	case cart.NES2 && cart.Submapper == 2:
		m.lines = [2]uint{4, 4}
	default:
		m.lines = [2]uint{3, 4}
	}
	m.s.Audio = newVRC7Audio()
	m.update()
	return m
}

func (m *Mapper85) Save(encoder *gob.Encoder) error {
	m.board.Save(encoder)
	return encoder.Encode(m.s)
}

func (m *Mapper85) Load(decoder *gob.Decoder) error {
	m.board.Load(decoder)
	// gob leaves out zero fields: start from a clean state
	m.s = vrc7State{}
	err := decoder.Decode(&m.s)
	m.update()
	return err
}

func (m *Mapper85) update() {
	s := &m.s
	for i, bank := range s.PRG {
		m.setPRG8(i, int(bank&0x3F))
	}
	m.setPRG8(3, -1)
	for i, bank := range s.CHR {
		m.setCHR1(i, int(bank))
	}
	m.setMirror([4]byte{MirrorVertical, MirrorHorizontal, MirrorSingle0, MirrorSingle1}[s.Control&3])
	ram := s.Control&0x80 != 0
	m.setWRAMEnabled(ram, ram)
	s.Audio.Silenced = s.Control&0x40 != 0
}

func (m *Mapper85) Write(address uint16, value byte) {
	if address < 0x8000 {
		m.board.Write(address, value)
		return
	}
	s := &m.s
	second := (address>>m.lines[0] | address>>m.lines[1]) & 1
	switch address & 0xF000 {
	case 0x8000:
		s.PRG[second] = value
	case 0x9000:
		switch {
		case address&0x20 != 0: // $9030: sound data
			if !s.Audio.Silenced {
				s.Audio.write(value)
			}
			return
		case second != 0: // $9010: sound register select
			if !s.Audio.Silenced {
				s.Audio.Select = value
			}
			return
		default:
			s.PRG[2] = value
		}
	case 0xA000, 0xB000, 0xC000, 0xD000:
		s.CHR[int(address>>12-0xA)*2+int(second)] = value
	case 0xE000:
		if second != 0 {
			s.IRQ.Latch = value
			return
		}
		if value&0x40 != 0 && s.Control&0x40 == 0 {
			s.Audio.reset() // setting bit 6 silences and clears the sound
		}
		s.Control = value
	case 0xF000:
		s.IRQ.write(m.console.CPU, second+1, value) // control, acknowledge
		return
	}
	m.update()
}

func (m *Mapper85) cpuCycle() {
	m.s.IRQ.clock(m.console.CPU)
	m.s.Audio.clock()
}

func (m *Mapper85) audioOutput() float32 {
	return m.s.Audio.Output
}
