package auth

import (
	"testing"
	"time"
)

func TestStateToken(t *testing.T) {
	s := &Service{secret: []byte("0123456789abcdef0123456789abcdef")}
	tok := s.StateToken()
	if tok == "" || !s.VerifyState(tok) {
		t.Fatal("valid state rejected")
	}
	if s.VerifyState("") || s.VerifyState("nonce") || s.VerifyState("nonce.badsig") {
		t.Fatal("invalid state accepted")
	}
	other := &Service{secret: []byte("ffffffffffffffffffffffffffffffff")}
	if other.VerifyState(tok) {
		t.Fatal("state must be bound to the secret")
	}
	if s.StateToken() == tok {
		t.Fatal("state must be random")
	}
}

func TestCheckCSRF(t *testing.T) {
	cases := []struct {
		session, header string
		ok              bool
	}{
		{"abc", "abc", true},
		{"abc", "abd", false},
		{"abc", "", false},
		{"", "", false},
		{"", "abc", false},
		{"abc", "abcd", false},
	}
	for _, tc := range cases {
		if got := CheckCSRF(tc.session, tc.header); got != tc.ok {
			t.Errorf("CheckCSRF(%q, %q) = %v, want %v", tc.session, tc.header, got, tc.ok)
		}
	}
}

func TestSetupState(t *testing.T) {
	now := time.Unix(1700000000, 0)
	s := &Service{secret: []byte("0123456789abcdef0123456789abcdef"), Now: func() time.Time { return now }}
	tok := s.SetupState("USER123", 10*time.Minute)
	got, ok := s.VerifySetupState(tok)
	if !ok || got != "USER123" {
		t.Fatalf("valid setup state rejected: %q %v", got, ok)
	}
	if _, ok := s.VerifySetupState(tok + "x"); ok {
		t.Fatal("tampered signature accepted")
	}
	if _, ok := s.VerifySetupState(""); ok {
		t.Fatal("empty state accepted")
	}
	now = now.Add(11 * time.Minute)
	if _, ok := s.VerifySetupState(tok); ok {
		t.Fatal("expired state accepted")
	}
	other := &Service{secret: []byte("ffffffffffffffffffffffffffffffff"), Now: func() time.Time { return now }}
	if _, ok := other.VerifySetupState(tok); ok {
		t.Fatal("state must be bound to the secret")
	}
}
