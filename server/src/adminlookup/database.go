package adminlookup

import (
	"context"
	"fmt"
	"strings"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// DatabaseUser is a user with the stored instance role, the number of board sessions and, for OIDC users, the
// provider (slug is nil for the provider of the deployment and for deleted providers).
type DatabaseUser struct {
	ID               uuid.UUID          `bun:"id,type:uuid"`
	Name             string             `bun:"name"`
	AccountType      common.AccountType `bun:"account_type"`
	CreatedAt        time.Time          `bun:"created_at"`
	InstanceRole     users.InstanceRole `bun:"instance_role"`
	BoardCount       int                `bun:"board_count"`
	OIDCProviderID   *uuid.UUID         `bun:"oidc_provider_id,type:uuid"`
	OIDCProviderSlug *string            `bun:"oidc_provider_slug"`
}

// DatabaseIdentity is a row of one of the provider tables (github_users, …, oidc_users) with its full subject.
type DatabaseIdentity struct {
	ProviderType     common.AccountType `bun:"provider_type"`
	OIDCProviderID   *uuid.UUID         `bun:"oidc_provider_id,type:uuid"`
	OIDCProviderSlug *string            `bun:"oidc_provider_slug"`
	Subject          string             `bun:"subject"`
}

// DatabaseUserBoard is a board session of a user with the number of OWNER sessions on that board.
type DatabaseUserBoard struct {
	ID               uuid.UUID `bun:"id,type:uuid"`
	Name             *string   `bun:"name"`
	Role             role.Role `bun:"role"`
	JoinedAt         time.Time `bun:"joined_at"`
	OwnerCount       int       `bun:"owner_count"`
	ParticipantCount int       `bun:"participant_count"`
}

// DatabaseBoard is a board with its first OWNER (by joinedAt), if any.
type DatabaseBoard struct {
	ID               uuid.UUID           `bun:"id,type:uuid"`
	Name             *string             `bun:"name"`
	CreatedAt        time.Time           `bun:"created_at"`
	LastModifiedAt   time.Time           `bun:"last_modified_at"`
	AccessPolicy     boards.AccessPolicy `bun:"access_policy"`
	ParticipantCount int                 `bun:"participant_count"`
	OwnerID          *uuid.UUID          `bun:"owner_id,type:uuid"`
	OwnerName        *string             `bun:"owner_name"`
	OwnerAccountType *common.AccountType `bun:"owner_account_type"`
}

// DatabaseParticipant is a board session with the user's name and account type.
type DatabaseParticipant struct {
	UserID      uuid.UUID          `bun:"user_id,type:uuid"`
	Name        string             `bun:"name"`
	Role        role.Role          `bun:"role"`
	AccountType common.AccountType `bun:"account_type"`
	Banned      bool               `bun:"banned"`
	JoinedAt    time.Time          `bun:"joined_at"`
}

// Database reads users and boards for admins. Single lookups return sql.ErrNoRows if nothing exists.
type Database interface {
	GetUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error)
	// FindUsersByNamePrefix finds users whose name starts with prefix, ignoring case; % and _ in prefix are
	// literal. Sorted by name, createdAt; at most limit users.
	FindUsersByNamePrefix(ctx context.Context, prefix string, accountType *common.AccountType, limit int) ([]DatabaseUser, error)
	// FindUsersBySubject finds users whose subject in any provider table equals subject.
	FindUsersBySubject(ctx context.Context, subject string) ([]DatabaseUser, error)
	GetIdentities(ctx context.Context, userID uuid.UUID) ([]DatabaseIdentity, error)
	GetUserCounts(ctx context.Context, userID uuid.UUID) (UserCounts, error)
	// ListUserBoards lists the board sessions of a user sorted by joinedAt DESC, board id, after the keyset.
	ListUserBoards(ctx context.Context, userID uuid.UUID, after *Keyset, limit int) ([]DatabaseUserBoard, error)
	GetBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error)
	// ListOrphanedBoards lists boards without OWNER session sorted by lastModifiedAt DESC, id, after the keyset.
	ListOrphanedBoards(ctx context.Context, after *Keyset, limit int) ([]DatabaseBoard, error)
	GetBoardCounts(ctx context.Context, boardID uuid.UUID) (BoardCounts, error)
	// ListParticipants lists the sessions of a board sorted by role (OWNER, MODERATOR, PARTICIPANT), joinedAt,
	// user id, after the keyset.
	ListParticipants(ctx context.Context, boardID uuid.UUID, after *Keyset, limit int) ([]DatabaseParticipant, error)
}

type database struct {
	db *bun.DB
}

// NewDatabase returns the Database reading from db.
func NewDatabase(db *bun.DB) Database {
	return &database{db: db}
}

// escapeLike escapes \, % and _ so they match literally in a LIKE pattern (escape character \).
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// userOrder sorts users by name (ignoring case), createdAt and id.
const userOrder = `lower(%[1]s.name), %[1]s.name, %[1]s.created_at, %[1]s.id`

// selectUsers selects the users matching where (on users u), sorted by name; limited adds "limit ?" after the where
// arguments. The users are found and limited first; their board count and OIDC provider are only added to the
// found users. ctes are further common table expressions for where, each followed by a comma.
func selectUsers(ctes, where string, limited bool) string {
	limit := ""
	if limited {
		limit = ` limit ?`
	}
	return `
with ` + ctes + `found as (
    select u.id, u.name, u.account_type, u.created_at, u.instance_role
    from users u
    where ` + where + `
    order by ` + fmt.Sprintf(userOrder, "u") + limit + `
)
select f.id, f.name, f.account_type, f.created_at, f.instance_role,
       (select count(*) from board_sessions bs where bs."user" = f.id) as board_count,
       o.provider_id as oidc_provider_id,
       o.slug as oidc_provider_slug
from found f
left join lateral (
    select ou.provider_id, ap.slug
    from oidc_users ou
    left join auth_providers ap on ap.id = ou.provider_id
    where ou."user" = f.id
    order by ap.slug nulls last, ou.provider_id
    limit 1
) o on true
order by ` + fmt.Sprintf(userOrder, "f")
}

// identitiesTable is a common table expression of the rows of all provider tables (user, provider_type, subject,
// provider_id).
const identitiesTable = `
identities as (
    select "user", 'GOOGLE' as provider_type, id as subject, null::uuid as provider_id from google_users
    union all select "user", 'GITHUB', id, null from github_users
    union all select "user", 'MICROSOFT', id, null from microsoft_users
    union all select "user", 'AZURE_AD', id, null from azure_ad_users
    union all select "user", 'APPLE', id, null from apple_users
    union all select "user", 'OIDC', id, provider_id from oidc_users
)`

// selectBoards selects boards with the number of sessions and their first OWNER (by joinedAt), if any.
const selectBoards = `
select b.id, b.name, b.created_at, b.last_modified_at, b.access_policy,
       (select count(*) from board_sessions ps where ps.board = b.id) as participant_count,
       o."user" as owner_id, o.name as owner_name, o.account_type as owner_account_type
from boards b
left join lateral (
    select s."user", u.name, u.account_type
    from board_sessions s
    join users u on u.id = s."user"
    where s.board = b.id and s.role = 'OWNER'
    order by s.created_at, s."user"
    limit 1
) o on true`

// participantRank orders the sessions of a board by role: OWNER 0, MODERATOR 1, PARTICIPANT 2.
const participantRank = `case s.role when 'OWNER' then 0 when 'MODERATOR' then 1 else 2 end`

func (d *database) GetUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error) {
	var user DatabaseUser
	err := d.db.NewRaw(selectUsers("", `u.id = ?`, false), id).Scan(ctx, &user)
	return user, err
}

// FindUsersByNamePrefix compares lower(name) with the lower case prefix, so the index on
// lower(name) text_pattern_ops serves the search. Case folding of non-ASCII letters (Ä, ä) depends on the collation
// of the database: en_US.utf8 folds them, the C collation does not.
func (d *database) FindUsersByNamePrefix(ctx context.Context, prefix string, accountType *common.AccountType, limit int) ([]DatabaseUser, error) {
	where := `lower(u.name) like lower(?) || '%' escape '\'`
	args := []any{escapeLike(prefix)}
	if accountType != nil {
		where += ` and u.account_type = ?`
		args = append(args, string(*accountType))
	}
	args = append(args, limit)

	found := []DatabaseUser{}
	err := d.db.NewRaw(selectUsers("", where, true), args...).Scan(ctx, &found)
	return found, err
}

func (d *database) FindUsersBySubject(ctx context.Context, subject string) ([]DatabaseUser, error) {
	found := []DatabaseUser{}
	where := `u.id in (select i."user" from identities i where i.subject = ?)`
	err := d.db.NewRaw(selectUsers(identitiesTable+",", where, false), subject).Scan(ctx, &found)
	return found, err
}

func (d *database) GetIdentities(ctx context.Context, userID uuid.UUID) ([]DatabaseIdentity, error) {
	identities := []DatabaseIdentity{}
	err := d.db.NewRaw(`with `+identitiesTable+`
select i.provider_type, i.provider_id as oidc_provider_id, p.slug as oidc_provider_slug, i.subject
from identities i
left join auth_providers p on p.id = i.provider_id
where i."user" = ?
order by i.provider_type, i.subject`, userID).Scan(ctx, &identities)
	return identities, err
}

func (d *database) GetUserCounts(ctx context.Context, userID uuid.UUID) (UserCounts, error) {
	var counts UserCounts
	err := d.db.NewRaw(`
select (select count(*) from notes where author = ?0) as notes,
       (select count(*) from votes where "user" = ?0) as votes,
       (select count(*) from reactions where "user" = ?0) as reactions,
       (select count(*) from board_templates where creator = ?0) as templates,
       (select count(*)
        from board_sessions s
        where s."user" = ?0 and s.role = 'OWNER'
          and not exists (select 1 from board_sessions o where o.board = s.board and o.role = 'OWNER' and o."user" <> s."user")
       ) as sole_owner_boards`, userID).Scan(ctx, &counts)
	return counts, err
}

func (d *database) ListUserBoards(ctx context.Context, userID uuid.UUID, after *Keyset, limit int) ([]DatabaseUserBoard, error) {
	query := `
select b.id, b.name, s.role, s.created_at as joined_at,
       (select count(*) from board_sessions os where os.board = b.id and os.role = 'OWNER') as owner_count,
       (select count(*) from board_sessions ps where ps.board = b.id) as participant_count
from board_sessions s
join boards b on b.id = s.board
where s."user" = ?`
	args := []any{userID}
	if after != nil {
		query += ` and (s.created_at, s.board) < (?, ?)`
		args = append(args, after.At, after.ID)
	}
	query += ` order by s.created_at desc, s.board desc limit ?`
	args = append(args, limit)

	found := []DatabaseUserBoard{}
	err := d.db.NewRaw(query, args...).Scan(ctx, &found)
	return found, err
}

func (d *database) GetBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error) {
	var board DatabaseBoard
	err := d.db.NewRaw(selectBoards+` where b.id = ?`, id).Scan(ctx, &board)
	return board, err
}

func (d *database) ListOrphanedBoards(ctx context.Context, after *Keyset, limit int) ([]DatabaseBoard, error) {
	query := selectBoards + `
where not exists (select 1 from board_sessions os where os.board = b.id and os.role = 'OWNER')`
	var args []any
	if after != nil {
		query += ` and (b.last_modified_at, b.id) < (?, ?)`
		args = append(args, after.At, after.ID)
	}
	query += ` order by b.last_modified_at desc, b.id desc limit ?`
	args = append(args, limit)

	found := []DatabaseBoard{}
	err := d.db.NewRaw(query, args...).Scan(ctx, &found)
	return found, err
}

func (d *database) GetBoardCounts(ctx context.Context, boardID uuid.UUID) (BoardCounts, error) {
	var counts BoardCounts
	err := d.db.NewRaw(`
select (select count(*) from columns where board = ?0) as columns,
       (select count(*) from notes where board = ?0) as notes,
       (select count(*) from votings where board = ?0) as votings`, boardID).Scan(ctx, &counts)
	return counts, err
}

func (d *database) ListParticipants(ctx context.Context, boardID uuid.UUID, after *Keyset, limit int) ([]DatabaseParticipant, error) {
	query := `
select s."user" as user_id, u.name, s.role, u.account_type, s.banned, s.created_at as joined_at
from board_sessions s
join users u on u.id = s."user"
where s.board = ?`
	args := []any{boardID}
	if after != nil {
		query += ` and (` + participantRank + `, s.created_at, s."user") > (?, ?, ?)`
		args = append(args, after.Rank, after.At, after.ID)
	}
	query += ` order by ` + participantRank + `, s.created_at, s."user" limit ?`
	args = append(args, limit)

	found := []DatabaseParticipant{}
	err := d.db.NewRaw(query, args...).Scan(ctx, &found)
	return found, err
}
