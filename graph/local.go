package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/objects"
)

type localNodes struct {
	builder Builder
}

func (l *localNodes) add(fn func(*Builder)) {
	if l.builder.err != nil {
		return
	}
	fn(&l.builder)
	l.removeSystemNodes()
}

func (l *localNodes) removeSystemNodes() {
	delete(l.builder.nodes, START)
	delete(l.builder.nodes, END)
}

func (l *localNodes) nodes() map[string]node {
	return l.builder.nodes
}

func (l *localNodes) asyncBook() map[string][]string {
	return l.builder.asyncBook
}

func (l *localNodes) policies() map[string]NodePolicy {
	return l.builder.policies
}

func (l *localNodes) err() error {
	return l.builder.err
}

func (c *Component) AddActor(name string, node Actor, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddActor(name, node, options) })
	return c
}

func (c *Component) AddResource(name string, resource Resource, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddResource(name, resource, options) })
	return c
}

func (c *Component) AddFuncResource(name string, fn ResourceFunc, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddFuncResource(name, fn, options) })
	return c
}

func (c *Component) AddRouter(name string, router Router, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddRouter(name, router, options) })
	return c
}

func (c *Component) AddGraphActor(name string, factory GraphFactory, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddGraphActor(name, factory, options) })
	return c
}

func (c *Component) AddFuncActor(name string, fn ActorFunc, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddFuncActor(name, fn, options) })
	return c
}

func (c *Component) AddFuncRouter(name string, fn RouterFunc, options *NodeOptions) *Component {
	c.local.add(func(b *Builder) { b.AddFuncRouter(name, fn, options) })
	return c
}

func (c *Component) SetAsyncBook(asyncBook map[string][]string) *Component {
	c.local.add(func(b *Builder) { b.SetAsyncBook(asyncBook) })
	return c
}

func (c *Component) AddAsync(from string, targets []string) *Component {
	c.local.add(func(b *Builder) { b.AddAsync(from, targets) })
	return c
}

// AddComponent 在当前组件里展开一个组件。root 保持这个名字，内部节点加上名字前缀。
// AddComponent expands a component into this component. The root keeps this name, and inner nodes get a name prefix.
func (c *Component) AddComponent(name string, factory ComponentFactory) *Component {
	c.local.add(func(b *Builder) { b.AddComponent(name, factory) })
	return c
}

func (c *Component) SetRoot(root string) *Component {
	if c.err() != nil {
		return c
	}
	if root == "" {
		c.local.builder.err = fmt.Errorf("root cannot be empty")
		return c
	}
	if node, exist := c.local.nodes()[root]; !exist || !node.dock {
		c.local.builder.err = fmt.Errorf("root %s is not a dock node", root)
		return c
	}
	c.root = root
	return c
}

func (c *Component) Validate() error {
	if c == nil {
		return fmt.Errorf("nil component")
	}
	c.local.builder.finalizeEdges()
	c.local.builder.finalizeKeymaps()
	if err := c.err(); err != nil {
		return err
	}
	if len(c.local.nodes()) == 0 {
		return fmt.Errorf("empty component")
	}
	if c.root == "" {
		return fmt.Errorf("component root required")
	}
	if dock, exists := c.local.nodes()[c.root]; !exists || !dock.dock {
		return fmt.Errorf("component root must be dock node: %s", c.root)
	}
	mappedNames := make(map[string]string, len(c.local.nodes()))
	for local := range c.local.nodes() {
		if local == START || local == END {
			return fmt.Errorf("component node cannot be reserved node: %s", local)
		}
		mappedNames[local] = local
	}
	if err := validateLocalBoundary("component", c.local, mappedNames); err != nil {
		return err
	}
	return validateLocalIslands("component", c.local, mappedNames, c.root)
}

func (c *Component) err() error {
	if c == nil {
		return nil
	}
	return c.local.err()
}

func (b *Builder) AddComponent(name string, factory ComponentFactory) *Builder {
	if b.err != nil {
		return b
	}
	if factory == nil {
		b.err = fmt.Errorf("nil component factory")
		return b
	}
	component, err := factory()
	if err != nil {
		b.err = err
		return b
	}
	if component == nil {
		b.err = fmt.Errorf("nil component: %s", name)
		return b
	}
	if name == "" {
		b.err = fmt.Errorf("component name required")
		return b
	}
	if err := component.Validate(); err != nil {
		b.err = err
		return b
	}

	b.init()
	mappedNames := make(map[string]string, len(component.local.nodes()))
	for local := range component.local.nodes() {
		if local == START || local == END {
			b.err = fmt.Errorf("component node cannot be reserved node: %s", local)
			return b
		}
		mapped := name + "@" + local
		if local == component.root {
			mapped = name
		}
		if local == component.root {
			if err := b.validateNodeName(mapped); err != nil {
				b.err = err
				return b
			}
		} else if _, exists := b.nodes[mapped]; exists {
			b.err = fmt.Errorf("invalid node name : '%s' already exist", mapped)
			return b
		}
		mappedNames[local] = mapped
	}
	if err := validateLocalBoundary("component", component.local, mappedNames); err != nil {
		b.err = err
		return b
	}
	if err := validateLocalIslands("component", component.local, mappedNames, component.root); err != nil {
		b.err = err
		return b
	}
	return b.appendLocalNodes("component", component.local, mappedNames, name+"@"+component.root)
}

func mapLocalNodeName(mappedNames map[string]string, local string) (string, bool) {
	mapped, exists := mappedNames[local]
	return mapped, exists
}

func mapLocalRouter(router any, mappedNames map[string]string) any {
	if router == nil {
		return nil
	}
	mapRoutes := func(routes []Route) []Route {
		for index := range routes {
			if mapped, exists := mapLocalNodeName(mappedNames, routes[index].Target); exists {
				routes[index].Target = mapped
			}
		}
		return routes
	}
	switch router := router.(type) {
	case RouterFunc:
		if router == nil {
			return nil
		}
		return RouterFunc(func(ctx context.Context, input map[string]*objects.Value) ([]Route, error) {
			routes, err := router(ctx, input)
			if err != nil {
				return nil, err
			}
			return mapRoutes(routes), nil
		})
	case Router:
		if router == nil {
			return nil
		}
		return RouterFunc(func(ctx context.Context, input map[string]*objects.Value) ([]Route, error) {
			routes, err := router.Select(ctx, input)
			if err != nil {
				return nil, err
			}
			return mapRoutes(routes), nil
		})
	default:
		return router
	}
}

func validateLocalBoundary(kind string, local localNodes, mappedNames map[string]string) error {
	for localName, current := range local.nodes() {
		if _, exists := mapLocalNodeName(mappedNames, localName); !exists {
			return fmt.Errorf("%s node is outside node: %s", kind, localName)
		}
		for source := range current.edgeIn {
			if _, exists := mapLocalNodeName(mappedNames, source); !exists {
				return fmt.Errorf("%s node %s depends on outside node %s", kind, localName, source)
			}
		}
		for target := range current.edgeOut {
			if _, exists := mapLocalNodeName(mappedNames, target); !exists {
				return fmt.Errorf("%s node %s flows to outside node %s", kind, localName, target)
			}
		}
		for source := range current.kmaps {
			if _, exists := mapLocalNodeName(mappedNames, source); !exists {
				return fmt.Errorf("%s node %s keymaps outside node %s", kind, localName, source)
			}
		}
	}
	for source, targets := range local.asyncBook() {
		if _, exists := mapLocalNodeName(mappedNames, source); !exists {
			return fmt.Errorf("%s async source is outside node: %s", kind, source)
		}
		for _, target := range targets {
			if _, exists := mapLocalNodeName(mappedNames, target); !exists {
				return fmt.Errorf("%s async target is outside node: %s", kind, target)
			}
		}
	}
	for localName := range local.policies() {
		if _, exists := mapLocalNodeName(mappedNames, localName); !exists {
			return fmt.Errorf("%s policy target is outside node: %s", kind, localName)
		}
	}
	return nil
}

func validateLocalIslands(kind string, local localNodes, mappedNames map[string]string, roots ...string) error {
	validator := &Builder{}
	validator.init()
	validator.appendLocalNodes(kind, local, mappedNames)
	if validator.err != nil {
		return validator.err
	}
	islands := map[string]islandInfo{}
	validateRoot := func(root string) error {
		mappedRoot, exists := mapLocalNodeName(mappedNames, root)
		if !exists {
			return fmt.Errorf("%s island root is outside node: %s", kind, root)
		}
		if _, exists := islands[mappedRoot]; exists {
			return nil
		}
		island := validator.buildIsland(mappedRoot)
		if _, exists := island.flowNodes[END]; exists {
			return fmt.Errorf("%s island %s reaches %s", kind, root, END)
		}
		return validator.validateIsland(island, nil, islands)
	}
	for _, root := range roots {
		if err := validateRoot(root); err != nil {
			return err
		}
	}
	for localName, current := range local.nodes() {
		if !current.dock {
			continue
		}
		if err := validateRoot(localName); err != nil {
			return err
		}
	}
	return validator.validateIslandLoops(islands)
}

// splitComponentLocal 从最后一个 @ 切开 scope@root。root 不含 @，scope 可以含 @。
// splitComponentLocal splits scope@root at the last @. root contains no @, and scope may contain @.
func splitComponentLocal(local string) (scope, root string, ok bool) {
	index := strings.LastIndex(local, "@")
	if index <= 0 || index == len(local)-1 {
		return "", "", false
	}
	return local[:index], local[index+1:], true
}

func (b *Builder) appendLocalNodes(kind string, local localNodes, mappedNames map[string]string, localScope ...string) *Builder {
	localNameScope := ""
	if len(localScope) > 0 {
		localNameScope = localScope[0]
	}
	for localName, current := range local.nodes() {
		mapped := mappedNames[localName]
		localScope := localNameScope
		if current.local != "" {
			scope, root, ok := splitComponentLocal(current.local)
			if !ok {
				b.err = fmt.Errorf("%s local scope is invalid: %s", kind, current.local)
				return b
			}
			mappedScope, exists := mappedNames[scope]
			if !exists {
				public, _, publicOK := splitComponentLocal(localNameScope)
				if !publicOK {
					localScope = current.local
				} else {
					mappedScope = public + "@" + scope
					localScope = mappedScope + "@" + root
				}
			} else {
				if mappedScope != scope && !strings.HasSuffix(mappedScope, "@"+scope) {
					// 这个组件自己就是外层 root，根节点占用了外层名字，隐藏节点仍带着组件名。
					// This component is the outer root. The root node takes the outer name, and hidden nodes still carry the component name.
					mappedScope = mappedScope + "@" + scope
				}
				localScope = mappedScope + "@" + root
			}
		}
		copied := node{
			name:   mapped,
			local:  localScope,
			actor:  current.actor,
			dock:   current.dock,
			router: mapLocalRouter(current.router, mappedNames),
		}
		if len(current.edgeIn) > 0 {
			copied.edgeIn = make(map[string]int, len(current.edgeIn))
			for source, flag := range current.edgeIn {
				mappedSource, exists := mapLocalNodeName(mappedNames, source)
				if !exists {
					b.err = fmt.Errorf("%s node %s depends on outside node %s", kind, localName, source)
					return b
				}
				copied.edgeIn[mappedSource] = flag
			}
		}
		if len(current.edgeOut) > 0 {
			copied.edgeOut = make(map[string]int, len(current.edgeOut))
			for target, flag := range current.edgeOut {
				mappedTarget, exists := mapLocalNodeName(mappedNames, target)
				if !exists {
					b.err = fmt.Errorf("%s node %s flows to outside node %s", kind, localName, target)
					return b
				}
				copied.edgeOut[mappedTarget] = flag
			}
		}
		if len(current.kmaps) > 0 {
			copied.kmaps = make(map[string]map[string]string, len(current.kmaps))
			for source, keymap := range current.kmaps {
				mappedSource, exists := mapLocalNodeName(mappedNames, source)
				if !exists {
					b.err = fmt.Errorf("%s node %s keymaps outside node %s", kind, localName, source)
					return b
				}
				copied.kmaps[mappedSource] = make(map[string]string, len(keymap))
				for sourceKey, targetKey := range keymap {
					copied.kmaps[mappedSource][sourceKey] = targetKey
				}
			}
		}
		b.nodes[mapped] = copied
	}

	if len(local.asyncBook()) > 0 {
		if b.asyncBook == nil {
			b.asyncBook = make(map[string][]string)
		}
		for source, targets := range local.asyncBook() {
			mappedSource, exists := mapLocalNodeName(mappedNames, source)
			if !exists {
				b.err = fmt.Errorf("%s async source is outside node: %s", kind, source)
				return b
			}
			for _, target := range targets {
				mappedTarget, exists := mapLocalNodeName(mappedNames, target)
				if !exists {
					b.err = fmt.Errorf("%s async target is outside node: %s", kind, target)
					return b
				}
				b.asyncBook[mappedSource] = append(b.asyncBook[mappedSource], mappedTarget)
			}
		}
	}
	if len(local.policies()) > 0 {
		if b.policies == nil {
			b.policies = make(map[string]NodePolicy)
		}
		for localName, policy := range local.policies() {
			mapped, exists := mapLocalNodeName(mappedNames, localName)
			if !exists {
				b.err = fmt.Errorf("%s policy target is outside node: %s", kind, localName)
				return b
			}
			b.policies[mapped] = policy
		}
	}
	return b
}
