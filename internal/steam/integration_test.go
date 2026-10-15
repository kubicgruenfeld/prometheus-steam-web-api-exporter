//go:build integration

package steam

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Run with: STEAM_API_KEY=... STEAM_TEST_IDS=id1,id2 go test -tags integration ./internal/steam/
func TestIntegration(t *testing.T) {
	key, ids := os.Getenv("STEAM_API_KEY"), os.Getenv("STEAM_TEST_IDS")
	if key == "" || ids == "" {
		t.Skip("STEAM_API_KEY and STEAM_TEST_IDS must be set")
	}
	steamIDs := strings.Split(ids, ",")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := NewClient(Options{APIKey: key})

	players, err := c.GetPlayerSummaries(ctx, steamIDs)
	if err != nil {
		t.Fatal(err)
	}
	if len(players) != len(steamIDs) {
		t.Errorf("got %d players for %d IDs", len(players), len(steamIDs))
	}

	var appIDs []int
	for _, id := range steamIDs {
		level, ok, err := c.GetSteamLevel(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		games, err := c.GetOwnedGames(ctx, id, OwnedGamesOptions{})
		if err != nil {
			t.Fatal(err)
		}
		family, err := c.GetOwnedGames(ctx, id, OwnedGamesOptions{IncludeFamilyLicenses: true})
		if err != nil {
			t.Fatal(err)
		}
		shared := 0
		for _, g := range family.Games {
			if g.FamilyShared {
				shared++
			}
		}
		t.Logf("%s: level %d (public %v), %d games, %d with family licenses of which %d are marked family_shared (visible %v)",
			id, level, ok, len(games.Games), len(family.Games), shared, games.Visible)
		if len(family.Games)-len(games.Games) != shared {
			t.Errorf("%s: family licenses added %d games but %d are marked family_shared", id, len(family.Games)-len(games.Games), shared)
		}
		for _, g := range games.Games {
			appIDs = append(appIDs, g.AppID)
		}
	}

	if len(appIDs) > 0 {
		prices, err := c.GetPrices(ctx, appIDs[:min(len(appIDs), 20)], "us")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d of %d apps have a US price", len(prices), min(len(appIDs), 20))
	}
}
