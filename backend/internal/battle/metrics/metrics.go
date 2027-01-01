// Package metrics owns the Prometheus metrics of battles: the engine worker and the
// completed-battle cache. Labels must describe a finite set of values; identifiers such
// as battle, faction and worker IDs do not belong here.
package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// engineBattleDurationBuckets (seconds) run from failures in the first seconds to the
// longest default battle: 800 one-second ticks plus the 3-minute decision timeout at
// each of its 40 windows, about 8,000 s. They are densest around typical battles of
// 10 to 20 minutes. Longer battles, with custom tick counts or user pauses, fall in +Inf.
var engineBattleDurationBuckets = []float64{1, 5, 15, 30, 60, 120, 300, 600, 900, 1200, 1800, 2700, 3600, 5400, 7200, 9000}

// Battle processing outcomes. Every attempt the engine claims ends with exactly one.
const (
	BattleCompleted = "completed"
	BattleFailed    = "failed"
	BattleError     = "error"
	BattleLeaseLost = "lease_lost"
	BattleRequeued  = "requeued"
	// BattleStopped is an attempt that ended because somebody stopped its battle.
	BattleStopped = "stopped"
)

var battleOutcomes = []string{BattleCompleted, BattleFailed, BattleError, BattleLeaseLost, BattleRequeued, BattleStopped}

// resultCacheOutcomes lists the outcomes each result-cache operation records.
var resultCacheOutcomes = map[string][]string{"get": {"hit", "miss", "error"}, "set": {"stored", "error"}}

var (
	engineClaims = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "battle_claims_total",
		Help:      "Total battles claimed by an engine worker.",
	}, []string{"reclaimed"})
	engineBattlesProcessed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "battles_processed_total",
		Help:      "Total battle processing attempts by terminal worker outcome.",
	}, []string{"outcome"})
	engineBattleDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "battle_processing_duration_seconds",
		Help:      "Wall-clock time spent processing a claimed battle by outcome.",
		Buckets:   engineBattleDurationBuckets,
	}, []string{"outcome"})
	engineTicks = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "ticks_total",
		Help:      "Total battle ticks advanced by the engine worker.",
	})
	resultCacheOperations = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "battlefield",
		Subsystem: "result_cache",
		Name:      "operations_total",
		Help:      "Completed-battle Redis cache operations by operation (get, set) and outcome (hit, miss, stored, error).",
	}, []string{"operation", "outcome"})
	engineReady = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "worker_ready",
		Help:      "Whether this engine worker is ready to claim and process battles.",
	})
	engineSlots = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "battle_slots",
		Help:      "How many battles this engine worker can run at once.",
	})
	engineActiveBattles = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: "battlefield",
		Subsystem: "engine",
		Name:      "active_battles",
		Help:      "Battles this engine worker is running now.",
	})
)

func init() {
	prometheus.MustRegister(
		engineClaims,
		engineBattlesProcessed,
		engineBattleDuration,
		engineTicks,
		engineReady,
		engineSlots,
		engineActiveBattles,
		resultCacheOperations,
	)
}

// ObserveEngineClaim counts a battle claim, separating reclaimed expired leases.
func ObserveEngineClaim(reclaimed bool) {
	engineClaims.WithLabelValues(strconv.FormatBool(reclaimed)).Inc()
}

// ObserveEngineBattle records a battle attempt's terminal outcome and duration.
func ObserveEngineBattle(outcome string, duration time.Duration) {
	engineBattlesProcessed.WithLabelValues(outcome).Inc()
	engineBattleDuration.WithLabelValues(outcome).Observe(duration.Seconds())
}

// InitEngineSeries creates every claim and battle outcome series at zero. A labelled
// series otherwise appears only with its first event, already at 1, and rate() and
// increase() see no change from it. Created at zero, a series counts every event after
// Prometheus first scrapes it; an event before that first scrape is still missed.
func InitEngineSeries() {
	for _, reclaimed := range []bool{false, true} {
		engineClaims.WithLabelValues(strconv.FormatBool(reclaimed))
	}
	for _, outcome := range battleOutcomes {
		engineBattlesProcessed.WithLabelValues(outcome)
		engineBattleDuration.WithLabelValues(outcome)
	}
}

// InitResultCacheSeries creates every result-cache operation and outcome series at zero,
// for the reason given on InitEngineSeries.
func InitResultCacheSeries() {
	for operation, outcomes := range resultCacheOutcomes {
		for _, outcome := range outcomes {
			resultCacheOperations.WithLabelValues(operation, outcome)
		}
	}
}

// ObserveEngineTick counts one advanced battle tick.
func ObserveEngineTick() {
	engineTicks.Inc()
}

// ObserveResultCache records one completed-battle cache operation. The API answers
// from PostgreSQL whenever the cache misses or fails, so errors here are visible only
// through this metric.
func ObserveResultCache(operation, outcome string) {
	resultCacheOperations.WithLabelValues(operation, outcome).Inc()
}

// SetEngineSlots reports how many battles this engine worker can run at once.
func SetEngineSlots(slots int) {
	engineSlots.Set(float64(slots))
}

// TrackEngineBattle counts a battle as active until the returned function is called.
func TrackEngineBattle() func() {
	engineActiveBattles.Inc()
	return engineActiveBattles.Dec
}

// SetEngineReady reports whether this engine worker can claim battles.
func SetEngineReady(ready bool) {
	if ready {
		engineReady.Set(1)
		return
	}
	engineReady.Set(0)
}
