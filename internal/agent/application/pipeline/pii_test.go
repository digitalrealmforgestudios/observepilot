package pipeline

import (
	"strings"
	"testing"
)

func TestPIIRedaction(t *testing.T) {
	r, err := NewRedactionProcessor(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetPII([]string{"email", "credit_card", "jwt", "ipv4"}); err != nil {
		t.Fatal(err)
	}
	in := "user jane.doe@example.com paid with 4111 1111 1111 1111 (order 1234567890123) from 192.168.1.20 token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abcdefgh"
	out := r.Redact(in)
	for _, leak := range []string{"jane.doe@example.com", "4111 1111 1111 1111", "192.168.1.20", "eyJhbGci"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q not redacted: %s", leak, out)
		}
	}
	if !strings.Contains(out, "1234567890123") {
		t.Errorf("non-Luhn number must be kept: %s", out)
	}
	if err := r.SetPII([]string{"bogus"}); err == nil {
		t.Error("unknown rule must be rejected")
	}
}
