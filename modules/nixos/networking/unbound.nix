{ lib, config, ... }:

let
  inherit (lib.options) mkEnableOption;
  inherit (lib.modules) mkIf mkForce;
  cfg = config.ceirios.networking.unbound;
in
{
  # NOTE: putting it in ceirios.networking instead of ceirios.system.networking
  # for now since we already have that, might want to change later
  options.ceirios.networking.unbound.enable = mkEnableOption "unbound (force)";

  config = mkIf cfg.enable {
    services.resolved.enable = mkForce false;
    services.unbound.enable = true;
  };
}
