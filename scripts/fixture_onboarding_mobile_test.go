//go:build ignore

package main

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestRunUsagePaths(t *testing.T) {
	for _, args := range [][]string{
		{"fixture"},
		{"fixture", "not-a-uuid"},
		{"fixture", "11111111-1111-4111-8111-111111111111", "extra", "args", "more"},
	} {
		if code := run(args); code != 2 {
			t.Fatalf("run(%v) = %d, want usage exit 2", args, code)
		}
	}
}

func TestSignFixtureTokenDeterministic(t *testing.T) {
	claims := jwt.MapClaims{"sub": "fixture-device", "purpose": "mobile"}
	first, err := signFixtureToken(3, claims)
	if err != nil {
		t.Fatal(err)
	}
	second, err := signFixtureToken(3, claims)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("same seed and claims must sign identically")
	}
	other, err := signFixtureToken(4, claims)
	if err != nil {
		t.Fatal(err)
	}
	if first == other {
		t.Fatal("different seeds must sign differently")
	}
}
