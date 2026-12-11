package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestOfFormatsSHA256AsUppercaseHexPairs(t *testing.T) {
	data := []byte("certificate")
	sum := sha256.Sum256(data)
	want := strings.ToUpper(hex.EncodeToString(sum[:]))

	got := Of(data)
	if strings.ReplaceAll(got, ":", "") != want {
		t.Fatalf("Expected SHA-256 %s, got: %s", want, got)
	}
	if len(strings.Split(got, ":")) != 32 {
		t.Fatalf("Expected 32 pairs, got: %s", got)
	}
	if !IsValid(got) {
		t.Fatalf("Expected %s to be valid", got)
	}
}

func TestIsValidRejectsMalformedValues(t *testing.T) {
	valid := Of([]byte("x"))
	cases := map[string]string{
		"empty":     "",
		"lowercase": strings.ToLower(valid),
		"short":     valid[:len(valid)-3],
		"long":      valid + ":AA",
		"no colons": strings.ReplaceAll(valid, ":", ""),
		"not hex":   "ZZ" + valid[2:],
		"triple":    "AAA" + valid[2:],
	}
	for name, value := range cases {
		if IsValid(value) {
			t.Fatalf("%s: expected %q to be invalid", name, value)
		}
	}
}
