package graph

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

type graphShape struct {
	Nodes     []graphNodeShape
	AsyncBook []graphTargetsShape
}

type graphNodeShape struct {
	Name        string
	Local       string
	Actor       string
	Dock        bool
	Router      bool
	Edges       []graphEdgeShape
	Keymaps     []graphKeymapShape
	Retry       *RetryPolicy
	MaxDuration *time.Duration
	ChildHash   string
}

type graphEdgeShape struct {
	Target string
	Flag   int
}

type graphKeymapShape struct {
	Source  string
	Entries []graphKeymapEntryShape
}

type graphKeymapEntryShape struct {
	SourceKey string
	TargetKey string
}

type graphTargetsShape struct {
	Source  string
	Targets []string
}

// buildGraphHash只描述Graph的稳定结构；函数实现变化由调用方更换graph id。
// buildGraphHash describes only the stable Graph structure. A function implementation change is represented by the caller changing the graph id.
func buildGraphHash(graph *Graph) (string, error) {
	if graph == nil {
		return "", fmt.Errorf("graph is nil")
	}
	shape := graphShape{}
	for _, name := range sortedKeys(graph.nodes) {
		node := graph.nodes[name]
		nodeShape := graphNodeShape{
			Name:        name,
			Local:       node.local,
			Actor:       fmt.Sprintf("%T", node.actor),
			Dock:        node.dock,
			Router:      node.router != nil,
			Retry:       graph.retryPolicy(name),
			MaxDuration: graph.policies[name].MaxDuration,
		}
		if child, ok := node.actor.(*Graph); ok && child != nil {
			nodeShape.ChildHash = child.hash
			if nodeShape.ChildHash == "" {
				var err error
				nodeShape.ChildHash, err = buildGraphHash(child)
				if err != nil {
					return "", err
				}
			}
		}
		for _, target := range sortedKeys(node.edgeOut) {
			nodeShape.Edges = append(nodeShape.Edges, graphEdgeShape{Target: target, Flag: node.edgeOut[target]})
		}
		for _, source := range sortedKeys(node.kmaps) {
			keymap := graphKeymapShape{Source: source}
			for _, sourceKey := range sortedKeys(node.kmaps[source]) {
				keymap.Entries = append(keymap.Entries, graphKeymapEntryShape{
					SourceKey: sourceKey,
					TargetKey: node.kmaps[source][sourceKey],
				})
			}
			nodeShape.Keymaps = append(nodeShape.Keymaps, keymap)
		}
		shape.Nodes = append(shape.Nodes, nodeShape)
	}
	for _, source := range sortedKeys(graph.asyncBook) {
		targets := slices.Clone(graph.asyncBook[source])
		slices.Sort(targets)
		shape.AsyncBook = append(shape.AsyncBook, graphTargetsShape{Source: source, Targets: targets})
	}
	data, err := json.Marshal(shape)
	if err != nil {
		return "", fmt.Errorf("encode graph shape: %w", err)
	}
	hash := sha256.Sum256(data)
	return fmt.Sprintf("%x", hash), nil
}
