{
  lib,
  pkgs,
  self,
  user,
  osConfig,
  ...
}:

let
  inherit (lib.modules) mkIf;
  inherit (osConfig.ceirios.users.${user}) home;
in
{
  # once ejected, home is a path and there's nothing left to eject
  config = mkIf (builtins.isString home) {
    ceirios.packages = {
      # note: not just "eject", util-linux has one (for cd trays)
      ceirios-eject = pkgs.writeShellApplication {
        name = "ceirios-eject";

        runtimeInputs = with pkgs; [
          coreutils
          gawk
          gnugrep
        ];

        text = ''
          EJECT_FROM="${home}"
          EJECT_SRC="${self}/home/${home}"
        ''
        + builtins.readFile ./eject.sh;
      };
    };
  };
}
