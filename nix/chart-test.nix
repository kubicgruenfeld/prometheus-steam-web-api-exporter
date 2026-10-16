# Installs the Helm chart into a single-node k3s cluster, with the Nix-built
# image and a mocked Steam API, and waits for the exporter to become ready.
{ image }:
{ pkgs, lib, ... }:

let
  mockSteam = import ./mock-steam.nix pkgs;
  chart = ../charts/prometheus-steam-web-api-exporter;
  pauseImage = pkgs.dockerTools.buildLayeredImage {
    name = "test.local/pause";
    tag = "local";
    contents = [
      pkgs.tini
      pkgs.coreutils
    ];
    config.Entrypoint = [
      "/bin/tini"
      "--"
      "/bin/sleep"
      "inf"
    ];
  };
in
{
  name = "prometheus-steam-exporter-chart";

  nodes.machine = {
    virtualisation = {
      memorySize = 2048;
      diskSize = 4096;
    };
    environment.systemPackages = [
      pkgs.kubectl
      pkgs.kubernetes-helm
    ];
    environment.sessionVariables.KUBECONFIG = "/etc/rancher/k3s/k3s.yaml";

    services.k3s = {
      enable = true;
      role = "server";
      disable = [
        "coredns"
        "local-storage"
        "metrics-server"
        "servicelb"
        "traefik"
      ];
      images = [
        pauseImage
        image
      ];
      extraFlags = [ "--pause-image test.local/pause:local" ];
    };

    networking.firewall.allowedTCPPorts = [ 8080 ];
    systemd.services.mock-steam = {
      wantedBy = [ "multi-user.target" ];
      serviceConfig.ExecStart = "${mockSteam} 0.0.0.0";
    };
  };

  testScript = ''
    machine.wait_for_unit("k3s")
    machine.wait_for_unit("mock-steam")
    machine.wait_until_succeeds("kubectl get serviceaccount default")

    node_ip = machine.succeed("kubectl get node -o jsonpath='{.items[0].status.addresses[0].address}'").strip()
    machine.succeed("kubectl create secret generic steam-api-key --from-literal=api-key=test-key")
    machine.succeed(
        "helm install steam ${chart}"
        " --set steam.existingSecret=steam-api-key"
        " --set 'steam.ids={76561198000000001,76561198000000002}'"
        " --set image.tag=${image.imageTag} --set image.pullPolicy=Never"
        f" --set 'extraArgs={{--steam.api-url=http://{node_ip}:8080,--steam.store-url=http://{node_ip}:8080}}'"
    )
    machine.succeed("kubectl rollout status deployment/steam-prometheus-steam-web-api-exporter --timeout=300s")

    pod_ip = machine.succeed("kubectl get pod -l app.kubernetes.io/instance=steam -o jsonpath='{.items[0].status.podIP}'").strip()
    metrics = machine.succeed(f"curl -sf http://{pod_ip}:6630/metrics")
    assert "steam_up 1" in metrics, metrics
    assert 'steam_player_games{license="family",steam_id="76561198000000001"} 1' in metrics, metrics

    # Runs as non-root with a read-only root filesystem.
    pod = machine.succeed("kubectl get pod -l app.kubernetes.io/instance=steam -o json")
    assert '"readOnlyRootFilesystem": true' in pod
    assert '"runAsNonRoot": true' in pod
  '';
}
