//go:build darwin

package sessionfile

import (
	"os"
	"testing"
)

func TestPreferSessionFileForAdHocBinary(t *testing.T) {
	if !Preferred() {
		t.Fatal("expected ad-hoc signed test binary to prefer private session file")
	}
}

func TestPathHasCertificateSignature(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if pathHasCertificateSignature(exe) {
		t.Errorf("ad-hoc signed test binary %s reported certificate signature", exe)
	}
	if !pathHasCertificateSignature("/usr/bin/true") {
		t.Error("Apple-signed /usr/bin/true reported no certificate signature")
	}
}
