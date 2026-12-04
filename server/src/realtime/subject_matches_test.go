package realtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSubjectMatches(t *testing.T) {
	tests := []struct {
		name    string
		subject string
		matches bool
	}{
		{name: "one token for the wildcard", subject: "user.6f1b3a52-2d8e-4c3a-9a57-0f6a3c9a1e01.revoked", matches: true},
		{name: "the wildcard stands for exactly one token", subject: "user.a.b.revoked", matches: false},
		{name: "an empty token is still one token", subject: "user..revoked", matches: true},
		{name: "missing token", subject: "user.revoked", matches: false},
		{name: "other prefix", subject: "board.a.revoked", matches: false},
		{name: "other suffix", subject: "user.a.updated", matches: false},
		{name: "prefix must match the whole token", subject: "users.a.revoked", matches: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.matches, subjectMatches("user.*.revoked", tt.subject))
		})
	}
}
