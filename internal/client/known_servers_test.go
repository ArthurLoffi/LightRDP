package client

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"LightRDP/internal/fingerprint"
)

func knownServersPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "known_servers", "servers")
}

func expectNoTemporaryFiles(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("Expected folder listing, got: %v", err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("Expected no temporary file left, got: %s", entry.Name())
		}
	}
}

func TestLoadKnownServersMissingFileIsEmpty(t *testing.T) {
	known, err := LoadKnownServers(knownServersPath(t))
	if err != nil {
		t.Fatalf("Expected empty known servers, got: %v", err)
	}
	if _, ok := known.Find("127.0.0.1:443"); ok {
		t.Fatal("Expected no pin in an empty file")
	}
}

func TestKnownServersSaveAndLoad(t *testing.T) {
	path := knownServersPath(t)
	first, second := fingerprint.Of([]byte("first")), fingerprint.Of([]byte("second"))

	known, err := LoadKnownServers(path)
	if err != nil {
		t.Fatalf("Expected known servers, got: %v", err)
	}
	if err := known.Save("192.168.0.10:8080", first); err != nil {
		t.Fatalf("Expected pin saved, got: %v", err)
	}
	if err := known.Save("[::1]:443", second); err != nil {
		t.Fatalf("Expected pin saved, got: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Expected file, got: %v", err)
	}
	want := "192.168.0.10:8080 sha256 " + first + "\n[::1]:443 sha256 " + second + "\n"
	if string(data) != want {
		t.Fatalf("Expected file %q, got: %q", want, data)
	}

	reloaded, err := LoadKnownServers(path)
	if err != nil {
		t.Fatalf("Expected reload, got: %v", err)
	}
	if pin, ok := reloaded.Find("192.168.0.10:8080"); !ok || pin != first {
		t.Fatalf("Expected first pin, got: %q, %v", pin, ok)
	}
	if pin, ok := reloaded.Find("[::1]:443"); !ok || pin != second {
		t.Fatalf("Expected second pin, got: %q, %v", pin, ok)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("Expected file mode 0600, got: %v, %v", info, err)
		}
		dirInfo, err := os.Stat(filepath.Dir(path))
		if err != nil || dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("Expected folder mode 0700, got: %v, %v", dirInfo, err)
		}
	}
	expectNoTemporaryFiles(t, filepath.Dir(path))
}

func TestKnownServersSaveReplacesExistingPin(t *testing.T) {
	path := knownServersPath(t)
	old, replacement := fingerprint.Of([]byte("old")), fingerprint.Of([]byte("new"))

	known, _ := LoadKnownServers(path)
	if err := known.Save("127.0.0.1:8080", old); err != nil {
		t.Fatalf("Expected pin saved, got: %v", err)
	}
	if err := known.Save("127.0.0.1:8080", replacement); err != nil {
		t.Fatalf("Expected pin replaced, got: %v", err)
	}

	data, _ := os.ReadFile(path)
	if string(data) != "127.0.0.1:8080 sha256 "+replacement+"\n" {
		t.Fatalf("Expected one line with the new pin, got: %q", data)
	}
}

func TestLoadKnownServersIgnoresBlankLinesAndCarriageReturns(t *testing.T) {
	path := knownServersPath(t)
	pin := fingerprint.Of([]byte("pin"))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("Expected folder, got: %v", err)
	}
	if err := os.WriteFile(path, []byte("\r\n127.0.0.1:8080 sha256 "+pin+"\r\n\n"), 0o600); err != nil {
		t.Fatalf("Expected file written, got: %v", err)
	}

	known, err := LoadKnownServers(path)
	if err != nil {
		t.Fatalf("Expected known servers, got: %v", err)
	}
	if got, ok := known.Find("127.0.0.1:8080"); !ok || got != pin {
		t.Fatalf("Expected pin, got: %q, %v", got, ok)
	}
}

func TestLoadKnownServersRejectsInvalidEntries(t *testing.T) {
	pin := fingerprint.Of([]byte("pin"))
	cases := map[string]string{
		"missing pin":       "127.0.0.1:8080 sha256",
		"wrong type":        "127.0.0.1:8080 sha1 " + pin,
		"lowercase pin":     "127.0.0.1:8080 sha256 " + strings.ToLower(pin),
		"short pin":         "127.0.0.1:8080 sha256 " + pin[:len(pin)-3],
		"extra space":       "127.0.0.1:8080  sha256 " + pin,
		"extra field":       "127.0.0.1:8080 sha256 " + pin + " more",
		"no port":           "127.0.0.1 sha256 " + pin,
		"uppercase host":    "SERVER.example:443 sha256 " + pin,
		"ipv6 without [ ]":  "::1:443 sha256 " + pin,
		"duplicate address": "127.0.0.1:8080 sha256 " + pin + "\n127.0.0.1:8080 sha256 " + fingerprint.Of([]byte("other")),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := knownServersPath(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatalf("Expected folder, got: %v", err)
			}
			if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
				t.Fatalf("Expected file written, got: %v", err)
			}

			_, err := LoadKnownServers(path)
			line := strings.Count(content, "\n") + 1
			want := "known servers: " + path + " line " + strconv.Itoa(line) + ": invalid entry"
			if err == nil || err.Error() != want {
				t.Fatalf("Expected %q, got: %v", want, err)
			}
		})
	}
}

func TestLoadKnownServersReportsUnreadableFile(t *testing.T) {
	path := knownServersPath(t)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatalf("Expected folder in place of the file, got: %v", err)
	}

	_, err := LoadKnownServers(path)
	if err == nil || !strings.HasPrefix(err.Error(), "known servers: read "+path+": ") {
		t.Fatalf("Expected read error, got: %v", err)
	}
}

func TestKnownServersSaveFailureLeavesNoTemporaryFile(t *testing.T) {
	path := knownServersPath(t)
	if err := os.MkdirAll(filepath.Join(path, "blocked"), 0o700); err != nil {
		t.Fatalf("Expected folder in place of the file, got: %v", err)
	}

	known := &KnownServers{path: path, pins: map[string]string{}}
	err := known.Save("127.0.0.1:8080", fingerprint.Of([]byte("pin")))
	if err == nil || !strings.HasPrefix(err.Error(), "known servers: write "+path+": ") {
		t.Fatalf("Expected write error, got: %v", err)
	}
	expectNoTemporaryFiles(t, filepath.Dir(path))
}

func TestServerAddress(t *testing.T) {
	cases := map[string]string{
		"wss://192.168.0.10:8080/ws":  "192.168.0.10:8080",
		"wss://Server.Example/ws":     "server.example:443",
		"WSS://server.example:443/ws": "server.example:443",
		"wss://[::1]:8443/ws":         "[::1]:8443",
		"wss://[::1]/ws":              "[::1]:443",
		"ws://localhost/ws":           "localhost:80",
	}
	for serverURL, want := range cases {
		got, err := ServerAddress(serverURL)
		if err != nil || got != want {
			t.Fatalf("%s: expected %q, got: %q, %v", serverURL, want, got, err)
		}
	}
	if _, err := ServerAddress("wss:///ws"); err == nil {
		t.Fatal("Expected error for a URL without host")
	}
}

func TestKnownServersTrustedAuthorityEntry(t *testing.T) {
	path := knownServersPath(t)
	pin := fingerprint.Of([]byte("pin"))

	known, _ := LoadKnownServers(path)
	if err := known.Save("server.example:443", TrustedAuthorityPin); err != nil {
		t.Fatalf("Expected entry saved, got: %v", err)
	}
	if err := known.Save("127.0.0.1:8080", pin); err != nil {
		t.Fatalf("Expected pin saved, got: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "server.example:443 ca\n127.0.0.1:8080 sha256 "+pin+"\n" {
		t.Fatalf("Expected ca and sha256 lines, got: %q", data)
	}

	reloaded, err := LoadKnownServers(path)
	if err != nil {
		t.Fatalf("Expected reload, got: %v", err)
	}
	if got, ok := reloaded.Find("server.example:443"); !ok || got != TrustedAuthorityPin {
		t.Fatalf("Expected trusted authority entry, got: %q, %v", got, ok)
	}

	for _, line := range []string{"server.example:443 CA", "server.example:443 ca extra", "server.example:443 sha256 ca"} {
		if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
			t.Fatalf("Expected file written, got: %v", err)
		}
		if _, err := LoadKnownServers(path); err == nil {
			t.Fatalf("Expected %q to be an invalid entry", line)
		}
	}
}
