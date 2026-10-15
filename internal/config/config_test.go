package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alecthomas/kingpin/v2"
)

func load(t *testing.T, args ...string) (Config, error) {
	t.Helper()
	for _, env := range []string{"STEAM_API_KEY", "STEAM_API_KEY_FILE", "STEAM_IDS", "STEAM_STORE_COUNTRY", "STEAM_FAMILY_SHARED_GAMES", "STEAM_ACHIEVEMENTS"} {
		t.Setenv(env, "")
	}
	app := kingpin.New("test", "")
	f := AddFlags(app)
	if _, err := app.Parse(args); err != nil {
		t.Fatal(err)
	}
	return f.Load()
}

func TestLoad(t *testing.T) {
	cfg, err := load(t, "--steam.api-key=abc", "--steam.ids=76561198000000001, 76561198000000002,76561198000000001", "--steam.store-country=DE")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "abc" {
		t.Errorf("APIKey = %q", cfg.APIKey)
	}
	if want := []string{"76561198000000001", "76561198000000002"}; !slices.Equal(cfg.SteamIDs, want) {
		t.Errorf("SteamIDs = %v, want %v", cfg.SteamIDs, want)
	}
	if cfg.StoreCountry != "de" {
		t.Errorf("StoreCountry = %q", cfg.StoreCountry)
	}
	if !cfg.Prices || !cfg.IncludeFamilyLicenses || cfg.Achievements || cfg.PlayerInterval.String() != "5m0s" || cfg.PriceInterval.String() != "24h0m0s" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadPlayers(t *testing.T) {
	cfg, err := load(t, "--steam.api-key=abc", "--steam.ids="+strings.Join([]string{
		"76561198000000001",
		"https://steamcommunity.com/profiles/76561198000000002/",
		"steamcommunity.com/profiles/76561198000000001",
		"gabelogannewell",
		"https://steamcommunity.com/id/GabeLoganNewell/",
		"http://www.steamcommunity.com/id/alice_99",
	}, ","))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"76561198000000001", "76561198000000002"}; !slices.Equal(cfg.SteamIDs, want) {
		t.Errorf("SteamIDs = %v, want %v", cfg.SteamIDs, want)
	}
	if want := []string{"gabelogannewell", "alice_99"}; !slices.Equal(cfg.VanityNames, want) {
		t.Errorf("VanityNames = %v, want %v", cfg.VanityNames, want)
	}
}

func TestLoadKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := load(t, "--steam.api-key-file="+path, "--steam.ids=76561198000000001")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "from-file" {
		t.Errorf("APIKey = %q", cfg.APIKey)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no key", []string{"--steam.ids=76561198000000001"}, "no Steam Web API key"},
		{"both keys", []string{"--steam.api-key=a", "--steam.api-key-file=/x", "--steam.ids=76561198000000001"}, "only one of"},
		{"missing key file", []string{"--steam.api-key-file=/does/not/exist", "--steam.ids=76561198000000001"}, "reading API key file"},
		{"no ids", []string{"--steam.api-key=a"}, "no SteamIDs"},
		{"bad id", []string{"--steam.api-key=a", "--steam.ids=12345"}, `invalid SteamID64 "12345"`},
		{"bad profile URL", []string{"--steam.api-key=a", "--steam.ids=https://steamcommunity.com/profiles/123"}, "invalid SteamID64 in profile URL"},
		{"bad player", []string{"--steam.api-key=a", "--steam.ids=a/b"}, `invalid player "a/b"`},
		{"bad country", []string{"--steam.api-key=a", "--steam.ids=76561198000000001", "--steam.store-country=usa"}, "invalid store country"},
		{"short interval", []string{"--steam.api-key=a", "--steam.ids=76561198000000001", "--steam.player-refresh-interval=1s"}, "at least 10s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
