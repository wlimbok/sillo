package graph

import (
	"fmt"
	"maps"
	"slices"

	"github.com/wlimbok/sillo/internal/objects"
)

// from,to,flag
// from, to, flag.
type edge objects.KVS[[2]string, int]

var (
	flagSymbol = map[int]string{
		1:  "&",
		2:  "|",
		3:  "&|",
		10: "#",
		11: "&#",
		12: "|#",
		13: "&|#",
	}
)

type view struct {
	Location string
	Paths    [][]edge
	// [0:parent 1:flag],name
	// [0:parent 1:flag], name.
	Stack [][]objects.KVS[[2]int, string]
}

func conditionOnly(flag int) bool {
	edgeFlag := flag % 10
	return edgeFlag&CONDITIONEDGE != 0 && edgeFlag&COMMONEDGE == 0
}

// asyncEdge 表示 from 到 to 会打开另一个 frame，不参与当前 frame 的依赖和环。
// asyncEdge reports that from -> to opens another frame and is not part of the current frame's dependencies or cycles.
func asyncEdge(book map[string][]string, from, to string) bool {
	return slices.Contains(book[from], to)
}

// dependencyFlags 组合节点的普通入边与显式 keymap 依赖，供依赖 trace 和 Builder 校验使用。
// dependencyFlags combines a node's ordinary incoming edges and explicit keymap dependencies for dependency trace and Builder checks.
// 十位标记 keymap，个位保留 edge 类型，使 condition-only 判断与调度输入语义保持一致。
// The tens digit marks a keymap and the ones digit keeps the edge type, so condition-only checks match scheduling input semantics.
func dependencyFlags(n node) map[string]int {
	flags := map[string]int{}
	maps.Copy(flags, n.edgeIn)
	for source := range n.kmaps {
		flags[source] += 10
	}
	return flags
}

func print(nodes map[string]node, title string) {
	l := len(title) + 52
	fmt.Printf("\n====================    < %s >    ====================\n\n", title)
	if nodes != nil {
		name := func(n string) string {
			if nodes[n].dock {
				return n + "(dock)"
			}
			return n
		}
		for _, vw := range traceFlow(nodes) {
			for _, path := range vw.Paths {
				for i, e := range path {
					if i == 0 {
						fmt.Printf("%s", name(e.Key[0]))
					}
					if e.Key[1] != "" {
						fmt.Printf(" --%s-> %s", flagSymbol[e.Val], name(e.Key[1]))
					}
				}
				fmt.Printf("\n")
			}
		}
		fmt.Printf("\n")
		for i := 0; i < l; i++ {
			fmt.Printf("-")
		}
		fmt.Printf("\n\n")
		for _, vw := range traceDepend(nodes) {
			for _, path := range vw.Paths {
				for i, e := range path {
					if i == 0 {
						fmt.Printf("%s", name(e.Key[0]))
					}
					if e.Key[1] != "" {
						fmt.Printf(" <-%s-- %s", flagSymbol[e.Val], name(e.Key[1]))
					}
				}
				fmt.Printf("\n")
			}
		}
	}
	fmt.Printf("\n")
	for i := 0; i < l; i++ {
		fmt.Printf("=")
	}
	fmt.Printf("\n\n")
}

// traceFlow 展开完整执行路径，仅供 Print 诊断；调度和校验不得依赖可能指数增长的路径集合。
// traceFlow expands complete execution paths for Print diagnostics only. Scheduling and validation must not depend on a path set that can grow exponentially.
func traceFlow(nodes map[string]node, specify ...string) []view {
	vws := []view{}
	for _, n := range nodes {
		if (len(specify) == 0 && len(n.edgeIn) == 0) ||
			(len(specify) != 0 && slices.Contains(specify, n.name)) {
			// stack 按层保存搜索前沿；Key[0] 指向上一层父节点下标，Key[1] 是边类型。
			// stack stores the search frontier by layer. Key[0] points at the parent index in the previous layer, and Key[1] is the edge type.
			stack := [][]objects.KVS[[2]int, string]{{{Key: [2]int{-1, -1}, Val: n.name}}}
			for {
				goon := false
				// cache 收集下一层，循环结束后作为新的前沿压入 stack。
				// cache collects the next layer and is pushed onto stack as the new frontier after the loop.
				cache := []objects.KVS[[2]int, string]{}
				for i, e := range stack[len(stack)-1] {
					if e.Val == "" {
						cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i, -1}, Val: ""})
					} else {
						hasNext := false
						for k, v := range nodes[e.Val].edgeOut {
							hasNext = true
							var exist bool
							_i := len(stack) - 1
							parent := e
							// 沿父下标检查候选 target 是否已经在当前路径上；自边会保留一跳后停止展开。
							// Parent indexes are followed to check whether a candidate target is already on the current path. A self-edge keeps one hop and then stops expanding.
							for parent.Key[0] != -1 {
								if parent.Val == k && stack[_i-1][parent.Key[0]].Val == e.Val {
									exist = true
									break
								}
								parent = stack[_i-1][parent.Key[0]]
								_i--
							}
							if exist {
								continue
							}
							cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i, v}, Val: k})
							goon = true
						}
						if !hasNext || !goon {
							cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i, -1}, Val: ""})
						}
					}
				}
				if goon {
					stack = append(stack, cache)
				} else {
					vw := view{Location: n.name, Stack: stack}
					if len(stack) == 1 {
						vw.Paths = append(vw.Paths, []edge{{Key: [2]string{stack[0][0].Val}, Val: -1}})
					} else {
						for _, e := range stack[len(stack)-1] {
							path := []edge{}
							parent := e
							i := len(stack) - 1
							// 从叶子节点沿父下标回溯，恢复一条从起点到叶子的 path。
							// Follow parent indexes from a leaf to restore one path from the start to that leaf.
							for parent.Key[0] != -1 {
								if parent.Val != "" {
									path = append([]edge{{Key: [2]string{stack[i-1][parent.Key[0]].Val, parent.Val}, Val: parent.Key[1]}}, path...)
								}
								parent = stack[i-1][parent.Key[0]]
								i--
							}
							vw.Paths = append(vw.Paths, path)
						}
					}
					vws = append(vws, vw)
					break
				}
			}
		}
	}
	return vws
}

// traceDepend 展开每个节点的完整依赖路径，仅供 Print 诊断；必要依赖计算使用线性图遍历。
// traceDepend expands each node's complete dependency path for Print diagnostics only. Required-dependency calculation uses a linear graph walk.
func traceDepend(nodes map[string]node, specify ...string) []view {
	vws := []view{}
	for _, n := range nodes {
		if len(specify) == 0 || slices.Contains(specify, n.name) {
			// stack 按层保存依赖搜索前沿；Key[0] 指向上一层父节点下标，Key[1] 是依赖类型。
			// stack stores the dependency-search frontier by layer. Key[0] points at the parent index in the previous layer, and Key[1] is the dependency type.
			stack := [][]objects.KVS[[2]int, string]{{{Key: [2]int{-1, -1}, Val: n.name}}}
			for {
				goon := false
				// cache 收集下一层依赖，循环结束后作为新的前沿压入 stack。
				// cache collects the next dependency layer and is pushed onto stack as the new frontier after the loop.
				cache := []objects.KVS[[2]int, string]{}
				for i, e := range stack[len(stack)-1] {
					if e.Val == "" {
						cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i}, Val: ""})
					} else {
						var exist bool
						_i := len(stack) - 1
						parent := e
						// 当前依赖链已经回到自己时停止展开，防止递归依赖无限追溯。
						// Expansion stops when the current dependency chain returns to itself, so recursive dependencies are not traced forever.
						for {
							if _i != len(stack)-1 && parent.Val == e.Val {
								exist = true
								break
							} else if _i == 0 {
								break
							}
							parent = stack[_i-1][parent.Key[0]]
							_i--
						}
						if exist {
							cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i}, Val: ""})
							continue
						}
						// dependencyFlags 保留 edge/keymap 的组合标记，Print 无需在路径展开时再次维护索引。
						// dependencyFlags keeps the combined edge and keymap mark, so Print does not maintain the index again while expanding a path.
						flags := dependencyFlags(nodes[e.Val])
						for source, flag := range flags {
							cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i, flag}, Val: source})
							goon = true
						}
						if len(flags) == 0 {
							cache = append(cache, objects.KVS[[2]int, string]{Key: [2]int{i}, Val: ""})
						}
					}
				}
				if goon {
					stack = append(stack, cache)
				} else {
					vw := view{Location: n.name, Stack: stack}
					if len(stack) == 1 {
						vw.Paths = append(vw.Paths, []edge{{Key: [2]string{stack[0][0].Val}, Val: -1}})
					} else {
						for _, e := range stack[len(stack)-1] {
							path := []edge{}
							parent := e
							i := len(stack) - 1
							// 从叶子依赖沿父下标回溯，恢复一条依赖 path。
							// Follow parent indexes from a leaf dependency to restore one dependency path.
							for parent.Key[0] != -1 {
								if parent.Val != "" {
									path = append([]edge{{Key: [2]string{stack[i-1][parent.Key[0]].Val, parent.Val}, Val: parent.Key[1]}}, path...)
								}
								parent = stack[i-1][parent.Key[0]]
								i--
							}
							vw.Paths = append(vw.Paths, path)
						}
					}
					vws = append(vws, vw)
					break
				}
			}
		}
	}
	return vws
}
