// Constructs the PostgreSQL adapter shared by battle services and workers; SQL operations
// are split across sibling files.

package repo

import (
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

type Postgres struct {
	db postgres.DBTX
}

func NewPostgres(db postgres.DBTX) *Postgres {
	return &Postgres{db: db}
}
