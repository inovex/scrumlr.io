package common

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestColorEnum(t *testing.T) {
	values := []Color{ColorBacklogBlue, ColorGoalGreen, ColorValueViolet, ColorOnlineOrange, ColorPlanningPink, ColorPokerPurple, ColorYieldingYellow}
	for _, value := range values {
		var color Color
		err := color.UnmarshalJSON(fmt.Appendf(nil, "\"%s\"", value))
		assert.Nil(t, err)
		assert.Equal(t, color, value)
	}
}

func TestUnmarshalColorNil(t *testing.T) {
	var color Color
	err := color.UnmarshalJSON(nil)
	assert.NotNil(t, err)
}

func TestUnmarshalColorEmptyString(t *testing.T) {
	var color Color
	err := color.UnmarshalJSON([]byte(""))
	assert.NotNil(t, err)
}

func TestUnmarshalColorEmptyStringWithQuoatation(t *testing.T) {
	var color Color
	err := color.UnmarshalJSON([]byte("\"\""))
	assert.NotNil(t, err)
}

func TestUnmarshalColorRandomValue(t *testing.T) {
	var color Color
	err := color.UnmarshalJSON([]byte("\"SOME_RANDOM_VALUE\""))
	assert.NotNil(t, err)
}
