package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/serviceinitialize"
)

func TestCustomLoginProviderUnavailability_NamesTheActualReasons(t *testing.T) {
	validKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	invalidKey := base64.StdEncoding.EncodeToString([]byte("too-short-key-value"))

	tests := []struct {
		name             string
		key              string
		redirectURIBase  string
		hasSessionSecret bool
		expected         []string
	}{
		{name: "everything configured", key: validKey, redirectURIBase: "https://scrumlr.example.com/login/", hasSessionSecret: true, expected: nil},
		{name: "no key", key: "", redirectURIBase: "https://scrumlr.example.com/login/", hasSessionSecret: true, expected: []string{"no settings encryption key"}},
		{name: "invalid key", key: invalidKey, redirectURIBase: "https://scrumlr.example.com/login/", hasSessionSecret: true, expected: []string{"encryption key (SCRUMLR_SETTINGS_ENCRYPTION_KEY) is invalid"}},
		{name: "no callback host", key: validKey, redirectURIBase: "", hasSessionSecret: true, expected: []string{"no auth callback host"}},
		{name: "no session secret", key: validKey, redirectURIBase: "https://scrumlr.example.com/login/", hasSessionSecret: false, expected: []string{"no session secret"}},
		{name: "nothing configured", key: "", redirectURIBase: "", hasSessionSecret: false, expected: []string{"no settings encryption key", "no auth callback host", "no session secret"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cipher, err := serviceinitialize.NewSettingsCipher(tt.key)

			reasons := customLoginProviderUnavailability(cipher, err, tt.redirectURIBase, tt.hasSessionSecret)

			require.Len(t, reasons, len(tt.expected), reasons)
			for i, expected := range tt.expected {
				assert.Contains(t, reasons[i], expected)
			}
			if tt.key != "" {
				assert.NotContains(t, strings.Join(reasons, " "), tt.key, "the key must never be logged")
			}
		})
	}
}
