# prometheus-steam-web-api-exporter

A Prometheus exporter for the Steam Web API: player profiles, playtime per game
and store prices of owned games.

The exporter polls Steam in the background (players every 5 minutes, each
game's price once a day) and serves the latest data on `/metrics`, so scrapes
are fast and never hit Steam directly.

## Requirements

- A Steam Web API key, see <https://steamcommunity.com/dev/apikey>.
- The players to export, as SteamID64s (the 17-digit number in
  `https://steamcommunity.com/profiles/<id>/`), custom profile URL names (the
  `<name>` in `https://steamcommunity.com/id/<name>/`) or full profile URLs.
  The exporter resolves each name to a SteamID64 once and keeps retrying
  names it cannot resolve yet; metrics always carry the SteamID64.
  Playtime is only visible if the profile's game details are public.

## Usage

Binaries for Linux, macOS and Windows are attached to each
[GitHub release](https://github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/releases).

```sh
echo "$STEAM_API_KEY" > steam-api-key
./prometheus-steam-web-api-exporter \
  --steam.api-key-file=steam-api-key \
  --steam.ids=76561198000000001,76561198000000002
```

### Docker

Images for `linux/amd64` and `linux/arm64` are published to
`ghcr.io/kubicgruenfeld/prometheus-steam-web-api-exporter` (`edge` follows
`main`, releases get version tags). They run as a non-root user and work with a
read-only root filesystem.

```sh
docker run -p 6630:6630 -v "$PWD/steam-api-key:/run/secrets/steam-api-key:ro" \
  ghcr.io/kubicgruenfeld/prometheus-steam-web-api-exporter:edge \
  --steam.api-key-file=/run/secrets/steam-api-key --steam.ids=76561198000000001
```

[`examples/docker-compose`](examples/docker-compose) starts the exporter
together with Prometheus. Published images are built from the `Dockerfile` and
signed with cosign (keyless). The flake also provides `nix build .#image-amd64`
and `.#image-arm64`.

### Nix

```sh
nix run github:kubicgruenfeld/prometheus-steam-web-api-exporter -- --help
```

The flake provides `packages.default`, `overlays.default` and a NixOS module:

```nix
{
  inputs.steam-exporter.url = "github:kubicgruenfeld/prometheus-steam-web-api-exporter";

  outputs = { nixpkgs, steam-exporter, ... }: {
    nixosConfigurations.host = nixpkgs.lib.nixosSystem {
      modules = [
        steam-exporter.nixosModules.default
        {
          services.prometheus-steam-exporter = {
            enable = true;
            apiKeyFile = "/run/secrets/steam-api-key"; # e.g. from sops-nix or agenix
            steamIds = [ "76561198000000001" ];
          };
        }
      ];
    };
  };
}
```

The key file is passed to the service with systemd's `LoadCredential`, so it
can stay readable by root only and never enters the Nix store. See
[`nix/module.nix`](nix/module.nix) for all options.

### Helm

```sh
kubectl create secret generic steam-api-key --from-literal=api-key=<your key>
helm install steam-exporter oci://ghcr.io/kubicgruenfeld/charts/prometheus-steam-web-api-exporter \
  --set steam.existingSecret=steam-api-key \
  --set 'steam.ids={76561198000000001}' \
  --set serviceMonitor.enabled=true
```

See the [chart README](charts/prometheus-steam-web-api-exporter/README.md) for
all values, including the optional `PrometheusRule` with alerts.

### Flags

Every option can be listed with `--help`. The most important ones:

| Flag | Environment | Default | |
| --- | --- | --- | --- |
| `--steam.api-key-file` | `STEAM_API_KEY_FILE` | | File with the API key. |
| `--steam.api-key` | `STEAM_API_KEY` | | The API key itself. |
| `--steam.ids` | `STEAM_IDS` | | Comma-separated players: SteamID64s, custom profile URL names or profile URLs. |
| `--steam.store-country` | `STEAM_STORE_COUNTRY` | `us` | Store whose prices are exported. |
| `--[no-]steam.prices` | | on | Export store prices. |
| `--[no-]steam.family-shared-games` | `STEAM_FAMILY_SHARED_GAMES` | on | Export games borrowed through Steam Families. |
| `--[no-]steam.achievements` | `STEAM_ACHIEVEMENTS` | off | Export unlocked achievements per played game. |
| `--steam.player-refresh-interval` | | `5m` | |
| `--steam.price-refresh-interval` | | `24h` | |
| `--web.listen-address` | | `:6630` | |
| `--web.config.file` | | | TLS and basic auth, see the [exporter-toolkit docs](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md). |

Besides `/metrics` the exporter serves `/healthz` (always OK while running)
and `/readyz` (OK once player data was fetched successfully).

## Metrics

| Metric | Labels |
| --- | --- |
| `steam_player_info` | `steam_id`, `persona_name`, `profile_url`, `country` |
| `steam_player_level` | `steam_id` |
| `steam_player_persona_state` | `steam_id` |
| `steam_player_last_logoff_timestamp_seconds` | `steam_id` |
| `steam_player_games` | `steam_id`, `license` |
| `steam_player_game_info` | `steam_id`, `app_id`, `license` |
| `steam_player_game_playtime_seconds_total` | `steam_id`, `app_id` |
| `steam_player_game_platform_playtime_seconds_total` | `steam_id`, `app_id`, `platform` |
| `steam_player_game_playtime_2weeks_seconds` | `steam_id`, `app_id` |
| `steam_player_game_last_played_timestamp_seconds` | `steam_id`, `app_id` |
| `steam_player_game_achievements_unlocked` | `steam_id`, `app_id` |
| `steam_player_game_last_achievement_timestamp_seconds` | `steam_id`, `app_id` |
| `steam_app_info` | `app_id`, `name` |
| `steam_app_achievements` | `app_id` |
| `steam_app_price_initial`, `steam_app_price_final` | `app_id`, `country`, `currency` |
| `steam_app_discount_percent` | `app_id`, `country` |
| `steam_up` | |
| `steam_refresh_last_success_timestamp_seconds` | `task` |
| `steam_api_requests_total`, `steam_api_request_duration_seconds` | `endpoint` |

Names live in the `_info` metrics, so join them in queries, for example the
top games by playtime:

```promql
topk(10, sum by (app_id) (steam_player_game_playtime_seconds_total))
  * on (app_id) group_left (name) steam_app_info
```

More examples:

```promql
# Hours played per game in the last 7 days
sum by (app_id) (increase(steam_player_game_playtime_seconds_total[7d])) / 3600
  * on (app_id) group_left (name) steam_app_info > 0

# Store value of each player's owned games at today's prices
sum by (steam_id, currency) (
  steam_player_game_info{license="owned"}
    * on (app_id) group_left (currency) steam_app_price_final
)

# Achievement completion per game in percent (with --steam.achievements)
100 * steam_player_game_achievements_unlocked
  / on (app_id) group_left steam_app_achievements

# Games in a library that are on sale
steam_app_discount_percent > 0
  and on (app_id) steam_player_game_info
```

Playtime is updated by Steam when a session ends, so an `increase()` over a
short window shows the whole session at its end rather than spread over it.

## Dashboard and alerts

The same dashboard is available for Grafana and Perses: levels, library sizes
and value, playtime per game and platform, recently played games, sales in the
libraries, achievements (with `--steam.achievements`) and the exporter's own
health.

- Grafana: [`dashboards/grafana/steam.json`](charts/prometheus-steam-web-api-exporter/dashboards/grafana/steam.json).
  Import it (Dashboards → New → Import), set `grafanaDashboard.enabled=true`
  in the Helm chart to have the Grafana sidecar load it, or start
  [`examples/docker-compose`](examples/docker-compose), which provisions it.
- Perses: [`dashboards/perses/steam.json`](charts/prometheus-steam-web-api-exporter/dashboards/perses/steam.json).
  Apply it with `percli apply -f steam.json --project <project>` (it uses the
  project's default Prometheus data source), or set
  `persesDashboard.enabled=true` in the Helm chart to create a
  `PersesDashboard` for the Perses operator.

Alerts for a down exporter, failing refreshes and stale prices come with the
Helm chart (`prometheusRule.enabled=true`) and as a plain rules file in
[`examples/docker-compose/alerts.yml`](examples/docker-compose/alerts.yml).

## Steam API usage

Each player refresh makes one `GetPlayerSummaries` call per 100 players and a
`GetOwnedGames` and `GetSteamLevel` call per player, plus one
`ResolveVanityURL` call per custom profile name until it resolves: with the
default 5-minute interval, about 600 calls per player per day, well below Steam's limit of
100,000 Web API calls per key and day. Store prices come from the
undocumented `store.steampowered.com/api/appdetails` endpoint, which is rate
limited much harder (roughly 200 requests per 5 minutes); the exporter asks
for 100 games per request, at most one request every 1.5 seconds, and only
fetches each game's price again after `--steam.price-refresh-interval`.
With `--steam.achievements`, the exporter fetches a player's achievements in
a game (`GetPlayerAchievements`) once at startup for every played game, and
again only when the game's playtime has changed, so achievements show up
when a play session ends.
Requests that fail with 429 or 5xx are retried with backoff, and
`steam_api_requests_total` counts every request by endpoint and status code.

The API key is sent in the `x-webapi-key` header rather than the URL, so it
does not end up in logs or error messages.

## Development

`nix develop` (or direnv) provides Go and the other tools. `nix flake check`
builds the package and runs two NixOS VM tests against a mocked Steam API:
one for the NixOS module, one that installs the Helm chart into k3s. Then:

```sh
go test -race ./...
golangci-lint run
# against the real API:
STEAM_API_KEY=... STEAM_TEST_IDS=76561198000000001 go test -tags integration -v ./internal/steam/
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for the conventions.

### Releases

Commits follow [Conventional Commits](https://www.conventionalcommits.org/)
(`feat:`, `fix:`, `deps:`, `docs:`, `ci:`, `chore:`). release-please keeps a
release PR open with the next version and changelog; merging it publishes the
GitHub release with binaries, the images and the Helm chart.

## Steam Families

Games borrowed through Steam Families are exported with the borrower's own
playtime, using an undocumented `GetOwnedGames` parameter. They have
`license="family"` in `steam_player_game_info` and `steam_player_games`; owned
games have `license="owned"`. Turn this off with `--no-steam.family-shared-games`.
