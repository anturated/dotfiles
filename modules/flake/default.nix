{ inputs }:

let
  # put overrides here, the rest is automated below
  overrides = {
    saeth = {
      class = "iso";
    };
  };

  inherit (inputs) nixpkgs self;
  inherit (nixpkgs) lib;
  inherit (lib.filesystem) readDir;
  inherit (lib.attrsets)
    genAttrs
    filterAttrs
    attrNames
    mapAttrs
    ;

  systems = [
    "x86_64-linux"
    "aarch64-linux"
    "aarch64-darwin"
  ];

  forAllSystems = f: genAttrs systems (system: f nixpkgs.legacyPackages.${system});

  mkHosts = mapAttrs self.lib.mkHost;

  # auto-discover from machines/
  machineNames = attrNames (
    filterAttrs (_: type: type == "directory") (readDir (self + "/machines"))
  );

  discovered = genAttrs machineNames (_: { });
in
{
  lib = import ./lib { inherit lib inputs; };

  nixosConfigurations = mkHosts (discovered // overrides);

  packages = forAllSystems (pkgs: {
    # ceirios options .md
    optionsDocs = pkgs.callPackage ./docs.nix {
      machine = self.nixosConfigurations.legion;
    };
  });

  checks.x86_64-linux = import ./checks.nix { inherit lib self; };

  devShells = forAllSystems (pkgs: {
    default = pkgs.callPackage ./shell.nix { };
  });
}
