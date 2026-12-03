# flatpak apps sit in a sandbox and can't see the rice, this lets them peek at it.
# gtk3 apps also need the adw-gtk3 theme, flatpak installs that from flathub on its own
# once it notices the host uses it.
# note: `flatpak override --user` writes to this same file, which is read-only now.
# add overrides here or use --system.
{ lib, config, ... }:

let
  inherit (lib.modules) mkIf;
  inherit (lib.strings) concatStringsSep optionalString;
  inherit (config.ceirios.profiles) appStore;

  cursor = config.home.pointerCursor;

  filesystems = [
    # matugen colors and the gtk.css that pulls them in
    "xdg-config/gtk-3.0:ro"
    "xdg-config/gtk-4.0:ro"
    # cursors and icons
    "xdg-data/icons:ro"
    # everything above is symlinks into the store
    "/nix/store:ro"
  ];
in
{
  config = mkIf appStore.enable {
    xdg.dataFile."flatpak/overrides/global".text = ''
      [Context]
      filesystems=${concatStringsSep ";" filesystems}

      [Environment]
      XCURSOR_PATH=${config.xdg.dataHome}/icons
    ''
    + optionalString (cursor != null) ''
      XCURSOR_THEME=${cursor.name}
      XCURSOR_SIZE=${toString cursor.size}
    '';
  };
}
