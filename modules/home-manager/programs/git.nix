# git basics every home gets: who you are, signing, ignores, safe defaults.
# workflow opinions (rebase, rerere, delta, ...) live in the homes themselves.
{
  pkgs,
  lib,
  user,
  config,
  osConfig,
  ...
}:

let
  inherit (lib.modules) mkIf mkDefault;

  cfg = osConfig.ceirios.allUsers.${user}.git;
in
{
  programs.git = {
    enable = mkDefault true;
    package = mkDefault pkgs.gitMinimal;

    signing = mkIf cfg.signing {
      format = "ssh";
      key = "${config.home.homeDirectory}/.ssh/id_ed25519.pub";
      signByDefault = true;
    };

    ignores = [
      # system residue
      ".cache/"
      ".DS_Store"
      ".Trashes"
      ".Trash-*"
      "*.bak"
      "*.swp"
      "*.swo"
      "*.elc"
      ".~lock*"

      # build residue
      "tmp/"
      "target/"
      "result"
      "result-*"
      "*.exe"
      "*.exe~"
      "*.dll"
      "*.so"
      "*.dylib"

      # dependencies
      ".direnv/"
      "node_modules"
      "vendor"
    ];

    settings = {
      user = {
        name = mkIf (cfg.name != null) cfg.name;
        email = mkIf (cfg.email != null) cfg.email;
      };

      init.defaultBranch = mkDefault "master";
      color.ui = mkDefault "auto";

      # prune branches that are no longer on the remote
      fetch.prune = mkDefault true;

      # if a remote does not have a branch that i have, create it
      push.autoSetupRemote = mkDefault true;

      # prevent data corruption
      transfer.fsckObjects = mkDefault true;
      fetch.fsckObjects = mkDefault true;
      receive.fsckObjects = mkDefault true;
    };
  };
}
