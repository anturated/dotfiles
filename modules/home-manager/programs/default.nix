# shared software between homes
{ ... }:

{
  imports = [
    ./defaults.nix
    ./eject
    ./git.nix
    ./flatpak.nix
    ./gpg-agent.nix
  ];
}
