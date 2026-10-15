package collector

import (
	"strconv"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/steam"
)

var (
	upDesc = prometheus.NewDesc("steam_up",
		"Whether the last refresh of player data from Steam succeeded.", nil, nil)
	lastSuccessDesc = prometheus.NewDesc("steam_refresh_last_success_timestamp_seconds",
		"Unix time of the last successful refresh, by task (players, prices or achievements).", []string{"task"}, nil)

	playerInfoDesc = prometheus.NewDesc("steam_player_info",
		"Profile of a Steam player. Always 1.", []string{"steam_id", "persona_name", "profile_url", "country"}, nil)
	playerLevelDesc = prometheus.NewDesc("steam_player_level",
		"Steam level of the player.", []string{"steam_id"}, nil)
	playerPersonaStateDesc = prometheus.NewDesc("steam_player_persona_state",
		"Persona state of the player: 0 offline, 1 online, 2 busy, 3 away, 4 snooze, 5 looking to trade, 6 looking to play.", []string{"steam_id"}, nil)
	playerLastLogoffDesc = prometheus.NewDesc("steam_player_last_logoff_timestamp_seconds",
		"Unix time the player was last online. Only for public profiles.", []string{"steam_id"}, nil)
	playerGamesDesc = prometheus.NewDesc("steam_player_games",
		"Number of games in the player's library, by license (owned or family, for games borrowed through Steam Families). Only when game details are public.", []string{"steam_id", "license"}, nil)

	gameInfoDesc = prometheus.NewDesc("steam_player_game_info",
		"A game in the player's library and how the player has it: license is owned, or family for games borrowed through Steam Families. Always 1.", []string{"steam_id", "app_id", "license"}, nil)

	gamePlaytimeDesc = prometheus.NewDesc("steam_player_game_playtime_seconds_total",
		"Total time the player has played the game.", []string{"steam_id", "app_id"}, nil)
	gamePlatformPlaytimeDesc = prometheus.NewDesc("steam_player_game_platform_playtime_seconds_total",
		"Time the player has played the game, by platform. Platforms without playtime are omitted.", []string{"steam_id", "app_id", "platform"}, nil)
	gamePlaytime2WeeksDesc = prometheus.NewDesc("steam_player_game_playtime_2weeks_seconds",
		"Time the player has played the game in the last two weeks.", []string{"steam_id", "app_id"}, nil)
	gameLastPlayedDesc = prometheus.NewDesc("steam_player_game_last_played_timestamp_seconds",
		"Unix time the player last played the game. Omitted when never played.", []string{"steam_id", "app_id"}, nil)

	gameAchievementsUnlockedDesc = prometheus.NewDesc("steam_player_game_achievements_unlocked",
		"Number of the game's achievements the player has unlocked. Only with --steam.achievements, for played games with achievements.", []string{"steam_id", "app_id"}, nil)
	gameLastAchievementDesc = prometheus.NewDesc("steam_player_game_last_achievement_timestamp_seconds",
		"Unix time the player last unlocked an achievement in the game. Omitted before the first unlock.", []string{"steam_id", "app_id"}, nil)
	appAchievementsDesc = prometheus.NewDesc("steam_app_achievements",
		"Number of achievements the app has. Only for apps with exported player achievements.", []string{"app_id"}, nil)

	appInfoDesc = prometheus.NewDesc("steam_app_info",
		"Name of a Steam app. Always 1.", []string{"app_id", "name"}, nil)
	appPriceInitialDesc = prometheus.NewDesc("steam_app_price_initial",
		"Store price of the app before discounts, in the currency's major unit.", []string{"app_id", "country", "currency"}, nil)
	appPriceFinalDesc = prometheus.NewDesc("steam_app_price_final",
		"Current store price of the app, in the currency's major unit.", []string{"app_id", "country", "currency"}, nil)
	appDiscountDesc = prometheus.NewDesc("steam_app_discount_percent",
		"Current store discount of the app in percent.", []string{"app_id", "country"}, nil)
)

// Collector exports the refresher's latest snapshot. Collecting never calls
// Steam.
type Collector struct {
	refresher *Refresher
	country   string
}

// New returns a Collector for the refresher.
func New(r *Refresher) *Collector {
	return &Collector{refresher: r, country: r.cfg.StoreCountry}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{
		upDesc, lastSuccessDesc,
		playerInfoDesc, playerLevelDesc, playerPersonaStateDesc, playerLastLogoffDesc, playerGamesDesc,
		gameInfoDesc, gamePlaytimeDesc, gamePlatformPlaytimeDesc, gamePlaytime2WeeksDesc, gameLastPlayedDesc,
		gameAchievementsUnlockedDesc, gameLastAchievementDesc, appAchievementsDesc,
		appInfoDesc, appPriceInitialDesc, appPriceFinalDesc, appDiscountDesc,
	} {
		ch <- d
	}
}

// Collect implements prometheus.Collector.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	snap := c.refresher.Snapshot()

	gauge := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	counter := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, v, labels...)
	}

	up := 0.0
	if snap.PlayersOK {
		up = 1
	}
	gauge(upDesc, up)
	if !snap.PlayersLastSuccess.IsZero() {
		gauge(lastSuccessDesc, float64(snap.PlayersLastSuccess.Unix()), "players")
	}
	if !snap.PricesLastSuccess.IsZero() {
		gauge(lastSuccessDesc, float64(snap.PricesLastSuccess.Unix()), "prices")
	}
	if !snap.AchievementsLastSuccess.IsZero() {
		gauge(lastSuccessDesc, float64(snap.AchievementsLastSuccess.Unix()), "achievements")
	}

	apps := map[int]string{}
	appAchievements := map[int]int{}
	for _, p := range snap.Players {
		s := p.Summary
		id := s.SteamID
		gauge(playerInfoDesc, 1, id, s.PersonaName, s.ProfileURL, s.CountryCode)
		gauge(playerPersonaStateDesc, float64(s.PersonaState), id)
		if s.LastLogoff > 0 {
			gauge(playerLastLogoffDesc, float64(s.LastLogoff), id)
		}
		if p.HasLevel {
			gauge(playerLevelDesc, float64(p.Level), id)
		}
		if !p.Games.Visible {
			continue
		}
		counts := map[string]int{"owned": 0, "family": 0}
		for _, g := range p.Games.Games {
			appID := strconv.Itoa(g.AppID)
			apps[g.AppID] = g.Name
			lic := license(g)
			counts[lic]++
			gauge(gameInfoDesc, 1, id, appID, lic)
			counter(gamePlaytimeDesc, minutes(g.PlaytimeForever), id, appID)
			gauge(gamePlaytime2WeeksDesc, minutes(g.Playtime2Weeks), id, appID)
			for _, pt := range []struct {
				platform string
				minutes  int64
			}{
				{"windows", g.PlaytimeWindowsForever},
				{"mac", g.PlaytimeMacForever},
				{"linux", g.PlaytimeLinuxForever},
				{"deck", g.PlaytimeDeckForever},
			} {
				if pt.minutes > 0 {
					counter(gamePlatformPlaytimeDesc, minutes(pt.minutes), id, appID, pt.platform)
				}
			}
			if g.LastPlayed > 0 {
				gauge(gameLastPlayedDesc, float64(g.LastPlayed), id, appID)
			}
			if a, ok := snap.Achievements[GameKey{id, g.AppID}]; ok {
				appAchievements[g.AppID] = a.Total
				gauge(gameAchievementsUnlockedDesc, float64(a.Unlocked), id, appID)
				if a.LastUnlock > 0 {
					gauge(gameLastAchievementDesc, float64(a.LastUnlock), id, appID)
				}
			}
		}
		for lic, n := range counts {
			gauge(playerGamesDesc, float64(n), id, lic)
		}
	}

	for appID, name := range apps {
		id := strconv.Itoa(appID)
		gauge(appInfoDesc, 1, id, name)
		if n, ok := appAchievements[appID]; ok {
			gauge(appAchievementsDesc, float64(n), id)
		}
		price, ok := snap.Prices[appID]
		if !ok {
			continue
		}
		// Steam reports all currencies in hundredths of the major unit.
		gauge(appPriceInitialDesc, float64(price.Initial)/100, id, c.country, price.Currency)
		gauge(appPriceFinalDesc, float64(price.Final)/100, id, c.country, price.Currency)
		gauge(appDiscountDesc, float64(price.DiscountPercent), id, c.country)
	}
}

// license is kept in its own info metric rather than as a label on the
// playtime counters, so buying a borrowed game does not reset its series.
func license(g steam.OwnedGame) string {
	if g.FamilyShared {
		return "family"
	}
	return "owned"
}

func minutes(m int64) float64 { return float64(m * 60) }
