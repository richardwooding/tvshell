//go:build linux

package splash

// A minimal Wayland client: just enough of the core protocol and xdg-shell
// to show one full-screen picture from shared memory. Written by hand so
// the splash needs no libraries; tvshelld is already in memory when the
// kiosk starts, so showing it costs no SD card reads.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

type conn struct {
	c      *net.UnixConn
	nextID uint32
	buf    []byte // unread input
}

func dial() (*conn, error) {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		name = "wayland-0"
	}
	path := name
	if !filepath.IsAbs(name) {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return nil, errors.New("XDG_RUNTIME_DIR not set")
		}
		path = filepath.Join(dir, name)
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	return &conn{c: c, nextID: 2}, nil // 1 is wl_display
}

func (w *conn) newID() uint32 {
	id := w.nextID
	w.nextID++
	return id
}

// msg builds a request: object, opcode and arguments, each a uint32,
// int32 or string. An fd, if given, goes as ancillary data.
func (w *conn) send(obj uint32, op uint16, fd int, args ...any) error {
	body := make([]byte, 0, 32)
	for _, a := range args {
		switch v := a.(type) {
		case uint32:
			body = binary.LittleEndian.AppendUint32(body, v)
		case int32:
			body = binary.LittleEndian.AppendUint32(body, uint32(v))
		case string:
			n := len(v) + 1
			body = binary.LittleEndian.AppendUint32(body, uint32(n))
			body = append(body, v...)
			body = append(body, 0)
			for len(body)%4 != 0 {
				body = append(body, 0)
			}
		default:
			return fmt.Errorf("wayland: unsupported argument %T", a)
		}
	}
	msg := binary.LittleEndian.AppendUint32(nil, obj)
	msg = binary.LittleEndian.AppendUint32(msg, uint32(8+len(body))<<16|uint32(op))
	msg = append(msg, body...)
	var oob []byte
	if fd >= 0 {
		oob = unix.UnixRights(fd)
	}
	_, _, err := w.c.WriteMsgUnix(msg, oob, nil)
	return err
}

type event struct {
	obj  uint32
	op   uint16
	args []byte
}

func (e event) u32(i int) uint32 { return binary.LittleEndian.Uint32(e.args[4*i:]) }

func (e event) str(i int) string {
	// Only valid when every argument before i is 4 bytes wide.
	off := 4 * i
	n := int(binary.LittleEndian.Uint32(e.args[off:]))
	if n == 0 || off+4+n > len(e.args) {
		return ""
	}
	return string(e.args[off+4 : off+4+n-1])
}

// next reads one event, waiting until deadline.
func (w *conn) next(deadline time.Time) (event, error) {
	for {
		if len(w.buf) >= 8 {
			size := int(binary.LittleEndian.Uint32(w.buf[4:]) >> 16)
			if size < 8 {
				return event{}, errors.New("wayland: bad message size")
			}
			if len(w.buf) >= size {
				e := event{
					obj:  binary.LittleEndian.Uint32(w.buf),
					op:   uint16(binary.LittleEndian.Uint32(w.buf[4:])),
					args: append([]byte(nil), w.buf[8:size]...),
				}
				w.buf = w.buf[size:]
				return e, nil
			}
		}
		if err := w.c.SetReadDeadline(deadline); err != nil {
			return event{}, err
		}
		p := make([]byte, 4096)
		oob := make([]byte, 64)
		n, oobn, _, _, err := w.c.ReadMsgUnix(p, oob)
		if oobn > 0 {
			if msgs, perr := unix.ParseSocketControlMessage(oob[:oobn]); perr == nil {
				for _, m := range msgs {
					if fds, ferr := unix.ParseUnixRights(&m); ferr == nil {
						for _, fd := range fds {
							_ = unix.Close(fd)
						}
					}
				}
			}
		}
		if n > 0 {
			w.buf = append(w.buf, p[:n]...)
			continue
		}
		if err != nil {
			return event{}, err
		}
	}
}

// Interface opcodes used (from wayland.xml and xdg-shell.xml).
const (
	displayGetRegistry = 1
	registryBind       = 0

	compositorCreateSurface = 0
	shmCreatePool           = 0
	poolCreateBuffer        = 0

	surfaceAttach = 1
	surfaceDamage = 2
	surfaceCommit = 6

	wmBaseGetXdgSurface = 2
	wmBasePong          = 3
	xdgSurfaceGetTop    = 1
	xdgSurfaceAckConfig = 4
	toplevelSetTitle    = 2
	toplevelSetAppID    = 3
	toplevelSetFullscr  = 11

	formatXRGB8888 = 1
)

// window is a mapped full-screen toplevel showing an XRGB image.
type window struct {
	w                                         *conn
	compositor, shm, wmBase                   uint32
	surface, xdgSurface, toplevel, pool, buff uint32
	width, height                             int
}

// open connects, maps a full-screen window and returns once it has been
// configured, with the size the compositor gave it.
func open(deadline time.Time) (*window, error) {
	w, err := dial()
	if err != nil {
		return nil, err
	}
	win := &window{w: w}
	registry := w.newID()
	if err := w.send(1, displayGetRegistry, -1, registry); err != nil {
		return nil, err
	}
	// Globals arrive first; bind the three we need as they are announced.
	for win.compositor == 0 || win.shm == 0 || win.wmBase == 0 {
		e, err := w.next(deadline)
		if err != nil {
			return nil, fmt.Errorf("wayland globals: %w", err)
		}
		if err := win.common(e); err != nil {
			return nil, err
		}
		if e.obj != registry || e.op != 0 { // wl_registry.global
			continue
		}
		name, iface := e.u32(0), e.str(1)
		bind := func(version uint32) (uint32, error) {
			id := w.newID()
			return id, w.send(registry, registryBind, -1, name, iface, version, id)
		}
		switch iface {
		case "wl_compositor":
			win.compositor, err = bind(4)
		case "wl_shm":
			win.shm, err = bind(1)
		case "xdg_wm_base":
			win.wmBase, err = bind(1)
		}
		if err != nil {
			return nil, err
		}
	}
	win.surface = w.newID()
	win.xdgSurface = w.newID()
	win.toplevel = w.newID()
	for _, req := range []struct {
		obj  uint32
		op   uint16
		args []any
	}{
		{win.compositor, compositorCreateSurface, []any{win.surface}},
		{win.wmBase, wmBaseGetXdgSurface, []any{win.xdgSurface, win.surface}},
		{win.xdgSurface, xdgSurfaceGetTop, []any{win.toplevel}},
		{win.toplevel, toplevelSetTitle, []any{"tvshell"}},
		{win.toplevel, toplevelSetAppID, []any{"tvshell-splash"}},
		{win.toplevel, toplevelSetFullscr, []any{uint32(0)}},
		{win.surface, surfaceCommit, nil},
	} {
		if err := w.send(req.obj, req.op, -1, req.args...); err != nil {
			return nil, err
		}
	}
	// Wait for the first configure: the toplevel's size, then the
	// xdg_surface configure that must be acknowledged.
	for {
		e, err := w.next(deadline)
		if err != nil {
			return nil, fmt.Errorf("wayland configure: %w", err)
		}
		if err := win.common(e); err != nil {
			return nil, err
		}
		switch {
		case e.obj == win.toplevel && e.op == 0 && len(e.args) >= 8:
			win.width, win.height = int(int32(e.u32(0))), int(int32(e.u32(1)))
		case e.obj == win.xdgSurface && e.op == 0:
			if err := w.send(win.xdgSurface, xdgSurfaceAckConfig, -1, e.u32(0)); err != nil {
				return nil, err
			}
			if win.width <= 0 || win.height <= 0 {
				win.width, win.height = 1920, 1080
			}
			return win, nil
		}
	}
}

// common handles events any state must: errors and pings.
func (win *window) common(e event) error {
	switch {
	case e.obj == 1 && e.op == 0: // wl_display.error
		return fmt.Errorf("wayland error %d on object %d: %s", e.u32(1), e.u32(0), e.str(2))
	case win.wmBase != 0 && e.obj == win.wmBase && e.op == 0: // ping
		return win.w.send(win.wmBase, wmBasePong, -1, e.u32(0))
	}
	return nil
}

// show puts XRGB8888 pixels (width*height*4 bytes, the window's size) on
// screen.
func (win *window) show(pixels []byte) error {
	w := win.w
	size := len(pixels)
	fd, err := unix.MemfdCreate("tvshell-splash", unix.MFD_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		return err
	}
	mem, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	copy(mem, pixels)
	_ = unix.Munmap(mem)
	win.pool = w.newID()
	win.buff = w.newID()
	if err := w.send(win.shm, shmCreatePool, fd, win.pool, int32(size)); err != nil {
		return err
	}
	if err := w.send(win.pool, poolCreateBuffer, -1, win.buff, int32(0), int32(win.width), int32(win.height), int32(win.width*4), uint32(formatXRGB8888)); err != nil {
		return err
	}
	if err := w.send(win.surface, surfaceAttach, -1, win.buff, int32(0), int32(0)); err != nil {
		return err
	}
	if err := w.send(win.surface, surfaceDamage, -1, int32(0), int32(0), int32(win.width), int32(win.height)); err != nil {
		return err
	}
	return w.send(win.surface, surfaceCommit, -1)
}

// serve answers pings and resizes until done is closed or the
// compositor goes away.
func (win *window) serve(done <-chan struct{}, draw func(w, h int) []byte) error {
	for {
		select {
		case <-done:
			return nil
		default:
		}
		e, err := win.w.next(time.Now().Add(250 * time.Millisecond))
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if err := win.common(e); err != nil {
			return err
		}
		switch {
		case e.obj == win.toplevel && e.op == 1: // close
			return nil
		case e.obj == win.toplevel && e.op == 0 && len(e.args) >= 8:
			if wd, ht := int(int32(e.u32(0))), int(int32(e.u32(1))); wd > 0 && ht > 0 && (wd != win.width || ht != win.height) {
				win.width, win.height = wd, ht
			}
		case e.obj == win.xdgSurface && e.op == 0:
			if err := win.w.send(win.xdgSurface, xdgSurfaceAckConfig, -1, e.u32(0)); err != nil {
				return err
			}
			if err := win.show(draw(win.width, win.height)); err != nil {
				return err
			}
		}
	}
}

func (win *window) close() { _ = win.w.c.Close() }
