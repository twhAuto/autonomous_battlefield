package ai

import (
	"math"
	"testing"
)

func TestMetadataMilliseconds(t *testing.T) {
	for _, value := range []any{float64(12), int64(0)} {
		if MetadataMilliseconds(map[string]any{"ms": value}, "ms") == nil {
			t.Fatal(value)
		}
	}
	for _, value := range []any{nil, "12", -1.0, int64(-1), 0.1, math.NaN(), math.Inf(1)} {
		if MetadataMilliseconds(map[string]any{"ms": value}, "ms") != nil {
			t.Fatal(value)
		}
	}
}

func TestContextDeliveryFiltersUnknownMetadata(t *testing.T) {
	for _, value := range []any{nil, "unexpected", 1, "tool", "prefetch"} {
		got := ContextDelivery(map[string]any{"contextDelivery": value})
		if value == "tool" || value == "prefetch" {
			if got != value {
				t.Fatal(got)
			}
		} else if got != "" {
			t.Fatal("unknown metadata exposed")
		}
	}
}
