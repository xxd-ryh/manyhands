package internal

import (
	"fmt"
)

// TopoOrders returns task IDs in dependency order (Kahn's algorithm) and
// detects cycles. Independent tasks keep their declaration order so the
// scheduler can start them first.
func TopoOrders(tasks []Task) ([][]string, error) {
	byID := map[string]*Task{}
	for i := range tasks {
		byID[tasks[i].ID] = &tasks[i]
	}
	indeg := map[string]int{}
	dependents := map[string][]string{}
	for _, t := range tasks {
		indeg[t.ID] = len(t.Deps)
		for _, d := range t.Deps {
			dependents[d] = append(dependents[d], t.ID)
		}
	}

	var order [][]string
	ready := make([]string, 0)
	for _, t := range tasks { // declaration order = fair start order
		if indeg[t.ID] == 0 {
			ready = append(ready, t.ID)
		}
	}

	placed := 0
	for len(ready) > 0 {
		order = append(order, append([]string(nil), ready...))
		var next []string
		for _, id := range ready {
			placed++
			for _, dep := range dependents[id] {
				indeg[dep]--
				if indeg[dep] == 0 {
					next = append(next, dep)
				}
			}
		}
		ready = next
	}

	if placed != len(tasks) {
		cycle := findCycle(tasks, byID)
		return nil, fmt.Errorf("dependency cycle detected: %s", cycle)
	}
	return order, nil
}

func findCycle(tasks []Task, byID map[string]*Task) string {
	// walk from any node with remaining indegree
	color := map[string]int{}
	var walk func(id string) []string
	walk = func(id string) []string {
		color[id] = 1
		for _, d := range byID[id].Deps {
			switch color[d] {
			case 0:
				if c := walk(d); c != nil {
					return append([]string{id}, c...)
				}
			case 1:
				return []string{id, d}
			}
		}
		color[id] = 2
		return nil
	}
	for _, t := range tasks {
		if color[t.ID] == 0 {
			if c := walk(t.ID); c != nil {
				return fmt.Sprint(c)
			}
		}
	}
	return "unknown"
}
