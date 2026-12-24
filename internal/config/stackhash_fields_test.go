package config

import (
	"reflect"
	"testing"
)

// notHashed lists the Stack fields that stay out of ConfigHash so editing them never redeploys.
var notHashed = map[string]bool{
	"Name":        true, // identity, not config
	"Icon":        true,
	"Autosync":    true,
	"SelfHeal":    true,
	"Rollback":    true,
	"UpdateCheck": true,
	"DependsOn":   true,
	"Hooks":       true,
	"Rollout":     true,
	"Disabled":    true,
	"ConfigHash":  true, // the hash itself

	"DeviationCheck": true,
	"ReleaseNotes":   true,
}

func TestStackFields_AreHashedOrExplicitlyExcluded(t *testing.T) {
	hashed := map[string]bool{}
	for f := range reflect.TypeFor[stackDeployInputs]().Fields() {
		hashed[f.Name] = true
	}
	for f := range reflect.TypeFor[Stack]().Fields() {
		switch {
		case hashed[f.Name] && notHashed[f.Name]:
			t.Errorf("Stack.%s is both in stackDeployInputs and notHashed", f.Name)
		case !hashed[f.Name] && !notHashed[f.Name]:
			t.Errorf("Stack.%s is neither in stackDeployInputs nor notHashed: decide whether editing it should redeploy", f.Name)
		}
	}
}

func TestStackHash_DeviationCheckIsNotHashed(t *testing.T) {
	off := false
	plain := stackConfigHash(Stack{Name: "web"})

	if got := stackConfigHash(Stack{Name: "web", DeviationCheck: &off}); got != plain {
		t.Errorf("deviation_check changed the hash: %s != %s", got, plain)
	}
	if got := stackConfigHash(Stack{Name: "web", WatchDirs: []string{"/x"}}); got == plain {
		t.Error("a hashed field must change the hash, or this test proves nothing")
	}
}
