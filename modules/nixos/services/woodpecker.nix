{
  config,
  lib,
  pkgs,
  self,
  ...
}:

let
  cfg = config.ceirios.services.woodpecker;
  rdomain = config.networking.domain;

  # it has DynamicUser so just put this wherever
  dbUser = "woodpecker-server";
  webuiAddr = "${cfg.host}:${toString cfg.port}";
  serverAddr = "${cfg.host}:${toString cfg.portGRPC}";
  healthAddr = "${cfg.host}:${toString cfg.portHealthcheck}";

  # only themes the dark mode, light stays stock
  theme = pkgs.fetchurl {
    url = "https://git.anturated.dev/anturated/gefail-themes/releases/download/latest/woodpecker-gefail.css";
    hash = "sha256-7/zdOcmghnIspM2s6ZBrkA9xGbK/3wW9r1Cpbedk+7g=";
  };

  inherit (lib.modules) mkIf;
  inherit (lib.attrsets) mapAttrs';
  inherit (lib.lists) singleton;
  inherit (self.lib) mkServiceOption mkSecret mkPortOption;
  inherit (config.sops) secrets;
  inherit (config.ceirios.services) forgejo;
in
{
  options.ceirios.services.woodpecker = mkServiceOption "Woodpecker CI" {
    domain = "ci.${rdomain}";
    port = 8000; # webui

    portGRPC = mkPortOption 9000; # agent comms
    portHealthcheck = mkPortOption 3001;
  };

  config = mkIf cfg.enable {
    services = {
      woodpecker-server = {
        enable = true;
        environmentFile = [
          secrets.woodpecker-env.path
          secrets.woodpecker-secret.path
        ];
        environment = {
          WOODPECKER_HOST = "https://${cfg.domain}";
          WOODPECKER_SERVER_ADDR = webuiAddr;
          WOODPECKER_GRPC_ADDR = serverAddr;
          WOODPECKER_OPEN = "true"; # you can only register with forgejo and that's closed
          WOODPECKER_ADMIN = "anturated";
          WOODPECKER_FORGEJO = "true";
          WOODPECKER_FORGEJO_URL = "https://${forgejo.domain}";
          WOODPECKER_DATABASE_DRIVER = "postgres";
          WOODPECKER_DATABASE_DATASOURCE = "postgres:///${dbUser}?host=/run/postgresql";
          WOODPECKER_CUSTOM_CSS_FILE = "${theme}";
        };
      };

      woodpecker-agents.agents."morthwyl" = {
        enable = true;
        environmentFile = [ secrets.woodpecker-secret.path ];
        environment = {
          WOODPECKER_SERVER = serverAddr;
          WOODPECKER_MAX_WORKFLOWS = "4";
          WOODPECKER_BACKEND = "docker";
          WOODPECKER_HEALTHCHECK_ADDR = healthAddr;
        };
      };

      postgresql = {
        ensureDatabases = [ dbUser ];
        ensureUsers = singleton {
          name = dbUser;
          ensureDBOwnership = true;
        };
      };

      anubis = mkIf config.ceirios.services.anubis.enable {
        instances.woodpecker.settings = {
          BIND = "/run/anubis/anubis-woodpecker/anubis.sock";
          METRICS_BIND = "/run/anubis/anubis-woodpecker/anubis-metrics.sock";
          TARGET = "http://${webuiAddr}";
          ED25519_PRIVATE_KEY_HEX_FILE = config.sops.secrets.anubis-woodpecker.path;
        };
      };

      nginx.virtualHosts.${cfg.domain} = {
        locations."/" = {
          recommendedProxySettings = true;
          proxyPass =
            "http://"
            + (
              if config.ceirios.services.anubis.enable then
                "unix:" + config.services.anubis.instances.woodpecker.settings.BIND
              else
                webuiAddr
            );
        };
      };
    };

    sops.secrets = {
      # site admin -> apps -> create one, get secrets -> profit
      # WOODPECKER_FORGEJO_CLIENT WOODPECKER_FORGEJO_SECRET
      woodpecker-env = mkSecret {
        key = "env";
        file = "woodpecker";
      };

      # just the secret from above (no key), shared between agent and server
      woodpecker-secret = mkSecret {
        key = "secret";
        file = "woodpecker";
      };

      anubis-woodpecker = mkSecret {
        key = "woodpecker";
        file = "anubis";
        owner = "anubis";
        group = "anubis";
      };
    };

    # let all agents connect to docker
    systemd.services = mapAttrs' (agent: _: {
      name = "woodpecker-agent-${agent}";
      value = {
        serviceConfig.SupplementaryGroups = [ "docker" ];
      };
    }) config.services.woodpecker-agents.agents;
  };
}
