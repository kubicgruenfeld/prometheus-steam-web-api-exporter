{
  description = "Prometheus exporter for the Steam Web API";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
      ];
      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # Bumped by release-please; builds between releases carry the last
      # released version and their own revision.
      version = lib.trim (builtins.readFile ./VERSION);
      revision = self.rev or self.dirtyRev or "unknown";
    in
    {
      packages = forAllSystems (
        pkgs:
        rec {
          prometheus-steam-web-api-exporter = pkgs.callPackage ./nix/package.nix {
            inherit version revision;
          };
          default = prometheus-steam-web-api-exporter;
        }
        // lib.optionalAttrs pkgs.stdenv.hostPlatform.isLinux (
          let
            image =
              p:
              p.callPackage ./nix/image.nix {
                exporter = p.callPackage ./nix/package.nix { inherit version revision; };
              };
          in
          {
            # Container images for linux/amd64 and linux/arm64, both
            # buildable from either Linux system.
            image-amd64 = image (if pkgs.stdenv.hostPlatform.isx86_64 then pkgs else pkgs.pkgsCross.gnu64);
            image-arm64 = image (
              if pkgs.stdenv.hostPlatform.isAarch64 then pkgs else pkgs.pkgsCross.aarch64-multiplatform
            );
          }
        )
      );

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = lib.getExe self.packages.${pkgs.stdenv.hostPlatform.system}.default;
          meta.description = "Prometheus exporter for the Steam Web API";
        };
      });

      overlays.default = final: _prev: {
        prometheus-steam-web-api-exporter = final.callPackage ./nix/package.nix {
          inherit version revision;
        };
      };

      nixosModules.default =
        { pkgs, ... }:
        {
          imports = [ ./nix/module.nix ];
          services.prometheus-steam-exporter.package =
            lib.mkDefault
              self.packages.${pkgs.stdenv.hostPlatform.system}.default;
        };

      checks = forAllSystems (
        pkgs:
        {
          package = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
        }
        // lib.optionalAttrs pkgs.stdenv.hostPlatform.isLinux {
          nixos-module = pkgs.testers.runNixOSTest (import ./nix/vm-test.nix self);
          helm-chart = pkgs.testers.runNixOSTest (
            import ./nix/chart-test.nix {
              image =
                self.packages.${pkgs.stdenv.hostPlatform.system}.${
                  if pkgs.stdenv.hostPlatform.isx86_64 then "image-amd64" else "image-arm64"
                };
            }
          );
        }
      );

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go_1_27
            gopls
            gotools
            golangci-lint
            govulncheck
            kubernetes-helm
            helm-docs
            yq-go
            chart-testing
            kind
            actionlint
            perses
          ];
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt-tree);
    };
}
