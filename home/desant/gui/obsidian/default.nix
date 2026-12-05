{ config, ... }:

let
  inherit (config.ceirios.profiles) graphical live;
in
{
  programs.obsidian = {
    enable = graphical.enable && !live.enable;
    # don't think i'm gonna customize it here
    # because it gets overridden by vault's settings anyways so
  };
}
