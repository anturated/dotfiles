# shared software between homes
{ ... }:

{
  imports = [
    ./defaults.nix
    ./git.nix
    ./gpg-agent.nix
  ];
}
