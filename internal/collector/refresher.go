// Package collector polls Steam in the background and exposes the latest
// results as Prometheus metrics.
package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/steam"
)

// API is the subset of the Steam client the refresher uses.
type API interface {
	GetPlayerSummaries(ctx context.Context, steamIDs []string) ([]steam.PlayerSummary, error)
	GetOwnedGames(ctx context.Context, steamID string, o steam.OwnedGamesOptions) (steam.OwnedGames, error)
	GetSteamLevel(ctx context.Context, steamID string) (level int, ok bool, err error)
	GetPrices(ctx context.Context, appIDs []int, country string) (map[int]steam.Price, error)
	ResolveVanityURL(ctx context.Context, name string) (steamID string, found bool, err error)
	GetPlayerAchievements(ctx context.Context, steamID string, appID int) (a steam.Achievements, ok bool, err error)
}

// Config controls what the refresher fetches and how often.
type Config struct {
	SteamIDs []string
	// VanityNames are custom profile URL names. Each is resolved once and
	// retried on every player refresh until it resolves.
	VanityNames           []string
	IncludeFamilyLicenses bool

	PlayerInterval time.Duration

	// Prices enables the price job. Each app's price is refetched once it is
	// older than PriceInterval.
	Prices        bool
	StoreCountry  string
	PriceInterval time.Duration

	// Achievements enables the achievement job. It fetches a player's
	// achievements in a game whenever the game's playtime has changed, so
	// only played games cost requests.
	Achievements bool
}

// Player is everything fetched for one SteamID.
type Player struct {
	Summary  steam.PlayerSummary
	Level    int
	HasLevel bool
	Games    steam.OwnedGames
}

// Snapshot is the result of the latest refreshes. It is never modified after
// it has been published, so readers need no locking.
type Snapshot struct {
	Players []Player
	// Prices holds the price of every owned app that has one.
	Prices map[int]steam.Price

	// Achievements holds the achievements of every played game whose
	// achievements Steam shows.
	Achievements map[GameKey]steam.Achievements

	PlayersOK               bool
	PlayersLastSuccess      time.Time
	PricesLastSuccess       time.Time
	AchievementsLastSuccess time.Time
}

// GameKey identifies a game in a player's library.
type GameKey struct {
	SteamID string
	AppID   int
}

// Refresher fetches data from Steam on an interval and publishes snapshots.
type Refresher struct {
	api    API
	cfg    Config
	logger *slog.Logger
	now    func() time.Time

	mu   sync.RWMutex
	snap Snapshot

	// resolved maps vanity names to SteamID64s. Only the player job
	// touches it.
	resolved map[string]string

	// priceFetched is when each app's price was last fetched. Only the
	// price job touches it.
	priceFetched map[int]time.Time
	priceWake    chan struct{}

	// achFetched is the playtime, in minutes, at which each game's
	// achievements were last fetched. Only the achievement job touches it.
	achFetched map[GameKey]int64
	achWake    chan struct{}
}

// NewRefresher returns a Refresher. Call Run to start it.
func NewRefresher(api API, cfg Config, logger *slog.Logger) *Refresher {
	return &Refresher{
		api:          api,
		cfg:          cfg,
		logger:       logger,
		now:          time.Now,
		snap:         Snapshot{Prices: map[int]steam.Price{}, Achievements: map[GameKey]steam.Achievements{}},
		resolved:     map[string]string{},
		priceFetched: map[int]time.Time{},
		priceWake:    make(chan struct{}, 1),
		achFetched:   map[GameKey]int64{},
		achWake:      make(chan struct{}, 1),
	}
}

// Snapshot returns the latest published snapshot.
func (r *Refresher) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snap
}

// Ready reports whether player data has been fetched successfully at least once.
func (r *Refresher) Ready() bool {
	return !r.Snapshot().PlayersLastSuccess.IsZero()
}

func (r *Refresher) update(f func(*Snapshot)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(&r.snap)
}

// Run refreshes until ctx is cancelled.
func (r *Refresher) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { r.runPlayers(ctx) })
	if r.cfg.Prices {
		wg.Go(func() { r.runPrices(ctx) })
	}
	if r.cfg.Achievements {
		wg.Go(func() { r.runAchievements(ctx) })
	}
	wg.Wait()
}

func (r *Refresher) runPlayers(ctx context.Context) {
	for {
		wait := r.cfg.PlayerInterval
		if err := r.RefreshPlayers(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			r.logger.Error("refreshing players failed", "err", err)
			if !r.Ready() {
				// Don't leave the exporter unready for a full interval.
				wait = min(wait, 30*time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (r *Refresher) runPrices(ctx context.Context) {
	ticker := time.NewTicker(r.cfg.PriceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.priceWake:
		case <-ticker.C:
		}
		if err := r.RefreshPrices(ctx); err != nil && ctx.Err() == nil {
			r.logger.Error("refreshing prices failed", "err", err)
		}
	}
}

func (r *Refresher) runAchievements(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.achWake:
		}
		if err := r.RefreshAchievements(ctx); err != nil && ctx.Err() == nil {
			r.logger.Error("refreshing achievements failed", "err", err)
		}
	}
}

// RefreshPlayers fetches profiles, levels and libraries of all configured
// players. A player whose data cannot be fetched keeps the previous data.
func (r *Refresher) RefreshPlayers(ctx context.Context) error {
	start := r.now()
	prev := map[string]Player{}
	for _, p := range r.Snapshot().Players {
		prev[p.Summary.SteamID] = p
	}

	ids, resolveErr := r.steamIDs(ctx)
	if len(ids) == 0 && resolveErr != nil {
		r.update(func(s *Snapshot) { s.PlayersOK = false })
		return resolveErr
	}

	summaries, err := r.api.GetPlayerSummaries(ctx, ids)
	if err != nil {
		r.update(func(s *Snapshot) { s.PlayersOK = false })
		return fmt.Errorf("fetching player summaries: %w", err)
	}
	byID := make(map[string]steam.PlayerSummary, len(summaries))
	for _, s := range summaries {
		byID[s.SteamID] = s
	}

	var (
		players []Player
		errs    = []error{resolveErr}
	)
	for _, id := range ids {
		summary, found := byID[id]
		if !found {
			r.logger.Warn("SteamID not found", "steam_id", id)
			continue
		}
		p, err := r.fetchPlayer(ctx, summary)
		if err != nil {
			errs = append(errs, fmt.Errorf("player %s: %w", id, err))
			old, ok := prev[id]
			if !ok {
				continue
			}
			p = old
			p.Summary = summary
		}
		players = append(players, p)
	}

	err = errors.Join(errs...)
	r.update(func(s *Snapshot) {
		s.Players = players
		s.PlayersOK = err == nil
		if err == nil {
			s.PlayersLastSuccess = start
		}
	})
	r.logger.Debug("refreshed players", "players", len(players), "duration", r.now().Sub(start), "err", err)

	for _, wake := range []struct {
		enabled bool
		ch      chan struct{}
	}{{r.cfg.Prices, r.priceWake}, {r.cfg.Achievements, r.achWake}} {
		if !wake.enabled {
			continue
		}
		select {
		case wake.ch <- struct{}{}:
		default:
		}
	}
	return err
}

// steamIDs returns the configured SteamID64s followed by those of the vanity
// names resolved so far, without duplicates. Names that have not been
// resolved yet are looked up; failures are retried on the next refresh.
func (r *Refresher) steamIDs(ctx context.Context) ([]string, error) {
	ids := slices.Clone(r.cfg.SteamIDs)
	var errs []error
	for _, name := range r.cfg.VanityNames {
		id, ok := r.resolved[name]
		if !ok {
			var (
				found bool
				err   error
			)
			id, found, err = r.api.ResolveVanityURL(ctx, name)
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("resolving vanity name %q: %w", name, err))
				continue
			case !found:
				r.logger.Warn("vanity name not found", "vanity_name", name)
				continue
			}
			r.logger.Info("resolved vanity name", "vanity_name", name, "steam_id", id)
			r.resolved[name] = id
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, errors.Join(errs...)
}

func (r *Refresher) fetchPlayer(ctx context.Context, summary steam.PlayerSummary) (Player, error) {
	p := Player{Summary: summary}
	var err error
	if p.Level, p.HasLevel, err = r.api.GetSteamLevel(ctx, summary.SteamID); err != nil {
		return p, err
	}
	p.Games, err = r.api.GetOwnedGames(ctx, summary.SteamID, steam.OwnedGamesOptions{
		IncludeFamilyLicenses: r.cfg.IncludeFamilyLicenses,
	})
	return p, err
}

// RefreshPrices fetches the prices of all owned apps whose price is missing
// or older than the price interval.
func (r *Refresher) RefreshPrices(ctx context.Context) error {
	start := r.now()
	snap := r.Snapshot()

	owned := map[int]bool{}
	for _, p := range snap.Players {
		for _, g := range p.Games.Games {
			owned[g.AppID] = true
		}
	}
	prices := map[int]steam.Price{}
	for id, price := range snap.Prices {
		if owned[id] {
			prices[id] = price
		}
	}
	maps.DeleteFunc(r.priceFetched, func(id int, _ time.Time) bool { return !owned[id] })

	var due []int
	for id := range owned {
		if fetched, ok := r.priceFetched[id]; !ok || start.Sub(fetched) >= r.cfg.PriceInterval {
			due = append(due, id)
		}
	}
	slices.Sort(due)

	// Fetch in batches and publish after each one, so a large library
	// shows prices progressively and a failure keeps earlier batches.
	var err error
	for batch := range slices.Chunk(due, 100) {
		var got map[int]steam.Price
		got, err = r.api.GetPrices(ctx, batch, r.cfg.StoreCountry)
		if err != nil {
			break
		}
		now := r.now()
		for _, id := range batch {
			r.priceFetched[id] = now
			if price, ok := got[id]; ok {
				prices[id] = price
			} else {
				delete(prices, id)
			}
		}
		published := maps.Clone(prices)
		r.update(func(s *Snapshot) { s.Prices = published })
	}
	// Publish once more: apps that are no longer owned were dropped.
	r.update(func(s *Snapshot) { s.Prices = prices })
	if err != nil {
		return fmt.Errorf("fetching prices: %w", err)
	}
	r.update(func(s *Snapshot) { s.PricesLastSuccess = start })
	r.logger.Debug("refreshed prices", "fetched", len(due), "priced", len(prices), "duration", r.now().Sub(start))
	return nil
}

// RefreshAchievements fetches the achievements of every played game whose
// playtime has changed since its achievements were last fetched. Games that
// fail keep their previous achievements and are retried next time.
func (r *Refresher) RefreshAchievements(ctx context.Context) error {
	start := r.now()
	snap := r.Snapshot()

	played := map[GameKey]int64{}
	for _, p := range snap.Players {
		for _, g := range p.Games.Games {
			if g.PlaytimeForever > 0 {
				played[GameKey{p.Summary.SteamID, g.AppID}] = g.PlaytimeForever
			}
		}
	}
	achievements := maps.Clone(snap.Achievements)
	maps.DeleteFunc(achievements, func(k GameKey, _ steam.Achievements) bool { _, ok := played[k]; return !ok })
	maps.DeleteFunc(r.achFetched, func(k GameKey, _ int64) bool { _, ok := played[k]; return !ok })

	var due []GameKey
	for k, playtime := range played {
		if fetched, ok := r.achFetched[k]; !ok || fetched != playtime {
			due = append(due, k)
		}
	}
	slices.SortFunc(due, func(a, b GameKey) int {
		if c := strings.Compare(a.SteamID, b.SteamID); c != 0 {
			return c
		}
		return a.AppID - b.AppID
	})

	var errs []error
	failedInARow := 0
	for i, k := range due {
		a, ok, err := r.api.GetPlayerAchievements(ctx, k.SteamID, k.AppID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("player %s app %d: %w", k.SteamID, k.AppID, err))
			// One broken game should not block the others, but when Steam
			// is down, give up until the next player refresh.
			if failedInARow++; failedInARow == 3 {
				break
			}
			continue
		}
		failedInARow = 0
		r.achFetched[k] = played[k]
		if ok && a.Total > 0 {
			achievements[k] = a
		} else {
			delete(achievements, k)
		}
		// Publish now and then, so a large first fetch shows up gradually.
		if (i+1)%25 == 0 {
			published := maps.Clone(achievements)
			r.update(func(s *Snapshot) { s.Achievements = published })
		}
	}
	err := errors.Join(errs...)
	r.update(func(s *Snapshot) {
		s.Achievements = achievements
		if err == nil {
			s.AchievementsLastSuccess = start
		}
	})
	r.logger.Debug("refreshed achievements", "fetched", len(due), "games", len(achievements), "duration", r.now().Sub(start), "err", err)
	if err != nil {
		return fmt.Errorf("fetching achievements: %w", err)
	}
	return nil
}
