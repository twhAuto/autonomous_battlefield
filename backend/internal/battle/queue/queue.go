// Package queue defines durable battle jobs and the ownership lease a worker holds
// while it runs one. The engine and the PostgreSQL adapter share these types, so
// neither depends on the other.
package queue

import (
	"errors"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
)

var (
	ErrNoBattleAvailable = errors.New("no battle available")
	ErrLeaseLost         = errors.New("battle lease lost")
	// ErrBattleStopped means that the lease is gone because somebody stopped the battle.
	ErrBattleStopped = errors.New("battle stopped")
)

// Lease identifies one claimed attempt of a battle and the worker that owns it.
type Lease struct {
	BattleID string
	Attempt  int
	Owner    string
}

type Job struct {
	Lease    Lease
	Scenario game.Scenario
	// ScenarioError reports a stored scenario snapshot that could not be decoded. The
	// claim still succeeds, so the worker fails that one battle instead of stopping.
	ScenarioError  error
	RequestedTicks uint64
	Traceparent    string
	Tracestate     string
}
