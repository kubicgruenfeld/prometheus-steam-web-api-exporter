package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/steam"
)

const (
	alice = "76561198000000001"
	bob   = "76561198000000002"
)

// fakeAPI serves canned data. Fields may be changed between refreshes.
type fakeAPI struct {
	mu          sync.Mutex
	summaries   []steam.PlayerSummary
	games       map[string]steam.OwnedGames
	levels      map[string]int
	prices      map[int]steam.Price
	failGames   map[string]bool
	failPrices  bool
	priceCalls  [][]int
	vanity      map[string]string
	failVanity  bool
	vanityCalls []string

	achievements map[GameKey]steam.Achievements
	failAch      map[int]bool
	achCalls     []GameKey
}

func (f *fakeAPI) GetPlayerSummaries(_ context.Context, ids []string) ([]steam.PlayerSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []steam.PlayerSummary
	for _, s := range f.summaries {
		if slices.Contains(ids, s.SteamID) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeAPI) GetOwnedGames(_ context.Context, id string, _ steam.OwnedGamesOptions) (steam.OwnedGames, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failGames[id] {
		return steam.OwnedGames{}, errors.New("boom")
	}
	return f.games[id], nil
}

func (f *fakeAPI) GetSteamLevel(_ context.Context, id string) (int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.levels[id]
	return l, ok, nil
}

func (f *fakeAPI) GetPrices(_ context.Context, ids []int, _ string) (map[int]steam.Price, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.priceCalls = append(f.priceCalls, slices.Clone(ids))
	if f.failPrices {
		return nil, errors.New("rate limited")
	}
	out := map[int]steam.Price{}
	for _, id := range ids {
		if p, ok := f.prices[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func (f *fakeAPI) ResolveVanityURL(_ context.Context, name string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vanityCalls = append(f.vanityCalls, name)
	if f.failVanity {
		return "", false, errors.New("unavailable")
	}
	id, ok := f.vanity[name]
	return id, ok, nil
}

func (f *fakeAPI) GetPlayerAchievements(_ context.Context, id string, appID int) (steam.Achievements, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := GameKey{id, appID}
	f.achCalls = append(f.achCalls, k)
	if f.failAch[appID] {
		return steam.Achievements{}, false, errors.New("boom")
	}
	a, ok := f.achievements[k]
	return a, ok, nil
}

func newFake() *fakeAPI {
	return &fakeAPI{
		summaries: []steam.PlayerSummary{
			{SteamID: alice, PersonaName: "Alice", ProfileURL: "https://steamcommunity.com/id/alice/", PersonaState: 1, LastLogoff: 1760000000, CountryCode: "DE"},
			{SteamID: bob, PersonaName: "Bob", ProfileURL: "https://steamcommunity.com/profiles/76561198000000002/"},
		},
		games: map[string]steam.OwnedGames{
			alice: {Visible: true, Games: []steam.OwnedGame{
				{AppID: 620, Name: "Portal 2", PlaytimeForever: 100, Playtime2Weeks: 10, PlaytimeWindowsForever: 60, PlaytimeDeckForever: 40, LastPlayed: 1759990000},
				{AppID: 570, Name: "Dota 2"},
				{AppID: 105600, Name: "Terraria", PlaytimeForever: 30, FamilyShared: true},
			}},
			bob: {},
		},
		levels: map[string]int{alice: 42},
		prices: map[int]steam.Price{620: {Currency: "EUR", Initial: 969, Final: 484, DiscountPercent: 50}},
		achievements: map[GameKey]steam.Achievements{
			{alice, 620}:    {Total: 51, Unlocked: 12, LastUnlock: 1759990000},
			{alice, 105600}: {Total: 88},
		},
	}
}

var testNow = time.Unix(1760000000, 0)

func newTestRefresher(api API) *Refresher {
	r := NewRefresher(api, Config{
		SteamIDs:       []string{alice, bob, "76561198000000003"},
		PlayerInterval: time.Minute,
		Prices:         true,
		StoreCountry:   "de",
		PriceInterval:  24 * time.Hour,
		Achievements:   true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.now = func() time.Time { return testNow }
	return r
}

func refresh(t *testing.T, r *Refresher) {
	t.Helper()
	if err := r.RefreshPlayers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.RefreshPrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.RefreshAchievements(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func golden(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestCollect(t *testing.T) {
	r := newTestRefresher(newFake())
	refresh(t, r)
	if !r.Ready() {
		t.Error("not ready after a successful refresh")
	}
	if err := testutil.CollectAndCompare(New(r), golden(t, "metrics.txt")); err != nil {
		t.Error(err)
	}
}

func TestLint(t *testing.T) {
	r := newTestRefresher(newFake())
	refresh(t, r)
	problems, err := testutil.CollectAndLint(New(r))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf("%s: %s", p.Metric, p.Text)
	}
}

func TestNotReadyBeforeRefresh(t *testing.T) {
	r := newTestRefresher(newFake())
	if r.Ready() {
		t.Error("ready before any refresh")
	}
	const want = `
# HELP steam_up Whether the last refresh of player data from Steam succeeded.
# TYPE steam_up gauge
steam_up 0
`
	if err := testutil.CollectAndCompare(New(r), strings.NewReader(want)); err != nil {
		t.Error(err)
	}
}

func TestRemovedGamesDisappear(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)

	api.games[alice] = steam.OwnedGames{Visible: true, Games: api.games[alice].Games[1:2]}
	refresh(t, r)

	if n := testutil.CollectAndCount(New(r), "steam_app_info"); n != 1 {
		t.Errorf("steam_app_info series = %d, want 1", n)
	}
	if n := testutil.CollectAndCount(New(r), "steam_app_price_final"); n != 0 {
		t.Errorf("steam_app_price_final series = %d, want 0", n)
	}
	if _, ok := r.priceFetched[620]; ok {
		t.Error("price cache still holds a removed app")
	}
}

func TestFailedPlayerKeepsPreviousData(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)

	api.failGames = map[string]bool{alice: true}
	if err := r.RefreshPlayers(context.Background()); err == nil {
		t.Fatal("want error")
	}
	snap := r.Snapshot()
	if snap.PlayersOK {
		t.Error("PlayersOK after a failed refresh")
	}
	if len(snap.Players) != 2 || len(snap.Players[0].Games.Games) != 3 {
		t.Errorf("previous data not kept: %+v", snap.Players)
	}
	if !r.Ready() {
		t.Error("no longer ready after one failed refresh")
	}
}

func TestPricesCachedUntilInterval(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)
	refresh(t, r)
	if len(api.priceCalls) != 1 {
		t.Fatalf("price calls = %d, want 1 (cached)", len(api.priceCalls))
	}
	if want := []int{570, 620, 105600}; !slices.Equal(api.priceCalls[0], want) {
		t.Errorf("fetched %v, want %v", api.priceCalls[0], want)
	}

	r.now = func() time.Time { return testNow.Add(24 * time.Hour) }
	refresh(t, r)
	if len(api.priceCalls) != 2 {
		t.Errorf("price calls = %d, want 2 after the interval", len(api.priceCalls))
	}
}

func TestPriceFailureKeepsOldPrices(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)

	api.failPrices = true
	r.now = func() time.Time { return testNow.Add(24 * time.Hour) }
	if err := r.RefreshPrices(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if _, ok := r.Snapshot().Prices[620]; !ok {
		t.Error("old price dropped after a failed refresh")
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	r := newTestRefresher(newFake())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for r.Snapshot().PricesLastSuccess.IsZero() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if r.Snapshot().PricesLastSuccess.IsZero() {
		t.Error("prices not fetched after the first player refresh")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

var _ prometheus.Collector = (*Collector)(nil)

func TestVanityNames(t *testing.T) {
	api := newFake()
	api.failVanity = true
	r := NewRefresher(api, Config{
		SteamIDs:       []string{bob},
		VanityNames:    []string{"alice", "Bob", "nobody"},
		PlayerInterval: time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	// A failed lookup is an error, but the other players are still exported.
	if err := r.RefreshPlayers(context.Background()); err == nil {
		t.Fatal("want error while names cannot be resolved")
	}
	if snap := r.Snapshot(); len(snap.Players) != 1 || snap.PlayersOK {
		t.Errorf("players = %d, PlayersOK = %v; want 1, false", len(snap.Players), snap.PlayersOK)
	}

	api.failVanity = false
	api.vanity = map[string]string{"alice": alice, "Bob": bob}
	api.vanityCalls = nil
	for range 2 {
		if err := r.RefreshPlayers(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, p := range r.Snapshot().Players {
		got = append(got, p.Summary.SteamID)
	}
	if want := []string{bob, alice}; !slices.Equal(got, want) {
		t.Errorf("players = %v, want %v (bob only once)", got, want)
	}
	// Resolved names are cached; unknown names are looked up again.
	if want := []string{"alice", "Bob", "nobody", "nobody"}; !slices.Equal(api.vanityCalls, want) {
		t.Errorf("lookups = %v, want %v", api.vanityCalls, want)
	}
}

func TestAchievementsFetchedWhenPlaytimeChanges(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)
	// Only played games are fetched: Portal 2 and Terraria, not Dota 2.
	if want := []GameKey{{alice, 620}, {alice, 105600}}; !slices.Equal(api.achCalls, want) {
		t.Fatalf("calls = %v, want %v", api.achCalls, want)
	}

	api.achCalls = nil
	refresh(t, r)
	if len(api.achCalls) != 0 {
		t.Errorf("refetched unchanged games: %v", api.achCalls)
	}

	api.games[alice].Games[0].PlaytimeForever += 30
	api.achievements[GameKey{alice, 620}] = steam.Achievements{Total: 51, Unlocked: 13, LastUnlock: 1760000000}
	refresh(t, r)
	if want := []GameKey{{alice, 620}}; !slices.Equal(api.achCalls, want) {
		t.Errorf("calls = %v, want %v", api.achCalls, want)
	}
	if got := r.Snapshot().Achievements[GameKey{alice, 620}].Unlocked; got != 13 {
		t.Errorf("unlocked = %d, want 13", got)
	}
}

func TestAchievementFailureKeepsOldData(t *testing.T) {
	api := newFake()
	r := newTestRefresher(api)
	refresh(t, r)

	api.games[alice].Games[0].PlaytimeForever += 30
	api.failAch = map[int]bool{620: true}
	if err := r.RefreshAchievements(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if got := r.Snapshot().Achievements[GameKey{alice, 620}].Unlocked; got != 12 {
		t.Errorf("unlocked = %d, want the previous 12", got)
	}

	// Retried on the next refresh even without a new playtime change.
	api.failAch = nil
	api.achCalls = nil
	if err := r.RefreshAchievements(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []GameKey{{alice, 620}}; !slices.Equal(api.achCalls, want) {
		t.Errorf("calls = %v, want %v", api.achCalls, want)
	}
}
