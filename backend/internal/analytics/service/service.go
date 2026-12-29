// Builds analytics reports from completed battles for every signed-in person, applying
// the league, rules-version, date and fallback filters.

package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/analytics"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
)

var ErrInvalidQuery = errors.New("invalid analytics query")

const (
	// MaxBattles bounds one report to the most recently completed battles.
	MaxBattles = 5000
	// AllRulesVersions selects battles of every rules version.
	AllRulesVersions = "all"
)

var uuidPattern = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

// Query selects the battles a report covers. An empty RulesVersion means the current
// rules; AllRulesVersions means every version.
type Query struct {
	LeagueID        string
	RulesVersion    string
	Since           *time.Time
	ExcludeFallback bool
}

// Filter is the storage-side selection; empty fields select everything.
type Filter struct {
	LeagueID         string
	RulesVersion     string
	Since            *time.Time
	MatchBattleRules bool
}

// Repository bounds detailed reports but streams rating inputs oldest first.
type Repository interface {
	CompletedBattles(context.Context, Filter, int) ([]analytics.Battle, error)
	WalkElo(context.Context, Filter, string, func(analytics.EloResult)) error
}

type Service struct {
	repo         Repository
	currentRules string
}

// New reports on currentRules by default; an empty version disables the default filter.
func New(repo Repository, currentRules string) *Service {
	return &Service{repo: repo, currentRules: currentRules}
}

func (s *Service) selection(ctx context.Context, q Query) (Filter, error) {
	if actor, ok := authn.ActorFromContext(ctx); !ok || !actor.CanView() {
		return Filter{}, authn.ErrForbidden
	}
	if q.LeagueID != "" && !uuidPattern.MatchString(q.LeagueID) {
		return Filter{}, ErrInvalidQuery
	}
	rules := q.RulesVersion
	if rules == "" {
		rules = s.currentRules
	}
	if rules == AllRulesVersions {
		rules = ""
	}
	return Filter{LeagueID: strings.ToLower(q.LeagueID), RulesVersion: rules, Since: q.Since}, nil
}

// Elo returns the whole trajectory or the changes for one battle. Without an
// explicit version, a single battle uses its own frozen rules version.
func (s *Service) Elo(ctx context.Context, q Query, battleID string) (analytics.EloHistory, error) {
	filter, err := s.selection(ctx, q)
	if err != nil {
		return analytics.EloHistory{}, err
	}
	if battleID != "" && !uuidPattern.MatchString(battleID) {
		return analytics.EloHistory{}, ErrInvalidQuery
	}
	battleID = strings.ToLower(battleID)
	replay := analytics.NewEloReplay(q.ExcludeFallback, battleID)
	if battleID != "" && q.RulesVersion == "" {
		filter.RulesVersion = ""
		filter.MatchBattleRules = true
	}
	if err := s.repo.WalkElo(ctx, filter, battleID, replay.Apply); err != nil {
		return analytics.EloHistory{}, err
	}
	return replay.History, nil
}

func (s *Service) Report(ctx context.Context, q Query) (analytics.Report, error) {
	filter, err := s.selection(ctx, q)
	if err != nil {
		return analytics.Report{}, err
	}
	battles, err := s.repo.CompletedBattles(ctx, filter, MaxBattles+1)
	if err != nil {
		return analytics.Report{}, err
	}
	truncated := len(battles) > MaxBattles
	if truncated {
		battles = battles[:MaxBattles]
	}
	kept := battles
	if q.ExcludeFallback {
		kept = make([]analytics.Battle, 0, len(battles))
		for _, b := range battles {
			if !b.HasFallback() {
				kept = append(kept, b)
			}
		}
	}
	report := analytics.Aggregate(kept)
	report.Truncated, report.ExcludedForFallback = truncated, len(battles)-len(kept)
	if filter.RulesVersion != "" {
		report.RulesVersion = &filter.RulesVersion
	}
	return report, nil
}
