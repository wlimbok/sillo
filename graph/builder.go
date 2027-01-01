package graph

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/wlimbok/sillo/internal/utils"
)

const nodeNameIllegalChars = "\"\\'.#$@^%*&(){}[]|;:<>,?`~ "

type Builder struct {
	nodes       map[string]node
	edges       []edgeConfig
	keymaps     []keymapConfig
	entry       string
	entryKeymap map[string]string
	exit        string
	exitKeymap  map[string]string
	asyncBook   map[string][]string
	policy      Policy
	policies    map[string]NodePolicy
	err         error
}

type edgeConfig struct {
	from string
	to   string
	flag int
}

type keymapConfig struct {
	from   string
	to     string
	keymap map[string]string
}

// AddActor 添加 Actor 形态节点；node 为 nil 时透传输入，Dock 表示该节点可作为独立工作域接入口。
// AddActor adds an Actor node. A nil node passes input through. Dock marks the node as an entry of its own work domain.
func (b *Builder) AddActor(name string, node Actor, options *NodeOptions) *Builder {
	return b.addNode(name, node, nil, options)
}

// AddResource 添加运行时资源节点；节点input用于首次加载及checkpoint恢复重建，成功后输出Resource声明的key字段。
// AddResource adds a runtime resource node. Its input loads the resource the first time and rebuilds it when resuming a checkpoint. On success it outputs the key declared by the Resource.
func (b *Builder) AddResource(name string, resource Resource, options *NodeOptions) *Builder {
	if b.err != nil {
		return b
	}
	if resource == nil {
		b.err = fmt.Errorf("nil resource: %s", name)
		return b
	}
	return b.addNode(name, resource, nil, options)
}

// AddFuncResource 添加 ResourceFunc 形态的运行时资源节点。
// AddFuncResource adds a runtime resource node backed by a ResourceFunc.
func (b *Builder) AddFuncResource(name string, fn ResourceFunc, options *NodeOptions) *Builder {
	if b.err != nil {
		return b
	}
	if fn == nil {
		b.err = fmt.Errorf("nil resource func: %s", name)
		return b
	}
	return b.addNode(name, fn, nil, options)
}

// AddRouter 添加 Router 形态节点；router 为 nil 时透传输入，Dock 表示该节点可作为独立工作域接入口。
// AddRouter adds a Router node. A nil router passes input through. Dock marks the node as an entry of its own work domain.
func (b *Builder) AddRouter(name string, router Router, options *NodeOptions) *Builder {
	return b.addNode(name, nil, router, options)
}

// AddGraphActor 添加子图节点；factory 返回 nil graph 时透传输入，Dock 语义与普通节点一致。
// AddGraphActor adds a subgraph node. A factory that returns a nil graph passes input through. Dock has the same meaning as on an ordinary node.
func (b *Builder) AddGraphActor(name string, factory GraphFactory, options *NodeOptions) *Builder {
	if b.err != nil {
		return b
	}
	if factory == nil {
		b.err = fmt.Errorf("nil graph factory: %s", name)
		return b
	}
	graph, err := factory()
	if err != nil {
		b.err = err
		return b
	}
	return b.addNode(name, graph, nil, options)
}

// AddFuncActor 添加 ActorFunc 形态节点；fn 为 nil 时透传输入，Dock 语义与 Actor/Graph 共用同一个内部 node 字段。
// AddFuncActor adds an ActorFunc node. A nil function passes input through. Dock uses the same internal node field as Actor and Graph nodes.
func (b *Builder) AddFuncActor(name string, fn ActorFunc, options *NodeOptions) *Builder {
	return b.addNode(name, fn, nil, options)
}

// AddFuncRouter 添加 RouterFunc 形态节点；fn 为 nil 时透传输入，Dock 语义与 Actor/Graph 共用同一个内部 node 字段。
// AddFuncRouter adds a RouterFunc node. A nil function passes input through. Dock uses the same internal node field as Actor and Graph nodes.
func (b *Builder) AddFuncRouter(name string, fn RouterFunc, options *NodeOptions) *Builder {
	return b.addNode(name, nil, fn, options)
}

func (b *Builder) SetEntry(name string, keymap map[string]string) *Builder {
	if b.err != nil {
		return b
	}
	if name == "" {
		b.err = fmt.Errorf("entry cannot be empty")
		return b
	}
	if b.entry != "" {
		b.err = fmt.Errorf("entry already set: %s", b.entry)
		return b
	}
	if err := b.validatePublicNodeRefNames([]string{name}); err != nil {
		b.err = err
		return b
	}
	b.entry = name
	b.entryKeymap = maps.Clone(keymap)
	return b
}

func (b *Builder) SetExit(name string, keymap map[string]string) *Builder {
	if b.err != nil {
		return b
	}
	if name == "" {
		b.err = fmt.Errorf("exit cannot be empty")
		return b
	}
	if b.exit != "" {
		b.err = fmt.Errorf("exit already set: %s", b.exit)
		return b
	}
	if err := b.validatePublicNodeRefNames([]string{name}); err != nil {
		b.err = err
		return b
	}
	b.exit = name
	b.exitKeymap = maps.Clone(keymap)
	return b
}

func routeTargets(routes []Route) []string {
	targets := make([]string, 0, len(routes))
	seen := map[string]struct{}{}
	for _, route := range routes {
		if _, exists := seen[route.Target]; exists {
			continue
		}
		seen[route.Target] = struct{}{}
		targets = append(targets, route.Target)
	}
	return targets
}

// SetPolicy 设置当前Graph的执行策略。
// SetPolicy sets the execution policy of the Graph being built.
func (b *Builder) SetPolicy(policy Policy) *Builder {
	if b.err != nil {
		return b
	}
	if policy.Retry != nil {
		if err := validateRetryPolicy(*policy.Retry); err != nil {
			b.err = fmt.Errorf("invalid graph retry policy: %w", err)
			return b
		}
		retry := *policy.Retry
		policy.Retry = &retry
	}
	b.policy = policy
	return b
}

// SetAsyncBook 设置 source 到 dock targets 的完整异步触发表。
// SetAsyncBook replaces the async trigger table from one source to dock targets.
// 默认 dock child frame 会进入父 frame await barrier；设置后对应 source -> target 命令创建的 child frame 不阻塞父 frame 继续调度。
// A dock child frame joins the parent frame's await barrier by default. After this table is set, a child frame created by a matching source-to-target command does not block the parent.
func (b *Builder) SetAsyncBook(asyncBook map[string][]string) *Builder {
	for source, targets := range asyncBook {
		if err := b.validatePublicNodeRefNames(append([]string{source}, targets...)); err != nil {
			b.err = err
			return b
		}
	}
	b.asyncBook = asyncBook
	return b
}

// AddAsync 追加 source 到 dock targets 的异步触发关系。
// AddAsync appends async trigger relations from one source to dock targets.
// 默认不追加任何异步触发；调用后等价于增量维护 asyncBook，同一 source 的重复 target 会在 Build 时去重。
// Nothing is async by default. This incrementally maintains asyncBook, and duplicate targets of the same source are deduplicated at Build.
func (b *Builder) AddAsync(from string, targets []string) *Builder {
	if len(targets) == 0 {
		return b
	}
	if err := b.validatePublicNodeRefNames(append([]string{from}, targets...)); err != nil {
		b.err = err
		return b
	}
	if b.asyncBook == nil {
		b.asyncBook = make(map[string][]string)
	}
	b.asyncBook[from] = append(b.asyncBook[from], targets...)
	return b
}

func (b *Builder) Print() *Builder {
	print(b.nodes, "builder print")
	return b
}

func (b *Builder) Build(id ...string) (graph *Graph, err error) {
	if b.err != nil {
		err = b.err
		return
	}
	if b.materializeTerminals(); b.err != nil {
		return nil, b.err
	}
	if b.finalizeEdges(); b.err != nil {
		return nil, b.err
	}
	if b.finalizeKeymaps(); b.err != nil {
		return nil, b.err
	}
	if err = utils.Require(len(b.nodes) > 0 && len(b.nodes[START].edgeOut) > 0, "entrypoint not found"); err != nil {
		return
	}
	if err = b.validateMutexNodes(); err != nil {
		return
	}
	islands, err := b.validateIslands()
	if err != nil {
		return
	}
	if err = b.validateIslandLoops(islands); err != nil {
		return
	}
	asyncBook, err := b.buildAsyncBook(islands)
	if err != nil {
		return
	}
	nodes := map[string]node{}
	for k, v := range b.nodes {
		n := node{
			name:    v.name,
			local:   v.local,
			actor:   v.actor,
			dock:    v.dock,
			router:  v.router,
			exec:    b.buildExecutor(v.actor, v.router),
			edgeIn:  maps.Clone(v.edgeIn),
			edgeOut: maps.Clone(v.edgeOut),
		}
		d := map[string]map[string]string{}
		for _k, _v := range v.kmaps {
			d[_k] = maps.Clone(_v)
		}
		n.kmaps = d
		nodes[k] = n
	}
	policies := make(map[string]NodePolicy, len(b.policies))
	for name, policy := range b.policies {
		switch retry := policy.Retry.(type) {
		case bool:
			if retry && b.policy.Retry == nil {
				return nil, fmt.Errorf("node %s enables graph retry without graph retry policy", name)
			}
		case *RetryPolicy:
			cloned := *retry
			policy.Retry = &cloned
		}
		policies[name] = policy
	}
	policy := b.policy
	if policy.Retry != nil {
		retry := *policy.Retry
		policy.Retry = &retry
	}
	graph = &Graph{
		nodes:     nodes,
		asyncBook: asyncBook,
		islands:   islands,
		policy:    policy,
		policies:  policies,
	}
	if len(id) > 0 {
		graph.id = id[0]
	}
	graph.hash, err = buildGraphHash(graph)
	if err != nil {
		return nil, fmt.Errorf("build graph hash: %w", err)
	}
	return
}

func (b *Builder) init() {
	if b.nodes == nil {
		b.nodes = map[string]node{
			START: {name: START, dock: true, actor: ActorFunc(startFn)},
			END:   {name: END, actor: ActorFunc(endFn)},
		}
	}
}

func (b *Builder) validateNodeName(name string) error {
	if err := utils.Requiref(
		!slices.Contains([]string{START, END, SysName, SlotName, ShareName, BufferName, RackName, ""}, name),
		"invalid node name : '%s'", name); err != nil {
		return err
	}
	if err := utils.Requiref(func() bool {
		_, exist := b.nodes[name]
		return !exist
	}(), "invalid node name : '%s' already exist", name); err != nil {
		return err
	}
	if err := utils.Requiref(!strings.ContainsAny(name, nodeNameIllegalChars), "invalid node name : '%s', contains illegal characters", name); err != nil {
		return err
	}
	return nil
}

func (b *Builder) validateNodeRefs(names []string) error {
	unexists := []string{}
	for _, e := range names {
		if _, exist := b.nodes[e]; !exist {
			unexists = append(unexists, e)
		}
	}
	if err := utils.Requiref(len(unexists) == 0, "nodes not exist: %s", strings.Join(unexists, ",")); err != nil {
		return err
	}
	return nil
}

func (b *Builder) validateNodeRefNames(names []string) error {
	invalid := []string{}
	for _, name := range names {
		if strings.ContainsAny(name, nodeNameIllegalChars) {
			invalid = append(invalid, name)
		}
	}
	if err := utils.Requiref(len(invalid) == 0, "invalid node reference: %s", strings.Join(invalid, ",")); err != nil {
		return err
	}
	return nil
}

func (b *Builder) validatePublicNodeRefNames(names []string) error {
	if err := b.validateNodeRefNames(names); err != nil {
		return err
	}
	reserved := []string{}
	for _, name := range names {
		if name == START || name == END {
			reserved = append(reserved, name)
		}
	}
	if err := utils.Requiref(len(reserved) == 0, "reserved node reference: %s", strings.Join(reserved, ",")); err != nil {
		return err
	}
	return nil
}

func (b *Builder) addTerminalEdge(from, to string) *Builder {
	b.init()
	if node, exists := b.nodes[from]; exists {
		if node.edgeOut[to]&COMMONEDGE != 0 {
			return b
		}
	}
	return b.addEdge(from, to, COMMONEDGE)
}

func (b *Builder) materializeTerminals() *Builder {
	if b.err != nil {
		return b
	}
	if b.entry != "" {
		b.addTerminalEdge(START, b.entry)
		if b.err != nil {
			return b
		}
		if b.entryKeymap != nil {
			b.keymaps = append(b.keymaps, keymapConfig{from: START, to: b.entry, keymap: maps.Clone(b.entryKeymap)})
		}
	}
	if b.exit != "" {
		if node, exists := b.nodes[b.exit]; exists && node.router != nil {
			b.err = fmt.Errorf("exit cannot be router: %s", b.exit)
			return b
		}
		b.addTerminalEdge(b.exit, END)
		if b.err != nil {
			return b
		}
		if b.exitKeymap != nil {
			b.keymaps = append(b.keymaps, keymapConfig{from: b.exit, to: END, keymap: maps.Clone(b.exitKeymap)})
		}
	}
	return b
}

func (b *Builder) addNode(name string, actor any, router any, options *NodeOptions) *Builder {
	if b.err != nil {
		return b
	}
	if options == nil {
		options = &NodeOptions{}
	}
	switch value := actor.(type) {
	case ActorFunc:
		if value == nil {
			actor = nil
		}
	case Resource:
		if value == nil {
			actor = nil
		}
	case ResourceFunc:
		if value == nil {
			actor = nil
		}
	case *Graph:
		if value == nil {
			actor = nil
		}
	}
	switch value := router.(type) {
	case Router:
		if value == nil {
			router = nil
		}
	case RouterFunc:
		if value == nil {
			router = nil
		}
	}
	if err := b.validateNodeName(name); err != nil {
		b.err = err
		return b
	}
	b.init()
	b.nodes[name] = node{
		name:   name,
		actor:  actor,
		router: router,
		dock:   options.Dock,
	}
	return b.applyNodeOptions(name, options)
}

func (b *Builder) applyNodeOptions(name string, options *NodeOptions) *Builder {
	if len(options.Next) != 0 {
		nextRefs := append([]string{name}, options.Next...)
		if err := b.validatePublicNodeRefNames(nextRefs); err != nil {
			b.err = err
			return b
		}
		flag := COMMONEDGE
		if b.nodes[name].router != nil {
			flag = CONDITIONEDGE
		}
		for _, target := range options.Next {
			b.edges = append(b.edges, edgeConfig{from: name, to: target, flag: flag})
		}
	}
	if len(options.Keymaps) != 0 {
		for target, keymap := range options.Keymaps {
			if err := b.validatePublicNodeRefNames([]string{name, target}); err != nil {
				b.err = err
				return b
			}
			b.keymaps = append(b.keymaps, keymapConfig{from: name, to: target, keymap: maps.Clone(keymap)})
		}
	}
	if b.err != nil || options.Policy == nil {
		return b
	}
	policy := *options.Policy
	if policy.MaxDuration != nil {
		duration := *policy.MaxDuration
		policy.MaxDuration = &duration
	}
	switch retry := policy.Retry.(type) {
	case nil, bool:
	case RetryPolicy:
		if err := validateRetryPolicy(retry); err != nil {
			b.err = fmt.Errorf("invalid retry policy for %s: %w", name, err)
			return b
		}
	case *RetryPolicy:
		if retry == nil {
			b.err = fmt.Errorf("nil retry policy for %s", name)
			return b
		}
		if err := validateRetryPolicy(*retry); err != nil {
			b.err = fmt.Errorf("invalid retry policy for %s: %w", name, err)
			return b
		}
		cloned := *retry
		policy.Retry = &cloned
	default:
		b.err = fmt.Errorf("unsupported retry policy for %s: %T", name, policy.Retry)
		return b
	}
	if b.policies == nil {
		b.policies = make(map[string]NodePolicy)
	}
	b.policies[name] = policy
	return b
}

func (b *Builder) finalizeEdges() *Builder {
	if b.err != nil || len(b.edges) == 0 {
		return b
	}
	edges := b.edges
	b.edges = nil
	for _, edge := range edges {
		b.addEdge(edge.from, edge.to, edge.flag)
		if b.err != nil {
			return b
		}
	}
	return b
}

func (b *Builder) finalizeKeymaps() *Builder {
	if b.err != nil || len(b.keymaps) == 0 {
		return b
	}
	keymaps := b.keymaps
	b.keymaps = nil
	for _, keymap := range keymaps {
		b.addKeymap(keymap.from, keymap.to, keymap.keymap)
		if b.err != nil {
			return b
		}
	}
	return b
}

func (b *Builder) addKeymap(from string, to string, keymap map[string]string) *Builder {
	if err := b.validateNodeRefs([]string{from, to}); err != nil {
		b.err = err
		return b
	}
	_, exist := b.nodes[to].kmaps[from]
	if b.err = utils.Requiref(!exist, "duplicated keymap: %s <-- %s", to, from); b.err != nil {
		return b
	}
	node := b.nodes[to]
	if node.kmaps == nil {
		node.kmaps = make(map[string]map[string]string)
	}
	// nil或空map显式依赖来源的完整输出；非空map显式映射字段。
	// A nil or empty map depends on the source's full output. A non-empty map maps individual fields.
	node.kmaps[from] = maps.Clone(keymap)
	if node.kmaps[from] == nil {
		node.kmaps[from] = map[string]string{}
	}
	b.nodes[to] = node
	return b
}

func (b *Builder) addEdge(from, to string, flag int) *Builder {
	if b.err != nil {
		return b
	}
	if b.err = utils.Requiref(slices.Contains([]int{COMMONEDGE, CONDITIONEDGE}, flag), "invalid flag: %d", flag); b.err != nil {
		return b
	}
	if err := b.validateNodeRefs([]string{from, to}); err != nil {
		b.err = err
		return b
	}
	if b.err = utils.Require(!(from == END || to == START), "invalid edge: from END or to START"); b.err != nil {
		return b
	}
	if b.err = utils.Requiref(!(from == to && flag == COMMONEDGE), "invalid edge: %s -%s-> %s", from, flagSymbol[flag], to); b.err != nil {
		return b
	}
	if from == to {
		node := b.nodes[from]
		if node.edgeOut == nil {
			node.edgeOut = make(map[string]int)
		}
		if node.edgeIn == nil {
			node.edgeIn = make(map[string]int)
		}
		if old, exist := node.edgeOut[to]; exist {
			if b.err = utils.Requiref(old&flag == 0, "duplicated edge: %s -%s-> %s", from, flagSymbol[flag], to); b.err != nil {
				return b
			}
			flag = old | flag
		}
		node.edgeOut[to] = flag
		node.edgeIn[from] = flag
		b.nodes[from] = node
		return b
	}
	fnode := b.nodes[from]
	tnode := b.nodes[to]
	if fnode.edgeOut == nil {
		fnode.edgeOut = make(map[string]int)
	}
	if tnode.edgeIn == nil {
		tnode.edgeIn = make(map[string]int)
	}
	if old, exist := fnode.edgeOut[to]; exist {
		if b.err = utils.Requiref(old&flag == 0, "duplicated edge: %s -%s-> %s", from, flagSymbol[flag], to); b.err != nil {
			return b
		}
		flag = old | flag
	}
	fnode.edgeOut[to] = flag
	tnode.edgeIn[from] = flag
	b.nodes[from] = fnode
	b.nodes[to] = tnode
	return b
}
