package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"LightRDP/internal/fingerprint"
	"LightRDP/internal/transport"
)

type certificateProblem int

const (
	unknownAuthority certificateProblem = iota
	invalidPeriod
	wrongName
)

var errNotTrustedByUser = errors.New("server certificate not trusted by the user")

type CertificateChangedError struct {
	Address  string
	Saved    string
	Received string
}

func (e *CertificateChangedError) Error() string {
	if e.Saved == TrustedAuthorityPin {
		return fmt.Sprintf("server certificate for %s changed: saved a certificate from a trusted authority, received sha256=%s", e.Address, e.Received)
	}
	return fmt.Sprintf("server certificate for %s changed: saved sha256=%s, received sha256=%s", e.Address, e.Saved, e.Received)
}

type certificateNotValidError struct {
	address string
	problem certificateProblem
}

func (e *certificateNotValidError) Error() string {
	if e.problem == wrongName {
		return fmt.Sprintf("server certificate for %s is not valid for this address", e.address)
	}
	return fmt.Sprintf("server certificate for %s expired or is not valid yet", e.address)
}

type serverTrust struct {
	knownServersFile string
	lines            <-chan stdinLine
	out              io.Writer
	isTerminal       func() bool
	answerGrace      time.Duration
	now              func() time.Time
}

func newServerTrust(knownServersFile string, lines <-chan stdinLine) serverTrust {
	return serverTrust{
		knownServersFile: knownServersFile,
		lines:            lines,
		out:              os.Stdout,
		isTerminal:       stdinIsTerminal,
		answerGrace:      hostAnswerGrace,
		now:              time.Now,
	}
}

func (t serverTrust) connect(ctx context.Context, serverURL string, tlsConfig *tls.Config) (*transport.Conn, error) {
	conn, err := transport.Dial(ctx, serverURL, tlsConfig)
	if t.knownServersFile == "" {
		return conn, err
	}
	if err == nil {
		if recordErr := t.recordTrustedAuthority(serverURL); recordErr != nil {
			_ = conn.Close()
			return nil, recordErr
		}
		return conn, nil
	}
	if !isAcceptedVerificationError(err) {
		return nil, err
	}
	var verification *tls.CertificateVerificationError
	errors.As(err, &verification)
	u, urlErr := url.Parse(serverURL)
	address, addressErr := ServerAddress(serverURL)
	if urlErr != nil || addressErr != nil || len(verification.UnverifiedCertificates) == 0 {
		return nil, err
	}
	leaf := verification.UnverifiedCertificates[0]
	problem := leafProblem(leaf, u.Hostname(), t.now())

	known, loadErr := LoadKnownServers(t.knownServersFile)
	if loadErr != nil {
		return nil, loadErr
	}
	if _, found := known.Find(address); !found && problem == wrongName {
		return nil, err
	}
	trusted, err := t.decide(ctx, known, address, leaf, problem)
	if err != nil {
		return nil, err
	}
	return transport.Dial(ctx, serverURL, pinnedTLSConfig(address, trusted))
}

func (t serverTrust) recordTrustedAuthority(serverURL string) error {
	u, err := url.Parse(serverURL)
	if err != nil || !isTLSScheme(u.Scheme) {
		return nil
	}
	address, err := ServerAddress(serverURL)
	if err != nil {
		return nil
	}
	known, err := LoadKnownServers(t.knownServersFile)
	if err != nil {
		return err
	}
	if pin, _ := known.Find(address); pin == TrustedAuthorityPin {
		return nil
	}
	return known.Save(address, TrustedAuthorityPin)
}

func isTLSScheme(scheme string) bool {
	scheme = strings.ToLower(scheme)
	return scheme == "wss" || scheme == "https"
}

func isAcceptedVerificationError(err error) bool {
	var verification *tls.CertificateVerificationError
	if !errors.As(err, &verification) {
		return false
	}
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	return errors.As(verification.Err, &unknown) ||
		errors.As(verification.Err, &invalid) && invalid.Reason == x509.Expired ||
		errors.As(verification.Err, &hostname)
}

func leafProblem(leaf *x509.Certificate, host string, now time.Time) certificateProblem {
	if leaf.VerifyHostname(host) != nil {
		return wrongName
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return invalidPeriod
	}
	return unknownAuthority
}

func (t serverTrust) decide(ctx context.Context, known *KnownServers, address string, leaf *x509.Certificate, problem certificateProblem) (string, error) {
	received := fingerprint.Of(leaf.Raw)
	saved, found := known.Find(address)

	switch {
	case !found:
		if err := known.Save(address, received); err != nil {
			return "", err
		}
		t.printNewServer(address, received, problem)
	case saved == TrustedAuthorityPin:
		changed := &CertificateChangedError{Address: address, Saved: saved, Received: received}
		warning := fmt.Sprintf("WARNING: the certificate of the server %s changed.\n"+
			"Before, it had a certificate from a trusted authority. Now it sent a certificate this computer does not trust.\n"+
			"Received SHA-256: %s\n"+
			"If the server did not change its certificate, someone on the network may be pretending to be the server.\n",
			address, received)
		if err := t.ask(ctx, warning, "Trust the new certificate? [y/N] ", changed); err != nil {
			return "", err
		}
		if err := known.Save(address, received); err != nil {
			return "", err
		}
	case saved != received:
		changed := &CertificateChangedError{Address: address, Saved: saved, Received: received}
		warning := fmt.Sprintf("WARNING: the certificate of the server %s changed.\n"+
			"Saved SHA-256:    %s\n"+
			"Received SHA-256: %s\n"+
			"If the server did not create a new certificate, someone on the network may be pretending to be the server.\n",
			address, saved, received)
		if err := t.ask(ctx, warning, "Trust the new certificate? [y/N] ", changed); err != nil {
			return "", err
		}
		if err := known.Save(address, received); err != nil {
			return "", err
		}
	case problem != unknownAuthority:
		notValid := &certificateNotValidError{address: address, problem: problem}
		warning := fmt.Sprintf("WARNING: the certificate of the server %s %s.\nSHA-256: %s\n", address, problemDescription(problem), received)
		if err := t.ask(ctx, warning, "Trust it anyway? [y/N] ", notValid); err != nil {
			return "", err
		}
	}
	return received, nil
}

func problemDescription(problem certificateProblem) string {
	if problem == wrongName {
		return "is not valid for this address"
	}
	return "expired or is not valid yet"
}

func (t serverTrust) printNewServer(address, received string, problem certificateProblem) {
	_, _ = fmt.Fprintf(t.out, "New server %s: saved its certificate in %s\n", address, t.knownServersFile)
	if problem != unknownAuthority {
		_, _ = fmt.Fprintf(t.out, "The certificate %s.\n", problemDescription(problem))
	}
	_, _ = fmt.Fprintf(t.out, "SHA-256: %s\n", received)
	_, _ = fmt.Fprintf(t.out, "Check that the server shows the same sha256. If it does not, delete that line from %s and do not use this network.\n", t.knownServersFile)
}

func (t serverTrust) ask(ctx context.Context, warning, question string, cause error) error {
	if !t.isTerminal() {
		return cause
	}
	_, _ = fmt.Fprint(t.out, warning)
	_, _ = fmt.Fprint(t.out, question)
	promptedAt := time.Now()

	for {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintln(t.out)
			return errNotTrustedByUser
		case line, ok := <-t.lines:
			if !ok {
				_, _ = fmt.Fprintln(t.out)
				return errNotTrustedByUser
			}
			if line.readAt.Before(promptedAt) {
				continue
			}
			if line.readAt.Before(promptedAt.Add(t.answerGrace)) {
				_, _ = fmt.Fprint(t.out, "Answer ignored: too fast. "+question)
				continue
			}
			if !isAcceptAnswer(line.text) {
				return errNotTrustedByUser
			}
			return nil
		}
	}
}

func pinnedTLSConfig(address, trusted string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("server sent no certificate")
			}
			received := fingerprint.Of(state.PeerCertificates[0].Raw)
			if received != trusted {
				return &CertificateChangedError{Address: address, Saved: trusted, Received: received}
			}
			return nil
		},
	}
}
