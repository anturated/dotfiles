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
  environment.systemPackages = [ llin ];

  # start the installer on the first tty, other ttys and ssh get a normal shell
  environment.loginShellInit = ''
    if [ "$(tty)" = /dev/tty1 ] && [ -z "$LLIN_STARTED" ]; then
      export LLIN_STARTED=1
      llin
    fi
  '';

  services.getty.helpLine = "Run `llin` to (re)start the installer.";
}
