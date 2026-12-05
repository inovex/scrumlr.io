package adminlookup

import (
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
)

func TestParseSearchQuery_InterpretsTheTerm(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name     string
		query    string
		expected SearchQuery
	}{
		{name: "uuid is an id", query: id.String(), expected: SearchQuery{Kind: QueryByID, ID: id}},
		{name: "upper case uuid is an id", query: strings.ToUpper(id.String()), expected: SearchQuery{Kind: QueryByID, ID: id}},
		{name: "uuid with surrounding spaces is an id", query: "  " + id.String() + "\t", expected: SearchQuery{Kind: QueryByID, ID: id}},
		{name: "board link is a board", query: "https://scrumlr.example.org/board/" + id.String(), expected: SearchQuery{Kind: QueryByBoardLink, ID: id}},
		{name: "relative board link is a board", query: "/board/" + id.String(), expected: SearchQuery{Kind: QueryByBoardLink, ID: id}},
		{name: "sub prefix is a provider subject", query: "sub:108234567890123456789", expected: SearchQuery{Kind: QueryBySubject, Subject: "108234567890123456789"}},
		{name: "subject is trimmed", query: " sub: 4711 ", expected: SearchQuery{Kind: QueryBySubject, Subject: "4711"}},
		{name: "anything else is a name prefix", query: "Ada", expected: SearchQuery{Kind: QueryByName, NamePrefix: "Ada"}},
		{name: "name prefix is trimmed but keeps its case", query: "  Ada Lo ", expected: SearchQuery{Kind: QueryByName, NamePrefix: "Ada Lo"}},
		{name: "three characters with umlaut are enough", query: "Äbe", expected: SearchQuery{Kind: QueryByName, NamePrefix: "Äbe"}},
		{name: "like wildcards are part of the name", query: "50%_", expected: SearchQuery{Kind: QueryByName, NamePrefix: "50%_"}},
		{name: "a uuid-like name that is no uuid is a name", query: "not-a-uuid", expected: SearchQuery{Kind: QueryByName, NamePrefix: "not-a-uuid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := ParseSearchQuery(tt.query, "")

			require.NoError(t, err)
			assert.Equal(t, tt.expected, parsed)
		})
	}
}

func TestParseSearchQuery_RejectsNamesShorterThanThreeCharacters(t *testing.T) {
	for _, query := range []string{"", "   ", "A", "Ad", " Ad ", "Äb"} {
		t.Run(query, func(t *testing.T) {
			_, err := ParseSearchQuery(query, "")

			assert.ErrorIs(t, err, ErrQueryTooShort)
		})
	}
}

func TestParseSearchQuery_AcceptsKnownAccountTypesAsFilter(t *testing.T) {
	parsed, err := ParseSearchQuery("Ada", "GOOGLE")

	require.NoError(t, err)
	require.NotNil(t, parsed.AccountType)
	assert.Equal(t, common.Google, *parsed.AccountType)
}

func TestParseSearchQuery_AcceptsAnonymousAsFilter(t *testing.T) {
	parsed, err := ParseSearchQuery(uuid.New().String(), "ANONYMOUS")

	require.NoError(t, err)
	require.NotNil(t, parsed.AccountType)
	assert.Equal(t, common.Anonymous, *parsed.AccountType)
}

func TestParseSearchQuery_WithoutFilterFindsAllAccountTypes(t *testing.T) {
	parsed, err := ParseSearchQuery("Ada", "")

	require.NoError(t, err)
	assert.Nil(t, parsed.AccountType)
}

func TestParseSearchQuery_RejectsUnknownAccountTypes(t *testing.T) {
	_, err := ParseSearchQuery("Ada", "MYSPACE")

	assert.ErrorIs(t, err, ErrInvalidFilter)
}

func TestParseBoardQuery_AcceptsUUIDsAndBoardLinks(t *testing.T) {
	id := uuid.New()
	for _, query := range []string{
		id.String(),
		" " + id.String() + " ",
		strings.ToUpper(id.String()),
		"https://scrumlr.example.org/board/" + id.String(),
		"/board/" + id.String(),
	} {
		t.Run(query, func(t *testing.T) {
			parsed, err := ParseBoardQuery(query)

			require.NoError(t, err)
			assert.Equal(t, id, parsed)
		})
	}
}

func TestParseBoardQuery_RejectsEverythingElse(t *testing.T) {
	for _, query := range []string{"", "Retro", "sub:4711", "https://scrumlr.example.org/board/not-a-uuid", "https://scrumlr.example.org/"} {
		t.Run(query, func(t *testing.T) {
			_, err := ParseBoardQuery(query)

			assert.ErrorIs(t, err, ErrInvalidBoardQuery)
		})
	}
}

func TestCursor_RoundTripsThePosition(t *testing.T) {
	position := Keyset{Rank: 2, At: time.Date(2026, 3, 4, 5, 6, 7, 891011000, time.UTC), ID: uuid.New()}

	cursor := EncodeCursor(position)
	require.NotEmpty(t, cursor)
	decoded, err := DecodeCursor(cursor)

	require.NoError(t, err)
	assert.Equal(t, position.Rank, decoded.Rank)
	assert.True(t, position.At.Equal(decoded.At), "expected %s, got %s", position.At, decoded.At)
	assert.Equal(t, position.ID, decoded.ID)
}

func TestCursor_IsOpaqueAndURLSafe(t *testing.T) {
	position := Keyset{At: time.Now().UTC(), ID: uuid.New()}

	cursor := EncodeCursor(position)

	require.NotEmpty(t, cursor)
	assert.NotContains(t, cursor, position.ID.String(), "the cursor is opaque")
	assert.NotContainsf(t, cursor, "+", "base64url")
	assert.NotContainsf(t, cursor, "/", "base64url")
}

func TestCursor_RejectsCursorsNotCreatedByTheServer(t *testing.T) {
	for _, cursor := range []string{"garbage", "%%%", "e30", "eyJmb28iOiJiYXIifQ"} {
		t.Run(cursor, func(t *testing.T) {
			_, err := DecodeCursor(cursor)

			assert.ErrorIs(t, err, ErrInvalidCursor)
		})
	}
}

func TestEscapeLike_MakesWildcardsLiteral(t *testing.T) {
	tests := map[string]string{
		"Ada":      "Ada",
		"50%":      `50\%`,
		"a_b":      `a\_b`,
		`back\sl`:  `back\\sl`,
		"%_\\":     `\%\_\\`,
		"Äbelmann": "Äbelmann",
	}
	for input, expected := range tests {
		t.Run(input, func(t *testing.T) {
			assert.Equal(t, expected, escapeLike(input))
		})
	}
}

func TestParseSearchQuery_RejectsSubjectSearchesWithoutSubject(t *testing.T) {
	for _, query := range []string{"sub:", "sub:   ", " SUB: \t"} {
		t.Run(query, func(t *testing.T) {
			_, err := ParseSearchQuery(query, "")

			assert.ErrorIs(t, err, ErrQueryTooShort)
		})
	}
}

func TestParseSearchQuery_SubjectPrefixIgnoresCase(t *testing.T) {
	parsed, err := ParseSearchQuery("SUB:4711", "")

	require.NoError(t, err)
	assert.Equal(t, SearchQuery{Kind: QueryBySubject, Subject: "4711"}, parsed)
}

func TestParseSearchQuery_RejectsControlCharacters(t *testing.T) {
	for _, query := range []string{"Ada\x00", "Ad\x00a Lovelace", "sub:47\x0011", "Ada\x1bLove", "Ada\u0085x", "Ada\nLovelace", "Ada\xff"} {
		t.Run(query, func(t *testing.T) {
			_, err := ParseSearchQuery(query, "")

			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}
