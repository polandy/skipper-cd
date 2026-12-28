# VM test: under the strict sandbox skipper-cd still clones and deploys, and its exposure stays under the threshold.
# A second host settles a rebuild that reloads systemd and restarts skipper-cd, as every switch may.
{ nixpkgs, system, module, package }:

let
  pkgs = nixpkgs.legacyPackages.${system};

  # On the 0-100 scale of --threshold (exposure x10).
  maxExposure = "45";

  image = pkgs.dockerTools.buildImage {
    name = "sandbox-probe";
    tag = "1";
    copyToRoot = [ pkgs.busybox ];
    config.Cmd = [ "sleep" "infinity" ];
  };

  skipperConfig = pkgs.writeText "skipper.yml" ''
    repo_url: file:///srv/deploy.git
    stacks_base_dir: stacks
  '';

  rebuildConfig = pkgs.writeText "skipper.yml" ''
    repo_url: file:///srv/deploy.git
    stacks_base_dir: stacks
    nixos_rebuild:
      flake: ".#rebuilder"
      change_detection: files
  '';

  fakeRebuild = pkgs.writeShellScriptBin "nixos-rebuild" ''
    set -e
    echo run >>/var/lib/skipper/rebuilds
    systemctl daemon-reload
    systemctl restart skipper-cd.service
    systemctl daemon-reload
  '';

  compose = pkgs.writeText "docker-compose.yml" ''
    services:
      probe:
        image: sandbox-probe:1
        pull_policy: never
  '';
in
pkgs.testers.runNixOSTest {
  name = "skipper-cd-sandbox";

  nodes.machine = { lib, ... }: {
    imports = [ module ];
    virtualisation.docker.enable = true;
    environment.systemPackages = [ pkgs.git ];
    services.skipper-cd = {
      enable = true;
      inherit package;
      configFile = skipperConfig;
    };
    # Started by the test once the repo and image exist.
    systemd.services.skipper-cd.wantedBy = lib.mkForce [ ];
  };

  nodes.rebuilder = { lib, ... }: {
    imports = [ module ];
    environment.systemPackages = [ pkgs.git ];
    services.skipper-cd = {
      enable = true;
      inherit package;
      configFile = rebuildConfig;
      docker.enable = false;
      nixosRebuild = true;
    };
    systemd.services.skipper-cd = {
      wantedBy = lib.mkForce [ ];
      path = lib.mkBefore [ fakeRebuild ];
    };
  };

  testScript = ''
    machine.wait_for_unit("docker.service")
    machine.succeed("docker load < ${image}")
    machine.succeed(
      "git init -q -b main /srv/work"
      " && mkdir -p /srv/work/stacks/probe"
      " && cp ${compose} /srv/work/stacks/probe/docker-compose.yml"
      " && git -C /srv/work add -A"
      " && git -C /srv/work -c user.name=t -c user.email=t@t commit -qm init"
      " && git clone -q --bare /srv/work /srv/deploy.git"
    )

    machine.succeed("systemctl start skipper-cd.service")
    # The state entry is written after `up` returns, so the container is running once it exists.
    machine.wait_until_succeeds("grep -q probe /var/lib/skipper/state.yaml")
    machine.succeed("docker ps --filter status=running --format '{{.Image}}' | grep -qx sandbox-probe:1")
    machine.succeed("systemctl is-active skipper-cd.service")

    print(machine.succeed("systemd-analyze security --no-pager skipper-cd.service | tail -1"))
    machine.succeed("systemd-analyze security --threshold=${maxExposure} skipper-cd.service")

    rebuilder.wait_for_unit("multi-user.target")
    rebuilder.succeed(
      "git init -q -b main /srv/work"
      " && mkdir -p /srv/work/stacks && touch /srv/work/stacks/.gitkeep"
      " && echo '{ }' > /srv/work/flake.nix"
      " && git -C /srv/work add -A"
      " && git -C /srv/work -c user.name=t -c user.email=t@t commit -qm init"
      " && git clone -q --bare /srv/work /srv/deploy.git"
    )
    rebuilder.succeed("systemctl start skipper-cd.service")
    # Either line ends the wait, so a lost record fails at once instead of timing out.
    settled = "reconciled nixos-rebuild interrupted by a self-restart"
    rebuilder.wait_until_succeeds(f"journalctl -u skipper-cd.service | grep -E '{settled}|the last nixos-rebuild did not succeed'")
    print(rebuilder.succeed("journalctl -u skipper-cd.service -u skipper-nixos-rebuild.service --no-pager"))
    rebuilder.succeed(f"journalctl -u skipper-cd.service | grep '{settled}'")
    rebuilder.succeed("grep -qE '^success exited 0 ' /var/lib/skipper/nixos-rebuild.result")
    rebuilder.succeed("test $(wc -l < /var/lib/skipper/rebuilds) -eq 1")
    rebuilder.fail("ls /var/lib/skipper/repo | grep SKIPPER_REBUILD_RESULT")
  '';
}
