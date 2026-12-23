package health

import (
	"bytes"
	"cmp"
	"context"
	"slices"
)

// Inspect reads what the given containers are in one docker call; Image stays empty, as only the listing has it.
func Inspect(ctx context.Context, out Outputter, ids []string) ([]Container, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	byDir, err := inspectContainers(ctx, out, ids, nil)
	if err != nil {
		return nil, err
	}
	var containers []Container
	for _, lines := range byDir {
		containers = append(containers, containersOf(lines)...)
	}
	slices.SortFunc(containers, func(a, b Container) int { return cmp.Compare(a.Name, b.Name) })
	return containers, nil
}

// inspectContainers runs the batched inspect; only one that failed and printed nothing is an error.
func inspectContainers(ctx context.Context, out Outputter, ids []string, listing map[string]listed) (map[string][]psLine, error) {
	printed, err := out.Output(ctx, "", "docker", append(slices.Clip(inspectArgs), ids...)...)
	if err != nil && len(bytes.TrimSpace(printed)) == 0 {
		return nil, err
	}
	return parseInspect(printed, listing)
}
