package httpapi

import "testing"

func TestVerifiedPhone(t *testing.T) {
	for _, tc := range []struct {
		jid   string
		group bool
		want  string
	}{
		{"6281234567890@s.whatsapp.net", false, "+6281234567890"},
		{"6281234567890@s.whatsapp.net", true, ""},
		{"12345@lid", false, ""},
		{"12345@g.us", false, ""},
		{"12345@s.whatsapp.net.example", false, ""},
	} {
		if got := verifiedPhone(tc.jid, tc.group); got != tc.want {
			t.Errorf("verifiedPhone(%q, %t) = %q, want %q", tc.jid, tc.group, got, tc.want)
		}
	}
}
