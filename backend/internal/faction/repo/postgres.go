// Implements faction profile reads and writes in PostgreSQL, mapping database outcomes to
// service errors.

package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	factionservice "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

type Postgres struct {
	db postgres.Pool
}

// NewPostgres accepts a pool or a transaction; limited creates open a transaction
// on it, nested as a savepoint inside a transaction.
func NewPostgres(db postgres.Pool) *Postgres {
	return &Postgres{db: db}
}

// factionOwnerLock is the first key of the transaction advisory lock that serializes
// limited creates per owner; the second is hashtext(owner_id). A hash collision only
// makes two owners wait for each other.
const factionOwnerLock = 741928330

const factionColumns = `id, name, COALESCE(ruleset_id, ''), blueprint, doctrine, background, owner_id, emblem`

// listFactionsSQL returns one page. $1/$2 cursor (NULL for the first page), $3 limit.
// The sentinels keep the cursor one row comparison, as in the battle history query.
const listFactionsSQL = `SELECT ` + factionColumns + `, created_at FROM factions
  WHERE (created_at, id) > (COALESCE($1::timestamptz, '-infinity'), COALESCE($2::uuid, '00000000-0000-0000-0000-000000000000'))
  ORDER BY created_at ASC, id ASC
  LIMIT $3`

// scanFaction decodes one row of factionColumns, plus any further columns into extra;
// older factions also carry a blueprint.
func scanFaction(row pgx.Row, extra ...any) (faction.Faction, error) {
	var stored faction.Faction
	var blueprint []byte
	columns := append([]any{&stored.ID, &stored.Name, &stored.RulesetID, &blueprint, &stored.Doctrine, &stored.Background, &stored.OwnerID, &stored.Emblem}, extra...)
	if err := row.Scan(columns...); err != nil {
		return faction.Faction{}, err
	}
	if len(blueprint) > 0 {
		if err := json.Unmarshal(blueprint, &stored.Blueprint); err != nil {
			return faction.Faction{}, fmt.Errorf("decode faction %q blueprint: %w", stored.ID, err)
		}
	}
	return stored, nil
}

func (r *Postgres) GetFaction(ctx context.Context, id string) (*faction.Faction, error) {
	stored, err := scanFaction(r.db.QueryRow(ctx, `SELECT `+factionColumns+` FROM factions WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, factionservice.ErrFactionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get faction %q: %w", id, err)
	}
	return &stored, nil
}

func (r *Postgres) ListFactions(ctx context.Context, query factionservice.ListQuery) ([]factionservice.ListedFaction, error) {
	var afterTime, afterID any
	if query.After != nil {
		afterTime, afterID = query.After.CreatedAt, query.After.ID
	}
	rows, err := r.db.Query(ctx, listFactionsSQL, afterTime, afterID, query.Limit)
	if err != nil {
		return nil, fmt.Errorf("list factions: %w", err)
	}
	defer rows.Close()

	factions := make([]factionservice.ListedFaction, 0)
	for rows.Next() {
		var listed factionservice.ListedFaction
		if listed.Faction, err = scanFaction(rows, &listed.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan faction: %w", err)
		}
		factions = append(factions, listed)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate factions: %w", err)
	}
	return factions, nil
}

func (r *Postgres) CreateFaction(ctx context.Context, stored faction.Faction, ownerLimit int) error {
	if ownerLimit <= 0 {
		return insertFaction(ctx, r.db, stored)
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("create faction %q: %w", stored.ID, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	// Each statement reads after the lock is granted, so a concurrent create by the
	// same owner that committed first is counted.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, factionOwnerLock, stored.OwnerID); err != nil {
		return fmt.Errorf("lock faction owner: %w", err)
	}
	// An ID already in use reaches the unique constraint instead, so a retried
	// request is answered as a retry rather than refused.
	var limited bool
	if err := tx.QueryRow(ctx, `
        SELECT NOT EXISTS (SELECT 1 FROM factions WHERE id = $1)
           AND (SELECT count(*) FROM factions WHERE owner_id = $2) >= $3
    `, stored.ID, stored.OwnerID, ownerLimit).Scan(&limited); err != nil {
		return fmt.Errorf("count owner factions: %w", err)
	}
	if limited {
		return factionservice.ErrFactionLimitReached
	}
	if err := insertFaction(ctx, tx, stored); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("create faction %q: %w", stored.ID, err)
	}
	return nil
}

func insertFaction(ctx context.Context, db postgres.DBTX, stored faction.Faction) error {
	_, err := db.Exec(ctx, `
        INSERT INTO factions (id, name, doctrine, background, owner_id, emblem) VALUES ($1, $2, $3, $4, $5, COALESCE(NULLIF($6, ''), 'star'))
    `, stored.ID, stored.Name, stored.Doctrine, stored.Background, stored.OwnerID, stored.Emblem)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %q", factionservice.ErrFactionAlreadyExists, stored.ID)
		}
		return fmt.Errorf("create faction %q: %w", stored.ID, err)
	}
	return nil
}

func (r *Postgres) DeleteFaction(ctx context.Context, id string) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM factions WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete faction %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return factionservice.ErrFactionNotFound
	}
	return nil
}

func (r *Postgres) UpdateFaction(ctx context.Context, stored faction.Faction) error {
	tag, err := r.db.Exec(
		ctx,
		`UPDATE factions SET name=$2, doctrine=$3, background=$4, emblem=COALESCE(NULLIF($5, ''), emblem) WHERE id=$1`,
		stored.ID,
		stored.Name,
		stored.Doctrine,
		stored.Background,
		stored.Emblem,
	)
	if err != nil {
		return fmt.Errorf("update faction: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return factionservice.ErrFactionNotFound
	}
	return nil
}
