package cli

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVersion(t *testing.T) {
	res := runCommand(t, &fakeRuntime{}, "version")

	if res.err != nil {
		t.Fatalf("Expected no error, got: %v", res.err)
	}
	if res.stdout != "lightrdp v0.0.1\n" {
		t.Fatalf("Expected 'lightrdp v0.0.1', got: %q", res.stdout)
	}
	if ExitCode(res.err) != exitOK {
		t.Fatalf("Expected exit code %d, got: %d", exitOK, ExitCode(res.err))
	}
}

func TestVersionInjectedAtBuildTime(t *testing.T) {
	const injectedVersion = "v9.9.9"
	binaryPath := filepath.Join(t.TempDir(), "lightrdp")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}

	build := exec.Command("go", "build", "-trimpath",
		"-ldflags", "-X LightRDP/internal/cli.Version="+injectedVersion,
		"-o", binaryPath, "LightRDP/cmd/lightrdp")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("Expected build to succeed, got: %v\n%s", err, output)
	}

	output, err := exec.Command(binaryPath, "version").Output()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if string(output) != "lightrdp "+injectedVersion+"\n" {
		t.Fatalf("Expected 'lightrdp %s', got: %q", injectedVersion, output)
	}
}
