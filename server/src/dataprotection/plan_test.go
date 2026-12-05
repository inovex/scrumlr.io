package dataprotection

import (
	"regexp"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
)

// planUser is the user whose deletion is planned.
var planUser = uuid.New()

func candidate(id uuid.UUID, r role.Role) Candidate {
	return Candidate{ID: id, Name: "name of " + id.String(), Role: r, AccountType: common.Google}
}

func TestPlanVersion_IsAHexSha256(t *testing.T) {
	version := PlanVersion(planUser, []SoleOwnerBoard{{ID: uuid.New(), Candidates: []Candidate{}}})

	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), version)
}

func TestPlanVersion_OfAnEmptyPlanIsStable(t *testing.T) {
	assert.Equal(t, PlanVersion(planUser, nil), PlanVersion(planUser, []SoleOwnerBoard{}))
	assert.Regexp(t, regexp.MustCompile(`^[0-9a-f]{64}$`), PlanVersion(planUser, nil))
}

func TestPlanVersion_DoesNotDependOnTheOrderOfBoardsAndCandidates(t *testing.T) {
	boardA, boardB := uuid.New(), uuid.New()
	moderator, participant := uuid.New(), uuid.New()

	first := PlanVersion(planUser, []SoleOwnerBoard{
		{ID: boardA, Candidates: []Candidate{candidate(moderator, role.ModeratorRole), candidate(participant, role.ParticipantRole)}},
		{ID: boardB, Candidates: []Candidate{}},
	})
	second := PlanVersion(planUser, []SoleOwnerBoard{
		{ID: boardB, Candidates: []Candidate{}},
		{ID: boardA, Candidates: []Candidate{candidate(participant, role.ParticipantRole), candidate(moderator, role.ModeratorRole)}},
	})

	assert.Equal(t, first, second)
}

func TestPlanVersion_IgnoresNamesRolesAndParticipantCounts(t *testing.T) {
	board, user := uuid.New(), uuid.New()
	name := "Retro"

	plain := PlanVersion(planUser, []SoleOwnerBoard{{ID: board, Candidates: []Candidate{candidate(user, role.ParticipantRole)}}})
	decorated := PlanVersion(planUser, []SoleOwnerBoard{{ID: board, Name: &name, ParticipantCount: 12, Candidates: []Candidate{
		{ID: user, Name: "renamed", Role: role.ModeratorRole, AccountType: common.GitHub},
	}}})

	assert.Equal(t, plain, decorated)
}

func TestPlanVersion_ChangesWithTheBoardsAndCandidates(t *testing.T) {
	board, other := uuid.New(), uuid.New()
	user, newcomer := uuid.New(), uuid.New()
	base := []SoleOwnerBoard{{ID: board, Candidates: []Candidate{candidate(user, role.ParticipantRole)}}}

	variants := map[string][]SoleOwnerBoard{
		"candidate joined":  {{ID: board, Candidates: []Candidate{candidate(user, role.ParticipantRole), candidate(newcomer, role.ParticipantRole)}}},
		"candidate left":    {{ID: board, Candidates: []Candidate{}}},
		"candidate swapped": {{ID: board, Candidates: []Candidate{candidate(newcomer, role.ParticipantRole)}}},
		"board added":       append([]SoleOwnerBoard{{ID: other, Candidates: []Candidate{}}}, base...),
		"other board":       {{ID: other, Candidates: []Candidate{candidate(user, role.ParticipantRole)}}},
		"no board":          {},
	}
	for name, variant := range variants {
		t.Run(name, func(t *testing.T) {
			assert.NotEqual(t, PlanVersion(planUser, base), PlanVersion(planUser, variant))
		})
	}
}

func TestPlanVersion_KeepsCandidatesOfDifferentBoardsApart(t *testing.T) {
	boardA, boardB := uuid.New(), uuid.New()
	user := uuid.New()

	onA := PlanVersion(planUser, []SoleOwnerBoard{{ID: boardA, Candidates: []Candidate{candidate(user, role.ParticipantRole)}}, {ID: boardB, Candidates: []Candidate{}}})
	onB := PlanVersion(planUser, []SoleOwnerBoard{{ID: boardA, Candidates: []Candidate{}}, {ID: boardB, Candidates: []Candidate{candidate(user, role.ParticipantRole)}}})

	assert.NotEqual(t, onA, onB)
}

func TestNewBackupNotice_WithoutConfiguredRotationIsGeneral(t *testing.T) {
	assert.Equal(t, auditlog.BackupNotice{Key: BackupNoticeGeneral, Days: nil}, NewBackupNotice(nil))
}

func TestNewBackupNotice_WithConfiguredRotationNamesTheDays(t *testing.T) {
	days := 30

	notice := NewBackupNotice(&days)

	assert.Equal(t, BackupNoticeWithDays, notice.Key)
	if assert.NotNil(t, notice.Days) {
		assert.Equal(t, 30, *notice.Days)
	}
}

func TestPlanVersion_DiffersBetweenUsers(t *testing.T) {
	boards := []SoleOwnerBoard{{ID: uuid.New(), Candidates: []Candidate{}}}

	assert.NotEqual(t, PlanVersion(uuid.New(), boards), PlanVersion(uuid.New(), boards), "a plan cannot be used for another user")
	assert.NotEqual(t, PlanVersion(uuid.New(), nil), PlanVersion(uuid.New(), nil))
}
