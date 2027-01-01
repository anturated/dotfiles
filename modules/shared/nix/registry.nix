{
  lib,
  config,
  inputs,
  ...
}:

let
  inherit (lib.attrsets) filterAttrs attrValues mapAttrs;
  inherit (lib.modules) mkForce mkIf mkMerge;
  inherit (lib.types) isType;
  inherit (config.ceirios.profiles) headless live;

  flakeInputs = filterAttrs (name: value: (isType "flake" value) && (name != "self")) inputs;
  selfBuilds = !headless.enable && !live.enable;
in
{
  # make nix run, nix shell, etc. use the nixpkgs present on system
  # instead of downloading whatever's pinned in the flake we're running
  # https://github.com/NixOS/nixpkgs/pull/388090

  # kinda defeats the purpose of flakes being super reprocducible
  # but also ain't nobody updating those
  # and i'm not downloading 215 versions of nixpkgs

  # this also saves ~200MiB on remotely-built stuff
  # (servers and isos now don't have nixpkgs in their closure)
  # but makes nixpkgs#... unusable (on said stuff) so there's a block below,
  # that makes comma, nix shell, and the likes download nixpkgs if they need it.

  # do NOT use nixpkgs pinned in the flake
  nixpkgs.flake.source = mkForce null;

  nix = mkMerge [
    {
      # no
      settings.flake-registry = "";
    }

    # do use the one we already have
    (mkIf selfBuilds {
      registry = mapAttrs (_: flake: { inherit flake; }) flakeInputs;
      nixPath = attrValues (mapAttrs (k: v: "${k}=flake:${v.outPath}") flakeInputs);
    })

    # make comma actually usable on stuff that didn't build itself
    (mkIf (!selfBuilds) {
      registry.nixpkgs.to = {
        type = "github";
        owner = "NixOS";
        repo = "nixpkgs";
        inherit (inputs.nixpkgs) rev narHash;
      };
      nixPath = [ "nixpkgs=flake:nixpkgs" ];
    })
  ];
}
