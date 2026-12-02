package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// renamedKeys maps retired keys to their replacements so the refusal names the new key; the names are unique across levels.
var renamedKeys = map[string]string{
	"working_dir":                  "project_directory",                    // ADR-0045
	"health_check":                 "deploy_health_check",                  // ADR-0047
	"health_poll_interval_seconds": "runtime_health_poll_interval_seconds", // ADR-0047
}

// checkRenamedKeys reports the first retired key in the document, naming its replacement.
func checkRenamedKeys(node *yaml.Node) error {
	switch node.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, child := range node.Content {
			if err := checkRenamedKeys(child); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		// Mapping content alternates key, value, key, value, …
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if replacement, renamed := renamedKeys[key.Value]; renamed {
				return fmt.Errorf("config key %q (line %d) was renamed to %q — rename the key; its meaning is unchanged", key.Value, key.Line, replacement)
			}
			if err := checkRenamedKeys(value); err != nil {
				return err
			}
		}
	}
	return nil
}
