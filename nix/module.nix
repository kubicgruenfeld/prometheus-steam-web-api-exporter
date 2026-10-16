{
  config,
  lib,
  ...
}:

let
  cfg = config.services.prometheus-steam-exporter;
  inherit (lib)
    mkEnableOption
    mkIf
    mkOption
    types
    ;
in
{
  options.services.prometheus-steam-exporter = {
    enable = mkEnableOption "the Prometheus Steam Web API exporter";

    package = mkOption {
      type = types.package;
      description = "The exporter package to use.";
    };

    listenAddress = mkOption {
      type = types.str;
      default = "";
      example = "127.0.0.1";
      description = "Address to listen on. Empty means all interfaces.";
    };

    port = mkOption {
      type = types.port;
      default = 6630;
      description = "Port to listen on.";
    };

    openFirewall = mkOption {
      type = types.bool;
      default = false;
      description = "Open the port in the firewall.";
    };

    apiKeyFile = mkOption {
      type = types.str;
      example = "/run/secrets/steam-api-key";
      description = ''
        File containing the Steam Web API key. It is passed to the service
        with systemd's LoadCredential, so it can be readable by root only and
        never ends up in the Nix store.
      '';
    };

    steamIds = mkOption {
      type = types.nonEmptyListOf (types.strMatching "[^,[:space:]]+");
      example = [
        "76561198000000001"
        "gabelogannewell"
      ];
      description = ''
        Players to export: SteamID64s, custom profile URL names
        (`steamcommunity.com/id/<name>`) or steamcommunity.com profile URLs.
      '';
    };

    storeCountry = mkOption {
      type = types.strMatching "[a-z]{2}";
      default = "us";
      description = "Two-letter country code of the store whose prices are exported.";
    };

    prices = mkOption {
      type = types.bool;
      default = true;
      description = "Export store prices of owned games.";
    };

    achievements = mkOption {
      type = types.bool;
      default = false;
      description = ''
        Export unlocked achievements per played game. Costs one API request
        per game whenever its playtime changes.
      '';
    };

    familySharedGames = mkOption {
      type = types.bool;
      default = true;
      description = "Also export games borrowed through Steam Families.";
    };

    playerRefreshInterval = mkOption {
      type = types.str;
      default = "5m";
      description = "How often player profiles and libraries are fetched.";
    };

    priceRefreshInterval = mkOption {
      type = types.str;
      default = "24h";
      description = "How often each game's store price is fetched again.";
    };

    extraFlags = mkOption {
      type = types.listOf types.str;
      default = [ ];
      example = [ "--log.level=debug" ];
      description = "Extra command line flags, see `--help`.";
    };
  };

  config = mkIf cfg.enable {
    networking.firewall.allowedTCPPorts = lib.optional cfg.openFirewall cfg.port;

    systemd.services.prometheus-steam-exporter = {
      description = "Prometheus Steam Web API exporter";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];

      serviceConfig = {
        ExecStart = lib.escapeShellArgs (
          [
            (lib.getExe cfg.package)
            "--web.listen-address=${cfg.listenAddress}:${toString cfg.port}"
            "--steam.api-key-file=%d/steam-api-key"
            "--steam.ids=${lib.concatStringsSep "," cfg.steamIds}"
            "--steam.store-country=${cfg.storeCountry}"
            "--steam.player-refresh-interval=${cfg.playerRefreshInterval}"
            "--steam.price-refresh-interval=${cfg.priceRefreshInterval}"
            (if cfg.prices then "--steam.prices" else "--no-steam.prices")
            (if cfg.familySharedGames then "--steam.family-shared-games" else "--no-steam.family-shared-games")
            (if cfg.achievements then "--steam.achievements" else "--no-steam.achievements")
          ]
          ++ cfg.extraFlags
        );
        LoadCredential = "steam-api-key:${cfg.apiKeyFile}";
        Restart = "on-failure";

        DynamicUser = true;
        CapabilityBoundingSet = "";
        DevicePolicy = "closed";
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        NoNewPrivileges = true;
        PrivateDevices = true;
        PrivateTmp = true;
        ProcSubset = "pid";
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHome = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectProc = "invisible";
        ProtectSystem = "strict";
        RemoveIPC = true;
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
          "AF_UNIX"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged"
          "~@resources"
        ];
        UMask = "0077";
      };
    };
  };
}
