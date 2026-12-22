package common

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestContextWithValues(t *testing.T) {
	ctx := context.Background()
	got := ContextWithValues(ctx, "first", 1, "second", "value")

	assert.Equal(t, 1, got.Value("first"))
	assert.Equal(t, "value", got.Value("second"))
	assert.Nil(t, ctx.Value("first"))
}

func TestContextWithValuesWithNoValues(t *testing.T) {
	ctx := context.Background()
	got := ContextWithValues(ctx)

	assert.Equal(t, ctx, got)
	assert.Nil(t, got.Value("key"))
}
