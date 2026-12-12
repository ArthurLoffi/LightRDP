package client

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"LightRDP/internal/fingerprint"
	"LightRDP/internal/privatefile"
)

var KnownServersFile = filepath.Join("known_servers", "servers")

const (
	knownServersPinType = "sha256"
	TrustedAuthorityPin = "ca"
)

type KnownServers struct {
	path      string
	addresses []string
	pins      map[string]string
}

type knownServersError struct {
	action string
	file   string
	err    error
}

func (e *knownServersError) Error() string {
	return fmt.Sprintf("known servers: %s %s: %v", e.action, e.file, e.err)
}

func (e *knownServersError) Unwrap() error {
	return e.err
}

type knownServersEntryError struct {
	file string
	line int
}

func (e *knownServersEntryError) Error() string {
	return fmt.Sprintf("known servers: %s line %d: invalid entry", e.file, e.line)
}

func LoadKnownServers(path string) (*KnownServers, error) {
	known := &KnownServers{path: path, pins: map[string]string{}}

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return known, nil
	}
	if err != nil {
		return nil, &knownServersError{action: "read", file: path, err: err}
	}

	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		address, pin, ok := parseKnownServerLine(line)
		if !ok {
			return nil, &knownServersEntryError{file: path, line: i + 1}
		}
		if _, duplicate := known.pins[address]; duplicate {
			return nil, &knownServersEntryError{file: path, line: i + 1}
		}
		known.addresses = append(known.addresses, address)
		known.pins[address] = pin
	}
	return known, nil
}

func parseKnownServerLine(line string) (string, string, bool) {
	fields := strings.Split(line, " ")
	var pin string
	switch {
	case len(fields) == 2 && fields[1] == TrustedAuthorityPin:
		pin = TrustedAuthorityPin
	case len(fields) == 3 && fields[1] == knownServersPinType && fingerprint.IsValid(fields[2]):
		pin = fields[2]
	default:
		return "", "", false
	}
	host, port, err := net.SplitHostPort(fields[0])
	if err != nil || host == "" || port == "" || net.JoinHostPort(strings.ToLower(host), port) != fields[0] {
		return "", "", false
	}
	return fields[0], pin, true
}

func (k *KnownServers) Find(address string) (string, bool) {
	pin, ok := k.pins[address]
	return pin, ok
}

func (k *KnownServers) Save(address, pin string) error {
	if _, ok := k.pins[address]; !ok {
		k.addresses = append(k.addresses, address)
	}
	k.pins[address] = pin

	var content strings.Builder
	for _, known := range k.addresses {
		if k.pins[known] == TrustedAuthorityPin {
			fmt.Fprintf(&content, "%s %s\n", known, TrustedAuthorityPin)
			continue
		}
		fmt.Fprintf(&content, "%s %s %s\n", known, knownServersPinType, k.pins[known])
	}

	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return &knownServersError{action: "write", file: k.path, err: err}
	}
	temporary := k.path + ".tmp-" + rand.Text()[:8]
	file, err := privatefile.Create(temporary)
	if err != nil {
		return &knownServersError{action: "write", file: k.path, err: err}
	}
	_, writeErr := file.WriteString(content.String())
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		_ = os.Remove(temporary)
		return &knownServersError{action: "write", file: k.path, err: err}
	}
	if err := os.Rename(temporary, k.path); err != nil {
		_ = os.Remove(temporary)
		return &knownServersError{action: "write", file: k.path, err: err}
	}
	return nil
}

func ServerAddress(serverURL string) (string, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return "", err
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("no host in %s", serverURL)
	}
	port := u.Port()
	if port == "" {
		port = defaultPort(strings.ToLower(u.Scheme))
	}
	return net.JoinHostPort(host, port), nil
}

func defaultPort(scheme string) string {
	if scheme == "ws" || scheme == "http" {
		return "80"
	}
	return "443"
}
