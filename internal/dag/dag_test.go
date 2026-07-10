package dag

import (
	"reflect"
	"testing"
)

// deps builds a depsOut func from an adjacency map; ids absent from the map
// have no dependencies.
func deps(adj map[string][]string) func(string) []string {
	return func(id string) []string { return adj[id] }
}

func TestLayersChain(t *testing.T) {
	got := Layers([]string{"a", "b", "c"}, deps(map[string][]string{
		"b": {"a"},
		"c": {"b"},
	}))
	want := map[string]int{"a": 0, "b": 1, "c": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("chain: got %v, want %v", got, want)
	}
}

func TestLayersDiamondUsesLongestPath(t *testing.T) {
	// d depends on both a (short path) and c (long path a->b->c): layer 3.
	got := Layers([]string{"a", "b", "c", "d"}, deps(map[string][]string{
		"b": {"a"},
		"c": {"b"},
		"d": {"a", "c"},
	}))
	want := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diamond: got %v, want %v", got, want)
	}
}

func TestLayersRootsOnly(t *testing.T) {
	got := Layers([]string{"x", "y"}, deps(nil))
	want := map[string]int{"x": 0, "y": 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("roots: got %v, want %v", got, want)
	}
}

// TestLayersCycleDeterministic pins the cycle-guard semantics: the node walked
// first sees the cycle back-edge contribute 0, so walk order decides layers —
// which is exactly why callers must pass ids in a deterministic order.
func TestLayersCycleDeterministic(t *testing.T) {
	adj := map[string][]string{"a": {"b"}, "b": {"a"}}
	got := Layers([]string{"a", "b"}, deps(adj))
	want := map[string]int{"a": 2, "b": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cycle a-first: got %v, want %v", got, want)
	}
	got = Layers([]string{"b", "a"}, deps(adj))
	want = map[string]int{"a": 1, "b": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cycle b-first: got %v, want %v", got, want)
	}
}

// TestLayersIgnoresUnknownDeps pins the contract that depsOut may return ids
// outside the walked set: they must never be walked (a caller's depsOut may
// only be defined over known ids) and must not appear in the result.
func TestLayersIgnoresUnknownDeps(t *testing.T) {
	got := Layers([]string{"a", "b"}, func(id string) []string {
		switch id {
		case "a":
			return nil
		case "b":
			return []string{"a", "ghost"}
		}
		t.Fatalf("depsOut called with unknown id %q", id)
		return nil
	})
	want := map[string]int{"a": 0, "b": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown deps: got %v, want %v", got, want)
	}
}

func TestLayersMemoSharedAcrossRoots(t *testing.T) {
	// Two consumers of the same chain must agree on the shared prefix.
	got := Layers([]string{"c1", "c2", "b", "a"}, deps(map[string][]string{
		"c1": {"b"},
		"c2": {"b"},
		"b":  {"a"},
	}))
	want := map[string]int{"a": 0, "b": 1, "c1": 2, "c2": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shared: got %v, want %v", got, want)
	}
}
