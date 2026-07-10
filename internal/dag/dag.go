// Package dag assigns layered-layout depths to a dependency graph: each node's
// layer is the length of the longest dependency path from a root, so nodes with
// no dependencies sit in layer 0 and dependents grow rightward.
package dag

// Layers returns, for every id, the length of the longest dependency path from
// a root, following depsOut (upstream) edges. ids are walked in slice order —
// callers pass a deterministic order, because with reference cycles the result
// depends on which node is walked first and layouts must not flap between
// reloads. depsOut may return ids outside the walked set; unknown ids are
// ignored — never walked, never in the result. Cycles are guarded: revisiting
// a node already on the current walk contributes 0.
func Layers(ids []string, depsOut func(id string) []string) map[string]int {
	known := make(map[string]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	memo := map[string]int{}
	var layer func(id string, stack map[string]bool) int
	layer = func(id string, stack map[string]bool) int {
		if v, ok := memo[id]; ok {
			return v
		}
		if stack[id] {
			return 0 // cycle guard
		}
		stack[id] = true
		max := -1
		for _, up := range depsOut(id) {
			if !known[up] {
				continue // unknown reference: ignored by contract
			}
			if l := layer(up, stack); l > max {
				max = l
			}
		}
		delete(stack, id)
		res := max + 1
		memo[id] = res
		return res
	}
	for _, id := range ids {
		layer(id, map[string]bool{})
	}
	return memo
}
