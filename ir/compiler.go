package ir

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
)

type ActorFactory func(spec ActorSpec) (graph.Actor, error)
type RouterFactory func(spec RouterSpec) (graph.Router, error)
type GraphFactory func(spec GraphSpec) (graph.GraphFactory, error)
type ComponentFactory func(spec ComponentSpec) (graph.ComponentFactory, error)
type ResourceFactory func(spec ResourceSpec) (graph.Resource, error)

type Compiler struct {
	actors     map[string]ActorFactory
	routers    map[string]RouterFactory
	graphs     map[string]GraphFactory
	components map[string]ComponentFactory
	resources  map[string]ResourceFactory
	catalog    Catalog
}

func New() *Compiler {
	return &Compiler{
		actors:     make(map[string]ActorFactory),
		routers:    make(map[string]RouterFactory),
		graphs:     make(map[string]GraphFactory),
		components: make(map[string]ComponentFactory),
		resources:  make(map[string]ResourceFactory),
		catalog: Catalog{
			Actors:     make(map[string]Definition),
			Routers:    make(map[string]RouterDefinition),
			Graphs:     make(map[string]Definition),
			Components: make(map[string]Definition),
			Resources:  make(map[string]Definition),
		},
	}
}

func (compiler *Compiler) RegisterActor(def Definition, factory ActorFactory) {
	if compiler != nil && def.Id != "" && factory != nil {
		compiler.actors[def.Id] = factory
		compiler.catalog.Actors[def.Id] = cloneDefinition(def)
	}
}

func (compiler *Compiler) RegisterRouter(def RouterDefinition, factory RouterFactory) {
	if compiler != nil && def.Id != "" && factory != nil {
		compiler.routers[def.Id] = factory
		compiler.catalog.Routers[def.Id] = RouterDefinition{
			Definition:     cloneDefinition(def.Definition),
			BranchesSchema: cloneSchema(def.BranchesSchema),
		}
	}
}

func (compiler *Compiler) RegisterGraph(def Definition, factory GraphFactory) {
	if compiler != nil && def.Id != "" && factory != nil {
		compiler.graphs[def.Id] = factory
		compiler.catalog.Graphs[def.Id] = cloneDefinition(def)
	}
}

func (compiler *Compiler) RegisterComponent(def Definition, factory ComponentFactory) {
	if compiler != nil && def.Id != "" && factory != nil {
		compiler.components[def.Id] = factory
		compiler.catalog.Components[def.Id] = cloneDefinition(def)
	}
}

func (compiler *Compiler) RegisterResource(def Definition, factory ResourceFactory) {
	if compiler != nil && def.Id != "" && factory != nil {
		compiler.resources[def.Id] = factory
		compiler.catalog.Resources[def.Id] = cloneDefinition(def)
	}
}

func (compiler *Compiler) Catalog() Catalog {
	if compiler == nil {
		return Catalog{}
	}
	catalog := Catalog{
		Actors:     make(map[string]Definition, len(compiler.catalog.Actors)),
		Routers:    make(map[string]RouterDefinition, len(compiler.catalog.Routers)),
		Graphs:     make(map[string]Definition, len(compiler.catalog.Graphs)),
		Components: make(map[string]Definition, len(compiler.catalog.Components)),
		Resources:  make(map[string]Definition, len(compiler.catalog.Resources)),
	}
	for id, definition := range compiler.catalog.Actors {
		catalog.Actors[id] = cloneDefinition(definition)
	}
	for id, definition := range compiler.catalog.Routers {
		catalog.Routers[id] = RouterDefinition{
			Definition:     cloneDefinition(definition.Definition),
			BranchesSchema: cloneSchema(definition.BranchesSchema),
		}
	}
	for id, definition := range compiler.catalog.Graphs {
		catalog.Graphs[id] = cloneDefinition(definition)
	}
	for id, definition := range compiler.catalog.Components {
		catalog.Components[id] = cloneDefinition(definition)
	}
	for id, definition := range compiler.catalog.Resources {
		catalog.Resources[id] = cloneDefinition(definition)
	}
	return catalog
}

func cloneDefinition(definition Definition) Definition {
	definition.Category = slices.Clone(definition.Category)
	definition.ConfigSchema = cloneSchema(definition.ConfigSchema)
	definition.Contract = cloneContract(definition.Contract)
	if definition.I18n != nil {
		i18n := make(map[string]map[string]string, len(definition.I18n))
		for locale, translations := range definition.I18n {
			i18n[locale] = maps.Clone(translations)
		}
		definition.I18n = i18n
	}
	return definition
}

func cloneContract(contract ContractDefinition) ContractDefinition {
	cloneFields := func(fields map[string]FieldDefinition) map[string]FieldDefinition {
		if fields == nil {
			return nil
		}
		cloned := make(map[string]FieldDefinition, len(fields))
		for name, field := range fields {
			field.TypeDefinition = cloneTypeDefinition(field.TypeDefinition)
			cloned[name] = field
		}
		return cloned
	}
	cloneTypeParams := func(params []string) []string {
		if params == nil {
			return nil
		}
		return slices.Clone(params)
	}
	cloneTypeArgs := func(args map[string]TypeDefinition) map[string]TypeDefinition {
		if args == nil {
			return nil
		}
		cloned := make(map[string]TypeDefinition, len(args))
		for name, arg := range args {
			cloned[name] = cloneTypeDefinition(arg)
		}
		return cloned
	}
	return ContractDefinition{
		Inputs:             cloneFields(contract.Inputs),
		Outputs:            cloneFields(contract.Outputs),
		AllowCustomInputs:  contract.AllowCustomInputs,
		AllowCustomOutputs: contract.AllowCustomOutputs,
		TypeParams:         cloneTypeParams(contract.TypeParams),
		TypeArgs:           cloneTypeArgs(contract.TypeArgs),
	}
}

func cloneTypeDefinition(definition TypeDefinition) TypeDefinition {
	if definition.Element != nil {
		element := cloneTypeDefinition(*definition.Element)
		definition.Element = &element
	}
	return definition
}

func cloneSchema(schema jsonschema.Value) jsonschema.Value {
	if schema == nil {
		return nil
	}
	cloned := make(jsonschema.Value, len(schema))
	for key, value := range schema {
		cloned[key] = cloneSchemaValue(value)
	}
	return cloned
}

func cloneSchemaValue(value any) any {
	switch value := value.(type) {
	case jsonschema.Value:
		return cloneSchema(value)
	case map[string]any:
		cloned := make(map[string]any, len(value))
		for key, child := range value {
			cloned[key] = cloneSchemaValue(child)
		}
		return cloned
	case []any:
		cloned := make([]any, len(value))
		for index, child := range value {
			cloned[index] = cloneSchemaValue(child)
		}
		return cloned
	default:
		return value
	}
}

func (compiler *Compiler) Compile(spec Spec) (*graph.Graph, error) {
	if compiler == nil {
		return nil, fmt.Errorf("nil ir compiler")
	}
	if err := ValidateWithCatalog(spec, compiler.catalog); err != nil {
		return nil, err
	}

	builder := &graph.Builder{}
	if spec.Policy != nil && spec.Policy.Retry != nil {
		builder.SetPolicy(graph.Policy{Retry: buildRetryPolicy(spec.Policy.Retry)})
	}
	for _, node := range spec.Nodes {
		options := buildNodeOptions(node.Options)
		switch {
		case node.Actor != nil:
			factory := compiler.actors[node.Actor.Id]
			actor, err := factory(*node.Actor)
			if err != nil {
				return nil, fmt.Errorf("build actor %s: %w", node.Name, err)
			}
			builder.AddActor(node.Name, actor, options)
		case node.Router != nil:
			factory := compiler.routers[node.Router.Id]
			router, err := factory(*node.Router)
			if err != nil {
				return nil, fmt.Errorf("build router %s: %w", node.Name, err)
			}
			builder.AddRouter(node.Name, router, options)
		case node.Graph != nil:
			if node.Graph.Inline != nil {
				contract, err := resolveNodeContract(node, compiler.catalog)
				if err != nil {
					return nil, err
				}
				inline := *node.Graph.Inline
				inline.Contract = contract
				builder.AddGraphActor(node.Name, func() (*graph.Graph, error) {
					return compiler.Compile(inline)
				}, options)
				continue
			}
			factory, err := compiler.graphs[node.Graph.Id](*node.Graph)
			if err != nil {
				return nil, fmt.Errorf("build graph factory %s: %w", node.Name, err)
			}
			builder.AddGraphActor(node.Name, factory, options)
		case node.Resource != nil:
			resource, err := compiler.resources[node.Resource.Id](*node.Resource)
			if err != nil {
				return nil, fmt.Errorf("build resource %s: %w", node.Name, err)
			}
			builder.AddResource(node.Name, resource, options)
		case node.Component != nil:
			if node.Component.Inline != nil {
				inline := *node.Component.Inline
				compiled, err := compiler.compileInlineComponent(inline)
				if err != nil {
					return nil, fmt.Errorf("build component %s: %w", node.Name, err)
				}
				builder.AddComponent(node.Name, func() (*graph.Component, error) {
					return compiled, nil
				})
				continue
			}
			factory, err := compiler.components[node.Component.Id](*node.Component)
			if err != nil {
				return nil, fmt.Errorf("build component factory %s: %w", node.Name, err)
			}
			builder.AddComponent(node.Name, factory)
		}
	}
	builder.SetEntry(spec.Entry, maps.Clone(spec.EntryKeymap)).SetExit(spec.Exit, maps.Clone(spec.ExitKeymap))
	asyncBook := make(map[string][]string, len(spec.AsyncBook))
	for source, targets := range spec.AsyncBook {
		asyncBook[source] = slices.Clone(targets)
	}
	builder.SetAsyncBook(asyncBook)
	return builder.Build(spec.Id)
}

func (compiler *Compiler) compileInlineComponent(inline IslandSpec) (*graph.Component, error) {
	component := &graph.Component{}
	for _, node := range inline.Nodes {
		options := buildNodeOptions(node.Options)
		switch {
		case node.Actor != nil:
			factory := compiler.actors[node.Actor.Id]
			actor, err := factory(*node.Actor)
			if err != nil {
				return nil, fmt.Errorf("build actor %s: %w", node.Name, err)
			}
			component.AddActor(node.Name, actor, options)
		case node.Router != nil:
			factory := compiler.routers[node.Router.Id]
			router, err := factory(*node.Router)
			if err != nil {
				return nil, fmt.Errorf("build router %s: %w", node.Name, err)
			}
			component.AddRouter(node.Name, router, options)
		case node.Graph != nil:
			if node.Graph.Inline != nil {
				contract, err := resolveNodeContract(node, compiler.catalog)
				if err != nil {
					return nil, err
				}
				nested := *node.Graph.Inline
				nested.Contract = contract
				component.AddGraphActor(node.Name, func() (*graph.Graph, error) {
					return compiler.Compile(nested)
				}, options)
				continue
			}
			factory, err := compiler.graphs[node.Graph.Id](*node.Graph)
			if err != nil {
				return nil, fmt.Errorf("build graph factory %s: %w", node.Name, err)
			}
			component.AddGraphActor(node.Name, factory, options)
		case node.Resource != nil:
			resource, err := compiler.resources[node.Resource.Id](*node.Resource)
			if err != nil {
				return nil, fmt.Errorf("build resource %s: %w", node.Name, err)
			}
			component.AddResource(node.Name, resource, options)
		case node.Component != nil:
			if node.Component.Inline != nil {
				nested := *node.Component.Inline
				compiled, err := compiler.compileInlineComponent(nested)
				if err != nil {
					return nil, fmt.Errorf("build component %s: %w", node.Name, err)
				}
				component.AddComponent(node.Name, func() (*graph.Component, error) {
					return compiled, nil
				})
				continue
			}
			factory, err := compiler.components[node.Component.Id](*node.Component)
			if err != nil {
				return nil, fmt.Errorf("build component factory %s: %w", node.Name, err)
			}
			component.AddComponent(node.Name, factory)
		}
	}
	asyncBook := make(map[string][]string, len(inline.AsyncBook))
	for source, targets := range inline.AsyncBook {
		asyncBook[source] = slices.Clone(targets)
	}
	component.SetAsyncBook(asyncBook).SetRoot(inline.Root)
	if err := component.Validate(); err != nil {
		return nil, err
	}
	return component, nil
}

func (compiler *Compiler) CompileJSON(data []byte) (*graph.Graph, error) {
	spec, err := DecodeJSON(data)
	if err != nil {
		return nil, err
	}
	return compiler.Compile(spec)
}

func buildNodeOptions(spec *NodeOptionsSpec) *graph.NodeOptions {
	if spec == nil {
		return nil
	}
	options := &graph.NodeOptions{
		Dock:    spec.Dock,
		Next:    slices.Clone(spec.Next),
		Keymaps: make(map[string]map[string]string, len(spec.Keymaps)),
	}
	for target, mapping := range spec.Keymaps {
		options.Keymaps[target] = maps.Clone(mapping)
	}
	if spec.Policy != nil {
		policy := &graph.NodePolicy{}
		switch retry := spec.Policy.Retry.(type) {
		case bool:
			policy.Retry = retry
		case *RetrySpec:
			policy.Retry = buildRetryPolicy(retry)
		}
		options.Policy = policy
	}
	return options
}

func buildRetryPolicy(spec *RetrySpec) *graph.RetryPolicy {
	if spec == nil {
		return nil
	}
	var initialDelay, maxDelay time.Duration
	if spec.Backoff.InitialDelay != "" {
		initialDelay, _ = time.ParseDuration(spec.Backoff.InitialDelay)
	}
	if spec.Backoff.MaxDelay != "" {
		maxDelay, _ = time.ParseDuration(spec.Backoff.MaxDelay)
	}
	return &graph.RetryPolicy{
		MaxAttempts: spec.MaxAttempts,
		Backoff: graph.RetryBackoff{
			Mode:         spec.Backoff.Mode,
			InitialDelay: initialDelay,
			MaxDelay:     maxDelay,
			Multiplier:   spec.Backoff.Multiplier,
		},
	}
}
