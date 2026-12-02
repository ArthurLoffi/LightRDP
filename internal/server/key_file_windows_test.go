//go:build windows

package server

import (
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestCreatedKeyFileOnlyAllowsCurrentUser(t *testing.T) {
	dir := t.TempDir()
	auto, err := LoadOrCreateCertificate(dir, "127.0.0.1", time.Now())
	if err != nil {
		t.Fatalf("Expected certificate created, got: %v", err)
	}

	sd, err := windows.GetNamedSecurityInfo(filepath.Clean(auto.KeyFile), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("Expected key file security info, got: %v", err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatalf("Expected security descriptor control, got: %v", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatal("Expected protected DACL without inherited entries")
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("Expected DACL, got: %v", err)
	}
	if dacl.AceCount != 1 {
		t.Fatalf("Expected 1 ACE, got: %d", dacl.AceCount)
	}

	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatalf("Expected ACE, got: %v", err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("Expected current user, got: %v", err)
	}
	sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	if !sid.Equals(user.User.Sid) {
		t.Fatalf("Expected ACE for %s, got: %s", user.User.Sid, sid)
	}
}
