{ config, lib, pkgs, ... }:

let
  cfg = config.services.skipper-cd;
  systemctl = "${config.systemd.package}/bin/systemctl";
  dockerUnits = lib.optionals cfg.docker.enable [ "docker.service" ];
  stateDirUnderVarLib = lib.hasPrefix "/var/lib/" cfg.stateDir;

  # Only without nixosRebuild: nix then runs as root against the local store, needing namespaces and /nix.
  strictSandbox = {
    PrivateDevices = true;
    ProtectKernelTunables = true;
    ProtectKernelModules = true;
    ProtectKernelLogs = true;
    ProtectControlGroups = true;
    ProtectClock = true;
    ProtectHostname = true;
    RestrictNamespaces = true;
    RestrictSUIDSGID = true;
    RestrictRealtime = true;
    LockPersonality = true;
    SystemCallArchitectures = "native";
    SystemCallFilter = [ "@system-service" ];
    RestrictAddressFamilies = [ "AF_UNIX" "AF_INET" "AF_INET6" "AF_NETLINK" ];
  };

  mcp = cfg.mcp;
  mcpUser = "skipper-mcp";
  # Every key and the Match block run exactly this; skipper-mcp only reads skipper's API unless allowMutations (ADR-0075).
  mcpCommand = lib.escapeShellArgs ([ "${cfg.package}/bin/skipper-mcp" "--api" mcp.api ]
    ++ lib.optionals (mcp.metrics != null) [ "--metrics" mcp.metrics ]
    ++ lib.optionals mcp.allowMutations [ "--allow-mutations" ]
    ++ lib.optionals (mcp.hostHeader != null) [ "--host-header" mcp.hostHeader ]
    ++ mcp.extraArgs);
  # authorized_keys quotes command="..." itself, so an inner double quote needs a backslash.
  mcpKeyCommand = lib.replaceStrings [ "\"" ] [ "\\\"" ] mcpCommand;

  # Restart the service only when it has entered a *failed* state — e.g. after a
  # self-update whose stop was force-killed at TimeoutStopSec (see ADR-0014,
  # ADR-0017). systemd's Restart= directive deliberately does not act on a
  # commanded or aborted stop, so without this a wedged self-update would leave
  # the host without CD until a manual `systemctl reset-failed && start`. A plain
  # intentional stop leaves the unit "inactive" (not "failed"), so it is left
  # alone. is-failed exits 0 when failed; the `if` keeps this oneshot green.
  recoverScript = pkgs.writeShellScript "skipper-cd-recover" ''
    if ${systemctl} is-failed --quiet skipper-cd.service; then
      echo "skipper-cd.service is failed; restarting"
      ${systemctl} restart skipper-cd.service
    fi
  '';
in
{
  options.services.skipper-cd = {
    enable = lib.mkEnableOption "skipper-cd Docker Compose CD";

    package = lib.mkOption {
      type = lib.types.package;
      description = "The skipper-cd package to use.";
    };

    configFile = lib.mkOption {
      type = lib.types.path;
      description = "Path to the skipper.yml config file.";
    };

    stateDir = lib.mkOption {
      type = lib.types.str;
      default = "/var/lib/skipper";
      description = ''
        Directory the service may write: deploy state and the repository
        clone. skipper keeps its state next to `repo_dir`, so a non-default
        value must match `repo_dir` in skipper.yml (e.g. `<stateDir>/repo`).
      '';
    };

    docker.enable = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Whether this host runs Docker Compose stacks. Set to false on a host
        that only uses skipper-cd for nixos_rebuild: the service then neither
        requires docker.service nor joins the docker group, which does not
        exist without Docker and would fail the unit (status=216/GROUP).
      '';
    };

    nixosRebuild = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Whether nixos_rebuild is configured in skipper.yml. Relaxes sandboxing so nixos-rebuild can run.";
    };

    stopTimeout = lib.mkOption {
      type = lib.types.str;
      default = "15min";
      description = ''
        systemd TimeoutStopSec for the service. On shutdown skipper-cd
        waits for an in-flight deploy to finish (see ADR-0007); this must
        be longer than a typical deploy run or systemd will SIGKILL the
        service mid-deploy after the default 90 seconds.
      '';
    };

    autoRecover = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Install a timer that restarts skipper-cd whenever it is in a failed
        state. This self-heals a self-update whose stop was force-killed
        (ADR-0014, ADR-0017), which systemd's Restart= directive cannot cover
        because it does not act on a commanded stop. An intentional
        `systemctl stop` leaves the unit inactive (not failed) and is untouched.
      '';
    };

    recoverInterval = lib.mkOption {
      type = lib.types.str;
      default = "2min";
      description = ''
        How often the autoRecover timer checks for and clears a failed
        skipper-cd service (systemd time span, e.g. "2min"). Ignored when
        autoRecover is false.
      '';
    };

    mcp = {
      enable = lib.mkEnableOption ''
        skipper-mcp over ssh: an MCP server, read-only unless allowMutations, an AI client starts with
        `ssh skipper-mcp@<host>`. It gets its own system user with no extra
        groups, and every key is forced to run skipper-mcp
      '';

      authorizedKeys = lib.mkOption {
        type = lib.types.listOf lib.types.str;
        default = [ ];
        description = "SSH public keys allowed to start skipper-mcp. Each is restricted to the skipper-mcp command.";
      };

      api = lib.mkOption {
        type = lib.types.str;
        default = "http://127.0.0.1:8080";
        description = "skipper's base URL on its `port`, as skipper-mcp reaches it.";
      };

      metrics = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = "http://127.0.0.1:9120";
        description = "skipper's metrics base URL on its `metrics_port`; null leaves out skipper_metrics.";
      };

      hostHeader = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        description = "Host header skipper-mcp sends; set it to a name in `allowed_hosts` when skipper.yml sets that list.";
      };

      allowMutations = lib.mkOption {
        type = lib.types.bool;
        default = false;
        description = ''
          Add skipper_retry and skipper_autosync, which ask skipper for one more
          attempt at a held change and set the non-persistent autosync override.
          The client must offer elicitation: the user confirms every call.
        '';
      };

      extraArgs = lib.mkOption {
        type = lib.types.listOf lib.types.str;
        default = [ ];
        example = [ "--no-container-logs" ];
        description = "Further skipper-mcp flags.";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [{
      assertion = lib.hasPrefix "/" cfg.stateDir;
      message = "services.skipper-cd.stateDir: \"${cfg.stateDir}\" is relative; give an absolute path such as /var/lib/skipper.";
    }] ++ lib.optionals mcp.enable [
      {
        assertion = config.services.openssh.enable;
        message = "services.skipper-cd.mcp.enable needs sshd: set services.openssh.enable = true, or turn mcp off.";
      }
      {
        assertion = mcp.authorizedKeys != [ ];
        message = "services.skipper-cd.mcp.authorizedKeys is empty; list the ssh public key of each client that may start skipper-mcp.";
      }
      {
        assertion = lib.all (k: !lib.hasInfix "\n" k) mcp.authorizedKeys;
        message = "services.skipper-cd.mcp.authorizedKeys: an entry spans several lines; give each public key as its own one-line string.";
      }
    ];

    users.users.${mcpUser} = lib.mkIf mcp.enable {
      isSystemUser = true;
      group = mcpUser;
      description = "skipper-mcp, MCP over ssh";
      # sshd runs the forced command through the login shell.
      useDefaultShell = true;
      openssh.authorizedKeys.keys = map (k: "restrict,command=\"${mcpKeyCommand}\" ${k}") mcp.authorizedKeys;
    };
    users.groups.${mcpUser} = lib.mkIf mcp.enable { };

    # ExposeAuthInfo hands skipper-mcp the key it was started with, for its audit log.
    services.openssh.extraConfig = lib.mkIf mcp.enable ''
      Match User ${mcpUser}
        ForceCommand ${mcpCommand}
        ExposeAuthInfo yes
        AuthenticationMethods publickey
        PasswordAuthentication no
        KbdInteractiveAuthentication no
        PermitTTY no
        AllowTcpForwarding no
        AllowAgentForwarding no
        AllowStreamLocalForwarding no
        X11Forwarding no
        PermitUserRC no
      Match all
    '';

    # StateDirectory= only manages paths under /var/lib.
    systemd.tmpfiles.rules = lib.optionals (!stateDirUnderVarLib) [ "d ${cfg.stateDir} 0700 root root -" ];

    systemd.services.skipper-cd = {
      description = "skipper-cd Docker Compose CD";
      wantedBy = [ "multi-user.target" ];
      # After= alone does not pull network-online.target into the boot
      # transaction; Wants= is required for the ordering to take effect.
      after = dockerUnits ++ [ "network-online.target" ];
      wants = [ "network-online.target" ];
      requires = dockerUnits;

      path = [ pkgs.git ]
        ++ lib.optionals cfg.docker.enable [ pkgs.docker pkgs.docker-compose pkgs.docker-buildx ]
        ++ lib.optionals cfg.nixosRebuild [
          pkgs.nixos-rebuild
          pkgs.nix
          pkgs.systemd
        ];

      serviceConfig = {
        ExecStart = "${cfg.package}/bin/skipper -config ${cfg.configFile}";
        # "always" keeps the CD service up across any spontaneous exit; a
        # failed/killed self-update stop is caught by the autoRecover timer
        # instead, which Restart= cannot cover (ADR-0017).
        Restart = "always";
        RestartSec = "5s";
        TimeoutStopSec = cfg.stopTimeout;
        StateDirectory = lib.mkIf stateDirUnderVarLib (lib.removePrefix "/var/lib/" cfg.stateDir);

        # Use the state directory as HOME so docker compose can write
        # CLI config (e.g. buildx state) under ProtectSystem=strict.
        Environment = "HOME=${cfg.stateDir}";

        # Allow Docker socket access
        SupplementaryGroups = lib.optionals cfg.docker.enable [ "docker" ];

        # Hardening
        NoNewPrivileges = !cfg.nixosRebuild;
        PrivateTmp = true;
        ProtectSystem = if cfg.nixosRebuild then "false" else "strict";
        ProtectHome = if cfg.nixosRebuild then "read-only" else true;
        ReadWritePaths = [ cfg.stateDir ]
          ++ lib.optionals cfg.nixosRebuild [ "/nix" "/run" "/etc/NIXOS" ];
        # "-" prefix: ignore when absent — /run/secrets only exists on
        # hosts using sops-nix; a hard reference fails namespace setup
        # (status=226/NAMESPACE) everywhere else.
        ReadOnlyPaths = [ "-/run/secrets" ];
      } // lib.optionalAttrs (!cfg.nixosRebuild) strictSandbox;
    };

    # Self-heal a failed self-update (ADR-0017): a oneshot that restarts the
    # service only when it is in a failed state, driven by a periodic timer.
    systemd.services.skipper-cd-recover = lib.mkIf cfg.autoRecover {
      description = "Restart skipper-cd if it has entered a failed state";
      serviceConfig = {
        Type = "oneshot";
        ExecStart = recoverScript;
      };
    };

    systemd.timers.skipper-cd-recover = lib.mkIf cfg.autoRecover {
      description = "Periodic recovery check for a failed skipper-cd service";
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnBootSec = cfg.recoverInterval;
        OnUnitActiveSec = cfg.recoverInterval;
      };
    };
  };
}
