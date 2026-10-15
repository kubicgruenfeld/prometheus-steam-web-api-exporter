package steam

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"golang.org/x/time/rate"
)

const testKey = "s3cr3t-key"

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *prometheus.Registry) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	reg := prometheus.NewRegistry()
	return NewClient(Options{
		APIKey:       testKey,
		APIURL:       srv.URL,
		StoreURL:     srv.URL,
		HTTPClient:   srv.Client(),
		APILimiter:   rate.NewLimiter(rate.Inf, 1),
		StoreLimiter: rate.NewLimiter(rate.Inf, 1),
		RetryBackoff: time.Millisecond,
		Registerer:   reg,
	}), reg
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serveFixture(t *testing.T, name string) http.HandlerFunc {
	b := fixture(t, name)
	return func(w http.ResponseWriter, _ *http.Request) { w.Write(b) }
}

func TestGetPlayerSummaries(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ISteamUser/GetPlayerSummaries/v2/" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("x-webapi-key"); got != testKey {
			t.Errorf("x-webapi-key = %q", got)
		}
		if r.URL.Query().Has("key") {
			t.Error("API key sent in the URL")
		}
		w.Write(fixture(t, "player_summaries.json"))
	})
	players, err := c.GetPlayerSummaries(context.Background(), []string{"76561198000000001", "76561198000000002"})
	if err != nil {
		t.Fatal(err)
	}
	if len(players) != 2 {
		t.Fatalf("got %d players", len(players))
	}
	want := PlayerSummary{
		SteamID:                  "76561198000000001",
		PersonaName:              "Alice",
		ProfileURL:               "https://steamcommunity.com/id/alice/",
		PersonaState:             1,
		CommunityVisibilityState: 3,
		LastLogoff:               1760000000,
		CountryCode:              "DE",
	}
	if players[0] != want {
		t.Errorf("players[0] = %+v, want %+v", players[0], want)
	}
}

func TestGetPlayerSummariesBatches(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if n := len(strings.Split(r.URL.Query().Get("steamids"), ",")); n > 100 {
			t.Errorf("request with %d IDs", n)
		}
		w.Write([]byte(`{"response":{"players":[]}}`))
	})
	ids := make([]string, 150)
	for i := range ids {
		ids[i] = "76561198000000001"
	}
	if _, err := c.GetPlayerSummaries(context.Background(), ids); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
}

func TestGetOwnedGames(t *testing.T) {
	var query atomic.Value
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		query.Store(r.URL.RawQuery)
		w.Write(fixture(t, "owned_games.json"))
	})
	games, err := c.GetOwnedGames(context.Background(), "76561198000000001", OwnedGamesOptions{IncludeFamilyLicenses: true})
	if err != nil {
		t.Fatal(err)
	}
	q := query.Load().(string)
	for _, p := range []string{"include_appinfo=true", "include_played_free_games=true", "include_family_licenses=true"} {
		if !strings.Contains(q, p) {
			t.Errorf("query %q lacks %s", q, p)
		}
	}
	if !games.Visible || len(games.Games) != 3 {
		t.Fatalf("got %+v", games)
	}
	want := OwnedGame{
		AppID: 620, Name: "Portal 2", PlaytimeForever: 1234, Playtime2Weeks: 90,
		PlaytimeWindowsForever: 1000, PlaytimeLinuxForever: 200, PlaytimeDeckForever: 34,
		LastPlayed: 1759990000,
	}
	if games.Games[0] != want {
		t.Errorf("games[0] = %+v, want %+v", games.Games[0], want)
	}
	if g := games.Games[2]; !g.FamilyShared || g.PlaytimeForever != 30 || g.LastPlayed != 0 {
		t.Errorf("family-shared game = %+v", g)
	}
}

func TestGetOwnedGamesPrivate(t *testing.T) {
	c, _ := newTestClient(t, serveFixture(t, "owned_games_private.json"))
	games, err := c.GetOwnedGames(context.Background(), "76561198000000002", OwnedGamesOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if games.Visible || len(games.Games) != 0 {
		t.Errorf("got %+v, want private", games)
	}
}

func TestGetSteamLevel(t *testing.T) {
	for _, tc := range []struct {
		fixture string
		level   int
		ok      bool
	}{
		{"steam_level.json", 42, true},
		{"steam_level_private.json", 0, false},
	} {
		c, _ := newTestClient(t, serveFixture(t, tc.fixture))
		level, ok, err := c.GetSteamLevel(context.Background(), "76561198000000001")
		if err != nil {
			t.Fatal(err)
		}
		if level != tc.level || ok != tc.ok {
			t.Errorf("%s: got %d %v, want %d %v", tc.fixture, level, ok, tc.level, tc.ok)
		}
	}
}

func TestGetPrices(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/appdetails" || q.Get("cc") != "de" || q.Get("filters") != "price_overview" {
			t.Errorf("unexpected request %s", r.URL)
		}
		if r.Header.Get("x-webapi-key") != "" {
			t.Error("API key sent to the store API")
		}
		w.Write(fixture(t, "appdetails.json"))
	})
	prices, err := c.GetPrices(context.Background(), []int{570, 620, 1}, "de")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]Price{620: {Currency: "EUR", Initial: 969, Final: 484, DiscountPercent: 50}}
	if len(prices) != 1 || prices[620] != want[620] {
		t.Errorf("got %+v, want %+v", prices, want)
	}
}

func TestRetry(t *testing.T) {
	var calls atomic.Int32
	c, reg := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Write([]byte(`{"response":{"player_level":1}}`))
		}
	})
	if _, _, err := c.GetSteamLevel(context.Background(), "76561198000000001"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", calls.Load())
	}
	const want = `
# HELP steam_api_requests_total Requests made to the Steam APIs, by endpoint and HTTP status code ("error" for transport failures).
# TYPE steam_api_requests_total counter
steam_api_requests_total{code="200",endpoint="IPlayerService/GetSteamLevel/v1"} 1
steam_api_requests_total{code="429",endpoint="IPlayerService/GetSteamLevel/v1"} 1
steam_api_requests_total{code="500",endpoint="IPlayerService/GetSteamLevel/v1"} 1
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "steam_api_requests_total"); err != nil {
		t.Error(err)
	}
}

func TestNoRetryOnClientError(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "Forbidden, key="+testKey, http.StatusForbidden)
	})
	_, _, err := c.GetSteamLevel(context.Background(), "76561198000000001")
	var serr *StatusError
	if !errors.As(err, &serr) || serr.StatusCode != http.StatusForbidden {
		t.Fatalf("err = %v, want 403 StatusError", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
	if strings.Contains(err.Error(), testKey) {
		t.Errorf("error leaks the API key: %v", err)
	}
}

func TestGivesUpAfterMaxAttempts(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	if _, _, err := c.GetSteamLevel(context.Background(), "76561198000000001"); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", calls.Load())
	}
}

func TestTransportErrorHidesKey(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // connections are refused from now on
	c := NewClient(Options{
		APIKey:       testKey,
		APIURL:       srv.URL,
		APILimiter:   rate.NewLimiter(rate.Inf, 1),
		MaxAttempts:  1,
		RetryBackoff: time.Millisecond,
	})
	_, _, err := c.GetSteamLevel(context.Background(), "76561198000000001")
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), testKey) {
		t.Errorf("error leaks the API key: %v", err)
	}
}

func TestContextCancelStopsRetries(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c.retryBackoff = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, err := c.GetSteamLevel(ctx, "76561198000000001"); err == nil {
		t.Fatal("want error")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("retry ignored context cancellation")
	}
}

func TestResolveVanityURL(t *testing.T) {
	for _, tc := range []struct {
		body    string
		id      string
		found   bool
		wantErr bool
	}{
		{`{"response":{"steamid":"76561197960287930","success":1}}`, "76561197960287930", true, false},
		{`{"response":{"success":42,"message":"No match"}}`, "", false, false},
		{`{"response":{"success":2,"message":"Invalid"}}`, "", false, true},
	} {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/ISteamUser/ResolveVanityURL/v1/" || r.URL.Query().Get("vanityurl") != "gabelogannewell" {
				t.Errorf("request = %s", r.URL)
			}
			w.Write([]byte(tc.body))
		})
		id, found, err := c.ResolveVanityURL(context.Background(), "gabelogannewell")
		if id != tc.id || found != tc.found || (err != nil) != tc.wantErr {
			t.Errorf("%s: got %q %v %v", tc.body, id, found, err)
		}
	}
}

func TestGetPlayerAchievements(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   Achievements
		ok     bool
	}{
		{"unlocked", 200, `{"playerstats":{"steamID":"1","gameName":"Portal 2","success":true,"achievements":[{"apiname":"A","achieved":1,"unlocktime":1700000000},{"apiname":"B","achieved":0,"unlocktime":0},{"apiname":"C","achieved":1,"unlocktime":1710000000}]}}`, Achievements{Total: 3, Unlocked: 2, LastUnlock: 1710000000}, true},
		{"no achievements", 200, `{"playerstats":{"steamID":"1","gameName":"Dota 2","success":true}}`, Achievements{}, true},
		{"no stats", 400, `{"playerstats":{"error":"Requested app has no stats","success":false}}`, Achievements{}, false},
		{"private", 403, `{"playerstats":{"error":"Profile is not public","success":false}}`, Achievements{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/ISteamUserStats/GetPlayerAchievements/v1/" || q.Get("steamid") != "76561198000000001" || q.Get("appid") != "620" {
					t.Errorf("request = %s", r.URL)
				}
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			got, ok, err := c.GetPlayerAchievements(context.Background(), "76561198000000001", 620)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || ok != tc.ok {
				t.Errorf("got %+v %v, want %+v %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
