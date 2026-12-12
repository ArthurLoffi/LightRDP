package server

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestValidateListenConfigAutoCertificate(t *testing.T) {
	const combined = "--auto-cert cannot be used with --cert or --key"
	const needsHost = "--auto-cert requires --cert-host when --bind is :: or 0.0.0.0"
	const badHost = "--cert-host must be an IP address or a host name"
	const needsAuto = "--cert-host requires --auto-cert"

	cases := []struct {
		cfg  ListenConfig
		want string
	}{
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true}, ""},
		{ListenConfig{Bind: "127.0.0.1", AutoCert: true}, ""},
		{ListenConfig{Bind: "fd00::10", AutoCert: true}, ""},
		{ListenConfig{Bind: "server.lan", AutoCert: true}, ""},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "192.168.0.10", CertHostSet: true}, ""},
		{ListenConfig{Bind: "::", AutoCert: true, CertHost: "server.lan"}, ""},
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true, CertHost: "server.lan"}, ""},
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true, CertFile: "server.crt", KeyFile: "server.key"}, combined},
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true, CertFile: "server.crt"}, combined},
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true, KeyFile: "server.key"}, combined},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true}, needsHost},
		{ListenConfig{Bind: "::", AutoCert: true}, needsHost},
		{ListenConfig{Bind: "", AutoCert: true}, needsHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "0.0.0.0"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "::"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "bad host"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "-bad.lan"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "server..lan"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: "[::1]"}, badHost},
		{ListenConfig{Bind: "0.0.0.0", AutoCert: true, CertHost: strings.Repeat("a", 64) + ".lan"}, badHost},
		{ListenConfig{Bind: "192.168.0.10", AutoCert: true, CertHostSet: true}, badHost},
		{ListenConfig{Bind: "127.0.0.1", CertHostSet: true}, needsAuto},
		{ListenConfig{Bind: "192.168.0.10", CertHost: "192.168.0.10", CertHostSet: true}, needsAuto},
		{ListenConfig{Bind: "192.168.0.10", CertHost: "192.168.0.10", CertFile: "server.crt", KeyFile: "server.key"}, needsAuto},
	}

	for _, c := range cases {
		err := ValidateListenConfig(c.cfg)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Fatalf("Expected ValidateListenConfig(%+v) = %q, got: %q", c.cfg, c.want, got)
		}
	}
}

func TestAutoCertificateHost(t *testing.T) {
	if got := AutoCertificateHost("192.168.0.10", ""); got != "192.168.0.10" {
		t.Fatalf("Expected --bind address, got: %q", got)
	}
	if got := AutoCertificateHost("0.0.0.0", "server.lan"); got != "server.lan" {
		t.Fatalf("Expected --cert-host, got: %q", got)
	}
}

func listenUntilPortError(t *testing.T, cfg ListenConfig) (string, error) {
	t.Helper()

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Expected listener, got: %v", err)
	}
	t.Cleanup(func() { _ = busy.Close() })
	cfg.Port = busy.Addr().(*net.TCPAddr).Port

	stderr := captureStderr(t)
	result := make(chan error, 1)
	go func() { result <- Listen(cfg) }()

	select {
	case err := <-result:
		return readCaptured(t, stderr), err
	case <-time.After(testTimeout):
		t.Fatal("Expected Listen to fail on the busy port before timeout")
		return "", nil
	}
}

func TestListenWithAutoCertificateLogsCertificate(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cfg := ListenConfig{Bind: "127.0.0.1", AutoCert: true}

	first, err := listenUntilPortError(t, cfg)
	var stopped *StoppedError
	if !errors.As(err, &stopped) {
		t.Fatalf("Expected StoppedError from the busy port, got: %v", err)
	}

	auto, err := LoadOrCreateCertificate(dir, "127.0.0.1", time.Now())
	if err != nil || auto.Created {
		t.Fatalf("Expected the certificate created by Listen to be reused, got: %+v, %v", auto, err)
	}
	keyPEM := readFile(t, auto.KeyFile)

	wantFields := []string{
		`msg="created TLS certificate"`,
		"cert=" + auto.CertFile,
		"sha256=" + auto.Fingerprint,
		"expires=" + auto.NotAfter.UTC().Format("2006-01-02"),
		`msg="copy the certificate (not the key) to every client and pass it with --ca"`,
		"tls=true",
	}
	for _, want := range wantFields {
		if !strings.Contains(first, want) {
			t.Fatalf("Expected %q in the logs, got: %q", want, first)
		}
	}
	assertNoKeyInLogs(t, first, keyPEM)

	second, _ := listenUntilPortError(t, cfg)
	if !strings.Contains(second, `msg="using TLS certificate"`) || !strings.Contains(second, "sha256="+auto.Fingerprint) {
		t.Fatalf("Expected the same certificate reused, got: %q", second)
	}
	if strings.Contains(second, "created TLS certificate") || strings.Contains(second, "replaced TLS certificate") {
		t.Fatalf("Expected no new certificate on the second start, got: %q", second)
	}
	assertNoKeyInLogs(t, second, keyPEM)
}

func TestListenWithAutoCertificateLogsReplacement(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := LoadOrCreateCertificate(dir, "192.168.0.10", time.Now()); err != nil {
		t.Fatalf("Expected certificate created, got: %v", err)
	}

	out, _ := listenUntilPortError(t, ListenConfig{Bind: "127.0.0.1", AutoCert: true})

	wantFields := []string{
		"level=WARN",
		`msg="replaced TLS certificate: every client needs the new certificate"`,
		`reason="server.crt is not valid for 127.0.0.1"`,
		"backup=",
		`msg="created TLS certificate"`,
	}
	for _, want := range wantFields {
		if !strings.Contains(out, want) {
			t.Fatalf("Expected %q in the logs, got: %q", want, out)
		}
	}
}

func TestListenWithAutoCertificateReturnsFileError(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	makeDirectory(t, dir, AutoCertFileName)

	_, err := listenUntilPortError(t, ListenConfig{Bind: "127.0.0.1", AutoCert: true})

	var stopped *StoppedError
	if err == nil || errors.As(err, &stopped) {
		t.Fatalf("Expected a certificate error before listening, got: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "auto certificate: read ") {
		t.Fatalf("Expected 'auto certificate: read ...', got: %v", err)
	}
}

func assertNoKeyInLogs(t *testing.T, logs string, keyPEM []byte) {
	t.Helper()

	if strings.Contains(logs, "PRIVATE KEY") {
		t.Fatalf("Expected no private key in the logs, got: %q", logs)
	}
	for _, line := range strings.Split(string(keyPEM), "\n") {
		if len(line) > 16 && !strings.HasPrefix(line, "-----") && strings.Contains(logs, line) {
			t.Fatalf("Expected no key content in the logs, got line %q", line)
		}
	}
}
