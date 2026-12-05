{ lib, _class, ... }:

let
  inherit (lib.options) mkEnableOption;
in
{
  options.ceirios.profiles = {
    graphical.enable = mkEnableOption ''
      Enable graphical applications
      (hyprland, browser, terminal, etc.)'';

    headless.enable = mkEnableOption ''
      stuff for better operation of a headless machine
      (like a VPS or WSL instance)'';

    workstation.enable = mkEnableOption ''
      coding stuff
      (ssh, docker, direnv, etc.)'';

    gaming.enable = mkEnableOption ''
      gaming apps and optimizations
      (prism, steam, bottles, etc.)'';

    laptop.enable = mkEnableOption ''
      laptop optimizations and services
      (tuned, acpid, etc.)'';

    virtualisation.enable = mkEnableOption "stuff for VM hosting (iommu, kvm, etc.)";

    qemuGuest.enable = mkEnableOption "QEMU guest optimizations";

    server.enable = mkEnableOption "server stuff (optimize Grub and whatnot)";

    appStore.enable = mkEnableOption ''
      an app store for people that don't want to touch nix
      (flatpak, flathub and bazaar, themed like the rest)'';

    live.enable = mkEnableOption ''
      for live ISOs
      (skips the heavy personal apps, opens the installer on login)'';
  };
}
