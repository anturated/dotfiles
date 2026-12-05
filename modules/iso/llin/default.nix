{ lib, pkgs, ... }:

let
  inherit (lib) fileset;
  inherit (lib.strings) makeBinPath;

  # everything llin shells out to.
  # nix, nmcli and systemd come from the iso itself
  runtimeDeps = with pkgs; [
    btrfs-progs
    dosfstools
    gitMinimal
    gptfdisk
    iproute2
    mkpasswd
    nix-output-monitor
    nixos-install-tools
    openssh
    parted
    util-linux
  ];

  llin = pkgs.buildGoModule {
    pname = "llin";
    version = "0.1.0";

    src = fileset.toSource {
      root = ./.;
      fileset = fileset.unions [
        ./go.mod
        ./go.sum
        (fileset.fileFilter (file: file.hasExt "go") ./.)
      ];
    };

    vendorHash = "sha256-UdRyylHSZ/b89cEArilaw6LcAw0epmpH6yCOKOiw9Gw=";

    env.CGO_ENABLED = 0;
    ldflags = [
      "-s"
      "-w"
    ];

    nativeBuildInputs = [ pkgs.makeWrapper ];

    postInstall = ''
      wrapProgram $out/bin/llin --prefix PATH : ${makeBinPath runtimeDeps}
    '';

    meta.mainProgram = "llin";
  };
in
{
  # the tty1 autostart is in tty.nix, the graphical iso opens llin in a terminal instead
  environment.systemPackages = [ llin ];
}
