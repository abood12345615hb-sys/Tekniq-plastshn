package secret

import (
	"path/filepath"
	"testing"
)

func TestRoundTripAndTamper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	sealed := b.Seal([]byte("key"))
	again, _ := Load(path)
	if got, err := again.Open(sealed); err != nil || string(got) != "key" {
		t.Fatalf("%q %v", got, err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := again.Open(sealed); err == nil {
		t.Fatal("tampered data accepted")
	}
	if _, err := again.Open(nil); err == nil {
		t.Fatal("empty data accepted")
	}
}
