{
  lib,
  buildGo127Module,
  version ? "dev",
  revision ? "unknown",
}:

buildGo127Module {
  pname = "prometheus-steam-web-api-exporter";
  inherit version;

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      ../main.go
      ../internal
    ];
  };

  vendorHash = "sha256-5zWS0bowbXwAs1+bfVSo3i2CpDqL4nYADKU76eZE+g4=";

  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
    "-X github.com/prometheus/common/version.Version=${version}"
    "-X github.com/prometheus/common/version.Revision=${revision}"
    "-X github.com/prometheus/common/version.BuildUser=nix"
  ];

  passthru = { inherit revision; };

  meta = {
    description = "Prometheus exporter for the Steam Web API";
    homepage = "https://github.com/kubicgruenfeld/prometheus-steam-web-api-exporter";
    license = lib.licenses.asl20;
    mainProgram = "prometheus-steam-web-api-exporter";
  };
}
