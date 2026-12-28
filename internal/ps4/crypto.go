// Package ps4 talks to PlayStation 4 consoles on the local network: status, wake,
// rest mode and pairing. The protocol follows playactor (ISC licence, Daniel Leong)
// and the Chiaki project; see THIRD_PARTY.md.
package ps4

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
)

//go:embed keys/init.bin
var initKeys []byte

//go:embed keys/aero.bin
var aeroKeys []byte

//go:embed keys/auth_nonce.bin
var authNonceKeys []byte

//go:embed keys/auth_seed.bin
var authSeedKeys []byte

var (
	hmacModern = mustHex("20d66f5904ea7c14e557ffc52e488ac8")
	hmacLegacy = mustHex("ac078883c83a1fe811463af39ee3e377")
	legacyPin  = mustHex("3f1cc4b6dcbb3ecc50baedef9734c7c9")
	echoA      = mustHex("0149879b65398b394b3a8d48c30aef51")
	echoB      = mustHex("e1ec9c3addbd0885fc0e1d789032c004")
)

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// protocol is the Remote Play dialect, chosen by the console's system software.
type protocol struct {
	version string
	modern  bool // system software 8.00 and later
}

func protocolFor(system string) protocol {
	n, _ := strconv.Atoi(system)
	switch {
	case n >= 8_000_000:
		return protocol{"10.0", true}
	case n >= 7_000_000:
		return protocol{"9.0", false}
	}
	return protocol{"8.0", false}
}

func (p protocol) path(legacy, modern string) string {
	if p.modern {
		return modern
	}
	return legacy
}

func (p protocol) iv(nonce []byte, counter uint64) []byte {
	key := hmacLegacy
	if p.modern {
		key = hmacModern
	}
	h := hmac.New(sha256.New, key)
	h.Write(nonce)
	h.Write(binary.BigEndian.AppendUint64(nil, counter))
	return h.Sum(nil)[:16]
}

func cfb(key, iv, data []byte, decrypt bool) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	out := make([]byte, len(data))
	//lint:ignore SA1019 the console speaks CFB
	if decrypt {
		cipher.NewCFBDecrypter(block, iv).XORKeyStream(out, data)
	} else {
		cipher.NewCFBEncrypter(block, iv).XORKeyStream(out, data)
	}
	return out
}

// pinCipher derives the key and the 480-byte preface used while pairing.
func (p protocol) pinCipher(pin uint32, nonce []byte) (key, preface []byte) {
	preface = bytes.Repeat([]byte("A"), 480)
	pinBytes := binary.BigEndian.AppendUint32(nil, pin)
	key = make([]byte, 16)
	if !p.modern {
		copy(key, legacyPin)
		for i, b := range pinBytes {
			key[i] ^= b
		}
		for i := range 16 {
			preface[0x11c+i] = (nonce[i] - byte(i) - 0x29) ^ echoB[i]
		}
		return key, preface
	}
	off := int(preface[0x18d] & 0x1f)
	for i := range 16 {
		key[i] = initKeys[(i*0x20+off)%len(initKeys)]
	}
	for i, b := range pinBytes {
		key[12+i] ^= b
	}
	aero := make([]byte, 16)
	off = int(preface[0] >> 3)
	for i := range 16 {
		aero[i] = (nonce[i] ^ aeroKeys[i*0x20+off]) + 0x29 + byte(i)
	}
	copy(preface[0xc7:], aero[8:])
	copy(preface[0x191:], aero[:8])
	return key, preface
}

func (p protocol) registerBody(pin uint32, nonce []byte, fields string) (body []byte, decode func([]byte) []byte) {
	key, preface := p.pinCipher(pin, nonce)
	iv := p.iv(nonce, 0)
	return append(preface, cfb(key, iv, []byte(fields), false)...),
		func(b []byte) []byte { return cfb(key, iv, b, true) }
}

// sessionCipher encrypts what follows the handshake. Each direction counts its messages.
type sessionCipher struct {
	p          protocol
	key, nonce []byte
	out, in    uint64
}

func newSessionCipher(p protocol, rpKey, serverNonce []byte) *sessionCipher {
	key, nonce := make([]byte, 16), make([]byte, 16)
	if p.modern {
		no, so := int(serverNonce[0]>>3)*0x70, int(serverNonce[7]>>3)*0x70
		for i := range 16 {
			nonce[i] = (serverNonce[i] + 0x36 + byte(i)) ^ authNonceKeys[no+i]
			key[i] = ((authSeedKeys[so+i] ^ rpKey[i]) + 0x21 + byte(i)) ^ serverNonce[i]
		}
	} else {
		for i := range 16 {
			nonce[i] = (serverNonce[i] - byte(i) - 0x27) ^ echoA[i]
			key[i] = ((rpKey[i] - byte(i) + 0x34) ^ echoB[i]) ^ serverNonce[i]
		}
	}
	return &sessionCipher{p: p, key: key, nonce: nonce}
}

func (c *sessionCipher) encrypt(b []byte) []byte {
	out := cfb(c.key, c.p.iv(c.nonce, c.out), b, false)
	c.out++
	return out
}

func (c *sessionCipher) decrypt(b []byte) []byte {
	out := cfb(c.key, c.p.iv(c.nonce, c.in), b, true)
	c.in++
	return out
}

func (c *sessionCipher) header(b []byte) string {
	return base64.StdEncoding.EncodeToString(c.encrypt(b))
}

// wakeCredential turns the registration key into the number the wake packet carries.
func wakeCredential(registKey string) (string, error) {
	text, err := hex.DecodeString(registKey)
	if err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(string(bytes.TrimRight(text, "\x00")), 16, 64)
	if err != nil {
		return "", fmt.Errorf("registration key: %w", err)
	}
	return strconv.FormatUint(n, 10), nil
}
