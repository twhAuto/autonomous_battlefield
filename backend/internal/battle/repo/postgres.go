// Constructs the PostgreSQL adapter shared by battle services and workers; SQL operations
// are split across sibling files.

package repo

import (
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

// Postgres needs transactions: a decision and its task change together.
type Postgres struct {
	db postgres.Pool
}

func NewPostgres(db postgres.Pool) *Postgres {
	return &Postgres{db: db}
}
