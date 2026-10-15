// Package config defines the exporter's Steam flags and validates them.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/alecthomas/kingpin/v2"
)

// Config is the validated Steam configuration.
type Config struct {
	APIKey   string
	SteamIDs []string
	// VanityNames are custom profile URL names that are resolved to
	// SteamID64s at runtime.
	VanityNames           []string
	IncludeFamilyLicenses bool
	Timeout               time.Duration
	APIURL                string
	StoreURL              string
	PlayerInterval        time.Duration
	Prices                bool
	StoreCountry          string
	PriceInterval         time.Duration
	Achievements          bool
}

// Flags holds the raw flag values until Load validates them.
type Flags struct {
	apiKey                string
	apiKeyFile            string
	apiURL                string
	storeURL              string
	steamIDs              string
	includeFamilyLicenses bool
	timeout               time.Duration
	playerInterval        time.Duration
	prices                bool
	storeCountry          string
	priceInterval         time.Duration
	achievements          bool
}

// AddFlags registers the Steam flags on app.
func AddFlags(app *kingpin.Application) *Flags {
	f := &Flags{}
	app.Flag("steam.api-key", "Steam Web API key. Prefer --steam.api-key-file, since flags are visible in the process list.").
		Envar("STEAM_API_KEY").StringVar(&f.apiKey)
	app.Flag("steam.api-key-file", "File containing the Steam Web API key.").
		Envar("STEAM_API_KEY_FILE").StringVar(&f.apiKeyFile)
	app.Flag("steam.ids", "Comma-separated players to export: SteamID64s, custom profile URL names, or steamcommunity.com profile URLs.").
		Envar("STEAM_IDS").StringVar(&f.steamIDs)
	app.Flag("steam.family-shared-games", "Also export games borrowed through Steam Families, with the borrower's playtime.").
		Envar("STEAM_FAMILY_SHARED_GAMES").Default("true").BoolVar(&f.includeFamilyLicenses)
	app.Flag("steam.api-url", "Base URL of the Steam Web API (for testing).").
		Hidden().Default("https://api.steampowered.com").StringVar(&f.apiURL)
	app.Flag("steam.store-url", "Base URL of the Steam store API (for testing).").
		Hidden().Default("https://store.steampowered.com").StringVar(&f.storeURL)
	app.Flag("steam.timeout", "Timeout of a single request to Steam.").
		Default("10s").DurationVar(&f.timeout)
	app.Flag("steam.player-refresh-interval", "How often player profiles and libraries are fetched.").
		Default("5m").DurationVar(&f.playerInterval)
	app.Flag("steam.prices", "Export store prices of owned games.").
		Default("true").BoolVar(&f.prices)
	app.Flag("steam.store-country", "Two-letter country code of the store whose prices are exported.").
		Envar("STEAM_STORE_COUNTRY").Default("us").StringVar(&f.storeCountry)
	app.Flag("steam.price-refresh-interval", "How often each game's store price is fetched again.").
		Default("24h").DurationVar(&f.priceInterval)
	app.Flag("steam.achievements", "Export unlocked achievements per played game. Costs one request per game whenever its playtime changes.").
		Envar("STEAM_ACHIEVEMENTS").Default("false").BoolVar(&f.achievements)
	return f
}

var (
	steamID64Re = regexp.MustCompile(`^7656119[0-9]{10}$`)
	digitsRe    = regexp.MustCompile(`^[0-9]+$`)
	vanityRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)
	profileRe   = regexp.MustCompile(`^(?:https?://)?(?:www\.)?steamcommunity\.com/(id|profiles)/([^/?#]+)/?$`)
	countryRe   = regexp.MustCompile(`^[a-z]{2}$`)
)

// Load validates the flags and reads the API key file.
func (f *Flags) Load() (Config, error) {
	cfg := Config{
		IncludeFamilyLicenses: f.includeFamilyLicenses,
		Timeout:               f.timeout,
		APIURL:                f.apiURL,
		StoreURL:              f.storeURL,
		PlayerInterval:        f.playerInterval,
		Prices:                f.prices,
		StoreCountry:          strings.ToLower(strings.TrimSpace(f.storeCountry)),
		PriceInterval:         f.priceInterval,
		Achievements:          f.achievements,
	}
	var errs []error

	switch {
	case f.apiKey != "" && f.apiKeyFile != "":
		errs = append(errs, errors.New("set only one of --steam.api-key and --steam.api-key-file"))
	case f.apiKeyFile != "":
		b, err := os.ReadFile(f.apiKeyFile)
		if err != nil {
			errs = append(errs, fmt.Errorf("reading API key file: %w", err))
		}
		cfg.APIKey = strings.TrimSpace(string(b))
	default:
		cfg.APIKey = strings.TrimSpace(f.apiKey)
	}
	if cfg.APIKey == "" && len(errs) == 0 {
		errs = append(errs, errors.New("no Steam Web API key: set --steam.api-key-file or STEAM_API_KEY"))
	}

	ids := strings.FieldsFunc(f.steamIDs, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	if len(ids) == 0 {
		errs = append(errs, errors.New("no SteamIDs: set --steam.ids or STEAM_IDS"))
	}
	seen := map[string]bool{}
	for _, entry := range ids {
		id, vanity, err := parsePlayer(entry)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		key := id
		if vanity != "" {
			// Vanity names are case-insensitive.
			key = "id/" + strings.ToLower(vanity)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if vanity != "" {
			cfg.VanityNames = append(cfg.VanityNames, vanity)
		} else {
			cfg.SteamIDs = append(cfg.SteamIDs, id)
		}
	}
	if !countryRe.MatchString(cfg.StoreCountry) {
		errs = append(errs, fmt.Errorf("invalid store country %q: expected a two-letter code such as us or de", f.storeCountry))
	}
	if cfg.Timeout <= 0 {
		errs = append(errs, errors.New("--steam.timeout must be positive"))
	}
	if cfg.PlayerInterval < 10*time.Second {
		errs = append(errs, errors.New("--steam.player-refresh-interval must be at least 10s"))
	}
	if cfg.PriceInterval < time.Minute {
		errs = append(errs, errors.New("--steam.price-refresh-interval must be at least 1m"))
	}
	return cfg, errors.Join(errs...)
}

// parsePlayer accepts a SteamID64, a custom profile URL name, or a
// steamcommunity.com profile URL, and returns either the SteamID64 or the
// vanity name.
func parsePlayer(entry string) (steamID, vanity string, err error) {
	if m := profileRe.FindStringSubmatch(entry); m != nil {
		if m[1] == "profiles" {
			if !steamID64Re.MatchString(m[2]) {
				return "", "", fmt.Errorf("invalid SteamID64 in profile URL %q", entry)
			}
			return m[2], "", nil
		}
		entry = m[2]
	}
	switch {
	case steamID64Re.MatchString(entry):
		return entry, "", nil
	case digitsRe.MatchString(entry):
		return "", "", fmt.Errorf("invalid SteamID64 %q: expected 17 digits starting with 7656119", entry)
	case vanityRe.MatchString(entry):
		return "", entry, nil
	}
	return "", "", fmt.Errorf("invalid player %q: expected a SteamID64, a custom profile URL name or a steamcommunity.com profile URL", entry)
}
