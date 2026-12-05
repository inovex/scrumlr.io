package dataprotection

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode/utf8"

	"uuid"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// PlanVersion returns the version of the plan of deleting the user: a hex sha256 over the user id and the boards
// sorted by id with their candidate ids sorted. Names, roles, counts and the order of the input do not change the
// version; the plan of one user is never valid for another.
func PlanVersion(userID uuid.UUID, boards []SoleOwnerBoard) string {
	sorted := slices.Clone(boards)
	slices.SortFunc(sorted, func(a, b SoleOwnerBoard) int { return a.ID.Compare(b.ID) })

	hash := sha256.New()
	hash.Write([]byte(userID.String()))
	hash.Write([]byte{'\n'})
	for _, board := range sorted {
		candidates := make([]uuid.UUID, 0, len(board.Candidates))
		for _, candidate := range board.Candidates {
			candidates = append(candidates, candidate.ID)
		}
		slices.SortFunc(candidates, uuid.UUID.Compare)

		// one line per board: "<board>:<candidate>,<candidate>"; ids have a fixed length, so lines cannot collide
		hash.Write([]byte(board.ID.String()))
		hash.Write([]byte{':'})
		for i, candidate := range candidates {
			if i > 0 {
				hash.Write([]byte{','})
			}
			hash.Write([]byte(candidate.String()))
		}
		hash.Write([]byte{'\n'})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// NewBackupNotice returns the notice for the configured backup rotation in days; nil gives the general notice.
func NewBackupNotice(days *int) auditlog.BackupNotice {
	if days == nil {
		return auditlog.BackupNotice{Key: BackupNoticeGeneral}
	}
	value := *days
	return auditlog.BackupNotice{Key: BackupNoticeWithDays, Days: &value}
}

// maxActorLabelLength is the length of actor_label in the audit log.
const maxActorLabelLength = 64

// actorLabel is the name of the acting admin as stored with a deletion: longer names are cut to fit the audit log
// and end with an ellipsis, so a long name never blocks a deletion.
func actorLabel(name string) string {
	if utf8.RuneCountInString(name) <= maxActorLabelLength {
		return name
	}
	runes := []rune(name)
	return string(runes[:maxActorLabelLength-1]) + "…"
}

// candidatesOf returns the participants who can take over a board: moderators first, then participants, each by
// joinedAt; banned users are left out.
func candidatesOf(participants []Participant) []Candidate {
	eligible := make([]Participant, 0, len(participants))
	for _, participant := range participants {
		if participant.Banned || participant.Role == role.OwnerRole {
			continue
		}
		eligible = append(eligible, participant)
	}
	slices.SortStableFunc(eligible, func(a, b Participant) int {
		if rank := roleRank(a.Role) - roleRank(b.Role); rank != 0 {
			return rank
		}
		if c := a.JoinedAt.Compare(b.JoinedAt); c != 0 {
			return c
		}
		return a.UserID.Compare(b.UserID)
	})

	candidates := make([]Candidate, 0, len(eligible))
	for _, participant := range eligible {
		candidates = append(candidates, Candidate{
			ID:          participant.UserID,
			Name:        participant.Name,
			Role:        participant.Role,
			AccountType: participant.AccountType,
		})
	}
	return candidates
}

func roleRank(r role.Role) int {
	if r == role.ModeratorRole {
		return 0
	}
	return 1
}

// newPlan builds the plan of deleting a user from the boards the user owns alone and the counts.
func newPlan(userID uuid.UUID, owned []OwnedBoard, counts PlanCounts, notice auditlog.BackupNotice) DeletionPlan {
	boards := make([]SoleOwnerBoard, 0, len(owned))
	for _, board := range owned {
		boards = append(boards, SoleOwnerBoard{
			ID:               board.ID,
			Name:             board.Name,
			ParticipantCount: board.ParticipantCount,
			Candidates:       candidatesOf(board.Participants),
		})
	}
	return DeletionPlan{
		PlanVersion:     PlanVersion(userID, boards),
		Counts:          counts,
		SoleOwnerBoards: boards,
		BackupNotice:    notice,
	}
}

// isAdmin tells whether the user is an instance admin; anonymous users never are, whatever role is stored.
func isAdmin(user User) bool {
	return user.InstanceRole == users.InstanceRoleAdmin && user.AccountType != common.Anonymous
}

// providerName is the slug of an OIDC provider ("oidc" for the provider of the deployment, nil for deleted
// providers), the lower case account type for the other providers and nil for anonymous users.
func providerName(user User) *string {
	switch user.AccountType {
	case common.Anonymous:
		return nil
	case common.TypeOIDC:
		if user.OIDCProviderID != nil && *user.OIDCProviderID == users.DeploymentOIDCProviderID {
			name := strings.ToLower(string(common.TypeOIDC))
			return &name
		}
		return user.OIDCProviderSlug
	}
	name := strings.ToLower(string(user.AccountType))
	return &name
}
