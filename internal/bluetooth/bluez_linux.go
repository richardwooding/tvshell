//go:build linux

package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	bluez        = "org.bluez"
	ifAdapter    = "org.bluez.Adapter1"
	ifDevice     = "org.bluez.Device1"
	ifAgentMgr   = "org.bluez.AgentManager1"
	ifAgent      = "org.bluez.Agent1"
	agentPath    = dbus.ObjectPath("/io/github/richardwooding/tvshell/agent")
	agentCaps    = "NoInputNoOutput" // a TV can't show or type a PIN
	pairWindow   = 2 * time.Minute   // how long after a search pairing requests are accepted
	pairTimeout  = 45 * time.Second
	powerOnTries = 20
)

// Manager talks to BlueZ on the system bus.
type Manager struct {
	conn    *dbus.Conn
	log     *slog.Logger
	adapter dbus.ObjectPath

	mu        sync.Mutex
	scanUntil time.Time
	pairUntil time.Time
	stopScan  *time.Timer
	pairing   map[string]bool // address -> pairing in progress
}

type objects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

// Open connects to BlueZ and finds the first adapter. It returns
// ErrUnavailable when there's no BlueZ or no adapter.
func Open(log *slog.Logger) (*Manager, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	m := &Manager{conn: conn, log: log, pairing: map[string]bool{}}
	objs, err := m.objects()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	for path, ifs := range objs {
		if _, ok := ifs[ifAdapter]; ok && (m.adapter == "" || path < m.adapter) {
			m.adapter = path // the lowest (hci0) if there are several
		}
	}
	if m.adapter == "" {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: no adapter", ErrUnavailable)
	}
	if err := conn.Export(&agent{m: m}, agentPath, ifAgent); err != nil {
		_ = conn.Close()
		return nil, err
	}
	m.registerAgent()
	return m, nil
}

// Close disconnects from BlueZ.
func (m *Manager) Close() error { return m.conn.Close() }

// registerAgent (re)registers tvshell's pairing agent. BlueZ forgets it if
// bluetoothd restarts, so this runs before every search and pairing.
func (m *Manager) registerAgent() {
	mgr := m.conn.Object(bluez, "/org/bluez")
	err := mgr.Call(ifAgentMgr+".RegisterAgent", 0, agentPath, agentCaps).Err
	if err != nil && !isBluezError(err, "AlreadyExists") {
		m.log.Warn("bluetooth: register agent", "err", err)
		return
	}
	if err := mgr.Call(ifAgentMgr+".RequestDefaultAgent", 0, agentPath).Err; err != nil {
		m.log.Debug("bluetooth: default agent", "err", err)
	}
}

func (m *Manager) objects() (objects, error) {
	var objs objects
	err := m.conn.Object(bluez, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs)
	return objs, err
}

func str(props map[string]dbus.Variant, k string) string {
	s, _ := props[k].Value().(string)
	return s
}

func boolean(props map[string]dbus.Variant, k string) bool {
	b, _ := props[k].Value().(bool)
	return b
}

// Status returns the adapter state and the devices worth showing.
func (m *Manager) Status() (Status, error) {
	objs, err := m.objects()
	if err != nil {
		return Status{}, err
	}
	ad, ok := objs[m.adapter][ifAdapter]
	if !ok {
		return Status{}, ErrUnavailable
	}
	m.mu.Lock()
	scanning := time.Now().Before(m.scanUntil)
	pairing := make(map[string]bool, len(m.pairing))
	for k, v := range m.pairing {
		pairing[k] = v
	}
	m.mu.Unlock()

	st := Status{Available: true, Powered: boolean(ad, "Powered"), Devices: []Device{}}
	st.Scanning = scanning && boolean(ad, "Discovering")
	prefix := string(m.adapter) + "/"
	for path, ifs := range objs {
		p, ok := ifs[ifDevice]
		if !ok || !strings.HasPrefix(string(path), prefix) {
			continue
		}
		addr := str(p, "Address")
		name := str(p, "Alias") // the name, or the address if it has none
		d := Device{
			Address: addr, Name: name, Kind: kindOf(str(p, "Icon")),
			Paired: boolean(p, "Paired"), Connected: boolean(p, "Connected"),
			Pairing: pairing[addr],
		}
		if !show(d, str(p, "Name") != "") {
			continue
		}
		if d.Connected {
			d.Battery = batteryFor(addr)
		}
		st.Devices = append(st.Devices, d)
	}
	sortDevices(st.Devices)
	return st, nil
}

// powerOn lifts a soft block on the radio and powers the adapter on.
func (m *Manager) powerOn() error {
	if bluetoothBlocked() {
		f, err := os.OpenFile("/dev/rfkill", os.O_WRONLY, 0)
		if err != nil {
			return fmt.Errorf("bluetooth is switched off and can't be switched on: %w", err)
		}
		_, err = f.Write(rfkillUnblockBluetooth)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("switch bluetooth on: %w", err)
		}
		m.log.Info("bluetooth: radio switched on")
	}
	ad := m.conn.Object(bluez, m.adapter)
	var err error
	for range powerOnTries { // BlueZ takes a moment to notice the unblock
		if err = ad.SetProperty(ifAdapter+".Powered", dbus.MakeVariant(true)); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("power bluetooth on: %w", err)
}

// Scan searches for devices for d, and accepts pairing requests until a
// while after.
func (m *Manager) Scan(d time.Duration) error {
	m.registerAgent()
	if err := m.powerOn(); err != nil {
		return err
	}
	ad := m.conn.Object(bluez, m.adapter)
	filter := map[string]dbus.Variant{"Transport": dbus.MakeVariant("auto")}
	if err := ad.Call(ifAdapter+".SetDiscoveryFilter", 0, filter).Err; err != nil {
		m.log.Debug("bluetooth: discovery filter", "err", err)
	}
	if err := ad.Call(ifAdapter+".StartDiscovery", 0).Err; err != nil && !isBluezError(err, "InProgress") {
		return fmt.Errorf("search for devices: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.scanUntil = now.Add(d)
	m.openWindowLocked(now.Add(d + pairWindow))
	if m.stopScan != nil {
		m.stopScan.Stop()
	}
	m.stopScan = time.AfterFunc(d, m.stopDiscovery)
	m.log.Info("bluetooth: searching", "for", d)
	return nil
}

func (m *Manager) openWindowLocked(until time.Time) {
	if until.After(m.pairUntil) {
		m.pairUntil = until
	}
}

func (m *Manager) stopDiscovery() {
	err := m.conn.Object(bluez, m.adapter).Call(ifAdapter+".StopDiscovery", 0).Err
	if err != nil && !isBluezError(err, "NotReady") && !isBluezError(err, "Failed") {
		m.log.Debug("bluetooth: stop discovery", "err", err)
	}
	m.mu.Lock()
	m.scanUntil = time.Time{}
	m.mu.Unlock()
}

// windowOpen reports whether pairing requests are being accepted.
func (m *Manager) windowOpen() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Now().Before(m.pairUntil)
}

func (m *Manager) devicePath(addr string) (dbus.ObjectPath, error) {
	objs, err := m.objects()
	if err != nil {
		return "", err
	}
	prefix := string(m.adapter) + "/"
	for path, ifs := range objs {
		if p, ok := ifs[ifDevice]; ok && strings.HasPrefix(string(path), prefix) && str(p, "Address") == addr {
			return path, nil
		}
	}
	return "", ErrNoDevice
}

// Pair pairs with, trusts and connects a device found by Scan.
func (m *Manager) Pair(ctx context.Context, addr string) error {
	path, err := m.devicePath(addr)
	if err != nil {
		return err
	}
	m.registerAgent()
	m.mu.Lock()
	if m.pairing[addr] {
		m.mu.Unlock()
		return errors.New("already pairing with this device")
	}
	m.pairing[addr] = true
	m.openWindowLocked(time.Now().Add(pairWindow))
	searching := time.Now().Before(m.scanUntil)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.pairing, addr)
		m.mu.Unlock()
	}()
	// Searching while pairing makes pairing unreliable on many adapters.
	if searching {
		m.mu.Lock()
		if m.stopScan != nil {
			m.stopScan.Stop()
		}
		m.mu.Unlock()
		m.stopDiscovery()
	}

	ctx, cancel := context.WithTimeout(ctx, pairTimeout)
	defer cancel()
	dev := m.conn.Object(bluez, path)
	if err := dev.CallWithContext(ctx, ifDevice+".Pair", 0).Err; err != nil && !isBluezError(err, "AlreadyExists") {
		m.log.Info("bluetooth: pairing failed", "device", addr, "err", err)
		return pairError(err)
	}
	if err := dev.SetProperty(ifDevice+".Trusted", dbus.MakeVariant(true)); err != nil {
		return fmt.Errorf("paired, but couldn't trust it (it may not reconnect by itself): %w", err)
	}
	err = dev.CallWithContext(ctx, ifDevice+".Connect", 0).Err
	if err != nil && !isBluezError(err, "AlreadyConnected") && !isBluezError(err, "InProgress") {
		m.log.Info("bluetooth: paired but not connected", "device", addr, "err", err)
		return fmt.Errorf("paired, but couldn't connect: press the controller's PS or Home button to connect it (%v)", err)
	}
	m.log.Info("bluetooth: paired", "device", addr)
	return nil
}

// Forget unpairs a device and removes it from BlueZ.
func (m *Manager) Forget(addr string) error {
	path, err := m.devicePath(addr)
	if err != nil {
		return err
	}
	if err := m.conn.Object(bluez, m.adapter).Call(ifAdapter+".RemoveDevice", 0, path).Err; err != nil {
		return fmt.Errorf("forget device: %w", err)
	}
	m.log.Info("bluetooth: forgot device", "device", addr)
	return nil
}

func isBluezError(err error, name string) bool {
	var de dbus.Error
	if errors.As(err, &de) {
		return de.Name == "org.bluez.Error."+name
	}
	var dp *dbus.Error
	return errors.As(err, &dp) && dp.Name == "org.bluez.Error."+name
}

// pairError turns BlueZ's errors into advice.
func pairError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("pairing timed out: put the controller in pairing mode again and retry")
	case isBluezError(err, "AuthenticationFailed"), isBluezError(err, "AuthenticationRejected"):
		return errors.New("the device refused to pair: put it in pairing mode again and retry")
	case isBluezError(err, "AuthenticationCanceled"), isBluezError(err, "AuthenticationTimeout"):
		return errors.New("pairing was cancelled: put the device in pairing mode again and retry")
	case isBluezError(err, "ConnectionAttemptFailed"), isBluezError(err, "Failed"):
		return fmt.Errorf("couldn't reach the device: make sure it's still in pairing mode and close to the TV (%v)", err)
	}
	return fmt.Errorf("pairing failed: %w", err)
}

// agent is tvshell's BlueZ pairing agent. A TV can't show or type a PIN,
// so it answers "yes" to pairing, but only while a pairing window opened
// from the admin is open: outside it, nearby devices can't pair.
type agent struct{ m *Manager }

var errRejected = dbus.NewError("org.bluez.Error.Rejected", nil)

func (a *agent) allow() *dbus.Error {
	if a.m.windowOpen() {
		return nil
	}
	return errRejected
}

func (a *agent) Release() *dbus.Error { return nil }
func (a *agent) Cancel() *dbus.Error  { return nil }

// RequestPinCode answers legacy PIN pairing with the common default.
func (a *agent) RequestPinCode(dbus.ObjectPath) (string, *dbus.Error) {
	if err := a.allow(); err != nil {
		return "", err
	}
	return "0000", nil
}

func (a *agent) DisplayPinCode(dbus.ObjectPath, string) *dbus.Error { return a.allow() }

// RequestPasskey can't be answered: it needs a number typed on the TV.
func (a *agent) RequestPasskey(dbus.ObjectPath) (uint32, *dbus.Error) { return 0, errRejected }

func (a *agent) DisplayPasskey(dbus.ObjectPath, uint32, uint16) *dbus.Error { return nil }
func (a *agent) RequestConfirmation(dbus.ObjectPath, uint32) *dbus.Error    { return a.allow() }
func (a *agent) RequestAuthorization(dbus.ObjectPath) *dbus.Error           { return a.allow() }

// AuthorizeService is only asked about untrusted devices; trusted
// (paired by tvshell) ones connect without asking.
func (a *agent) AuthorizeService(dbus.ObjectPath, string) *dbus.Error { return a.allow() }
