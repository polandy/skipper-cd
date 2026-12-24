{
  description = "skipper-cd — lightweight GitOps CD for Docker Compose, with first-class NixOS support";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
    in
    {
      packages = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system}; in
        {
          default = pkgs.buildGoModule rec {
            pname = "skipper-cd";
            # Single source of truth, kept current by release-please.
            version = (builtins.fromJSON (builtins.readFile ./.release-please-manifest.json))."." ;
            # The flake knows the commit but not the branch.
            commit = self.shortRev or self.dirtyShortRev or "unknown";
            src = ./.;
            vendorHash = null;
            # scripts/ holds repo checkers, not programs to install.
            excludedPackages = [ "scripts" ];
            ldflags = [ "-X main.version=${version}" "-X main.commit=${commit}" ];
            meta = {
              description = "Lightweight GitOps CD for Docker Compose";
              homepage = "https://github.com/polandy/skipper-cd";
              license = nixpkgs.lib.licenses.mit;
              mainProgram = "skipper";
            };
          };
        });

      nixosModules.default = import ./module.nix;

      checks = forAllSystems (system: {
        module = import ./nix/module-check.nix {
          inherit nixpkgs system;
          module = self.nixosModules.default;
          package = self.packages.${system}.default;
        };
        system-drv = import ./nix/system-drv-check.nix { inherit nixpkgs system; };
        sandbox = import ./nix/sandbox-vm-test.nix {
          inherit nixpkgs system;
          module = self.nixosModules.default;
          package = self.packages.${system}.default;
        };
      });

      # The full CI toolchain for `make ci`.
      devShells = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          # nixpkgs' Material is slightly newer than requirements.txt pins; CI stays the source of truth.
          mkdocs = pkgs.python3.withPackages (ps: [ ps.mkdocs-material ]);
        in
        {
          default = pkgs.mkShell {
            buildInputs = [
              # go.mod's minor, so govulncheck sees CI's stdlib; re-check the patch level on every flake bump.
              pkgs.go_1_26
              pkgs.gopls
              pkgs.gotools
              pkgs.gcc # cgo — required by `go test -race`
              pkgs.git # real git for internal/git + e2e tests
              # LFS baselines (ADR-0052); run `git lfs install && git lfs pull` once per clone.
              pkgs.git-lfs
              pkgs.golangci-lint # CI pins v2.12
              pkgs.govulncheck
              pkgs.actionlint
              pkgs.zizmor
              pkgs.trivy # image CVE scan (needs a running dockerd — see make)
              # Same Node major as CI's setup-node.
              pkgs.nodejs_24
              mkdocs
              # `make ui-icons`.
              pkgs.librsvg
            ];
            # Patched for NixOS and matched to @playwright/test 1.65.2; replaces `npx playwright install`.
            PLAYWRIGHT_BROWSERS_PATH = "${pkgs.playwright-driver.browsers}";
            PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD = "1";
            PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS = "true";
          };
        });
    };
}
