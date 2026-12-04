package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"
)

func testKey(t *testing.T) Key {
	t.Helper()
	raw := bytes.Repeat([]byte{7}, 32)
	k, err := ParseKey(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEncryptRoundTrip(t *testing.T) {
	k := testKey(t)
	aad := []byte("project:01A")
	ct, err := k.Encrypt([]byte("secret value"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("secret value")) {
		t.Fatal("ciphertext contains plaintext")
	}
	pt, err := k.Decrypt(ct, aad)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != "secret value" {
		t.Fatalf("got %q", pt)
	}
}

func TestDecryptRejects(t *testing.T) {
	k := testKey(t)
	ct, err := k.Encrypt([]byte("value"), []byte("aad"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Decrypt(ct, []byte("other")); err == nil {
		t.Fatal("wrong aad must fail")
	}
	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := k.Decrypt(tampered, []byte("aad")); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
	if _, err := k.Decrypt(ct[:10], []byte("aad")); err == nil {
		t.Fatal("short ciphertext must fail")
	}
}

func TestParseKeyValidation(t *testing.T) {
	if _, err := ParseKey(""); err == nil {
		t.Fatal("empty key must fail")
	}
	if _, err := ParseKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("short key must fail")
	}
}

func TestULID(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	id := NewULID(at)
	if len(id) != 26 || !ValidateULID(id) {
		t.Fatalf("invalid ulid %q", id)
	}
	other := NewULID(at.Add(time.Second))
	if id == other {
		t.Fatal("ulids must differ")
	}
	if !(id < other) {
		t.Fatalf("ulids must sort by time: %q %q", id, other)
	}
	for _, bad := range []string{"", "01ABC", "01abcdefghijklmnopqrstuvwx", "81ABCDEFGHJKMNPQRSTVWXYZ0"} {
		if ValidateULID(bad) {
			t.Errorf("expected invalid: %q", bad)
		}
	}
}
