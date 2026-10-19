# Contributing

Bug reports, ideas and pull requests are welcome. For larger changes, open an
issue first so the approach can be agreed on before you spend time on it.

## Setup

[Nix](https://nixos.org/download) with flakes gives you every tool CI uses:

```sh
nix develop          # or: direnv allow
```

Without Nix you need Go (the version in `go.mod`), and for the chart Helm and
[helm-docs](https://github.com/norwoodj/helm-docs).

## Checks

Run these before opening a pull request; CI runs the same:

```sh
go test -race ./...
golangci-lint run      # includes gofmt and goimports
go mod tidy            # must not change go.mod or go.sum
nix fmt                # formats the Nix files
nix flake check        # package, NixOS module and k3s chart VM tests
```

`nix flake check` runs two NixOS VM tests and is slow without KVM; CI runs it
on every pull request, so skipping it locally is fine.

Tests that call the real Steam API are behind a build tag:

```sh
STEAM_API_KEY=... STEAM_TEST_IDS=76561198000000001 go test -tags integration -v ./internal/steam/
```

## Changes that need extra steps

- **Go dependencies**: after changing `go.mod` or `go.sum`, update the Nix
  `vendorHash` with `.github/scripts/update-vendor-hash.sh`.
- **Metrics**: update the golden file with the new output
  (`internal/collector/testdata/metrics.txt`), the metrics table in
  `README.md`, and the dashboards if a panel uses the metric.
- **Chart values**: document them with `# --` comments in `values.yaml`,
  add them to `values.schema.json` and regenerate the chart README with
  `helm-docs --chart-search-root charts`. Leave `version` in `Chart.yaml`
  alone; it is set at release.
- **Dashboards**: there is one for Grafana and one for Perses in
  `charts/prometheus-steam-web-api-exporter/dashboards/`; change both. Export
  the Grafana one with "Export for sharing externally" turned off, so it keeps
  the `datasource` variable, and check the Perses one with
  `percli lint -f dashboards/perses/steam.json`.

## Commit messages

Commits follow [Conventional Commits](https://www.conventionalcommits.org/),
because the changelog and the next version are derived from them:

| Prefix | For | Version bump (before 1.0) |
| --- | --- | --- |
| `feat:` | new functionality | minor |
| `fix:` | bug fixes | patch |
| `deps:` | dependency updates | patch |
| `docs:` | documentation only | none |
| `ci:`, `chore:`, `test:`, `refactor:` | everything else | none |

Mark breaking changes (renamed metrics or flags, changed defaults) with `!`,
as in `feat!: rename steam_player_games`, and describe the migration in the
commit body.

## Releases

release-please keeps a pull request open that bumps `VERSION`, the chart
version and `CHANGELOG.md` from the commits since the last release. Merging
it tags the release; the release workflow then publishes the binaries, the
container images and the Helm chart.
