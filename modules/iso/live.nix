# syllwr: the full ceirios system (nixos class) booted from an iso, instead of saeth's bare installer
{
  lib,
  config,
  modulesPath,
  ...
}:

let
  inherit (lib.modules) mkForce;
  inherit (lib.meta) getExe';
in
{
  imports = [
    "${modulesPath}/installer/cd-dvd/iso-image.nix"
    # kernel modules for whatever a friend boots it on
    "${modulesPath}/profiles/all-hardware.nix"
    # only so space.nix can turn the channel off
    "${modulesPath}/installer/cd-dvd/channel.nix"

    # the bits of saeth that make sense here (not networking.nix: its root ssh key is useless with
    # PermitRootLogin = "no", and a live desktop has no business running sshd)
    ./fixes.nix
    ./image.nix
    ./nix.nix
    ./programs.nix
    ./space.nix
  ];

  # the iso brings its own
  ceirios.boot = {
    loader = "none";
    # time to pick the nvidia entry, same as the nixpkgs iso default
    timeout = 10;
  };

  isoImage = {
    makeEfiBootable = true;
    makeUsbBootable = true;
  };

  boot = {
    # note: no toram like saeth, a graphical image that big would eat most of the RAM
    swraid.enable = mkForce false;
    supportedFilesystems.zfs = false;
  };

  # straight into hyprland, the live user has no password
  services.greetd.settings.initial_session = {
    user = config.ceirios.system.mainUser;
    command = getExe' config.programs.hyprland.package "start-hyprland";
  };

  # nvidia gets its own boot menu entry, everyone else stays on mesa
  specialisation.nvidia.configuration = {
    ceirios.hardware.gpu = "nvidia";
    isoImage.configurationName = "(NVIDIA)";
  };
}
