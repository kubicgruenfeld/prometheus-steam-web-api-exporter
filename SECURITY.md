# Security

## Reporting a vulnerability

Please report vulnerabilities privately through
[GitHub security advisories](https://github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/security/advisories/new),
not in a public issue.

Only the latest release is supported with fixes.

## Handling the Steam API key

The exporter needs a Steam Web API key, which gives read access to public
Steam data under your account's quota. To keep it safe:

- Pass it as a file (`--steam.api-key-file`, a Kubernetes Secret, the NixOS
  module's `apiKeyFile`) rather than `--steam.api-key`, which shows up in the
  process list.
- The exporter sends the key in a request header, never in a URL, and removes
  it from error messages, so it does not appear in logs or metrics.
- If a key leaks, revoke it at <https://steamcommunity.com/dev/apikey> and
  create a new one.

The `/metrics` endpoint exposes the profile names, libraries and playtime of
the configured players. Protect it with `--web.config.file` (TLS and basic
auth) or a network policy if those players' profiles are not public.

## Release integrity

Container images and the release checksums are signed with cosign keyless
signing from the release workflow. Verify an image with:

```sh
cosign verify ghcr.io/kubicgruenfeld/prometheus-steam-web-api-exporter:<version> \
  --certificate-identity-regexp '^https://github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

and the binaries with:

```sh
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing checksums.txt
```
