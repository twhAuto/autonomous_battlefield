// Composes API repositories, services, routes, and authentication middleware; process
// startup remains in cmd/server.

package app

import (
	"context"
	"net/http"

	analyticsapi "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/api"
	analyticsrepo "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/repo"
	analyticsservice "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/service"
	battleapi "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/api"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/catalog"
	battlerepo "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/repo"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	factionapi "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/api"
	factionrepo "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/repo"
	factionservice "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	generationapi "github.com/twhAuto/autonomous_battlefield/backend/internal/generation/api"
	generationrepo "github.com/twhAuto/autonomous_battlefield/backend/internal/generation/repo"
	leagueapi "github.com/twhAuto/autonomous_battlefield/backend/internal/league/api"
	leaguerepo "github.com/twhAuto/autonomous_battlefield/backend/internal/league/repo"
	leagueservice "github.com/twhAuto/autonomous_battlefield/backend/internal/league/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/access"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/members"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/people"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

// unnamedOwner names the owner of a battle or faction who has not chosen a display name.
const unnamedOwner = "Unnamed commander"

// App is the application's composition root. It constructs and connects the
// repositories, services, and handlers used by the process.
type App struct {
	httpHandler    http.Handler
	leagues        *leagueservice.Service
	authentication *authn.Manager
}

// Options configures optional API dependencies. Zero values select defaults: the local
// model catalog, no result cache, the default background-generation configuration, and
// no member store.
type Options struct {
	Auth       authn.Config
	Cache      battleservice.ResultCache
	Generation *generation.Config
	Profiles   *profile.Registry
	Members    members.Repository
	// EngineConcurrency is how many battles the engine runs at once; leagues fill it.
	EngineConcurrency int
}

// New composes the API from its database, scenario catalog, and battle tick limit.
func New(db postgres.Pool, catalog *catalog.Catalog, maxTicks uint64, options Options) *App {
	authentication := options.Auth
	profiles := options.Profiles
	if profiles == nil {
		profiles = profile.NewCatalog("local", nil)
	}
	generationConfig := generation.DefaultConfig()
	if options.Generation != nil {
		generationConfig = *options.Generation
	}
	accessService := &access.Service{Repository: &access.Postgres{DB: db}, Profiles: profiles}
	accessHandler := &access.Handler{Service: accessService}
	profiles = profiles.WithAccessPolicy(accessService.ReadPolicy)
	generationHandler := generationapi.NewHandler(generationrepo.NewPostgres(db), generationConfig, profiles)
	factionRepository := factionrepo.NewPostgres(db)
	factionService := factionservice.NewService(factionRepository, catalog)
	battleService := battleservice.NewService(battlerepo.NewPostgres(db), factionRepository, catalog, maxTicks, battleservice.Options{Cache: options.Cache, Profiles: profiles})

	leagueService := leagueservice.New(leaguerepo.NewPostgres(db), battleService, factionRepository, leagueservice.Options{BattleSlots: options.EngineConcurrency, Profiles: profiles})
	analyticsService := analyticsservice.New(analyticsrepo.NewPostgres(db), currentRulesVersion(catalog))

	peopleStore := people.NewStore(db, unnamedOwner)
	authentication.People = peopleStore.SessionName
	factionHandler := factionapi.NewHandler(factionService).WithOwnerNames(peopleStore)
	battleHandler := battleapi.NewHandler(battleService).WithOwnerNames(peopleStore)
	authenticationManager := authn.NewManager(authentication)
	policy := authn.NewPolicy(apiRoutes)
	authenticationMiddleware := func(next http.Handler) http.Handler {
		return authn.BrowserProtection(
			[]string{authentication.Origin, authentication.GuestOrigin},
			policy.RequireAuthentication(authenticationManager.Enabled(), authenticationManager, authn.RolePreview(policy.Authorize(next))),
		)
	}
	router := httpapi.NewRouterWithMiddleware(
		[]httpapi.Middleware{authenticationMiddleware},
		authn.NewRoutes(
			authenticationManager,
		),
		factionHandler,
		battleHandler,
		leagueapi.NewHandler(leagueService),
		analyticsapi.NewHandler(analyticsService),
		generationHandler,
		accessHandler,
		members.NewHandler(options.Members, authentication.Origin),
		people.NewHandler(peopleStore),
	)
	// Tracing wraps access logging so completion logs share the request span.
	return &App{httpHandler: tracing.HTTPHandler("battlefield-api.http", router), leagues: leagueService, authentication: authenticationManager}
}

func (a *App) HTTPHandler() http.Handler {
	return a.httpHandler
}

// Ready reports whether the API can authenticate requests.
func (a *App) Ready() bool { return a.authentication.Ready() }

// PrepareAuthentication makes Ready true, retrying until it succeeds or ctx ends.
func (a *App) PrepareAuthentication(ctx context.Context) { a.authentication.Prepare(ctx) }

// currentRulesVersion is the rules version new battles use, the analytics default. Every
// catalog scenario shares one ruleset; an empty catalog reports no default.
func currentRulesVersion(scenarios *catalog.Catalog) string {
	summaries := scenarios.Summaries()
	if len(summaries) == 0 {
		return ""
	}
	return summaries[0].RulesVersion
}

// StartLeagueScheduler plays league fixtures in the background until ctx ends or stop
// is called; stop waits for the current pass to finish.
func (a *App) StartLeagueScheduler(ctx context.Context) (stop func()) {
	schedulerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.leagues.RunScheduler(schedulerCtx, leagueservice.SchedulerInterval)
	}()
	return func() { cancel(); <-done }
}
