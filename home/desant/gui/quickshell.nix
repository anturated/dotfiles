{
  config,
  inputs,
  lib,
  ...
}:

let
  inherit (config.ceirios.profiles) graphical;
  inherit (lib.modules) mkIf;
  inherit (config.xdg.userDirs) videos;
in
{
  imports = [ inputs.ifori.homeModules.default ];

  programs.ifori = mkIf graphical.enable {
    enable = true;

    settings = {
      useTwelveHourClock = false;
      clockAmPm = true;

      recorder.saveDir = "${videos}/sekiro shadows die twice";

      wallpaper = {
        transition = "tear";
        hook = "chwal %IMAGE% --theme-only";
      };
    };
  };
}
