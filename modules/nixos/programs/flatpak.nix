{
  lib,
  pkgs,
  config,
  ...
}:

let
  inherit (lib.modules) mkIf;
  inherit (config.ceirios.profiles) appStore;

  flatpak = config.services.flatpak.package;
in
{
  config = mkIf appStore.enable {
    services.flatpak.enable = true;

    ceirios.packages = { inherit (pkgs) bazaar; };

    # flatpak apps only see the system fonts through this
    fonts.fontDir.enable = true;

    # flathub has pretty much everything, it's what bazaar browses
    systemd.services.flatpak-flathub = {
      description = "Add the flathub remote";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];

      serviceConfig = {
        Type = "oneshot";
        # no internet on boot shouldn't mean no flathub forever
        Restart = "on-failure";
        RestartSec = 30;
      };

      script = ''
        ${flatpak}/bin/flatpak remote-add --system --if-not-exists \
          flathub https://dl.flathub.org/repo/flathub.flatpakrepo
      '';
    };
  };
}
