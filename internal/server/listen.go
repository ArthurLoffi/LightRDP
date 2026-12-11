package server

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"LightRDP/internal/fingerprint"
	"LightRDP/internal/transport"
)

type ListenConfig struct {
	Bind        string
	Port        int
	Debug       bool
	CertFile    string
	KeyFile     string
	AutoCert    bool
	CertHost    string
	CertHostSet bool
}

func Listen(cfg ListenConfig) error {
	addr := net.JoinHostPort(cfg.Bind, strconv.Itoa(cfg.Port))

	log := NewLogger(cfg.Debug)

	certFile, keyFile := cfg.CertFile, cfg.KeyFile
	if cfg.AutoCert {
		dir, err := os.Getwd()
		if err != nil {
			return &autoCertificateError{action: "read", file: "working folder", err: err}
		}
		auto, err := LoadOrCreateCertificate(dir, AutoCertificateHost(cfg.Bind, cfg.CertHost), time.Now())
		if err != nil {
			return err
		}
		logAutoCertificate(log, auto)
		certFile, keyFile = auto.CertFile, auto.KeyFile
	} else if certFile != "" {
		logCertificateFile(log, certFile)
	}

	srv := NewHTTPServer(addr, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	stopped := make(chan error, 1)
	go func() {
		log.Info("signaling server listening", "addr", addr, "path", "/ws", "tls", certFile != "")
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			err = Serve(srv, ln, certFile, keyFile)
		}
		stopped <- err
	}()

	select {
	case err := <-stopped:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		log.Error("server stopped", "err", err)
		return &StoppedError{Err: err}
	case <-ctx.Done():
	}

	log.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return nil
}

type StoppedError struct {
	Err error
}

func (e *StoppedError) Error() string {
	return "server stopped: " + e.Err.Error()
}

func (e *StoppedError) Unwrap() error {
	return e.Err
}

func NewLogger(debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

func NewHTTPServer(addr string, log *slog.Logger) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/ws", NewHub(log))

	return &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func logAutoCertificate(log *slog.Logger, auto AutoCertificate) {
	if auto.ReplacedReason != "" {
		log.Warn("replaced TLS certificate: every client needs the new certificate", "reason", auto.ReplacedReason, "backup", strings.Join(auto.Backups, ","))
	}
	message := "using TLS certificate"
	if auto.Created {
		message = "created TLS certificate"
	}
	log.Info(message, "cert", auto.CertFile, "sha256", auto.Fingerprint, "expires", auto.NotAfter.UTC().Format(certificateDateLayout))
	log.Info("copy the certificate (not the key) to every client and pass it with --ca", "cert", auto.CertFile)
}

func logCertificateFile(log *slog.Logger, certFile string) {
	cert, err := readLeafCertificate(certFile)
	if err != nil {
		return
	}
	log.Info("using TLS certificate", "cert", certFile, "sha256", fingerprint.Of(cert.Raw), "expires", cert.NotAfter.UTC().Format(certificateDateLayout))
}

func readLeafCertificate(certFile string) (*x509.Certificate, error) {
	rest, err := os.ReadFile(certFile)
	if err != nil {
		return nil, err
	}
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, errors.New("no certificate in " + certFile)
		}
		if block.Type == "CERTIFICATE" {
			return x509.ParseCertificate(block.Bytes)
		}
	}
}

func AutoCertificateHost(bind, certHost string) string {
	if certHost != "" {
		return certHost
	}
	return bind
}

func ValidateListenConfig(cfg ListenConfig) error {
	certHostGiven := cfg.CertHostSet || cfg.CertHost != ""
	if cfg.AutoCert {
		if cfg.CertFile != "" || cfg.KeyFile != "" {
			return errors.New("--auto-cert cannot be used with --cert or --key")
		}
		if !certHostGiven && isUnspecifiedHost(cfg.Bind) {
			return errors.New("--auto-cert requires --cert-host when --bind is 0.0.0.0 or ::")
		}
		host := cfg.Bind
		if certHostGiven {
			host = cfg.CertHost
		}
		if !isCertificateHost(host) {
			return errors.New("--cert-host must be an IP address or a host name")
		}
		return nil
	}
	if certHostGiven {
		return errors.New("--cert-host requires --auto-cert")
	}
	if (cfg.CertFile == "") != (cfg.KeyFile == "") {
		return errors.New("--cert and --key must be used together")
	}
	if cfg.CertFile == "" && !transport.IsLoopbackHost(cfg.Bind) {
		return errors.New("--cert and --key are required when --bind is not a loopback address")
	}
	return nil
}

func isUnspecifiedHost(host string) bool {
	if host == "" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsUnspecified()
}

func isCertificateHost(host string) bool {
	if isUnspecifiedHost(host) {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !isHostLabel(label) {
			return false
		}
	}
	return true
}

func isHostLabel(label string) bool {
	if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, r := range label {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func Serve(srv *http.Server, ln net.Listener, certFile, keyFile string) error {
	if certFile == "" {
		return srv.Serve(ln)
	}
	return srv.ServeTLS(ln, certFile, keyFile)
}
