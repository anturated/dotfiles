{
  pkgs,
  config,
  lib,
  ...
}:

let
  inherit (lib.modules) mkIf mkMerge;
  inherit (config.ceirios.profiles) graphical live;
in
{
  config = mkIf graphical.enable {
    ceirios.packages = mkMerge [
      {
        inherit (pkgs)
          # settings
          pwvucontrol
          ;
      }

      (mkIf (!live.enable) {
        inherit (pkgs)
          # settings
          piper

          # media viewing
          okteta

          # tools
          transmission_4-gtk
          losslesscut-bin
          ;
      })
    ];
  };
}
