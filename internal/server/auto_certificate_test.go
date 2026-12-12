package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"LightRDP/internal/transport"
)

var fixedNow = time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)

func readFile(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Expected %s readable, got: %v", path, err)
	}
	return data
}

func makeDirectory(t *testing.T, dir, name string) {
	t.Helper()

	if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatalf("Expected directory %s, got: %v", name, err)
	}
}

func createAutoCertificate(t *testing.T, dir, host string, now time.Time) AutoCertificate {
	t.Helper()

	auto, err := LoadOrCreateCertificate(dir, host, now)
	if err != nil {
		t.Fatalf("Expected certificate created, got: %v", err)
	}
	if !auto.Created {
		t.Fatalf("Expected a new certificate, got: %+v", auto)
	}
	return auto
}

func parseCertificateFile(t *testing.T, path string) *x509.Certificate {
	t.Helper()

	block, rest := pem.Decode(readFile(t, path))
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatalf("Expected one PEM CERTIFICATE block in %s, got: %v", path, block)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("Expected parsed certificate, got: %v", err)
	}
	return cert
}

func TestLoadOrCreateCertificateCreatesPair(t *testing.T) {
	dir := t.TempDir()
	auto := createAutoCertificate(t, dir, "192.168.0.10", fixedNow)

	if auto.CertFile != filepath.Join(dir, "server.crt") || auto.KeyFile != filepath.Join(dir, "server.key") {
		t.Fatalf("Expected server.crt and server.key in %s, got: %+v", dir, auto)
	}
	if auto.ReplacedReason != "" || len(auto.Backups) != 0 {
		t.Fatalf("Expected no replacement, got: %+v", auto)
	}

	cert := parseCertificateFile(t, auto.CertFile)
	if cert.Subject.CommonName != "LightRDP" {
		t.Fatalf("Expected CN=LightRDP, got: %q", cert.Subject.CommonName)
	}
	if !cert.NotBefore.Equal(fixedNow) || !cert.NotAfter.Equal(fixedNow.Add(90*24*time.Hour)) {
		t.Fatalf("Expected validity %v to %v, got: %v to %v", fixedNow, fixedNow.Add(90*24*time.Hour), cert.NotBefore, cert.NotAfter)
	}
	if !auto.NotAfter.Equal(cert.NotAfter) {
		t.Fatalf("Expected NotAfter %v, got: %v", cert.NotAfter, auto.NotAfter)
	}
	if cert.IsCA || !cert.BasicConstraintsValid {
		t.Fatalf("Expected a non-CA certificate, got: IsCA=%v BasicConstraintsValid=%v", cert.IsCA, cert.BasicConstraintsValid)
	}
	if cert.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Fatalf("Expected digital signature key usage only, got: %v", cert.KeyUsage)
	}
	if len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("Expected server auth extended key usage, got: %v", cert.ExtKeyUsage)
	}
	if cert.SerialNumber.Sign() <= 0 || cert.SerialNumber.BitLen() > 128 {
		t.Fatalf("Expected a positive serial number of at most 128 bits, got: %v", cert.SerialNumber)
	}
	publicKey, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || publicKey.Curve != elliptic.P256() {
		t.Fatalf("Expected ECDSA P-256 public key, got: %T", cert.PublicKey)
	}

	sum := sha256.Sum256(cert.Raw)
	wantFingerprint := strings.ToUpper(hex.EncodeToString(sum[:]))
	if strings.ReplaceAll(auto.Fingerprint, ":", "") != wantFingerprint || strings.Count(auto.Fingerprint, ":") != 31 {
		t.Fatalf("Expected colon-separated SHA-256 of the DER certificate %s, got: %s", wantFingerprint, auto.Fingerprint)
	}

	keyBlock, rest := pem.Decode(readFile(t, auto.KeyFile))
	if keyBlock == nil || keyBlock.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatalf("Expected one PEM PRIVATE KEY block, got: %v", keyBlock)
	}
	key, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		t.Fatalf("Expected PKCS #8 key, got: %v", err)
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok || !ecKey.PublicKey.Equal(publicKey) {
		t.Fatalf("Expected the key to match the certificate, got: %T", key)
	}

	if runtime.GOOS != "windows" {
		keyInfo, err := os.Stat(auto.KeyFile)
		if err != nil {
			t.Fatalf("Expected key file info, got: %v", err)
		}
		if keyInfo.Mode().Perm() != 0o600 {
			t.Fatalf("Expected key mode 0600, got: %v", keyInfo.Mode().Perm())
		}
	}
}

func TestLoadOrCreateCertificateSubjectAltName(t *testing.T) {
	cases := map[string]struct {
		host  string
		ips   int
		names []string
	}{
		"IPv4": {"192.168.0.10", 1, nil},
		"IPv6": {"fd00::10", 1, nil},
		"name": {"server.lan", 0, []string{"server.lan"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			auto := createAutoCertificate(t, t.TempDir(), c.host, fixedNow)
			cert := parseCertificateFile(t, auto.CertFile)

			if len(cert.IPAddresses) != c.ips || len(cert.DNSNames) != len(c.names) {
				t.Fatalf("Expected %d IPs and names %v, got: %v %v", c.ips, c.names, cert.IPAddresses, cert.DNSNames)
			}
			if c.ips == 1 && !cert.IPAddresses[0].Equal(net.ParseIP(c.host)) {
				t.Fatalf("Expected IP %s, got: %v", c.host, cert.IPAddresses)
			}
			if c.names != nil && cert.DNSNames[0] != c.names[0] {
				t.Fatalf("Expected DNS name %s, got: %v", c.names[0], cert.DNSNames)
			}
			if err := cert.VerifyHostname(c.host); err != nil {
				t.Fatalf("Expected certificate valid for %s, got: %v", c.host, err)
			}
			if err := cert.VerifyHostname("192.168.0.99"); err == nil {
				t.Fatal("Expected certificate invalid for another address, got: nil")
			}
		})
	}
}

func TestLoadOrCreateCertificateReusesPair(t *testing.T) {
	dir := t.TempDir()
	created := createAutoCertificate(t, dir, "192.168.0.10", fixedNow)
	certBefore := readFile(t, created.CertFile)
	keyBefore := readFile(t, created.KeyFile)

	reused, err := LoadOrCreateCertificate(dir, "192.168.0.10", fixedNow.Add(89*24*time.Hour))
	if err != nil {
		t.Fatalf("Expected certificate reused, got: %v", err)
	}
	if reused.Created || reused.ReplacedReason != "" || len(reused.Backups) != 0 {
		t.Fatalf("Expected reuse without changes, got: %+v", reused)
	}
	if reused.Fingerprint != created.Fingerprint || !reused.NotAfter.Equal(created.NotAfter) {
		t.Fatalf("Expected same fingerprint and expiry, got: %+v and %+v", created, reused)
	}
	if !bytes.Equal(readFile(t, created.CertFile), certBefore) || !bytes.Equal(readFile(t, created.KeyFile), keyBefore) {
		t.Fatal("Expected files unchanged on reuse")
	}
	assertNoBackups(t, dir)
}

func assertNoBackups(t *testing.T, dir string) {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(dir, "*.bak-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("Expected no backup files, got: %v, %v", matches, err)
	}
}

func TestLoadOrCreateCertificateReplacesUnusablePair(t *testing.T) {
	later := fixedNow.Add(time.Hour)
	suffix := ".bak-" + later.Format("20060102-150405")

	cases := map[string]struct {
		prepare    func(t *testing.T, dir string)
		host       string
		now        time.Time
		reason     string
		backedUpAs []string
	}{
		"expired": {
			prepare: func(t *testing.T, dir string) {
				createAutoCertificate(t, dir, "192.168.0.10", later.Add(-91*24*time.Hour))
			},
			host:       "192.168.0.10",
			now:        later,
			reason:     "server.crt expired on 2026-11-30",
			backedUpAs: []string{"server.crt", "server.key"},
		},
		"not yet valid": {
			prepare:    func(t *testing.T, dir string) { createAutoCertificate(t, dir, "192.168.0.10", later.Add(time.Minute)) },
			host:       "192.168.0.10",
			now:        later,
			reason:     "server.crt is not valid before 2026-12-01",
			backedUpAs: []string{"server.crt", "server.key"},
		},
		"other address": {
			prepare:    func(t *testing.T, dir string) { createAutoCertificate(t, dir, "192.168.0.10", fixedNow) },
			host:       "192.168.0.20",
			now:        later,
			reason:     "server.crt is not valid for 192.168.0.20",
			backedUpAs: []string{"server.crt", "server.key"},
		},
		"key missing": {
			prepare: func(t *testing.T, dir string) {
				createAutoCertificate(t, dir, "192.168.0.10", fixedNow)
				if err := os.Remove(filepath.Join(dir, "server.key")); err != nil {
					t.Fatalf("Expected key removed, got: %v", err)
				}
			},
			host:       "192.168.0.10",
			now:        later,
			reason:     "server.crt exists but server.key is missing",
			backedUpAs: []string{"server.crt"},
		},
		"certificate missing": {
			prepare: func(t *testing.T, dir string) {
				createAutoCertificate(t, dir, "192.168.0.10", fixedNow)
				if err := os.Remove(filepath.Join(dir, "server.crt")); err != nil {
					t.Fatalf("Expected certificate removed, got: %v", err)
				}
			},
			host:       "192.168.0.10",
			now:        later,
			reason:     "server.key exists but server.crt is missing",
			backedUpAs: []string{"server.key"},
		},
		"key does not match": {
			prepare: func(t *testing.T, dir string) {
				createAutoCertificate(t, dir, "192.168.0.10", fixedNow)
				other := createAutoCertificate(t, t.TempDir(), "192.168.0.10", fixedNow)
				if err := os.Remove(filepath.Join(dir, "server.key")); err != nil {
					t.Fatalf("Expected key removed, got: %v", err)
				}
				if err := os.WriteFile(filepath.Join(dir, "server.key"), readFile(t, other.KeyFile), 0o600); err != nil {
					t.Fatalf("Expected key written, got: %v", err)
				}
			},
			host:       "192.168.0.10",
			now:        later,
			reason:     "invalid certificate or key: tls: private key does not match public key",
			backedUpAs: []string{"server.crt", "server.key"},
		},
		"invalid PEM": {
			prepare: func(t *testing.T, dir string) {
				for _, name := range []string{"server.crt", "server.key"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte("not pem"), 0o600); err != nil {
						t.Fatalf("Expected file written, got: %v", err)
					}
				}
			},
			host:       "192.168.0.10",
			now:        later,
			reason:     "invalid certificate or key: tls: failed to find any PEM data in certificate input",
			backedUpAs: []string{"server.crt", "server.key"},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c.prepare(t, dir)
			original := map[string][]byte{}
			for _, file := range c.backedUpAs {
				original[file] = readFile(t, filepath.Join(dir, file))
			}

			auto, err := LoadOrCreateCertificate(dir, c.host, c.now)
			if err != nil {
				t.Fatalf("Expected the pair replaced, got: %v", err)
			}
			if !auto.Created || auto.ReplacedReason != c.reason {
				t.Fatalf("Expected a new pair with reason %q, got: %+v", c.reason, auto)
			}

			var wantBackups []string
			for _, file := range c.backedUpAs {
				backup := filepath.Join(dir, file+suffix)
				wantBackups = append(wantBackups, backup)
				if !bytes.Equal(readFile(t, backup), original[file]) {
					t.Fatalf("Expected %s to keep the original content", backup)
				}
			}
			if strings.Join(auto.Backups, ",") != strings.Join(wantBackups, ",") {
				t.Fatalf("Expected backups %v, got: %v", wantBackups, auto.Backups)
			}

			cert := parseCertificateFile(t, auto.CertFile)
			if err := cert.VerifyHostname(c.host); err != nil {
				t.Fatalf("Expected new certificate valid for %s, got: %v", c.host, err)
			}
			if !cert.NotBefore.Equal(c.now) {
				t.Fatalf("Expected new certificate from %v, got: %v", c.now, cert.NotBefore)
			}
			if _, err := tls.LoadX509KeyPair(auto.CertFile, auto.KeyFile); err != nil {
				t.Fatalf("Expected a matching new pair, got: %v", err)
			}
		})
	}
}

func TestLoadOrCreateCertificateNeverOverwritesBackup(t *testing.T) {
	dir := t.TempDir()
	created := createAutoCertificate(t, dir, "192.168.0.10", fixedNow)
	later := fixedNow.Add(time.Hour)
	existingBackup := created.CertFile + ".bak-" + later.Format("20060102-150405")
	if err := os.WriteFile(existingBackup, []byte("older backup"), 0o600); err != nil {
		t.Fatalf("Expected backup written, got: %v", err)
	}
	certBefore := readFile(t, created.CertFile)

	_, err := LoadOrCreateCertificate(dir, "192.168.0.20", later)
	if err == nil || !strings.HasPrefix(err.Error(), "auto certificate: back up "+created.CertFile+": ") {
		t.Fatalf("Expected back up error, got: %v", err)
	}
	if string(readFile(t, existingBackup)) != "older backup" {
		t.Fatal("Expected the existing backup unchanged")
	}
	if !bytes.Equal(readFile(t, created.CertFile), certBefore) {
		t.Fatal("Expected server.crt unchanged")
	}
}

func TestLoadOrCreateCertificateUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	makeDirectory(t, dir, "server.key")

	_, err := LoadOrCreateCertificate(dir, "192.168.0.10", fixedNow)
	if err == nil || !strings.HasPrefix(err.Error(), "auto certificate: read "+filepath.Join(dir, "server.key")+": ") {
		t.Fatalf("Expected read error, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "server.crt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Expected no certificate created, got: %v", err)
	}
	assertNoBackups(t, dir)
}

func TestLoadOrCreateCertificateWriteFailureLeavesNoHalfPair(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "missing-target"), filepath.Join(dir, "server.crt")); err != nil {
		t.Skipf("Symlinks not available: %v", err)
	}

	_, err := LoadOrCreateCertificate(dir, "192.168.0.10", fixedNow)
	if err == nil || !strings.HasPrefix(err.Error(), "auto certificate: write "+filepath.Join(dir, "server.crt")+": ") {
		t.Fatalf("Expected write error for server.crt, got: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "server.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Expected server.key removed after the failure, got: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "missing-target")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Expected nothing written through the link, got: %v", err)
	}
}

func TestLoadOrCreateCertificateReadOnlyFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("Folder permissions are not enforced here")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("Expected folder made read-only, got: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	_, err := LoadOrCreateCertificate(dir, "192.168.0.10", fixedNow)
	if err == nil || !strings.HasPrefix(err.Error(), "auto certificate: write "+filepath.Join(dir, "server.key")+": ") {
		t.Fatalf("Expected write error for server.key, got: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("Expected no files created, got: %v", entries)
	}
}

func TestAutoCertificateServesTLS(t *testing.T) {
	auto, err := LoadOrCreateCertificate(t.TempDir(), "127.0.0.1", time.Now())
	if err != nil {
		t.Fatalf("Expected certificate created, got: %v", err)
	}
	addr, _ := startTestServer(t, auto.CertFile, auto.KeyFile)

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(readFile(t, auto.CertFile)) {
		t.Fatal("Expected created certificate usable as --ca")
	}

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	conn, err := transport.Dial(ctx, "wss://"+addr+"/ws", &tls.Config{RootCAs: roots})
	if err != nil {
		t.Fatalf("Expected wss handshake with the created certificate as CA, got: %v", err)
	}
	_ = conn.Close()

	_, err = transport.Dial(ctx, "wss://"+addr+"/ws", &tls.Config{})
	if err == nil || !strings.Contains(err.Error(), "certificate signed by unknown authority") {
		t.Fatalf("Expected 'certificate signed by unknown authority' without --ca, got: %v", err)
	}
}
