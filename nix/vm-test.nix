# Starts the NixOS module against a mocked Steam API and scrapes /metrics.
self:
{ pkgs, ... }:

let
  mockSteam = import ./mock-steam.nix pkgs;
in
{
  name = "prometheus-steam-exporter";

  nodes.machine = {
    imports = [ self.nixosModules.default ];

    systemd.services.mock-steam = {
      wantedBy = [ "multi-user.target" ];
      before = [ "prometheus-steam-exporter.service" ];
      serviceConfig.ExecStart = "${mockSteam} 127.0.0.1";
    };

    environment.etc."steam-api-key" = {
      text = "test-key";
      mode = "0400";
    };

    services.prometheus-steam-exporter = {
      enable = true;
      apiKeyFile = "/etc/steam-api-key";
      steamIds = [
        "76561198000000001"
        "76561198000000002"
      ];
      extraFlags = [
        "--steam.api-url=http://127.0.0.1:8080"
        "--steam.store-url=http://127.0.0.1:8080"
      ];
    };
  };

  testScript = ''
    machine.wait_for_unit("mock-steam.service")
    machine.wait_for_unit("prometheus-steam-exporter.service")
    machine.wait_for_open_port(6630)
    machine.wait_until_succeeds("curl -sf http://localhost:6630/readyz")

    metrics = machine.succeed("curl -sf http://localhost:6630/metrics")
    for line in [
        "steam_up 1",
        'steam_player_games{license="family",steam_id="76561198000000001"} 1',
        'steam_player_game_playtime_seconds_total{app_id="620",steam_id="76561198000000001"} 74040',
    ]:
        assert line in metrics, f"missing: {line}"
    machine.wait_until_succeeds(
        "curl -sf http://localhost:6630/metrics | grep -F 'steam_app_price_final{app_id=\"620\",country=\"us\",currency=\"EUR\"} 4.84'"
    )

    # The key is passed as a credential, not on the command line.
    machine.fail("grep -a test-key /proc/$(systemctl show -P MainPID prometheus-steam-exporter)/cmdline")
  '';
}
