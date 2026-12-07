package secretbox

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestSealOpen(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	if k, err := ParseKey(base64.StdEncoding.EncodeToString(key)); err != nil || !bytes.Equal(k, key) {
		t.Fatalf("parse: %v", err)
	}
	if _, err := ParseKey("short"); err == nil {
		t.Fatal("short key accepted")
	}
	b, _ := New(key)
	ct, err := b.Seal([]byte("hunter2"), []byte("srv_1"))
	if err != nil || bytes.Contains(ct, []byte("hunter2")) {
		t.Fatalf("seal: %v", err)
	}
	if pt, err := b.Open(ct, []byte("srv_1")); err != nil || string(pt) != "hunter2" {
		t.Fatalf("open: %q %v", pt, err)
	}
	if _, err := b.Open(ct, []byte("srv_2")); err == nil {
		t.Fatal("ciphertext moved to another server must not decrypt")
	}
	other, _ := New(bytes.Repeat([]byte{2}, 32))
	if _, err := other.Open(ct, []byte("srv_1")); err == nil {
		t.Fatal("wrong key decrypted")
	}
}
