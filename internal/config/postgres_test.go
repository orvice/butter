package config

import "testing"

func TestEffectiveMaxOpenConns(t *testing.T) {
	for given, want := range map[int]int{0: 20, -1: 20, 1: 2, 2: 2, 50: 50} {
		if got := (PostgresConfig{MaxOpenConns: given}).EffectiveMaxOpenConns(); got != want {
			t.Errorf("max_open_conns %d gives %d, want %d", given, got, want)
		}
	}
}
