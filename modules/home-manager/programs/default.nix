# shared software between homes
{ ... }:

{
  imports = [
    ./defaults.nix
    ./git.nix
    ./flatpak.nix
    ./gpg-agent.nix
  ];
}
