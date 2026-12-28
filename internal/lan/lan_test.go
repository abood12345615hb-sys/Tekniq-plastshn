package lan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileFromTheApp(t *testing.T) {
	File = filepath.Join(t.TempDir(), "net.txt")
	defer func() { File = "" }()
	if len(Nets()) != 0 || DNS() != "" {
		t.Fatal("missing file must be harmless")
	}
	os.WriteFile(File, []byte("192.168.43.1/24\njunk\n127.0.0.1/8\ndns=192.168.43.129\n"), 0o600)
	b := Broadcasts()
	if len(Nets()) != 1 || len(b) != 2 || b[1].String() != "192.168.43.255" || DNS() != "192.168.43.129" {
		t.Fatal(Nets(), b, DNS())
	}
}
