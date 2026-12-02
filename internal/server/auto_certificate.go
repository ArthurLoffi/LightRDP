package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	AutoCertFileName      = "server.crt"
	AutoKeyFileName       = "server.key"
	autoCertValidity      = 90 * 24 * time.Hour
	autoCertCommonName    = "LightRDP"
	backupTimeLayout      = "20060102-150405"
	certificateDateLayout = "2006-01-02"
)

type AutoCertificate struct {
	CertFile       string
	KeyFile        string
	Fingerprint    string
	NotAfter       time.Time
	Created        bool
	ReplacedReason string
	Backups        []string
}

type autoCertificateError struct {
	action string
	file   string
	err    error
}

func (e *autoCertificateError) Error() string {
	return fmt.Sprintf("auto certificate: %s %s: %v", e.action, e.file, e.err)
}

func (e *autoCertificateError) Unwrap() error {
	return e.err
}

func LoadOrCreateCertificate(dir, host string, now time.Time) (AutoCertificate, error) {
	result := AutoCertificate{
		CertFile: filepath.Join(dir, AutoCertFileName),
		KeyFile:  filepath.Join(dir, AutoKeyFileName),
	}

	certPEM, certExists, err := readOptionalFile(result.CertFile)
	if err != nil {
		return AutoCertificate{}, err
	}
	keyPEM, keyExists, err := readOptionalFile(result.KeyFile)
	if err != nil {
		return AutoCertificate{}, err
	}

	if certExists || keyExists {
		cert, reason := checkSavedPair(certPEM, keyPEM, certExists, keyExists, host, now)
		if reason == "" {
			result.Fingerprint = CertificateFingerprint(cert)
			result.NotAfter = cert.NotAfter
			return result, nil
		}
		backups, err := backUpFiles(now, existingFiles(result.CertFile, certExists, result.KeyFile, keyExists)...)
		if err != nil {
			return AutoCertificate{}, err
		}
		result.ReplacedReason = reason
		result.Backups = backups
	}

	cert, err := createCertificatePair(result.CertFile, result.KeyFile, host, now)
	if err != nil {
		return AutoCertificate{}, err
	}
	result.Fingerprint = CertificateFingerprint(cert)
	result.NotAfter = cert.NotAfter
	result.Created = true
	return result, nil
}

func CertificateFingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

func readOptionalFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, &autoCertificateError{action: "read", file: path, err: err}
	}
	return data, true, nil
}

func existingFiles(certFile string, certExists bool, keyFile string, keyExists bool) []string {
	var files []string
	if certExists {
		files = append(files, certFile)
	}
	if keyExists {
		files = append(files, keyFile)
	}
	return files
}

func checkSavedPair(certPEM, keyPEM []byte, certExists, keyExists bool, host string, now time.Time) (*x509.Certificate, string) {
	if !certExists {
		return nil, AutoKeyFileName + " exists but " + AutoCertFileName + " is missing"
	}
	if !keyExists {
		return nil, AutoCertFileName + " exists but " + AutoKeyFileName + " is missing"
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, "invalid certificate or key: " + err.Error()
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, "invalid certificate: " + err.Error()
	}
	if now.Before(cert.NotBefore) {
		return nil, AutoCertFileName + " is not valid before " + cert.NotBefore.UTC().Format(certificateDateLayout)
	}
	if now.After(cert.NotAfter) {
		return nil, AutoCertFileName + " expired on " + cert.NotAfter.UTC().Format(certificateDateLayout)
	}
	if err := cert.VerifyHostname(host); err != nil {
		return nil, AutoCertFileName + " is not valid for " + host
	}
	return cert, ""
}

func backUpFiles(now time.Time, files ...string) ([]string, error) {
	suffix := ".bak-" + now.Format(backupTimeLayout)
	var backups []string
	for _, file := range files {
		backup := file + suffix
		if err := os.Link(file, backup); err != nil {
			return backups, &autoCertificateError{action: "back up", file: file, err: err}
		}
		if err := os.Remove(file); err != nil {
			return backups, &autoCertificateError{action: "back up", file: file, err: err}
		}
		backups = append(backups, backup)
	}
	return backups, nil
}

func createCertificatePair(certFile, keyFile, host string, now time.Time) (*x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, &autoCertificateError{action: "create key for", file: keyFile, err: err}
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, &autoCertificateError{action: "create key for", file: keyFile, err: err}
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, &autoCertificateError{action: "create", file: certFile, err: err}
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: autoCertCommonName},
		NotBefore:             now,
		NotAfter:              now.Add(autoCertValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{host}
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, &autoCertificateError{action: "create", file: certFile, err: err}
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, &autoCertificateError{action: "create", file: certFile, err: err}
	}

	if err := writeKeyFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return nil, err
	}
	if err := writeNewFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), 0o644); err != nil {
		os.Remove(keyFile)
		return nil, err
	}
	return cert, nil
}

func writeKeyFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return &autoCertificateError{action: "write", file: path, err: err}
	}
	if err := restrictKeyFile(path); err != nil {
		file.Close()
		os.Remove(path)
		return &autoCertificateError{action: "write", file: path, err: err}
	}
	return finishNewFile(file, path, data)
}

func writeNewFile(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return &autoCertificateError{action: "write", file: path, err: err}
	}
	return finishNewFile(file, path, data)
}

func finishNewFile(file *os.File, path string, data []byte) error {
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(path)
		return &autoCertificateError{action: "write", file: path, err: err}
	}
	return nil
}
