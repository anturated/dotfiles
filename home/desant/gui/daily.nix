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
  # these don't deserve separate modules probably
  ceirios.packages = mkIf graphical.enable (mkMerge [
    { inherit (pkgs) vivaldi; }

    (mkIf (!live.enable) {
      inherit (pkgs)
        telegram-desktop
        libreoffice
        signal-desktop
        element-desktop
        ;
    })
  ]);
}
