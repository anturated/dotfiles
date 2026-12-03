##############
#  INTERNAL  #
##############

flake := env('FLAKE', justfile_directory())

[group('rebuild')]
[no-exit-message]
[private]
builder action *args:
  #!/usr/bin/env bash
  set -euo pipefail
  nixos-rebuild {{ action }} \
    --flake {{ flake }} \
    --log-format internal-json \
    --no-reexec \
    --sudo \
    {{ args }} \
    |& nom --json

[group('deploy')]
[no-exit-message]
[private]
deployer host action *args:
  #!/usr/bin/env bash
  set -euo pipefail
  just builder {{ action }} \
    --target-host {{ host }} \
    --use-substitutes \
    {{ args }}

[group('deploy')]
[no-exit-message]
[private]
deployer-all goal *args:
    #!/usr/bin/env bash
    set -euo pipefail

    just deployer cynnil {{ goal }} {{ args }}

################
#   REBUILDS   #
################

alias rb := rebuild

[group('rebuild')]
[no-exit-message]
rebuild *args: (builder "switch" args)

[group('rebuild')]
[no-exit-message]
boot *args: (builder "boot" args)

[group('rebuild')]
[no-exit-message]
test *args: (builder "test" args)

###############
#   DEPLOYS   #
###############

[group('deploy')]
[no-exit-message]
deploy host *args: (deployer host "switch" args)

[group('deploy')]
[no-exit-message]
deploy-boot host *args: (deployer host "boot" args)

[group('rebuild')]
[no-exit-message]
deploy-all *args: (deployer-all "switch" args)

[group('rebuild')]
[no-exit-message]
deploy-all-boot *args: (deployer-all "boot" args)

###############
#   SHARING   #
###############

[group('sharing')]
[no-exit-message]
iso image:
  nom build {{ flake }}#nixosConfigurations.{{ image }}.config.system.build.isoImage

# boots an iso in qemu with a blank disk. rm the disk to start over.
[group('sharing')]
[no-exit-message]
iso-test image="saeth" firmware="uefi":
  #!/usr/bin/env bash
  set -euo pipefail
  iso=$(nix build -L --no-link --print-out-paths {{ flake }}#nixosConfigurations.{{ image }}.config.system.build.isoImage)
  disk="${XDG_CACHE_HOME:-$HOME/.cache}/llin/disk.qcow2"
  mkdir -p "$(dirname "$disk")"
  [[ -f $disk ]] || nix shell nixpkgs#qemu -c qemu-img create -f qcow2 "$disk" 64G

  bios=()
  if [[ {{ firmware }} == uefi ]]; then
    ovmf=$(nix build --no-link --print-out-paths nixpkgs#OVMF.fd)
    bios=(-bios "$ovmf/FV/OVMF.fd")
  fi

  echo "ssh -p 2222 root@localhost to get in without the window"
  nix shell nixpkgs#qemu -c qemu-system-x86_64 \
    -enable-kvm -cpu host -smp 4 -m 8G \
    "${bios[@]}" \
    -cdrom "$iso"/iso/*.iso \
    -drive file="$disk",if=virtio \
    -nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:2222-:22 \
    -vga virtio

# this produces the entire system config
[group('sharing')]
[no-exit-message]
tar host:
  sudo nix run {{ flake }}#nixosConfigurations.{{ host }}.config.system.build.tarballBuilder

[group('sharing')]
[no-exit-message]
dots host user:
  nix build -L {{ flake }}#nixosConfigurations.{{host}}.config.home-manager.users.{{ user }}.home-files
  tar -czvhf dotfiles.tar.gz result/

#############
#   ADMIN   $
#############

[group('admin')]
[no-exit-message]
update *inputs:
    nix flake update {{ inputs }} \
      --flake {{ flake }} \
      --refresh \
      --commit-lock-file \
      --commit-lockfile-summary "flake: {{ if inputs == "" { "bump" } else { "update " + inputs } }}"

[group('admin')]
[no-exit-message]
rotate-secrets:
    find secrets/ -name "*.yaml" | xargs -I {} sops rotate -i {}

[group('admin')]
[no-exit-message]
update-secrets:
    find secrets/ -name "*.yaml" | xargs -I {} sops updatekeys -y {}

#############
#   UTILS   #
#############

[group('utils')]
[no-exit-message]
gc:
    nix-collect-garbage --delete-older-than 3d
    nix store optimise

# makes a gif from a video
[group('utils')]
[no-exit-message]
gif input:
    #!/usr/bin/env bash
    stem=$(basename "{{input}}" | sed 's/\.[^.]*$//')
    palette="/tmp/${stem}-palette.png"
    output="$XDG_PICTURES_DIR/wallpapers/${stem}.gif"
    ffmpeg -i "{{input}}" \
      -vf "fps=60,scale=1920:1080:flags=lanczos:force_original_aspect_ratio=increase,crop=1920:1080,palettegen=stats_mode=diff" \
      "$palette"
    ffmpeg -i "{{input}}" -i "$palette" \
      -lavfi "fps=60,scale=1920:1080:flags=lanczos:force_original_aspect_ratio=increase,crop=1920:1080 [x]; [x][1:v] paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle" \
      "$output"

# same as gif but tries to make it better quality
[group('utils')]
[no-exit-message]
bettergif input:
    #!/usr/bin/env bash
    stem=$(basename "{{input}}" | sed 's/\.[^.]*$//')
    palette="/tmp/${stem}-palette.png"
    output="$XDG_PICTURES_DIR/wallpapers/${stem}.gif"
    ffmpeg -i "{{input}}" \
      -vf "fps=60,scale=1920:1080:flags=lanczos:force_original_aspect_ratio=increase,crop=1920:1080,unsharp=5:5:0.8:3:3:0.4,palettegen=stats_mode=diff" \
      "$palette"
    ffmpeg -i "{{input}}" -i "$palette" \
      -lavfi "fps=60,scale=1920:1080:flags=lanczos:force_original_aspect_ratio=increase,crop=1920:1080,unsharp=5:5:0.8:3:3:0.4 [x]; [x][1:v] paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle" \
      "$output"

[group('utils')]
[no-exit-message]
hash url:
    nix-prefetch-url --type sha256 '{{url}}' 2>/dev/null | xargs -I{} nix hash convert --hash-algo sha256 {}
