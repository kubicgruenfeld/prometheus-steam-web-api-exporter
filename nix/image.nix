# OCI image built with Nix.
{
  dockerTools,
  cacert,
  exporter,
}:

dockerTools.buildLayeredImage {
  name = "ghcr.io/kubicgruenfeld/prometheus-steam-web-api-exporter";
  tag = exporter.version;
  # Uncompressed archive for direct loading into Docker/containerd.
  compressor = "none";
  contents = [ cacert ];
  config = {
    Entrypoint = [ (exporter + "/bin/prometheus-steam-web-api-exporter") ];
    User = "65532:65532";
    ExposedPorts."6630/tcp" = { };
    Env = [ "SSL_CERT_FILE=${cacert}/etc/ssl/certs/ca-bundle.crt" ];
    Labels = {
      "org.opencontainers.image.title" = "prometheus-steam-web-api-exporter";
      "org.opencontainers.image.description" = exporter.meta.description;
      "org.opencontainers.image.source" = exporter.meta.homepage;
      "org.opencontainers.image.licenses" = "Apache-2.0";
      "org.opencontainers.image.version" = exporter.version;
      "org.opencontainers.image.revision" = exporter.revision;
    };
  };
}
