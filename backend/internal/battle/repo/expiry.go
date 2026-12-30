// Expires unfinished battles by wall-clock age, independently of pause and leases.
package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// battleTimeout is the product limit on a battle's wall-clock lifetime, counted from
// creation and including queued and paused time. Keep battleTimeoutMessage in step.
const (
	battleTimeout        = time.Hour
	battleTimeoutMessage = "Battle timed out after one hour, including queued and paused time."
)

func (r *Postgres) ExpireBattles(ctx context.Context) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin expiring battles: %w", err)
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
  UPDATE battle_runs
  SET status = 'failed', paused = false, error_code = 'battle_timeout',
      error_message = $2,
      lease_owner = NULL, lease_expires_at = NULL, completed_at = now(), updated_at = now()
  WHERE status IN ('queued', 'running') AND created_at <= now() - $1::interval
  RETURNING id::text
 `, battleTimeout.String(), battleTimeoutMessage)
	if err != nil {
		return fmt.Errorf("expire battles: %w", err)
	}
	expired, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("expire battles: %w", err)
	}
	if len(expired) > 0 {
		if err := closeDecisions(ctx, tx, expired...); err != nil {
			return fmt.Errorf("close the decisions of expired battles: %w", err)
		}
	}
	return tx.Commit(ctx)
}
