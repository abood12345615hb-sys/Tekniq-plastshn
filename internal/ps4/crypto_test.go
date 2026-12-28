package ps4

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// Vectors come from playactor 0.5.2, which works against real consoles.
type vectors struct {
	Crypto     []struct{ System, Nonce, Pin, Register, Key, Enc1, Enc2 string }
	Credential struct{ Regist, Want string }
	Account    struct {
		UserID string `json:"user_id"`
		Want   string
	}
	Wake string
}

func load(t *testing.T) (v vectors) {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func unhex(s string) []byte { b, _ := hex.DecodeString(s); return b }

func TestCryptoMatchesReference(t *testing.T) {
	for _, c := range load(t).Crypto {
		proto := protocolFor(c.System)
		body, _ := proto.registerBody(1234567, unhex(c.Nonce), "Client-Type: x\r\nNp-AccountId: AAECAwQFBgc=\r\n")
		if hex.EncodeToString(body) != c.Register {
			t.Errorf("%s: registration payload differs", c.System)
		}
		sc := newSessionCipher(proto, unhex(c.Key), unhex(c.Nonce))
		if got := hex.EncodeToString(sc.encrypt([]byte("hello world 12345 hello"))); got != c.Enc1 {
			t.Errorf("%s: first packet %s want %s", c.System, got, c.Enc1)
		}
		if got := hex.EncodeToString(sc.encrypt([]byte{1, 2, 3})); got != c.Enc2 {
			t.Errorf("%s: second packet %s want %s", c.System, got, c.Enc2)
		}
	}
}

func TestIdentifiersMatchReference(t *testing.T) {
	v := load(t)
	if got, err := wakeCredential(v.Credential.Regist); err != nil || got != v.Credential.Want {
		t.Errorf("credential %q %v", got, err)
	}
	if got := string(wakeMessage(v.Credential.Want)); got != v.Wake {
		t.Errorf("wake message\n%q\n%q", got, v.Wake)
	}
}
