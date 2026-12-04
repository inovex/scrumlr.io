package info

import (
	"time"

	"scrumlr.io/server/common"
)

type Info struct {
	AuthProvider                  []common.AccountType `json:"authProvider"`
	AnonymousLoginDisabled        bool                 `json:"anonymousLoginDisabled"`
	AllowAnonymousCustomTemplates bool                 `json:"allowAnonymousCustomTemplates"`
	AllowAnonymousBoardCreation   bool                 `json:"allowAnonymousBoardCreation"`
	AllowAnonymousHistory         bool                 `json:"allowAnonymousHistory"`
	AllowAnonymousJoin            bool                 `json:"allowAnonymousJoin"`
	ServerTime                    time.Time            `json:"serverTime"`
	FeedbackEnabled               bool                 `json:"feedbackEnabled"`
	BoardDefaults                 BoardDefaults        `json:"boardDefaults"`
	AllowedAccessPolicies         []string             `json:"allowedAccessPolicies"`
	LoginProviders                []LoginProvider      `json:"loginProviders"`
}

// BoardDefaults are the instance defaults for new boards.
type BoardDefaults struct {
	AccessPolicy          string `json:"accessPolicy"`
	ShowAuthors           bool   `json:"showAuthors"`
	ShowNotesOfOtherUsers bool   `json:"showNotesOfOtherUsers"`
	ShowNoteReactions     bool   `json:"showNoteReactions"`
	AllowStacking         bool   `json:"allowStacking"`
}

// LoginProvider is a login provider shown on the login page. The id is used in /login/{id}.
type LoginProvider struct {
	ID          string             `json:"id"`
	Type        common.AccountType `json:"type"`
	DisplayName *string            `json:"displayName,omitempty"`
}
