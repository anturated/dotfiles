{ config, inputs, ... }:

{
  imports = [ inputs.ifori.homeModules.default ];

  programs.ifori = {
    inherit (config.ceirios.profiles.graphical) enable;
    wallpapers = true; # use the package with ffmpeg and whatnot
  };
}
