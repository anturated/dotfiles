#!/usr/bin/env bash
set -euo pipefail

# spit out "<machine> <package>" for every cache miss. needs jq
for host in $(nix eval --raw .#nixosConfigurations --apply 'x: toString (builtins.attrNames x)'); do
  drvs=$(
    nix build --dry-run ".#nixosConfigurations.$host.config.system.build.toplevel" 2>&1 |
      grep -E '^  /nix/store/.+\.drv$' || true
  )
  [[ -z $drvs ]] && continue

  # note: pname has no version, so a bump alone doesn't count as new
  # shellcheck disable=SC2086
  nix derivation show $drvs |
    jq -r --arg host "$host" '
      (.derivations // .) | .[]
      | select(.outputs.out.hash == null) # downloads, not builds
      | (.env.pname // .structuredAttrs.pname) as $pname
      | select($pname != null) # assume stuff without pname never gets cached
      | "\($host) \($pname)"'
done | sort -u
