package client

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"LightRDP/internal/fingerprint"
)

const testAnswerGrace = 100 * time.Millisecond

type testCertificate struct {
	pair tls.Certificate
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func (c testCertificate) fingerprint() string {
	return fingerprint.Of(c.cert.Raw)
}

func newTestCertificate(t *testing.T, template *x509.Certificate, parent *testCertificate) testCertificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("Expected key, got: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	if err != nil {
		t.Fatalf("Expected serial, got: %v", err)
	}
	template.SerialNumber = serial
	signer, signerCert := key, template
	if parent != nil {
		signer, signerCert = parent.key, parent.cert
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signerCert, &key.PublicKey, signer)
	if err != nil {
		t.Fatalf("Expected certificate, got: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("Expected parsed certificate, got: %v", err)
	}
	return testCertificate{pair: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, cert: cert, key: key}
}

func serverTemplate() *x509.Certificate {
	return &x509.Certificate{
		Subject:     pkix.Name{CommonName: "LightRDP"},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
}

func selfSignedCertificate(t *testing.T) testCertificate {
	t.Helper()
	return newTestCertificate(t, serverTemplate(), nil)
}

type trustTestServer struct {
	url        string
	address    string
	handshakes atomic.Int32
	mu         sync.Mutex
	certs      []testCertificate
}

func startTrustTestServer(t *testing.T, certs ...testCertificate) *trustTestServer {
	t.Helper()

	ts := &trustTestServer{certs: certs}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, _, _ = conn.Read(r.Context())
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.Listener = tls.NewListener(srv.Listener, &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		index := int(ts.handshakes.Add(1)) - 1
		if index >= len(ts.certs) {
			index = len(ts.certs) - 1
		}
		return &ts.certs[index].pair, nil
	}})
	srv.Start()
	t.Cleanup(srv.Close)

	ts.address = srv.Listener.Addr().String()
	ts.url = "wss://" + ts.address + "/ws"
	return ts
}

type promptOutput struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	prompted chan struct{}
}

func newPromptOutput() *promptOutput {
	return &promptOutput{prompted: make(chan struct{}, 8)}
}

func (o *promptOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.buf.Write(p)
	if bytes.Contains(p, []byte("[y/N]")) {
		o.prompted <- struct{}{}
	}
	return len(p), nil
}

func (o *promptOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

func (o *promptOutput) waitPrompt(t *testing.T) {
	t.Helper()
	select {
	case <-o.prompted:
	case <-time.After(5 * time.Second):
		t.Fatalf("Expected a question, got output: %q", o.String())
	}
}

type trustTest struct {
	trust serverTrust
	out   *promptOutput
	lines chan stdinLine
}

func newTrustTest(t *testing.T, terminal bool) *trustTest {
	t.Helper()

	out := newPromptOutput()
	lines := make(chan stdinLine, 8)
	return &trustTest{
		trust: serverTrust{
			knownServersFile: knownServersPath(t),
			lines:            lines,
			out:              out,
			isTerminal:       func() bool { return terminal },
			answerGrace:      testAnswerGrace,
			now:              time.Now,
		},
		out:   out,
		lines: lines,
	}
}

func (tt *trustTest) answerAfterGrace(t *testing.T, text string) {
	t.Helper()
	go func() {
		<-tt.out.prompted
		time.Sleep(testAnswerGrace + 50*time.Millisecond)
		tt.lines <- stdinLine{text: text, readAt: time.Now()}
	}()
}

func (tt *trustTest) connect(t *testing.T, ctx context.Context, serverURL string) error {
	t.Helper()

	cfg, err := LoadTLSConfig("")
	if err != nil {
		t.Fatalf("Expected TLS config, got: %v", err)
	}
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := tt.trust.connect(dialCtx, serverURL, cfg)
	if err == nil {
		conn.Close()
	}
	return err
}

func (tt *trustTest) savePin(t *testing.T, address, pin string) {
	t.Helper()
	known, err := LoadKnownServers(tt.trust.knownServersFile)
	if err != nil {
		t.Fatalf("Expected known servers, got: %v", err)
	}
	if err := known.Save(address, pin); err != nil {
		t.Fatalf("Expected pin saved, got: %v", err)
	}
}

func (tt *trustTest) pin(t *testing.T, address string) string {
	t.Helper()
	known, err := LoadKnownServers(tt.trust.knownServersFile)
	if err != nil {
		t.Fatalf("Expected known servers, got: %v", err)
	}
	pin, _ := known.Find(address)
	return pin
}

func TestFirstConnectionSavesPinAndConnects(t *testing.T) {
	cert := selfSignedCertificate(t)
	server := startTrustTestServer(t, cert)
	tt := newTrustTest(t, false)

	if err := tt.connect(t, context.Background(), server.url); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if got := tt.pin(t, server.address); got != cert.fingerprint() {
		t.Fatalf("Expected pin %s, got: %q", cert.fingerprint(), got)
	}
	output := tt.out.String()
	for _, want := range []string{
		"New server " + server.address + ": saved its certificate in " + tt.trust.knownServersFile,
		"SHA-256: " + cert.fingerprint(),
		"Check that the server shows the same sha256.",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("Expected %q in the output, got: %q", want, output)
		}
	}
	if strings.Contains(output, "[y/N]") {
		t.Fatalf("Expected no question on first use, got: %q", output)
	}
}

func TestFirstConnectionWithExpiredCertificateSavesPinWithWarning(t *testing.T) {
	template := serverTemplate()
	template.NotBefore = time.Now().Add(-2 * time.Hour)
	template.NotAfter = time.Now().Add(-time.Hour)
	cert := newTestCertificate(t, template, nil)
	server := startTrustTestServer(t, cert)
	tt := newTrustTest(t, false)

	if err := tt.connect(t, context.Background(), server.url); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if got := tt.pin(t, server.address); got != cert.fingerprint() {
		t.Fatalf("Expected pin saved, got: %q", got)
	}
	if !strings.Contains(tt.out.String(), "The certificate expired or is not valid yet.") {
		t.Fatalf("Expected expiry warning, got: %q", tt.out.String())
	}
}

func TestMatchingPinConnectsSilently(t *testing.T) {
	cert := selfSignedCertificate(t)
	server := startTrustTestServer(t, cert)
	tt := newTrustTest(t, false)
	tt.savePin(t, server.address, cert.fingerprint())

	if err := tt.connect(t, context.Background(), server.url); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if output := tt.out.String(); output != "" {
		t.Fatalf("Expected no output, got: %q", output)
	}
}

func TestChangedCertificateReplacesPinAfterYes(t *testing.T) {
	old, replacement := selfSignedCertificate(t), selfSignedCertificate(t)
	server := startTrustTestServer(t, replacement)
	tt := newTrustTest(t, true)
	tt.savePin(t, server.address, old.fingerprint())
	tt.answerAfterGrace(t, "y\n")

	if err := tt.connect(t, context.Background(), server.url); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if got := tt.pin(t, server.address); got != replacement.fingerprint() {
		t.Fatalf("Expected new pin, got: %q", got)
	}
	output := tt.out.String()
	for _, want := range []string{
		"WARNING: the certificate of the server " + server.address + " changed.",
		"Saved SHA-256:    " + old.fingerprint(),
		"Received SHA-256: " + replacement.fingerprint(),
		"Trust the new certificate? [y/N] ",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("Expected %q in the output, got: %q", want, output)
		}
	}
}

func TestChangedCertificateKeepsPinWithoutYes(t *testing.T) {
	cases := map[string]struct {
		terminal bool
		act      func(tt *trustTest, cancel context.CancelFunc)
		wantErr  func(err error) bool
	}{
		"answer n": {
			terminal: true,
			act: func(tt *trustTest, cancel context.CancelFunc) {
				<-tt.out.prompted
				time.Sleep(testAnswerGrace + 50*time.Millisecond)
				tt.lines <- stdinLine{text: "n\n", readAt: time.Now()}
			},
			wantErr: isNotTrustedByUser,
		},
		"answer yes": {
			terminal: true,
			act: func(tt *trustTest, cancel context.CancelFunc) {
				<-tt.out.prompted
				time.Sleep(testAnswerGrace + 50*time.Millisecond)
				tt.lines <- stdinLine{text: "yes\n", readAt: time.Now()}
			},
			wantErr: isNotTrustedByUser,
		},
		"end of input": {
			terminal: true,
			act: func(tt *trustTest, cancel context.CancelFunc) {
				<-tt.out.prompted
				close(tt.lines)
			},
			wantErr: isNotTrustedByUser,
		},
		"interrupt": {
			terminal: true,
			act: func(tt *trustTest, cancel context.CancelFunc) {
				<-tt.out.prompted
				cancel()
			},
			wantErr: isNotTrustedByUser,
		},
		"line typed before the question": {
			terminal: true,
			act: func(tt *trustTest, cancel context.CancelFunc) {
				tt.lines <- stdinLine{text: "y\n", readAt: time.Now().Add(-time.Second)}
				<-tt.out.prompted
				close(tt.lines)
			},
			wantErr: isNotTrustedByUser,
		},
		"not a terminal": {
			terminal: false,
			act:      func(tt *trustTest, cancel context.CancelFunc) {},
			wantErr: func(err error) bool {
				var changed *CertificateChangedError
				return errors.As(err, &changed)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			old, replacement := selfSignedCertificate(t), selfSignedCertificate(t)
			server := startTrustTestServer(t, replacement)
			tt := newTrustTest(t, tc.terminal)
			tt.savePin(t, server.address, old.fingerprint())

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go tc.act(tt, cancel)

			err := tt.connect(t, ctx, server.url)
			if !tc.wantErr(err) {
				t.Fatalf("Expected refusal, got: %v", err)
			}
			if got := tt.pin(t, server.address); got != old.fingerprint() {
				t.Fatalf("Expected old pin kept, got: %q", got)
			}
			if handshakes := server.handshakes.Load(); handshakes != 1 {
				t.Fatalf("Expected no second dial, got %d handshakes", handshakes)
			}
		})
	}
}

func isNotTrustedByUser(err error) bool {
	return err != nil && err.Error() == "server certificate not trusted by the user"
}

func TestChangedCertificateFromScriptReportsBothFingerprints(t *testing.T) {
	old, replacement := selfSignedCertificate(t), selfSignedCertificate(t)
	server := startTrustTestServer(t, replacement)
	tt := newTrustTest(t, false)
	tt.savePin(t, server.address, old.fingerprint())

	err := tt.connect(t, context.Background(), server.url)
	want := "server certificate for " + server.address + " changed: saved sha256=" + old.fingerprint() + ", received sha256=" + replacement.fingerprint()
	if err == nil || err.Error() != want {
		t.Fatalf("Expected %q, got: %v", want, err)
	}
	if output := tt.out.String(); output != "" {
		t.Fatalf("Expected no question without a terminal, got: %q", output)
	}
}

func TestTooFastAnswerIsIgnored(t *testing.T) {
	old, replacement := selfSignedCertificate(t), selfSignedCertificate(t)
	server := startTrustTestServer(t, replacement)
	tt := newTrustTest(t, true)
	tt.savePin(t, server.address, old.fingerprint())

	go func() {
		<-tt.out.prompted
		tt.lines <- stdinLine{text: "y\n", readAt: time.Now()}
		<-tt.out.prompted
		time.Sleep(testAnswerGrace + 50*time.Millisecond)
		tt.lines <- stdinLine{text: "n\n", readAt: time.Now()}
	}()

	err := tt.connect(t, context.Background(), server.url)
	if !isNotTrustedByUser(err) {
		t.Fatalf("Expected the later answer n to refuse, got: %v", err)
	}
	if !strings.Contains(tt.out.String(), "Answer ignored: too fast. Trust the new certificate? [y/N] ") {
		t.Fatalf("Expected too fast message, got: %q", tt.out.String())
	}
	if got := tt.pin(t, server.address); got != old.fingerprint() {
		t.Fatalf("Expected old pin kept, got: %q", got)
	}
}

func TestPinnedCertificateProblemsAsk(t *testing.T) {
	expired := serverTemplate()
	expired.NotBefore = time.Now().Add(-2 * time.Hour)
	expired.NotAfter = time.Now().Add(-time.Hour)
	otherName := serverTemplate()
	otherName.IPAddresses = nil
	otherName.DNSNames = []string{"other.example"}

	cases := map[string]struct {
		template *x509.Certificate
		reason   string
	}{
		"expired":    {expired, "expired or is not valid yet"},
		"other name": {otherName, "is not valid for this address"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cert := newTestCertificate(t, tc.template, nil)
			server := startTrustTestServer(t, cert)

			script := newTrustTest(t, false)
			script.savePin(t, server.address, cert.fingerprint())
			err := script.connect(t, context.Background(), server.url)
			want := "server certificate for " + server.address + " " + tc.reason
			if err == nil || err.Error() != want {
				t.Fatalf("Expected %q without a terminal, got: %v", want, err)
			}

			tt := newTrustTest(t, true)
			tt.savePin(t, server.address, cert.fingerprint())
			tt.answerAfterGrace(t, "Y\r\n")
			if err := tt.connect(t, context.Background(), server.url); err != nil {
				t.Fatalf("Expected connection after Y, got: %v", err)
			}
			output := tt.out.String()
			for _, want := range []string{
				"WARNING: the certificate of the server " + server.address + " " + tc.reason + ".",
				"SHA-256: " + cert.fingerprint(),
				"Trust it anyway? [y/N] ",
			} {
				if !strings.Contains(output, want) {
					t.Fatalf("Expected %q in the output, got: %q", want, output)
				}
			}
			if got := tt.pin(t, server.address); got != cert.fingerprint() {
				t.Fatalf("Expected pin kept, got: %q", got)
			}
		})
	}
}

func TestTrustedCertificateForAnotherNameIsCheckedAgainstThePin(t *testing.T) {
	caTemplate := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	ca := newTestCertificate(t, caTemplate, nil)
	leafTemplate := serverTemplate()
	leafTemplate.IPAddresses = nil
	leafTemplate.DNSNames = []string{"attacker.example"}
	leaf := newTestCertificate(t, leafTemplate, &ca)
	pinned := selfSignedCertificate(t)
	server := startTrustTestServer(t, leaf)

	tt := newTrustTest(t, false)
	tt.savePin(t, server.address, pinned.fingerprint())
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := tt.trust.connect(ctx, server.url, cfg)
	if err == nil {
		conn.Close()
		t.Fatal("Expected the certificate for another name to be refused")
	}
	var changed *CertificateChangedError
	if !errors.As(err, &changed) || changed.Received != leaf.fingerprint() {
		t.Fatalf("Expected changed certificate error, got: %v", err)
	}
	if got := tt.pin(t, server.address); got != pinned.fingerprint() {
		t.Fatalf("Expected pin kept, got: %q", got)
	}
}

func TestOtherVerificationErrorsFailAsToday(t *testing.T) {
	caTemplate := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	ca := newTestCertificate(t, caTemplate, nil)
	leafTemplate := serverTemplate()
	leafTemplate.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	leaf := newTestCertificate(t, leafTemplate, &ca)
	server := startTrustTestServer(t, leaf)

	tt := newTrustTest(t, true)
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := tt.trust.connect(ctx, server.url, cfg)
	if err == nil {
		conn.Close()
		t.Fatal("Expected the certificate to be refused")
	}
	var invalid x509.CertificateInvalidError
	if !errors.As(err, &invalid) || invalid.Reason != x509.IncompatibleUsage {
		t.Fatalf("Expected incompatible usage error, got: %v", err)
	}
	if _, statErr := os.Stat(tt.trust.knownServersFile); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("Expected no known servers file, got: %v", statErr)
	}
}

func TestWithoutKnownServersFileFailsAsToday(t *testing.T) {
	server := startTrustTestServer(t, selfSignedCertificate(t))
	tt := newTrustTest(t, true)
	tt.trust.knownServersFile = ""

	err := tt.connect(t, context.Background(), server.url)
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatalf("Expected unknown authority error, got: %v", err)
	}
	if output := tt.out.String(); output != "" {
		t.Fatalf("Expected no output, got: %q", output)
	}
}

func TestCertificateSwappedBeforeSecondDialFails(t *testing.T) {
	first, second := selfSignedCertificate(t), selfSignedCertificate(t)
	server := startTrustTestServer(t, first, second)
	tt := newTrustTest(t, false)

	err := tt.connect(t, context.Background(), server.url)
	var changed *CertificateChangedError
	if !errors.As(err, &changed) || changed.Saved != first.fingerprint() || changed.Received != second.fingerprint() {
		t.Fatalf("Expected changed certificate error on the second dial, got: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "transport: dial "+server.url+": ") {
		t.Fatalf("Expected transport error, got: %v", err)
	}
}

func TestInvalidKnownServersFileStopsConnect(t *testing.T) {
	server := startTrustTestServer(t, selfSignedCertificate(t))
	tt := newTrustTest(t, true)
	path := tt.trust.knownServersFile
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("Expected folder, got: %v", err)
	}
	if err := os.WriteFile(path, []byte("broken\n"), 0o600); err != nil {
		t.Fatalf("Expected file written, got: %v", err)
	}

	err := tt.connect(t, context.Background(), server.url)
	if err == nil || err.Error() != "known servers: "+path+" line 1: invalid entry" {
		t.Fatalf("Expected invalid entry error, got: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "broken\n" {
		t.Fatalf("Expected file unchanged, got: %q", data)
	}
}

func TestSaveFailureStopsBeforeSecondDial(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the current user cannot write")
	}
	server := startTrustTestServer(t, selfSignedCertificate(t))
	tt := newTrustTest(t, true)
	dir := filepath.Dir(tt.trust.knownServersFile)
	if err := os.MkdirAll(dir, 0o500); err != nil {
		t.Fatalf("Expected read-only folder, got: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	err := tt.connect(t, context.Background(), server.url)
	if err == nil || !strings.HasPrefix(err.Error(), "known servers: write "+tt.trust.knownServersFile+": ") {
		t.Fatalf("Expected write error, got: %v", err)
	}
	if handshakes := server.handshakes.Load(); handshakes != 1 {
		t.Fatalf("Expected no second dial, got %d handshakes", handshakes)
	}
	if strings.Contains(tt.out.String(), "New server") {
		t.Fatalf("Expected no saved message, got: %q", tt.out.String())
	}
}

func testCertificateAuthority(t *testing.T) (testCertificate, *x509.CertPool) {
	t.Helper()

	ca := newTestCertificate(t, &x509.Certificate{
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}, nil)
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	return ca, roots
}

func (tt *trustTest) connectWithRoots(t *testing.T, serverURL string, roots *x509.CertPool) error {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := tt.trust.connect(ctx, serverURL, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots})
	if err == nil {
		conn.Close()
	}
	return err
}

func TestCertificateForAnotherNameWithoutPinFailsAsToday(t *testing.T) {
	ca, roots := testCertificateAuthority(t)
	otherName := func() *x509.Certificate {
		template := serverTemplate()
		template.IPAddresses = nil
		template.DNSNames = []string{"attacker.example"}
		return template
	}
	cases := map[string]testCertificate{
		"signed by a trusted authority": newTestCertificate(t, otherName(), &ca),
		"self-signed":                   newTestCertificate(t, otherName(), nil),
	}
	for name, cert := range cases {
		t.Run(name, func(t *testing.T) {
			server := startTrustTestServer(t, cert)
			tt := newTrustTest(t, true)

			err := tt.connectWithRoots(t, server.url, roots)
			var hostname x509.HostnameError
			if !errors.As(err, &hostname) {
				t.Fatalf("Expected the existing name error, got: %v", err)
			}
			if _, statErr := os.Stat(tt.trust.knownServersFile); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("Expected no known servers file, got: %v", statErr)
			}
			if output := tt.out.String(); output != "" {
				t.Fatalf("Expected no output, got: %q", output)
			}
		})
	}
}

func TestServerWithTrustedCertificateIsRecordedAndProtected(t *testing.T) {
	ca, roots := testCertificateAuthority(t)
	legit := newTestCertificate(t, serverTemplate(), &ca)
	attacker := selfSignedCertificate(t)
	server := startTrustTestServer(t, legit, attacker, attacker)

	script := newTrustTest(t, false)
	if err := script.connectWithRoots(t, server.url, roots); err != nil {
		t.Fatalf("Expected connection to the trusted server, got: %v", err)
	}
	data, err := os.ReadFile(script.trust.knownServersFile)
	if err != nil || string(data) != server.address+" ca\n" {
		t.Fatalf("Expected the server recorded as trusted, got: %q, %v", data, err)
	}

	err = script.connectWithRoots(t, server.url, roots)
	want := "server certificate for " + server.address + " changed: saved a certificate from a trusted authority, received sha256=" + attacker.fingerprint()
	if err == nil || err.Error() != want {
		t.Fatalf("Expected %q, got: %v", want, err)
	}
	if after, _ := os.ReadFile(script.trust.knownServersFile); string(after) != string(data) {
		t.Fatalf("Expected file unchanged, got: %q", after)
	}
	if handshakes := server.handshakes.Load(); handshakes != 2 {
		t.Fatalf("Expected no pinned dial, got %d handshakes", handshakes)
	}

	terminal := newTrustTest(t, true)
	terminal.trust.knownServersFile = script.trust.knownServersFile
	terminal.answerAfterGrace(t, "y\n")
	if err := terminal.connectWithRoots(t, server.url, roots); err != nil {
		t.Fatalf("Expected connection after y, got: %v", err)
	}
	output := terminal.out.String()
	for _, want := range []string{
		"WARNING: the certificate of the server " + server.address + " changed.",
		"Before, it had a certificate from a trusted authority.",
		"Received SHA-256: " + attacker.fingerprint(),
		"Trust the new certificate? [y/N] ",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("Expected %q in the output, got: %q", want, output)
		}
	}
	if got := terminal.pin(t, server.address); got != attacker.fingerprint() {
		t.Fatalf("Expected the accepted certificate pinned, got: %q", got)
	}
}

func TestTrustedServerReplacesPinWithTrustedAuthority(t *testing.T) {
	ca, roots := testCertificateAuthority(t)
	server := startTrustTestServer(t, newTestCertificate(t, serverTemplate(), &ca))
	tt := newTrustTest(t, false)
	tt.savePin(t, server.address, selfSignedCertificate(t).fingerprint())

	if err := tt.connectWithRoots(t, server.url, roots); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if got := tt.pin(t, server.address); got != TrustedAuthorityPin {
		t.Fatalf("Expected the server recorded as trusted, got: %q", got)
	}
}

func TestLoopbackWebSocketDoesNotUseKnownServers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, _, _ = conn.Read(r.Context())
	}))
	t.Cleanup(srv.Close)
	tt := newTrustTest(t, true)

	if err := tt.connect(t, context.Background(), "ws://"+strings.TrimPrefix(srv.URL, "http://")+"/ws"); err != nil {
		t.Fatalf("Expected connection, got: %v", err)
	}
	if _, err := os.Stat(tt.trust.knownServersFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Expected no known servers file, got: %v", err)
	}
}

func TestLeafProblemDoesNotDependOnTheVerifierError(t *testing.T) {
	now := time.Now()
	expired := serverTemplate()
	expired.NotBefore = now.Add(-2 * time.Hour)
	expired.NotAfter = now.Add(-time.Hour)
	notYetValid := serverTemplate()
	notYetValid.NotBefore = now.Add(time.Hour)
	notYetValid.NotAfter = now.Add(2 * time.Hour)
	otherName := serverTemplate()
	otherName.IPAddresses = nil
	otherName.DNSNames = []string{"other.example"}

	cases := map[string]struct {
		template *x509.Certificate
		want     certificateProblem
	}{
		"valid":         {serverTemplate(), unknownAuthority},
		"expired":       {expired, invalidPeriod},
		"not yet valid": {notYetValid, invalidPeriod},
		"other name":    {otherName, wrongName},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			leaf := newTestCertificate(t, tc.template, nil).cert
			err := fmt.Errorf("transport: dial: %w", &tls.CertificateVerificationError{
				UnverifiedCertificates: []*x509.Certificate{leaf},
				Err:                    x509.UnknownAuthorityError{Cert: leaf},
			})
			if !isAcceptedVerificationError(err) {
				t.Fatal("Expected an unknown authority error to start trust on first use")
			}
			if got := leafProblem(leaf, "127.0.0.1", now); got != tc.want {
				t.Fatalf("Expected problem %d, got: %d", tc.want, got)
			}
		})
	}
}

func TestPinnedExpiredCertificateReportedAsUnknownAuthorityStillAsks(t *testing.T) {
	cert := selfSignedCertificate(t)
	server := startTrustTestServer(t, cert)
	tt := newTrustTest(t, false)
	tt.savePin(t, server.address, cert.fingerprint())
	tt.trust.now = func() time.Time { return cert.cert.NotAfter.Add(time.Minute) }

	err := tt.connect(t, context.Background(), server.url)
	want := "server certificate for " + server.address + " expired or is not valid yet"
	if err == nil || err.Error() != want {
		t.Fatalf("Expected %q, got: %v", want, err)
	}
}

func TestOtherVerificationErrorTypesDoNotStartTrustOnFirstUse(t *testing.T) {
	leaf := selfSignedCertificate(t).cert
	for name, verifyErr := range map[string]error{
		"incompatible usage": x509.CertificateInvalidError{Cert: leaf, Reason: x509.IncompatibleUsage},
		"system roots":       x509.SystemRootsError{},
		"plain error":        errors.New("x509: certificate signed by unknown authority"),
	} {
		err := &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{leaf}, Err: verifyErr}
		if isAcceptedVerificationError(err) {
			t.Fatalf("%s: expected no trust on first use", name)
		}
	}
	if isAcceptedVerificationError(errors.New("connection refused")) {
		t.Fatal("Expected no trust on first use for a dial error")
	}
}

func TestRecordFailureAfterTrustedDialStopsTheClient(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the current user cannot write")
	}
	ca, roots := testCertificateAuthority(t)
	server := startTrustTestServer(t, newTestCertificate(t, serverTemplate(), &ca))
	tt := newTrustTest(t, false)
	dir := filepath.Dir(tt.trust.knownServersFile)
	if err := os.MkdirAll(dir, 0o500); err != nil {
		t.Fatalf("Expected read-only folder, got: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	err := tt.connectWithRoots(t, server.url, roots)
	if err == nil || !strings.HasPrefix(err.Error(), "known servers: write "+tt.trust.knownServersFile+": ") {
		t.Fatalf("Expected write error, got: %v", err)
	}
}
