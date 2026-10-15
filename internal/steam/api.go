package steam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// PlayerSummary is a player's public profile from GetPlayerSummaries.
type PlayerSummary struct {
	SteamID                  string `json:"steamid"`
	PersonaName              string `json:"personaname"`
	ProfileURL               string `json:"profileurl"`
	PersonaState             int    `json:"personastate"`
	CommunityVisibilityState int    `json:"communityvisibilitystate"`
	LastLogoff               int64  `json:"lastlogoff"`
	CountryCode              string `json:"loccountrycode"`
}

// GetPlayerSummaries returns the profiles of the given SteamID64s. Unknown
// IDs are missing from the result.
func (c *Client) GetPlayerSummaries(ctx context.Context, steamIDs []string) ([]PlayerSummary, error) {
	var out []PlayerSummary
	for ids := range slices.Chunk(steamIDs, maxSummaryIDs) {
		var resp struct {
			Response struct {
				Players []PlayerSummary `json:"players"`
			} `json:"response"`
		}
		params := url.Values{"steamids": {strings.Join(ids, ",")}}
		if err := c.getAPI(ctx, "ISteamUser/GetPlayerSummaries/v2", params, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Response.Players...)
	}
	return out, nil
}

// ResolveVanityURL returns the SteamID64 of the profile with the given
// custom URL name. found is false when no profile uses the name.
func (c *Client) ResolveVanityURL(ctx context.Context, name string) (steamID string, found bool, err error) {
	var resp struct {
		Response struct {
			Success int    `json:"success"`
			SteamID string `json:"steamid"`
			Message string `json:"message"`
		} `json:"response"`
	}
	const endpoint = "ISteamUser/ResolveVanityURL/v1"
	if err := c.getAPI(ctx, endpoint, url.Values{"vanityurl": {name}}, &resp); err != nil {
		return "", false, err
	}
	switch r := resp.Response; {
	case r.Success == 1 && r.SteamID != "":
		return r.SteamID, true, nil
	case r.Success == 42: // No match
		return "", false, nil
	default:
		return "", false, fmt.Errorf("steam %s: unexpected response %d %q", endpoint, r.Success, r.Message)
	}
}

// OwnedGame is one entry of GetOwnedGames. Playtimes are in minutes.
type OwnedGame struct {
	AppID                  int    `json:"appid"`
	Name                   string `json:"name"`
	PlaytimeForever        int64  `json:"playtime_forever"`
	Playtime2Weeks         int64  `json:"playtime_2weeks"`
	PlaytimeWindowsForever int64  `json:"playtime_windows_forever"`
	PlaytimeMacForever     int64  `json:"playtime_mac_forever"`
	PlaytimeLinuxForever   int64  `json:"playtime_linux_forever"`
	PlaytimeDeckForever    int64  `json:"playtime_deck_forever"`
	LastPlayed             int64  `json:"rtime_last_played"`
	// FamilyShared is set for games borrowed through Steam Families. Their
	// playtimes are the borrower's own.
	FamilyShared bool `json:"family_shared"`
}

// OwnedGames is the result of GetOwnedGames. Visible is false when the
// profile's game details are private, in which case Games is empty.
// Steam's game_count excludes family-shared games, so it is not used.
type OwnedGames struct {
	Visible bool
	Games   []OwnedGame
}

// OwnedGamesOptions select optional parts of GetOwnedGames.
type OwnedGamesOptions struct {
	// IncludeFamilyLicenses also returns games borrowed through Steam
	// Families, marked FamilyShared. The parameter is not documented by Valve.
	IncludeFamilyLicenses bool
}

// GetOwnedGames returns the games in a player's library, including played
// free games, with names.
func (c *Client) GetOwnedGames(ctx context.Context, steamID string, o OwnedGamesOptions) (OwnedGames, error) {
	var resp struct {
		Response struct {
			GameCount *int        `json:"game_count"`
			Games     []OwnedGame `json:"games"`
		} `json:"response"`
	}
	params := url.Values{
		"steamid":                   {steamID},
		"include_appinfo":           {"true"},
		"include_played_free_games": {"true"},
	}
	if o.IncludeFamilyLicenses {
		params.Set("include_family_licenses", "true")
	}
	if err := c.getAPI(ctx, "IPlayerService/GetOwnedGames/v1", params, &resp); err != nil {
		return OwnedGames{}, err
	}
	// A private library yields an empty response object without game_count.
	return OwnedGames{Visible: resp.Response.GameCount != nil, Games: resp.Response.Games}, nil
}

// GetSteamLevel returns a player's Steam level. ok is false when the profile
// is private.
func (c *Client) GetSteamLevel(ctx context.Context, steamID string) (level int, ok bool, err error) {
	var resp struct {
		Response struct {
			PlayerLevel *int `json:"player_level"`
		} `json:"response"`
	}
	if err := c.getAPI(ctx, "IPlayerService/GetSteamLevel/v1", url.Values{"steamid": {steamID}}, &resp); err != nil {
		return 0, false, err
	}
	if resp.Response.PlayerLevel == nil {
		return 0, false, nil
	}
	return *resp.Response.PlayerLevel, true, nil
}

// Achievements summarizes a player's achievements in one game.
type Achievements struct {
	// Total is the number of achievements the game has; 0 for games
	// without achievements.
	Total    int
	Unlocked int
	// LastUnlock is the Unix time of the latest unlock, or 0.
	LastUnlock int64
}

// GetPlayerAchievements returns a player's achievements in a game. ok is
// false when Steam does not show them: the game has no stats, the profile's
// game details are private, or the player does not have the game.
func (c *Client) GetPlayerAchievements(ctx context.Context, steamID string, appID int) (a Achievements, ok bool, err error) {
	var resp struct {
		PlayerStats struct {
			Success      bool `json:"success"`
			Achievements []struct {
				Achieved   int   `json:"achieved"`
				UnlockTime int64 `json:"unlocktime"`
			} `json:"achievements"`
		} `json:"playerstats"`
	}
	params := url.Values{"steamid": {steamID}, "appid": {strconv.Itoa(appID)}}
	err = c.getAPI(ctx, "ISteamUserStats/GetPlayerAchievements/v1", params, &resp)
	// Steam answers 400 "Requested app has no stats" for games without
	// stats, and 403 "Profile is not public" both for private profiles and
	// for games the player does not have.
	if serr := (*StatusError)(nil); errors.As(err, &serr) &&
		(serr.StatusCode == http.StatusBadRequest || serr.StatusCode == http.StatusForbidden) {
		return Achievements{}, false, nil
	}
	if err != nil {
		return Achievements{}, false, err
	}
	if !resp.PlayerStats.Success {
		return Achievements{}, false, nil
	}
	a.Total = len(resp.PlayerStats.Achievements)
	for _, ach := range resp.PlayerStats.Achievements {
		if ach.Achieved != 0 {
			a.Unlocked++
			a.LastUnlock = max(a.LastUnlock, ach.UnlockTime)
		}
	}
	return a, true, nil
}

// Price is an app's store price in the currency's minor unit (cents).
type Price struct {
	Currency        string `json:"currency"`
	Initial         int64  `json:"initial"`
	Final           int64  `json:"final"`
	DiscountPercent int    `json:"discount_percent"`
}

// GetPrices returns the store prices of the given apps in the store of the
// given country. Apps that are free, unreleased, delisted or not sold in that
// country are missing from the result.
func (c *Client) GetPrices(ctx context.Context, appIDs []int, country string) (map[int]Price, error) {
	out := make(map[int]Price, len(appIDs))
	for ids := range slices.Chunk(appIDs, maxPriceAppIDs) {
		strIDs := make([]string, len(ids))
		for i, id := range ids {
			strIDs[i] = strconv.Itoa(id)
		}
		params := url.Values{
			"appids":  {strings.Join(strIDs, ",")},
			"cc":      {country},
			"filters": {"price_overview"},
		}
		// Free apps come back as {"success":true,"data":[]}, so data is
		// decoded lazily.
		var resp map[string]struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		endpoint := "store/appdetails"
		if err := c.get(ctx, c.storeLimiter, endpoint, c.storeURL+"/api/appdetails?"+params.Encode(), false, &resp); err != nil {
			return nil, err
		}
		for key, app := range resp {
			if !app.Success || len(app.Data) == 0 || app.Data[0] != '{' {
				continue
			}
			id, err := strconv.Atoi(key)
			if err != nil {
				continue
			}
			var data struct {
				PriceOverview *Price `json:"price_overview"`
			}
			if err := json.Unmarshal(app.Data, &data); err != nil {
				return nil, fmt.Errorf("steam %s: decoding app %d: %w", endpoint, id, err)
			}
			if data.PriceOverview != nil {
				out[id] = *data.PriceOverview
			}
		}
	}
	return out, nil
}
