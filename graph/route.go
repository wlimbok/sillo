package graph

import (
	"maps"
	"slices"
)

func CloneRouteBranches(branches map[string][]Route) map[string][]Route {
	if branches == nil {
		return nil
	}
	cloned := make(map[string][]Route, len(branches))
	for branch, routes := range branches {
		cloned[branch] = CloneRoutes(routes)
	}
	return cloned
}

func CloneRoutes(routes []Route) []Route {
	if routes == nil {
		return nil
	}
	cloned := make([]Route, len(routes))
	for i, route := range routes {
		cloned[i] = Route{
			Target:  route.Target,
			Payload: maps.Clone(route.Payload),
			As:      route.As,
			Await:   slices.Clone(route.Await),
		}
	}
	return cloned
}
