//go:build linux

package cec

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Kernel ABI from include/uapi/linux/cec.h.

type cecMsg struct {
	TxTs          uint64
	RxTs          uint64
	Len           uint32
	Timeout       uint32
	Sequence      uint32
	Flags         uint32
	Msg           [16]byte
	Reply         uint8
	RxStatus      uint8
	TxStatus      uint8
	TxArbLostCnt  uint8
	TxNackCnt     uint8
	TxLowDriveCnt uint8
	TxErrorCnt    uint8
	_             uint8 // pad to the C struct's 8-byte alignment
}

type cecLogAddrs struct {
	LogAddr           [4]uint8
	LogAddrMask       uint16
	CECVersion        uint8
	NumLogAddrs       uint8
	VendorID          uint32
	Flags             uint32
	OSDName           [15]byte
	PrimaryDeviceType [4]uint8
	LogAddrType       [4]uint8
	AllDeviceTypes    [4]uint8
	Features          [4][12]uint8
	_                 [1]byte
}

type cecEvent struct {
	Ts    uint64
	Event uint32
	Flags uint32
	Raw   [16]uint32
}

const (
	cecModeInitiator = 0x1
	cecModeFollower  = 0x1 << 4

	cecLogAddrTypePlayback  = 3
	cecPrimDevtypePlayback  = 4
	cecAllDevtypePlayback   = 0x10
	cecVersion14            = 5
	cecVendorIDNone         = 0xffffffff
	cecLogAddrsFlAllowUnreg = 1 << 0
	cecLogAddrInvalid       = 0xff

	cecEventStateChange = 1
	cecEventLostMsgs    = 2
)

func ioc(dir, nr, size uintptr) uintptr {
	const (
		nrShift   = 0
		typeShift = 8
		sizeShift = 16
		dirShift  = 30
	)
	return dir<<dirShift | uintptr('a')<<typeShift | nr<<nrShift | size<<sizeShift
}

const (
	iocWrite = 1
	iocRead  = 2
)

var (
	cecAdapGPhysAddr = ioc(iocRead, 1, 2)
	cecAdapGLogAddrs = ioc(iocRead, 3, unsafe.Sizeof(cecLogAddrs{}))
	cecAdapSLogAddrs = ioc(iocRead|iocWrite, 4, unsafe.Sizeof(cecLogAddrs{}))
	cecTransmit      = ioc(iocRead|iocWrite, 5, unsafe.Sizeof(cecMsg{}))
	cecReceive       = ioc(iocRead|iocWrite, 6, unsafe.Sizeof(cecMsg{}))
	cecDQEvent       = ioc(iocRead|iocWrite, 7, unsafe.Sizeof(cecEvent{}))
	cecSMode         = ioc(iocWrite, 9, 4)
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

// Adapter is a Linux CEC adapter configured as a playback device.
type Adapter struct {
	f  *os.File
	fd uintptr
	mu sync.Mutex
}

// Open opens a CEC device node (e.g. /dev/cec0) and claims a playback
// logical address with the given OSD name.
func Open(path, osdName string) (*Adapter, error) {
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	a := &Adapter{f: f, fd: f.Fd()}
	mode := uint32(cecModeInitiator | cecModeFollower)
	if err := ioctl(a.fd, cecSMode, unsafe.Pointer(&mode)); err != nil {
		f.Close()
		return nil, fmt.Errorf("cec: set mode: %w", err)
	}
	if err := a.claim(osdName); err != nil {
		f.Close()
		return nil, err
	}
	return a, nil
}

func (a *Adapter) claim(osdName string) error {
	var cur cecLogAddrs
	if err := ioctl(a.fd, cecAdapGLogAddrs, unsafe.Pointer(&cur)); err != nil {
		return fmt.Errorf("cec: get log addrs: %w", err)
	}
	if cur.NumLogAddrs > 0 {
		var clear cecLogAddrs
		if err := ioctl(a.fd, cecAdapSLogAddrs, unsafe.Pointer(&clear)); err != nil {
			return fmt.Errorf("cec: clear log addrs: %w", err)
		}
	}
	la := cecLogAddrs{
		CECVersion:  cecVersion14,
		NumLogAddrs: 1,
		VendorID:    cecVendorIDNone,
		Flags:       cecLogAddrsFlAllowUnreg,
	}
	for i := range la.LogAddr {
		la.LogAddr[i] = cecLogAddrInvalid
	}
	copy(la.OSDName[:14], osdName)
	la.PrimaryDeviceType[0] = cecPrimDevtypePlayback
	la.LogAddrType[0] = cecLogAddrTypePlayback
	la.AllDeviceTypes[0] = cecAllDevtypePlayback
	// Non-blocking fd: the kernel claims the address in the background and
	// reports it with a state-change event.
	if err := ioctl(a.fd, cecAdapSLogAddrs, unsafe.Pointer(&la)); err != nil {
		return fmt.Errorf("cec: set log addrs: %w", err)
	}
	return nil
}

// State reads the current physical and logical address.
func (a *Adapter) State() State {
	s := State{Phys: InvalidPhysAddr, Logical: AddrUnregistered}
	var phys uint16
	if ioctl(a.fd, cecAdapGPhysAddr, unsafe.Pointer(&phys)) == nil {
		s.Phys = PhysAddr(phys)
	}
	var la cecLogAddrs
	if ioctl(a.fd, cecAdapGLogAddrs, unsafe.Pointer(&la)) == nil && la.NumLogAddrs > 0 && la.LogAddr[0] != cecLogAddrInvalid {
		s.Logical = LogicalAddr(la.LogAddr[0])
	}
	return s
}

// Receive implements Transport.
func (a *Adapter) Receive(ctx context.Context) (*Msg, *State, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		fds := []unix.PollFd{{Fd: int32(a.fd), Events: unix.POLLIN | unix.POLLPRI}}
		n, err := unix.Poll(fds, 250)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return nil, nil, err
		}
		if n == 0 {
			continue
		}
		if fds[0].Revents&unix.POLLPRI != 0 {
			var ev cecEvent
			if err := ioctl(a.fd, cecDQEvent, unsafe.Pointer(&ev)); err == nil && ev.Event == cecEventStateChange {
				// state_change: phys_addr (u16) then log_addr_mask (u16).
				raw := make([]byte, 4)
				binary.LittleEndian.PutUint32(raw, ev.Raw[0])
				phys := PhysAddr(binary.LittleEndian.Uint16(raw[0:2]))
				st := a.State()
				st.Phys = phys
				return nil, &st, nil
			}
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			var cm cecMsg
			if err := ioctl(a.fd, cecReceive, unsafe.Pointer(&cm)); err != nil {
				if errors.Is(err, unix.EAGAIN) {
					continue
				}
				return nil, nil, fmt.Errorf("cec: receive: %w", err)
			}
			if cm.Len == 0 || cm.Len > 16 {
				continue
			}
			m, err := Decode(cm.Msg[:cm.Len])
			if err != nil {
				continue
			}
			return &m, nil, nil
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLHUP) != 0 {
			return nil, nil, errors.New("cec: device error")
		}
	}
}

// Transmit implements Transport. It does not wait for the bus acknowledgment.
func (a *Adapter) Transmit(m Msg) error {
	b, err := m.Encode()
	if err != nil {
		return err
	}
	var cm cecMsg
	cm.Len = uint32(len(b))
	copy(cm.Msg[:], b)
	a.mu.Lock()
	defer a.mu.Unlock()
	return ioctl(a.fd, cecTransmit, unsafe.Pointer(&cm))
}

// Close releases the adapter.
func (a *Adapter) Close() error { return a.f.Close() }
