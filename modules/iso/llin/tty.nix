{
  # start the installer on the first tty, other ttys and ssh get a normal shell.
  # note: not on syllwr, greetd sources the login profile and llin would start before hyprland
  environment.loginShellInit = ''
    if [ "$(tty)" = /dev/tty1 ] && [ -z "$LLIN_STARTED" ]; then
      export LLIN_STARTED=1
      llin
    fi
  '';

  services.getty.helpLine = "Run `llin` to (re)start the installer.";
}
