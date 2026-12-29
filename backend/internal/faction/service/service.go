// Normalizes faction profiles, enforces text and identifier rules, and coordinates
// repository and ruleset-catalog access.

package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/pagination"
)

var (
	ErrFactionNotFound      = errors.New("faction not found")
	ErrFactionAlreadyExists = errors.New("faction already exists")
	ErrInvalidFaction       = errors.New("invalid faction")
	ErrInvalidList          = errors.New("invalid faction list request")
	// ErrFactionLimitReached refuses a Player's create while they own any faction.
	ErrFactionLimitReached = errors.New("faction limit reached")
)

// playerFactionLimit is how many factions a Player may own before creating another
// is refused. Testers and Admins have no limit; a Player who owns more, such as a
// Tester whose role became Player, keeps them all.
const playerFactionLimit = 1

var uuidPattern = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

// ProfileInput is the editable faction profile, used for both creation and editing.
type ProfileInput struct {
	Emblem     string
	Background string
	Doctrine   string
	ID         string
	Name       string
}

// maxPageSize bounds one page of the faction list.
const maxPageSize = 100

// ListInput selects a page of factions; an empty Cursor starts from the oldest.
type ListInput struct {
	Cursor string
	Limit  int
}

// Page is one page of factions in creation order. NextCursor is nil on the last page.
type Page struct {
	Factions   []faction.Faction
	NextCursor *string
}

type Service interface {
	ListFactions(ctx context.Context, input ListInput) (Page, error)
	ListRulesets() []game.Ruleset
	CreateFaction(ctx context.Context, input ProfileInput) error
	UpdateFaction(ctx context.Context, input ProfileInput) error
	DeleteFaction(ctx context.Context, id string) error
}

type RulesetCatalog interface {
	Rulesets() []game.Ruleset
}

type service struct {
	repository Repository
	catalog    RulesetCatalog
}

func NewService(repository Repository, catalog RulesetCatalog) Service {
	return &service{repository: repository, catalog: catalog}
}

// ListFactions fetches one extra faction to decide whether to return a next-page cursor
// without a separate count query.
func (s *service) ListFactions(ctx context.Context, input ListInput) (Page, error) {
	if input.Limit < 1 || input.Limit > maxPageSize {
		return Page{}, ErrInvalidList
	}
	query := ListQuery{Limit: input.Limit + 1}
	if input.Cursor != "" {
		cursor, err := pagination.Decode(input.Cursor)
		if err != nil || !uuidPattern.MatchString(cursor.ID) {
			return Page{}, ErrInvalidList
		}
		query.After = &cursor
	}
	listed, err := s.repository.ListFactions(ctx, query)
	if err != nil {
		return Page{}, err
	}
	var page Page
	if len(listed) > input.Limit {
		listed = listed[:input.Limit]
		last := listed[len(listed)-1]
		cursor := pagination.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}.Encode()
		page.NextCursor = &cursor
	}
	page.Factions = make([]faction.Faction, len(listed))
	for i, item := range listed {
		page.Factions[i] = item.Faction
	}
	return page, nil
}

func (s *service) ListRulesets() []game.Ruleset {
	if rulesets := s.catalog.Rulesets(); rulesets != nil {
		return rulesets
	}
	return []game.Ruleset{}
}

func (s *service) CreateFaction(ctx context.Context, input ProfileInput) error {
	stored, err := normalizeFaction(input)
	if err != nil {
		return err
	}
	stored.OwnerID = authn.Owner(ctx)
	err = s.repository.CreateFaction(ctx, stored, ownerLimit(ctx))
	if errors.Is(err, ErrFactionAlreadyExists) {
		// A retry of the same caller's identical request succeeds, matching battle
		// creation; any other reuse of the client-generated ID remains a conflict.
		existing, getErr := s.repository.GetFaction(ctx, stored.ID)
		if getErr != nil && !errors.Is(getErr, ErrFactionNotFound) {
			// An unverified retry must surface as a server error, not a conflict.
			return getErr
		}
		if getErr == nil && existing != nil && existing.OwnerID == stored.OwnerID && existing.Name == stored.Name &&
			existing.Doctrine == stored.Doctrine && existing.Background == stored.Background && existing.Emblem == stored.Emblem {
			return nil
		}
	}
	return err
}

// ownerLimit is the caller's faction limit, or zero for none.
func ownerLimit(ctx context.Context) int {
	if a, ok := authn.ActorFromContext(ctx); ok && a.Role == authn.Player {
		return playerFactionLimit
	}
	return 0
}

// normalizeFaction keeps creation and editing subject to the same profile rules.
func normalizeFaction(input ProfileInput) (faction.Faction, error) {
	emblem := input.Emblem
	if emblem == "" {
		emblem = "star"
	}
	// Keep the public identifiers aligned with frontend/src/shared/domain/emblems.ts.
	switch emblem {
	case "star", "crown", "shield", "swords", "wolf", "raven", "serpent", "tree", "leaf", "flame", "sun", "moon":
	default:
		return faction.Faction{}, ErrInvalidFaction
	}
	stored := faction.Faction{
		Emblem:     emblem,
		ID:         input.ID,
		Name:       strings.TrimSpace(input.Name),
		Doctrine:   strings.TrimSpace(input.Doctrine),
		Background: strings.TrimSpace(input.Background),
	}
	if !uuidPattern.MatchString(stored.ID) || stored.Name == "" || stored.Doctrine == "" ||
		utf8.RuneCountInString(stored.Doctrine) > faction.MaxDoctrineLength || utf8.RuneCountInString(stored.Background) > faction.MaxBackgroundLength {
		return faction.Faction{}, ErrInvalidFaction
	}
	return stored, nil
}

func (s *service) DeleteFaction(ctx context.Context, id string) error {
	if !uuidPattern.MatchString(id) {
		return ErrInvalidFaction
	}
	if err := s.authorize(ctx, id); err != nil {
		return err
	}
	return s.repository.DeleteFaction(ctx, id)
}

func (s *service) authorize(ctx context.Context, id string) error {
	a, ok := authn.ActorFromContext(ctx)
	if !ok {
		return authn.ErrForbidden
	}
	if a.Role == authn.Admin {
		return nil
	}
	stored, err := s.repository.GetFaction(ctx, id)
	if err != nil {
		return err
	}
	return authn.AuthorizeOwner(ctx, stored.OwnerID)
}
