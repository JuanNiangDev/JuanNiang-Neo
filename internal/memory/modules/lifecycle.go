package modules

import (
	"math"
	"time"
)

const (
	DefaultShortDecayDays   = 30
	DefaultLongDecayDays    = 200
	DefaultProtectionLine   = 0.5
	DefaultDormantThreshold = 0.1
	DefaultDormantGraceDays = 30
)

// DefaultLayerForKind separates transient experiences from stable social
// knowledge. Callers may explicitly promote a well-supported episode to the
// long layer, but ordinary events and live plugin state start short-lived.
func DefaultLayerForKind(kind MemoryKind) MemoryLayer {
	switch kind {
	case KindEpisode, KindState:
		return LayerShort
	default:
		return LayerLong
	}
}

func DefaultDecayDays(layer MemoryLayer) int {
	if layer == LayerShort {
		return DefaultShortDecayDays
	}
	return DefaultLongDecayDays
}

func IsPinned(item MemoryItem) bool {
	return item.PinnedAt != nil || item.Protection >= 1
}

// EffectiveStrength applies linear decay without mutating persistence. Recall
// is deliberately read-only: only new evidence may reset StrengthUpdatedAt.
func EffectiveStrength(item MemoryItem, now time.Time) float64 {
	strength := clamp01(item.Strength)
	if IsPinned(item) {
		return strength
	}
	updatedAt := item.StrengthUpdatedAt
	if updatedAt.IsZero() {
		updatedAt = item.CreatedAt
	}
	if updatedAt.IsZero() || !now.After(updatedAt) {
		return strength
	}
	decayDays := item.DecayDays
	if decayDays <= 0 {
		decayDays = DefaultDecayDays(item.Layer)
	}
	elapsedDays := now.Sub(updatedAt).Hours() / 24
	return clamp01(strength - elapsedDays/float64(decayDays))
}

func clamp01(value float64) float64 {
	return math.Max(0, math.Min(1, value))
}

// NormalizePolicy keeps rows created before Social Memory V2.1 safe after an
// additive migration and centralizes the defaults used by service and tests.
func NormalizePolicy(policy *MemoryPolicy) {
	if policy.ShortDecayDays <= 0 {
		policy.ShortDecayDays = DefaultShortDecayDays
	}
	if policy.LongDecayDays <= 0 {
		policy.LongDecayDays = DefaultLongDecayDays
	}
	if policy.ProtectionLine <= 0 || policy.ProtectionLine > 1 {
		policy.ProtectionLine = DefaultProtectionLine
	}
	if policy.DormantThreshold <= 0 || policy.DormantThreshold >= 1 {
		policy.DormantThreshold = DefaultDormantThreshold
	}
	if policy.DormantGraceDays <= 0 {
		policy.DormantGraceDays = DefaultDormantGraceDays
	}
}
