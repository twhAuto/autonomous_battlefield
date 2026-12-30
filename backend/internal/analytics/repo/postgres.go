// Reads completed battles for analytics: each battle's frozen factions, controllers and
// result, plus its sides' model decision totals from the battle's final attempt.

package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/analytics"
	analyticsservice "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

type Postgres struct {
	db postgres.DBTX
}

func NewPostgres(db postgres.DBTX) *Postgres {
	return &Postgres{db: db}
}

const completedFilter = ` WHERE r.status = 'completed' AND r.result IS NOT NULL
		  AND ($1 = '' OR r.rules_version = $1)
		  AND ($2::timestamptz IS NULL OR r.completed_at >= $2)
		  AND ($3 = '' OR EXISTS (SELECT 1 FROM league_fixtures f WHERE f.battle_id = r.id AND f.league_id::text = $3)) `

// fallbackDecision holds for a decision d whose model task t gave no plan. Reused plans have no
// task, but retain the source of the original fallback on the final attempt.
const fallbackDecision = `(COALESCE(t.status, '') = 'failed' OR d.fallback_source IN ('scripted_fallback', 'previous_plan'))`

func (r *Postgres) CompletedBattles(ctx context.Context, filter analyticsservice.Filter, limit int) ([]analytics.Battle, error) {
	rows, err := r.db.Query(ctx, `
		SELECT r.id, r.scenario_id, COALESCE(r.scenario_snapshot->>'rulesVersion', ''), r.scenario_snapshot->'factions', r.result
		FROM battle_runs r `+completedFilter+`
		ORDER BY r.completed_at DESC, r.id DESC
		LIMIT $4`, filter.RulesVersion, filter.Since, filter.LeagueID, limit)
	if err != nil {
		return nil, fmt.Errorf("list completed battles: %w", err)
	}
	battles, err := pgx.CollectRows(rows, scanBattle)
	if err != nil {
		return nil, fmt.Errorf("list completed battles: %w", err)
	}
	if err := r.addDecisions(ctx, battles); err != nil {
		return nil, err
	}
	return battles, nil
}

type snapshotFaction struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Controller game.ControllerConfig `json:"controller"`
}

func scanBattle(row pgx.CollectableRow) (analytics.Battle, error) {
	var b analytics.Battle
	var factions, result []byte
	if err := row.Scan(&b.ID, &b.ScenarioID, &b.RulesVersion, &factions, &result); err != nil {
		return b, err
	}
	var sides []snapshotFaction
	if err := json.Unmarshal(factions, &sides); err != nil || len(sides) != 2 {
		return b, fmt.Errorf("decode battle %q factions: %v", b.ID, err)
	}
	var decoded game.Result
	if err := json.Unmarshal(result, &decoded); err != nil {
		return b, fmt.Errorf("decode battle %q result: %w", b.ID, err)
	}
	b.Reason, b.WinnerFactionID, b.TicksRun = decoded.Reason, decoded.WinnerFactionID, decoded.TicksRun
	for i, faction := range sides {
		b.Sides[i] = analytics.Side{FactionID: faction.ID, FactionName: faction.Name, Controller: faction.Controller}
		for j := range decoded.Factions {
			if decoded.Factions[j].FactionID == faction.ID {
				b.Sides[i].Stats = &decoded.Factions[j]
			}
		}
	}
	return b, nil
}

// addDecisions attaches each side's model decision totals from the final attempt. A
// retried battle stores a plan reused from an earlier attempt as accepted with its
// original fallback source, so reused fallbacks still count as fallbacks.
func (r *Postgres) addDecisions(ctx context.Context, battles []analytics.Battle) error {
	if len(battles) == 0 {
		return nil
	}
	index := make(map[string]*analytics.Battle, len(battles))
	ids := make([]string, 0, len(battles))
	for i := range battles {
		index[battles[i].ID] = &battles[i]
		ids = append(ids, battles[i].ID)
	}
	rows, err := r.db.Query(ctx, `
		SELECT d.battle_id::text, d.faction_id::text,
		       count(*),
		       count(*) FILTER (WHERE `+fallbackDecision+`),
		       count(*) FILTER (WHERE t.invalid_answers > 0),
		       count(*) FILTER (WHERE d.resolved_at IS NOT NULL),
		       COALESCE(sum(EXTRACT(epoch FROM d.resolved_at - d.created_at) * 1000) FILTER (WHERE d.resolved_at IS NOT NULL), 0)::float8,
		       COALESCE(sum((t.usage->>'inputTokens')::bigint), 0)::bigint,
		       COALESCE(sum((t.usage->>'cachedInputTokens')::bigint), 0)::bigint,
		       COALESCE(sum((t.usage->>'outputTokens')::bigint), 0)::bigint
		FROM battle_decisions d
		JOIN battle_runs r ON r.id = d.battle_id AND d.attempt = r.attempt
		LEFT JOIN agent_tasks t ON t.id = d.id
		WHERE d.battle_id = ANY($1::uuid[]) AND d.controller_type = 'model'
		GROUP BY d.battle_id, d.faction_id`, ids)
	if err != nil {
		return fmt.Errorf("total battle decisions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var battleID, factionID string
		var d analytics.Decisions
		if err := rows.Scan(&battleID, &factionID, &d.Model, &d.Fallbacks, &d.InvalidPlans, &d.Resolved, &d.LatencyMS, &d.InputTokens, &d.CachedInputTokens, &d.OutputTokens); err != nil {
			return fmt.Errorf("scan battle decisions: %w", err)
		}
		if b := index[battleID]; b != nil {
			for i := range b.Sides {
				if strings.EqualFold(b.Sides[i].FactionID, factionID) {
					b.Sides[i].Decisions = d
				}
			}
		}
	}
	return rows.Err()
}

// WalkElo streams one compact row per result in a single snapshot. Do not load
// observations, unit statistics or the full scenario for historical ratings.
func (r *Postgres) WalkElo(ctx context.Context, filter analyticsservice.Filter, battleID string, visit func(analytics.EloResult)) error {
	args := []any{filter.RulesVersion, filter.Since, filter.LeagueID}
	scope := completedFilter
	if battleID != "" {
		scope = ` JOIN battle_runs target ON target.id = $4 AND target.status = 'completed'
			AND (r.completed_at, r.id) <= (target.completed_at, target.id) ` + completedFilter
		args = append(args, battleID)
		if filter.MatchBattleRules {
			scope += ` AND r.rules_version IS NOT DISTINCT FROM target.rules_version `
		}
	}
	rows, err := r.db.Query(ctx, `
		SELECT r.id, COALESCE(r.rules_version, ''),
		       COALESCE(r.scenario_snapshot #> '{factions,0,controller}', '{}'),
		       COALESCE(r.scenario_snapshot #> '{factions,1,controller}', '{}'),
		       CASE
		         WHEN r.result->>'winnerFactionId' IS NULL THEN 0.5
		         WHEN r.result->>'winnerFactionId' = r.scenario_snapshot #>> '{factions,0,id}' THEN 1.0
		         WHEN r.result->>'winnerFactionId' = r.scenario_snapshot #>> '{factions,1,id}' THEN 0.0
		       END::float8,
		       EXISTS (SELECT 1 FROM battle_decisions d LEFT JOIN agent_tasks t ON t.id = d.id
		               WHERE d.battle_id = r.id AND d.attempt = r.attempt AND d.controller_type = 'model'
		                 AND `+fallbackDecision+`)
		FROM battle_runs r `+scope+` ORDER BY r.completed_at, r.id`, args...)
	if err != nil {
		return fmt.Errorf("query Elo history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var b analytics.EloResult
		if err := rows.Scan(&b.ID, &b.RulesVersion, &b.Controllers[0], &b.Controllers[1], &b.Score, &b.Fallback); err != nil {
			return fmt.Errorf("scan Elo result: %w", err)
		}
		visit(b)
	}
	return rows.Err()
}
