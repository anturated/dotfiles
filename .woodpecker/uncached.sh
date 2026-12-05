#!/usr/bin/env bash
set -euo pipefail

# spit out "<machine> <package>" for every cache miss. needs jq
for host in $(nix eval --raw .#nixosConfigurations --apply 'x: toString (builtins.attrNames x)'); do
  drvs=$(
    nix build --dry-run ".#nixosConfigurations.$host.config.system.build.toplevel" 2>&1 |
      sed -n '/will be built:$/,/^[^ ]/{/^  \//p}'
  )
  [[ -z $drvs ]] && continue

  # note: versions get stripped so a bump alone doesn't count as new
  # shellcheck disable=SC2086
  nix derivation show $drvs |
    jq -r --arg host "$host" '
      (.derivations // .) | .[]
      | select(.outputs.out.hash == null) # downloads, not builds
      | "\($host) \(.env.pname // (.name | gsub("-[0-9][^-]*"; "")))"'
done | sort -u
