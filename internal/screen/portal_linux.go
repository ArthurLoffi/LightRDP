//go:build linux && cgo

package screen

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"syscall"

	"github.com/godbus/dbus/v5"
)

const (
	portalService       = "org.freedesktop.portal.Desktop"
	portalPath          = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	screenCastInterface = "org.freedesktop.portal.ScreenCast"
	requestInterface    = "org.freedesktop.portal.Request"
	sessionInterface    = "org.freedesktop.portal.Session"

	sourceTypeMonitor   = uint32(1)
	cursorModeEmbedded  = uint32(2)
	portalResponseOK    = uint32(0)
	portalResponseAbort = uint32(1)
)

type screenCast struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
	fd      int
	nodeID  uint32
}

func (s *screenCast) takeFD() int {
	fd := s.fd
	s.fd = -1
	return fd
}

func (s *screenCast) close() {
	if s.fd >= 0 {
		_ = syscall.Close(s.fd)
		s.fd = -1
	}
	if s.session != "" {
		_ = s.conn.Object(portalService, s.session).Call(sessionInterface+".Close", 0).Err
	}
	_ = s.conn.Close()
}

func checkScreenCastPortal() error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return captureUnavailable("no session bus")
	}
	defer func() { _ = conn.Close() }()

	sourceTypes, err := portalProperty(conn, "AvailableSourceTypes")
	if err != nil {
		return captureUnavailable("no screen capture portal")
	}
	if sourceTypes&sourceTypeMonitor == 0 {
		return captureUnavailable("the screen capture portal cannot share monitors")
	}
	return nil
}

func portalProperty(conn *dbus.Conn, name string) (uint32, error) {
	variant, err := conn.Object(portalService, portalPath).GetProperty(screenCastInterface + "." + name)
	if err != nil {
		return 0, err
	}
	value, ok := variant.Value().(uint32)
	if !ok {
		return 0, errors.New("unexpected portal property type")
	}
	return value, nil
}

func openScreenCast(ctx context.Context) (*screenCast, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, captureUnavailable("no session bus")
	}
	stopWatch := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopWatch()

	cast := &screenCast{conn: conn, fd: -1}
	if err := cast.start(ctx); err != nil {
		cast.close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return cast, nil
}

func (s *screenCast) start(ctx context.Context) error {
	results, err := s.request(ctx, "CreateSession", map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant(newPortalToken()),
	})
	if err != nil {
		return err
	}
	var handle string
	if err := results["session_handle"].Store(&handle); err != nil || handle == "" {
		return captureUnavailable("the screen capture portal returned no session")
	}
	s.session = dbus.ObjectPath(handle)

	sourceOptions := map[string]dbus.Variant{
		"types":    dbus.MakeVariant(sourceTypeMonitor),
		"multiple": dbus.MakeVariant(false),
	}
	if cursorModes, err := portalProperty(s.conn, "AvailableCursorModes"); err == nil && cursorModes&cursorModeEmbedded != 0 {
		sourceOptions["cursor_mode"] = dbus.MakeVariant(cursorModeEmbedded)
	}
	if _, err := s.request(ctx, "SelectSources", sourceOptions, s.session); err != nil {
		return err
	}

	results, err = s.request(ctx, "Start", map[string]dbus.Variant{}, s.session, "")
	if err != nil {
		return err
	}
	var streams []struct {
		NodeID     uint32
		Properties map[string]dbus.Variant
	}
	if err := results["streams"].Store(&streams); err != nil || len(streams) == 0 {
		return captureUnavailable("no screen was selected")
	}
	s.nodeID = streams[0].NodeID

	var fd dbus.UnixFD
	call := s.conn.Object(portalService, portalPath).CallWithContext(ctx, screenCastInterface+".OpenPipeWireRemote", 0, s.session, map[string]dbus.Variant{})
	if err := call.Store(&fd); err != nil {
		return captureUnavailable("cannot open the screen stream")
	}
	s.fd = int(fd)
	return nil
}

func (s *screenCast) request(ctx context.Context, method string, options map[string]dbus.Variant, args ...any) (map[string]dbus.Variant, error) {
	token := newPortalToken()
	options["handle_token"] = dbus.MakeVariant(token)
	path := requestPath(s.conn.Names()[0], token)

	signals := make(chan *dbus.Signal, 4)
	s.conn.Signal(signals)
	defer s.conn.RemoveSignal(signals)
	match := []dbus.MatchOption{
		dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(requestInterface),
		dbus.WithMatchMember("Response"),
	}
	if err := s.conn.AddMatchSignalContext(ctx, match...); err != nil {
		return nil, captureUnavailable("cannot reach the screen capture portal")
	}
	defer func() { _ = s.conn.RemoveMatchSignal(match...) }()

	callArgs := append(args, options)
	call := s.conn.Object(portalService, portalPath).CallWithContext(ctx, screenCastInterface+"."+method, 0, callArgs...)
	if call.Err != nil {
		return nil, captureUnavailable(fmt.Sprintf("screen capture portal %s failed", method))
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case signal, ok := <-signals:
			if !ok {
				return nil, captureUnavailable("the session bus closed")
			}
			if signal.Path != path || signal.Name != requestInterface+".Response" {
				continue
			}
			return portalResponse(signal)
		}
	}
}

func portalResponse(signal *dbus.Signal) (map[string]dbus.Variant, error) {
	if len(signal.Body) != 2 {
		return nil, captureUnavailable("unexpected screen capture portal response")
	}
	code, ok := signal.Body[0].(uint32)
	results, resultsOK := signal.Body[1].(map[string]dbus.Variant)
	if !ok || !resultsOK {
		return nil, captureUnavailable("unexpected screen capture portal response")
	}
	switch code {
	case portalResponseOK:
		return results, nil
	case portalResponseAbort:
		return nil, captureUnavailable("screen sharing was cancelled")
	default:
		return nil, captureUnavailable("the screen capture portal refused the request")
	}
}

func requestPath(uniqueName, token string) dbus.ObjectPath {
	sender := strings.ReplaceAll(strings.TrimPrefix(uniqueName, ":"), ".", "_")
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)
}

func newPortalToken() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "lightrdp_" + hex.EncodeToString(b)
}
