# copies the home config this user runs into their own flake, so they can change it.
# EJECT_FROM (the home it was, e.g. desant) and EJECT_SRC (its source) come from nix

yes=false
case "${1:-}" in
-y | --yes) yes=true ;;
"") ;;
*)
  echo "usage: ceirios-eject [-y]" >&2
  exit 1
  ;;
esac

user=$(id -un)
flake=${FLAKE:-}
[[ -n $flake ]] || flake=$HOME/dev/dotfiles

# only flakes that use ceirios as an input, never the ceirios repo itself
if ! grep -q 'ceirios.lib.mkHost' "$flake/flake.nix" 2>/dev/null; then
  echo "$flake isn't a config that uses Ceirios as an input, nothing to eject." >&2
  exit 1
fi

dest=$flake/home/$user
if [[ -e $dest ]]; then
  echo "$dest already exists. Already ejected?" >&2
  exit 1
fi

# machines where this user still gets home = "$EJECT_FROM" (as llin writes it)
switch_home() {
  awk -v user="$user" -v from="$EJECT_FROM" -v to="../../home/$user" '
    $0 ~ "users\\." user " = \\{" { inblock = 1 }
    inblock && index($0, "home = \"" from "\";") {
      sub("\"" from "\"", to)
      changed = 1
    }
    inblock && /};/ { inblock = 0 }
    { print }
    END { exit !changed }
  ' "$1"
}

machines=()
for f in "$flake"/machines/*/default.nix; do
  [[ -f $f ]] || continue
  switch_home "$f" >/dev/null && machines+=("$f")
done

if [[ ${#machines[@]} -eq 0 ]]; then
  echo "Couldn't find 'users.$user = { home = \"$EJECT_FROM\"; };' in $flake/machines." >&2
  echo "Set ceirios.users.$user.home yourself after copying $EJECT_SRC to $dest." >&2
  exit 1
fi

echo "This copies your home config ($EJECT_FROM) to $dest."
echo "From then on it's yours to change, but updates to it from Ceirios won't reach you anymore."
echo "The rest of the system keeps updating as usual."
echo
echo "Machines that switch to it:"
for f in "${machines[@]}"; do
  echo "  $(basename "$(dirname "$f")")"
done
echo

if ! $yes; then
  read -r -p "Eject? [y/N] " answer
  [[ $answer == [yY]* ]] || {
    echo "Nothing changed."
    exit 0
  }
fi

backup=$(mktemp -d)
trap 'rm -rf "$backup"' EXIT

saved() { echo "$backup/$(basename "$(dirname "$1")").nix"; }

undo() {
  rm -rf "$dest"
  rmdir "$flake/home" 2>/dev/null || true
  for f in "${machines[@]}"; do
    old=$(saved "$f")
    [[ -f $old ]] && cp "$old" "$f"
  done
  echo "Put everything back, nothing changed." >&2
  exit 1
}

mkdir -p "$flake/home"
# store files are read-only, the copy shouldn't be.
# note: not --no-preserve=mode, that drops executable bits and the store paths change with them
cp -r "$EJECT_SRC" "$dest"
chmod -R u+w "$dest"

for f in "${machines[@]}"; do
  old=$(saved "$f")
  cp "$f" "$old"
  switch_home "$old" >"$f" || undo
done

echo "Checking that it still evaluates..."
host=$(basename "$(dirname "${machines[0]}")")
if ! nix eval --raw "path:$flake#nixosConfigurations.$host.config.home-manager.users.$user.home.username" >/dev/null; then
  echo "It doesn't, see above." >&2
  undo
fi

echo
echo "Done. Your home config lives in $dest now."
echo "Nothing changes until you edit it. Rebuild with: upd"
