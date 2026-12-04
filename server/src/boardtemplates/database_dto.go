package boardtemplates

import (
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/columntemplates"
)

type DatabaseBoardTemplate struct {
	bun.BaseModel `bun:"table:board_templates"`
	ID            uuid.UUID
	Creator       *uuid.UUID
	Name          *string
	Description   *string
	Favourite     *bool
	CreatedAt     time.Time
	ModifiedAt    time.Time
}

type DatabaseBoardTemplateFull struct {
	bun.BaseModel   `bun:"table:board_templates"`
	Template        DatabaseBoardTemplate
	ColumnTemplates []columntemplates.DatabaseColumnTemplate
}

type DatabaseBoardTemplateInsert struct {
	bun.BaseModel `bun:"table:board_templates"`
	Creator       uuid.UUID
	Name          *string
	Description   *string
	Favourite     *bool
}

type DatabaseBoardTemplateUpdate struct {
	bun.BaseModel `bun:"table:board_templates"`
	ID            uuid.UUID
	Name          *string
	Description   *string
	Favourite     *bool
	ModifiedAt    time.Time
}

// DatabaseInstanceTemplate is the complete content of an instance template (no creator), written atomically with its columns.
type DatabaseInstanceTemplate struct {
	Name        string
	Description string
	Columns     []columntemplates.DatabaseColumnTemplateInsert
}
