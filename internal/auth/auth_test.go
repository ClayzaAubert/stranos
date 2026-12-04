package auth

import "testing"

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
