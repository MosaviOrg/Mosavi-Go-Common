package switchboard

import (
	"strings"
	"testing"
	"time"
)

// TestConfigWithDefaults verifies that zero-value fields get their defaults and non-zero fields stay unchanged.
func TestConfigWithDefaults(t *testing.T) {
	cfg := Config{
		Category:   "channel",
		InstanceID: "i1",
	}.withDefaults()

	if cfg.BroadcastConcurrency != defaultBroadcastConcurrency {
		t.Errorf("BroadcastConcurrency: got %d want %d", cfg.BroadcastConcurrency, defaultBroadcastConcurrency)
	}
	if cfg.DispatchTimeout != defaultDispatchTimeout {
		t.Errorf("DispatchTimeout: got %v want %v", cfg.DispatchTimeout, defaultDispatchTimeout)
	}
	if cfg.Logger == nil {
		t.Error("Logger should be defaulted to noop, not nil")
	}
	if cfg.Metrics == nil {
		t.Error("Metrics should be defaulted to noop, not nil")
	}
	// Fields that were set must not be overwritten
	if cfg.Category != "channel" || cfg.InstanceID != "i1" {
		t.Error("non-zero fields should not be overwritten")
	}
}

// TestConfigPreservesExplicitValues verifies that explicitly set fields are not overwritten by defaults.
func TestConfigPreservesExplicitValues(t *testing.T) {
	cfg := Config{
		Category:             "channel",
		BroadcastConcurrency: 100,
		DispatchTimeout:      10 * time.Second,
	}.withDefaults()

	if cfg.BroadcastConcurrency != 100 ||
		cfg.DispatchTimeout != 10*time.Second {
		t.Errorf("explicit values overwritten: %+v", cfg)
	}
}

// TestNewRejectsMissingFields verifies that New returns an error right away when required fields are missing or the service key is invalid.
func TestNewRejectsMissingFields(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"missing Category", Config{Redis: RedisConfig{Addr: "a"}}},
		{"missing Redis.Addr", Config{Category: "c"}},
		{"StreamServiceNsec not hex", Config{Category: "c", Redis: RedisConfig{Addr: "a"}, StreamServiceNsec: "not-a-key"}},
		{"StreamServiceNsec zero", Config{Category: "c", Redis: RedisConfig{Addr: "a"}, StreamServiceNsec: strings.Repeat("0", 64)}},
		{"StreamServiceNsec above the curve order", Config{Category: "c", Redis: RedisConfig{Addr: "a"}, StreamServiceNsec: strings.Repeat("f", 64)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := New(c.cfg); err == nil {
				t.Fatal("expected error for missing required field")
			}
		})
	}
}
