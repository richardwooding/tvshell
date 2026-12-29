// Package cec implements an HDMI-CEC playback device on top of the Linux
// kernel CEC framework (/dev/cecN) in pure Go: no libcec, no cgo.
//
// The protocol logic (Device) is OS-independent and talks to a Transport; the
// Linux transport lives in adapter_linux.go.
package cec

import (
	"errors"
	"fmt"
)

// ErrUnsupported is returned on platforms without the Linux CEC framework.
var ErrUnsupported = errors.New("cec: only supported on Linux")

// LogicalAddr is a CEC logical address (0-15).
type LogicalAddr uint8

const (
	AddrTV           LogicalAddr = 0
	AddrPlayback1    LogicalAddr = 4
	AddrUnregistered LogicalAddr = 15
	AddrBroadcast    LogicalAddr = 15
)

// PhysAddr is a CEC physical address such as 1.0.0.0 encoded as 0x1000.
type PhysAddr uint16

// InvalidPhysAddr is reported while no HDMI sink is connected.
const InvalidPhysAddr PhysAddr = 0xffff

func (p PhysAddr) String() string {
	return fmt.Sprintf("%d.%d.%d.%d", p>>12, (p>>8)&0xf, (p>>4)&0xf, p&0xf)
}

// Opcodes used by tvshell (HDMI-CEC 1.4b / 2.0).
const (
	OpFeatureAbort           byte = 0x00
	OpImageViewOn            byte = 0x04
	OpTextViewOn             byte = 0x0d
	OpStandby                byte = 0x36
	OpUserControlPressed     byte = 0x44
	OpUserControlReleased    byte = 0x45
	OpGiveOSDName            byte = 0x46
	OpSetOSDName             byte = 0x47
	OpRoutingChange          byte = 0x80
	OpRoutingInformation     byte = 0x81
	OpActiveSource           byte = 0x82
	OpGivePhysicalAddr       byte = 0x83
	OpReportPhysicalAddr     byte = 0x84
	OpRequestActiveSource    byte = 0x85
	OpSetStreamPath          byte = 0x86
	OpDeviceVendorID         byte = 0x87
	OpGiveDeviceVendorID     byte = 0x8c
	OpMenuRequest            byte = 0x8d
	OpMenuStatus             byte = 0x8e
	OpGiveDevicePowerStatus  byte = 0x8f
	OpReportPowerStatus      byte = 0x90
	OpInactiveSource         byte = 0x9d
	OpCECVersion             byte = 0x9e
	OpGetCECVersion          byte = 0x9f
	OpVendorCommandWithID    byte = 0xa0
	OpReportFeatures         byte = 0xa6
	OpGiveFeatures           byte = 0xa5
	OpAbort                  byte = 0xff
	OpVendorCommand          byte = 0x89
	OpVendorRemoteButtonDown byte = 0x8a
	OpVendorRemoteButtonUp   byte = 0x8b
)

// Feature abort reasons.
const (
	AbortUnrecognized byte = 0x00
	AbortRefused      byte = 0x04
)

// Power status operands.
const (
	PowerOn byte = 0x00
)

// Msg is one CEC frame. A Msg with no Opcode is a poll.
type Msg struct {
	Initiator   LogicalAddr
	Destination LogicalAddr
	Opcode      byte
	HasOpcode   bool
	Operands    []byte
}

// New builds a message with an opcode.
func New(from, to LogicalAddr, opcode byte, operands ...byte) Msg {
	return Msg{Initiator: from, Destination: to, Opcode: opcode, HasOpcode: true, Operands: operands}
}

// Broadcast reports whether the message is addressed to everyone.
func (m Msg) Broadcast() bool { return m.Destination == AddrBroadcast }

// Encode serialises the message to wire bytes (max 16).
func (m Msg) Encode() ([]byte, error) {
	if m.Initiator > 15 || m.Destination > 15 {
		return nil, errors.New("cec: logical address out of range")
	}
	b := []byte{byte(m.Initiator)<<4 | byte(m.Destination)}
	if !m.HasOpcode {
		if len(m.Operands) > 0 {
			return nil, errors.New("cec: operands without opcode")
		}
		return b, nil
	}
	b = append(b, m.Opcode)
	b = append(b, m.Operands...)
	if len(b) > 16 {
		return nil, fmt.Errorf("cec: message too long (%d bytes)", len(b))
	}
	return b, nil
}

// Decode parses wire bytes.
func Decode(b []byte) (Msg, error) {
	if len(b) == 0 {
		return Msg{}, errors.New("cec: empty message")
	}
	if len(b) > 16 {
		return Msg{}, fmt.Errorf("cec: message too long (%d bytes)", len(b))
	}
	m := Msg{Initiator: LogicalAddr(b[0] >> 4), Destination: LogicalAddr(b[0] & 0xf)}
	if len(b) > 1 {
		m.Opcode = b[1]
		m.HasOpcode = true
		if len(b) > 2 {
			m.Operands = append([]byte(nil), b[2:]...)
		}
	}
	return m, nil
}

func (m Msg) String() string {
	if !m.HasOpcode {
		return fmt.Sprintf("%X->%X poll", m.Initiator, m.Destination)
	}
	return fmt.Sprintf("%X->%X op=%02x % x", m.Initiator, m.Destination, m.Opcode, m.Operands)
}

func physOperands(p PhysAddr) []byte { return []byte{byte(p >> 8), byte(p)} }

func physFrom(ops []byte) (PhysAddr, bool) {
	if len(ops) < 2 {
		return 0, false
	}
	return PhysAddr(uint16(ops[0])<<8 | uint16(ops[1])), true
}
