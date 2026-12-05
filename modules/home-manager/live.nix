# the live user on syllwr
{
  lib,
  pkgs,
  config,
  ...
}:

let
  inherit (lib.modules) mkIf mkForce;
  inherit (config.ceirios.profiles) live;
  inherit (config.ceirios.programs.defaults) terminal;

  # own window class, so hyprland can float it (below)
  installer =
    {
      kitty = "kitty --class llin llin";
      ghostty = "ghostty --class=llin -e llin";
      wezterm = "wezterm start --class llin -- llin";
    }
    .${terminal};

  # vivaldi's welcome questionnaire (import tabs, theme, layout...) has no place on a live system.
  # note: these are the keys a finished setup leaves behind, browser.has_seen_welcome_page alone doesn't do it
  # this helped a bit: https://forum.vivaldi.net/topic/58205/vivaldi-welcome-page-continues-to-display-after-first-run/7
  vivaldiPrefs = pkgs.writeText "vivaldi-preferences" (
    builtins.toJSON {
      vivaldi = {
        startup = {
          has_seen_welcome_page = true;
          has_seen_feature = 1;
          check_is_default = false;
          first_seen_version = pkgs.vivaldi.version;
          last_seen_version = pkgs.vivaldi.version;
        };

        welcome.read_pages = [
          "intro"
          "account"
          "control"
          "tracker_and_ad"
          "layouts"
          "personalize"
          "panel_internal"
          "panel_apps"
          "welcome_feature_amount"
        ];
      };
    }
  );

  vivaldiLocalState = pkgs.writeText "vivaldi-local-state" (
    builtins.toJSON { browser.first_run_finished = true; }
  );
in
{
  config = mkIf live.enable {
    # the installer opens on login and stays in the app launcher
    systemd.user.services.llin-live = {
      Unit = {
        Description = "Ceirios installer";
        PartOf = [ "graphical-session.target" ];
        After = [ "graphical-session.target" ];
      };

      Install.WantedBy = [ "graphical-session.target" ];

      Service = {
        Type = "simple";
        ExecStart = "/bin/sh -c '${installer}'";
      };
    };

    xdg.desktopEntries.llin = {
      name = "Install Ceirios";
      exec = installer;
      icon = "system-software-install";
      categories = [ "System" ];
    };

    # note: llin's forms redraw badly when the terminal gets resized,
    # floating keeps the browser (and everything else) from squishing it
    wayland.windowManager.hyprland.extraConfig = ''
      hl.window_rule({
        name = "llin",
        match = { class = "^(llin)$" },

        float = true,
        center = true,
        size = "1000 650",
      })
    '';

    # autologin never unlocks a keyring, so vivaldi would ask for a new keyring password
    ceirios.packages.vivaldi = mkForce (
      pkgs.vivaldi.override { commandLineArgs = "--password-store=basic"; }
    );

    # note: vivaldi only reads these on first launch, they have to exist before it
    home.activation.vivaldiFirstRun = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
      dir="$HOME/.config/vivaldi"
      if [[ ! -e "$dir/First Run" ]]; then
        run mkdir -p "$dir/Default"
        run touch "$dir/First Run"
        [[ -e "$dir/Default/Preferences" ]] || run install -m 644 ${vivaldiPrefs} "$dir/Default/Preferences"
        [[ -e "$dir/Local State" ]] || run install -m 644 ${vivaldiLocalState} "$dir/Local State"
      fi
    '';
  };
}
