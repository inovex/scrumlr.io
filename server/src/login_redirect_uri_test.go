package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoginRedirectURIBase(t *testing.T) {
	tests := []struct {
		name         string
		callbackHost string
		basePath     string
		expected     string
	}{
		{name: "root base path", callbackHost: "https://scrumlr.example.com", basePath: "/", expected: "https://scrumlr.example.com/login/"},
		{name: "base path and trailing slash on host", callbackHost: "https://scrumlr.example.com/", basePath: "/api", expected: "https://scrumlr.example.com/api/login/"},
		{name: "no callback host means no login providers", callbackHost: "", basePath: "/api", expected: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, loginRedirectURIBase(tt.callbackHost, tt.basePath))
		})
	}
}
