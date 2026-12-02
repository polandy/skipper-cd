package nixos

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// SystemDrvKey cannot collide with a file key: those are absolute paths (ADR-0065).
const SystemDrvKey = "@system-drv"

// SystemDrvApplyExpr nulls configurationRevision so a new commit alone does not change the drvPath (ADR-0065).
const SystemDrvApplyExpr = `c: (c.extendModules { modules = [ { system.configurationRevision = c.pkgs.lib.mkForce null; } ]; }).config.system.build.toplevel.drvPath`

// flakeAttrSeparator splits a flake reference from its attribute (`.#host`).
const flakeAttrSeparator = "#"

// drvSuffix ends every store derivation path.
const drvSuffix = ".drv"

// Outputter runs a command and returns its captured stdout.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// ParseFlake splits at the last "#" like nixos-rebuild; name "" for `.` or `.#`, ok false for an empty ref.
func ParseFlake(flake string) (ref, name string, ok bool) {
	ref = flake
	if i := strings.LastIndex(flake, flakeAttrSeparator); i >= 0 {
		ref, name = flake[:i], flake[i+len(flakeAttrSeparator):]
	}
	if ref == "" {
		return "", "", false
	}
	return ref, name, true
}

// SystemDerivation evaluates the system drvPath without building (ADR-0065); anything but one absolute .drv path is an error.
func SystemDerivation(ctx context.Context, out Outputter, repoDir, flake string, hostname func() (string, error)) (string, error) {
	ref, name, ok := ParseFlake(flake)
	if !ok {
		return "", fmt.Errorf("flake %q names no flake reference", flake)
	}
	if name == "" {
		host, err := hostname()
		if err != nil {
			return "", fmt.Errorf("flake %q names no configuration and the host name cannot be read: %w", flake, err)
		}
		if host == "" {
			return "", fmt.Errorf("flake %q names no configuration and the host name is empty", flake)
		}
		name = host
	}
	// Quoted like nixos-rebuild does, so a host name containing a dot stays one attribute.
	installable := fmt.Sprintf(`%s%snixosConfigurations.%q`, ref, flakeAttrSeparator, name)
	stdout, err := out.Output(ctx, repoDir, "nix",
		"--extra-experimental-features", "nix-command flakes",
		"eval", "--raw", installable,
		"--apply", SystemDrvApplyExpr)
	if err != nil {
		return "", fmt.Errorf("evaluate the system derivation of %s: %w", flake, err)
	}
	drv := strings.TrimSpace(string(stdout))
	if !filepath.IsAbs(drv) || !strings.HasSuffix(drv, drvSuffix) || strings.ContainsAny(drv, " \t\r\n") {
		return "", fmt.Errorf("evaluate the system derivation of %s: output %q is not a store derivation path", flake, drv)
	}
	return drv, nil
}
