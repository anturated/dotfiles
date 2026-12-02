{
  ceirios.allUsers.desant = {
    hashedPassword = "$y$j9T$gVFMTg9bPiCeQV1QmYCW80$Sow4EyH1UCKBRYra94EY1d2DFWKxE/0ZzADroGJzg/9";

    git = {
      name = "Desant";
      email = "desant" + "@" + "anturated" + "." + "dev";
      signing = true;
    };

    ssh.settings = {
      "pinwydd" = {
        user = "anturated";
        hostname = "82.38.2.58";
      };

      "cynnil" = {
        user = "anturated";
        hostname = "178.105.140.238";
      };

      "fawrion" = {
        user = "wizard";
        hostname = "185.233.46.184";
      };

      "brethyn" = {
        user = "wizard";
        hostname = "185.233.36.209";
      };

      "ffortwin" = {
        user = "wizard";
        hostname = "173.242.60.122";
      };

      "forge" = {
        user = "forgejo";
        hostname = "anturated.dev";
      };
    };
  };
}
