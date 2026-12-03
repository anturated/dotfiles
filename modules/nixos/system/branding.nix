{ ... }:

{
  # os-release, boot menu titles, getty greeting and the iso menu all follow these.
  # ID_LIKE=nixos gets added automatically, so things checking for nixos keep working
  system.nixos = {
    distroName = "Ceirios";
    distroId = "ceirios";

    extraOSReleaseArgs.HOME_URL = "https://git.anturated.dev/anturated/dotfiles";
  };
}
