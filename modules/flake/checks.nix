{ lib, self }:

# check my stuff too
# this is probably hacky as hell but

let
  inherit (lib.attrsets) getAttrs;
  inherit (lib.lists) findFirst;

  ceiriosPrograms = [
    "ceirios-eject"
    "ceirios-screenshot"
    "ceirios-upd"
    "chwal"
    "grabge"
    "mute-active"
    "url-dispatch"
  ];

  legion = self.nixosConfigurations.legion.config;
  saeth = self.nixosConfigurations.saeth.config;
in
getAttrs ceiriosPrograms legion.home-manager.users.desant.ceirios.packages
// {
  inherit (legion.ceirios.packages) kale;
  llin = findFirst (
    p: (p.pname or "") == "llin"
  ) (throw "checks.nix: llin isn't in saeth anymore") saeth.environment.systemPackages;
}
