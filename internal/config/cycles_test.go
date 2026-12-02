package config

import (
	"slices"
	"testing"
)

// TestCyclicStacks checks that the host config and discovery agree on which stacks are cyclic.
func TestCyclicStacks(t *testing.T) {
	tests := []struct {
		name   string
		stacks []Stack
		want   []string
	}{
		{
			name:   "a resolvable chain has no cycle",
			stacks: []Stack{{Name: "db"}, {Name: "api", DependsOn: []string{"db"}}, {Name: "web", DependsOn: []string{"api"}}},
		},
		{
			name:   "two stacks depending on each other are both stuck",
			stacks: []Stack{{Name: "a", DependsOn: []string{"b"}}, {Name: "b", DependsOn: []string{"a"}}},
			want:   []string{"a", "b"},
		},
		{
			name:   "a stack depending on itself is stuck",
			stacks: []Stack{{Name: "a", DependsOn: []string{"a"}}},
			want:   []string{"a"},
		},
		{
			name: "a dependent of a cycle is stuck with it",
			stacks: []Stack{
				{Name: "a", DependsOn: []string{"b"}},
				{Name: "b", DependsOn: []string{"a"}},
				{Name: "web", DependsOn: []string{"a"}},
			},
			want: []string{"a", "b", "web"},
		},
		{
			// Discovery drops a broken stack first; its dependents must not read as cyclic.
			name:   "a dependency outside the set does not make a stack cyclic",
			stacks: []Stack{{Name: "web", DependsOn: []string{"gone"}}},
		},
		{
			name:   "the report keeps config order",
			stacks: []Stack{{Name: "z", DependsOn: []string{"y"}}, {Name: "y", DependsOn: []string{"z"}}},
			want:   []string{"z", "y"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cyclicStacks(tt.stacks)
			if !slices.Equal(got, tt.want) {
				t.Errorf("cyclicStacks = %v, want %v", got, tt.want)
			}
		})
	}
}
