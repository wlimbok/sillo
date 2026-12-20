package graph

import (
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/internal/slicesx"
)

type islandInfo struct {
	dock string
	// 当前 island 拥有的结构节点，包含 dock；keymaps 会纳入结构边界。
	// Structural nodes owned by this island, including the dock. Keymaps are part of the structural boundary.
	nodes map[string]struct{}
	// 当前 island 内沿 edgeOut 可执行到的节点；只用于判断是否真正到达 END。
	// Nodes reachable through edgeOut inside this island. Used only to decide whether END is actually reached.
	flowNodes map[string]struct{}
	// 当前 island 直接触发的子 docks。
	// Child docks triggered directly by this island.
	childDocks map[string]struct{}
}

// validateIslands 校验 main / background island 的静态边界，并返回运行时可复用的 dock island 索引。
// validateIslands checks the static boundaries of the main and background islands and returns the dock-island index reused at runtime.
// builder 只产出结构合法的 dock 元信息；frame 创建、等待和 runtime guard 留给运行时实现。
// The builder only produces structurally valid dock metadata. Frame creation, waiting, and runtime guards belong to the runtime.
func (b *Builder) validateIslands() (map[string]islandInfo, error) {
	root := b.buildIsland(START)
	if _, exist := root.flowNodes[END]; !exist {
		return nil, fmt.Errorf("main island has no path to %s", END)
	}
	islandsSet := map[string]islandInfo{}
	if err := b.validateIsland(root, nil, islandsSet); err != nil {
		return nil, err
	}
	return islandsSet, nil
}

// findRequiredCycle 在移除 condition-only 边和异步边后查找第一条环。
// findRequiredCycle finds the first cycle after condition-only edges and async edges are removed.
// 条件路由可能不选择对应边，因此包含 condition-only 边的环不是必然死循环；&| 仍含普通边，必须参与校验。异步边打开另一个 frame，不是当前 frame 的依赖。
// A conditional route may not select its edge, so a cycle that contains a condition-only edge is not a certain deadlock. An edge that also has an ordinary part must still be checked. An async edge opens another frame and is not a dependency of the current frame.
func (b *Builder) findRequiredCycle(names map[string]struct{}, adjacent func(node) map[string]int) []string {
	const (
		visiting = 1
		visited  = 2
	)
	states := map[string]int{}
	positions := map[string]int{}
	stack := make([]string, 0, len(names))
	var visit func(string) []string
	visit = func(name string) []string {
		states[name] = visiting
		positions[name] = len(stack)
		stack = append(stack, name)

		flags := adjacent(b.nodes[name])
		for _, next := range sortedKeys(flags) {
			if _, inIsland := names[next]; !inIsland {
				continue
			}
			if conditionOnly(flags[next]) {
				continue
			}
			switch states[next] {
			case visiting:
				cycle := append([]string{}, stack[positions[next]:]...)
				return append(cycle, next)
			case visited:
				continue
			}
			if cycle := visit(next); len(cycle) > 0 {
				return cycle
			}
		}

		stack = stack[:len(stack)-1]
		delete(positions, name)
		states[name] = visited
		return nil
	}

	// map 顺序不能决定错误内容；稳定起点和邻接顺序保证同一非法图返回同一条环。
	// Map order must not decide the error text. A stable start and adjacency order make one illegal graph report the same cycle.
	for _, name := range sortedKeys(names) {
		if states[name] != 0 {
			continue
		}
		if cycle := visit(name); len(cycle) > 0 {
			return cycle
		}
	}
	return nil
}

func (b *Builder) validateIslandLoops(islands map[string]islandInfo) error {
	for _, dock := range sortedKeys(islands) {
		island := islands[dock]
		if cycle := b.findRequiredCycle(island.nodes, b.sameFrameEdgeOut); len(cycle) > 0 {
			return fmt.Errorf("dead loop path: %s", strings.Join(cycle, fmt.Sprintf(" --%s-> ", flagSymbol[COMMONEDGE])))
		}

		// 依赖方向是 target <- source；edgeIn 与 keymap 必须先组合，避免漏掉显式数据依赖形成的环。异步边不参与。
		// Dependency direction is target <- source. edgeIn and keymap must be combined first so an explicit data dependency cannot hide a cycle. Async edges are not included.
		if cycle := b.findRequiredCycle(island.nodes, b.sameFrameDependencyFlags); len(cycle) > 0 {
			return fmt.Errorf("dead loop depend: %s", strings.Join(cycle, fmt.Sprintf(" <-%s-- ", flagSymbol[COMMONEDGE])))
		}
	}
	return nil
}

func (b *Builder) sameFrameEdgeOut(n node) map[string]int {
	out := make(map[string]int, len(n.edgeOut))
	for target, flag := range n.edgeOut {
		if asyncEdge(b.asyncBook, n.name, target) {
			continue
		}
		out[target] = flag
	}
	return out
}

func (b *Builder) sameFrameDependencyFlags(n node) map[string]int {
	flags := dependencyFlags(n)
	for source := range flags {
		if asyncEdge(b.asyncBook, source, n.name) {
			delete(flags, source)
		}
	}
	return flags
}

func (b *Builder) buildAsyncBook(islands map[string]islandInfo) (map[string][]string, error) {
	if len(b.asyncBook) == 0 {
		return nil, nil
	}
	asyncBook := make(map[string][]string, len(b.asyncBook))
	for from, targets := range b.asyncBook {
		if err := b.validateNodeRefs([]string{from}); err != nil {
			return nil, err
		}
		for _, target := range slicesx.SliceUnique(targets) {
			if err := b.validateNodeRefs([]string{target}); err != nil {
				return nil, err
			}
			if !b.nodes[target].dock {
				return nil, fmt.Errorf("async edge target must be dock: %s -> %s", from, target)
			}
			if _, exist := b.nodes[target].edgeIn[from]; !exist {
				return nil, fmt.Errorf("async edge missing edge: %s -> %s", from, target)
			}
			if _, exist := islands[target]; !exist {
				return nil, fmt.Errorf("async edge target dock island not found: %s", target)
			}
			asyncBook[from] = append(asyncBook[from], target)
		}
	}
	return asyncBook, nil
}

func (b *Builder) validateIsland(info islandInfo, ancestors []islandInfo, islandsSet map[string]islandInfo) error {
	b.expandIslandDependencies(&info, ancestors)
	if islandsSet != nil {
		islandsSet[info.dock] = info
	}
	if info.dock != START {
		// 子 island 不能把祖先 dock 当成 child dock 重新触发，也不能和祖先共享结构节点。
		// A child island cannot retrigger an ancestor dock as its own child dock, and it cannot share structural nodes with an ancestor.
		for _, ancestor := range ancestors {
			if _, exist := info.childDocks[ancestor.dock]; exist {
				return fmt.Errorf("dock island %s flows back to ancestor island dock %s", info.dock, ancestor.dock)
			}
			for name := range info.nodes {
				if _, exist := ancestor.nodes[name]; exist {
					return fmt.Errorf("dock island %s intersects ancestor island %s at node %s", info.dock, ancestor.dock, name)
				}
			}
		}
		// dock 入口可以被任意外部边触发；触发 payload 会固定到 child frame 的 Trigger 里。
		// A dock entry can be triggered by any external edge. The trigger payload is fixed on the child frame's Trigger.
		// 只有没有实际 edge 支撑的外部 keymap 才算纯 # 依赖，会让 dock 偷读外部 frame output。
		// Only an external keymap with no real edge is a pure hash dependency, and it would let a dock read another frame's output.
		for source := range b.nodes[info.dock].kmaps {
			if _, sameIsland := info.nodes[source]; sameIsland {
				continue
			}
			if _, hasTriggerEdge := b.nodes[info.dock].edgeIn[source]; hasTriggerEdge {
				continue
			}
			return fmt.Errorf("dock island %s has pure external keymap from %s", info.dock, source)
		}
	}
	ancestorNodes := map[string]struct{}{}
	for _, ancestor := range ancestors {
		for name := range ancestor.nodes {
			ancestorNodes[name] = struct{}{}
		}
	}

	// # 会在 target 构建 input 时反向点火 source，所以和 edgeIn 一样必须遵守 island 边界。
	// A hash dependency reverse-fires its source while building the target input, so it must obey island boundaries just like edgeIn.
	for name := range info.nodes {
		if name == info.dock {
			continue
		}
		for source := range b.nodes[name].edgeIn {
			if _, sameIsland := info.nodes[source]; sameIsland {
				continue
			}
			if b.nodes[source].dock {
				if _, ancestor := ancestorNodes[source]; !ancestor && info.dock != START {
					continue
				}
			}
			return fmt.Errorf("dock island %s node %s depends on outside node %s", info.dock, name, source)
		}
		for source := range b.nodes[name].kmaps {
			if _, sameIsland := info.nodes[source]; sameIsland {
				continue
			}
			return fmt.Errorf("dock island %s node %s depends on outside node %s", info.dock, name, source)
		}
	}

	for childDock := range info.childDocks {
		child := b.buildIsland(childDock)
		if _, exist := child.flowNodes[END]; exist {
			return fmt.Errorf("dock island %s reaches %s", child.dock, END)
		}
		if err := b.validateIsland(child, append(ancestors, info), islandsSet); err != nil {
			return err
		}
	}
	return nil
}

func (b *Builder) expandIslandDependencies(info *islandInfo, ancestors []islandInfo) {
	ancestorNodes := map[string]struct{}{}
	for _, ancestor := range ancestors {
		for name := range ancestor.nodes {
			ancestorNodes[name] = struct{}{}
		}
	}
	canAdd := func(source string) bool {
		if _, exists := ancestorNodes[source]; exists {
			return false
		}
		if node, exists := b.nodes[source]; exists && node.dock && source != info.dock {
			return false
		}
		return true
	}
	queue := sortedKeys(info.nodes)
	processed := map[string]struct{}{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, exists := processed[name]; exists {
			continue
		}
		processed[name] = struct{}{}
		if name == info.dock {
			continue
		}
		deps := dependencyFlags(b.nodes[name])
		for _, source := range sortedKeys(deps) {
			if _, exists := info.nodes[source]; exists {
				queue = append(queue, source)
				continue
			}
			if !canAdd(source) {
				continue
			}
			info.nodes[source] = struct{}{}
			queue = append(queue, source)
		}
	}
}

func (b *Builder) buildIsland(dock string) islandInfo {
	info := islandInfo{
		dock:       dock,
		nodes:      map[string]struct{}{},
		flowNodes:  map[string]struct{}{},
		childDocks: map[string]struct{}{},
	}
	visited := map[string]struct{}{}
	var walkFlow func(string)
	walkFlow = func(name string) {
		if _, exist := visited[name]; exist {
			return
		}
		visited[name] = struct{}{}
		info.nodes[name] = struct{}{}
		info.flowNodes[name] = struct{}{}
		for target := range b.nodes[name].edgeOut {
			if target == dock {
				continue
			}
			if b.nodes[target].dock {
				info.childDocks[target] = struct{}{}
				continue
			}
			walkFlow(target)
		}
		for target, node := range b.nodes {
			if _, exists := node.kmaps[name]; exists && node.dock && target != dock {
				info.childDocks[target] = struct{}{}
			}
		}
	}
	walkFlow(dock)
	return info
}
