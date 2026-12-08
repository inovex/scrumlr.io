package boards

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"uuid"
)

func TestBoardUpdateRequest_UnmarshalJSON_SharedNote(t *testing.T) {
	noteID := uuid.New()

	tests := []struct {
		name            string
		body            string
		wantSharedNote  *uuid.UUID
		wantClearShared bool
	}{
		{name: "absent keeps the shared note", body: `{"showAuthors": true}`},
		{name: "null clears the shared note", body: `{"sharedNote": null}`, wantClearShared: true},
		{name: "id shares a note", body: `{"sharedNote": "` + noteID.String() + `"}`, wantSharedNote: &noteID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req BoardUpdateRequest
			err := json.Unmarshal([]byte(tt.body), &req)

			assert.NoError(t, err)
			assert.Equal(t, tt.wantSharedNote, req.SharedNote)
			assert.Equal(t, tt.wantClearShared, req.ClearSharedNote)
		})
	}
}

func TestBoardUpdateRequest_UnmarshalJSON_DecodesOtherFields(t *testing.T) {
	var req BoardUpdateRequest
	err := json.Unmarshal([]byte(`{"name": "Board", "showAuthors": false, "sharedNote": null}`), &req)

	assert.NoError(t, err)
	assert.Equal(t, new("Board"), req.Name)
	assert.Equal(t, new(false), req.ShowAuthors)
	assert.True(t, req.ClearSharedNote)
}

func TestBoardUpdateRequest_UnmarshalJSON_RejectsInvalidBody(t *testing.T) {
	var req BoardUpdateRequest
	assert.Error(t, json.Unmarshal([]byte(`{"sharedNote": 42}`), &req))
	assert.Error(t, json.Unmarshal([]byte(`[]`), &req))
}
