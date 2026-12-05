# the graohical iso
{ ... }:

{
  imports = [ ../../modules/iso/live.nix ];

  ceirios = {
    profiles = {
      graphical.enable = true;
      live.enable = true;
    };

    # no password, greetd logs it straight in
    allUsers.ceirios.hashedPassword = "";

    users.ceirios = {
      home = "desant";
    };

    system.stateVersion = "27.05";
  };
}
