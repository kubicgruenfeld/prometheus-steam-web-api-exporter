#!/usr/bin/env bash
# Recomputes vendorHash in nix/package.nix after go.mod or go.sum changed.
# Prints the new hash, or nothing when it was already correct.
set -euo pipefail

file=nix/package.nix
old=$(sed -nE 's/.*vendorHash = "(.*)";/\1/p' "$file")
sed -i -E 's|vendorHash = ".*";|vendorHash = "";|' "$file"
new=$(nix build --no-link .#default 2>&1 | sed -nE 's/.*got: +(sha256-[^ ]+).*/\1/p' | tail -1 || true)
if [[ -z "$new" ]]; then
  # The build succeeded or failed for another reason; keep the old hash.
  sed -i -E "s|vendorHash = \"\";|vendorHash = \"$old\";|" "$file"
  nix build --no-link -L .#default
  exit 0
fi
sed -i -E "s|vendorHash = \"\";|vendorHash = \"$new\";|" "$file"
nix build --no-link -L .#default
[[ "$new" == "$old" ]] || echo "$new"
