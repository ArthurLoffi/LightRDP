package fingerprint

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

func Of(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

func IsValid(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != sha256.Size {
		return false
	}
	for _, part := range parts {
		if len(part) != 2 || !isUpperHex(part[0]) || !isUpperHex(part[1]) {
			return false
		}
	}
	return true
}

func isUpperHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'F'
}
