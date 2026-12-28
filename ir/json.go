package ir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

func DecodeJSON(data []byte) (Spec, error) {
	var spec Spec
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return Spec{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return Spec{}, fmt.Errorf("multiple JSON values")
		}
		return Spec{}, err
	}
	if err := Validate(spec); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

func (policy *NodePolicySpec) UnmarshalJSON(data []byte) error {
	var raw struct {
		Retry json.RawMessage `json:"retry,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	retryData := bytes.TrimSpace(raw.Retry)
	if len(retryData) == 0 || bytes.Equal(retryData, []byte("null")) {
		policy.Retry = nil
		return nil
	}
	if bytes.Equal(retryData, []byte("true")) {
		policy.Retry = true
		return nil
	}
	if bytes.Equal(retryData, []byte("false")) {
		policy.Retry = false
		return nil
	}
	var retry RetrySpec
	decoder = json.NewDecoder(bytes.NewReader(retryData))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&retry); err != nil {
		return fmt.Errorf("retry must be boolean or policy: %w", err)
	}
	policy.Retry = &retry
	return nil
}

func Validate(spec Spec) error {
	if spec.Version != "" && spec.Version != "v1" {
		return fmt.Errorf("unsupported ir version: %s", spec.Version)
	}
	if err := validatePolicy(spec.Policy); err != nil {
		return fmt.Errorf("invalid graph policy: %w", err)
	}
	if err := validateContract(spec.Contract); err != nil {
		return fmt.Errorf("invalid graph contract: %w", err)
	}

	nodes, err := validateNodeSet(spec.Nodes, spec.AsyncBook, spec.Policy != nil && spec.Policy.Retry != nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(spec.Entry) == "" {
		return fmt.Errorf("entry is required")
	}
	if _, exists := nodes[spec.Entry]; !exists {
		return fmt.Errorf("entry node not found: %s", spec.Entry)
	}
	if strings.TrimSpace(spec.Exit) == "" {
		return fmt.Errorf("exit is required")
	}
	exit, exists := nodes[spec.Exit]
	if !exists {
		return fmt.Errorf("exit node not found: %s", spec.Exit)
	}
	if nodeIsDock(exit) {
		return fmt.Errorf("dock cannot be graph exit: %s", spec.Exit)
	}
	if err := validateTerminalKeymap("entryKeymap", spec.EntryKeymap); err != nil {
		return err
	}
	if err := validateTerminalKeymap("exitKeymap", spec.ExitKeymap); err != nil {
		return err
	}

	if !exitReachable(spec, nodes) {
		return fmt.Errorf("exit is unreachable from entry: %s", spec.Exit)
	}
	return nil
}

func validateNodeSet(list []NodeSpec, asyncBook map[string][]string, hasGraphRetry bool) (map[string]NodeSpec, error) {
	nodes := make(map[string]NodeSpec, len(list))
	for index, node := range list {
		if err := validateNodeName(node.Name); err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		if _, exists := nodes[node.Name]; exists {
			return nil, fmt.Errorf("duplicated node name: %s", node.Name)
		}
		if err := validateNode(node, hasGraphRetry); err != nil {
			return nil, fmt.Errorf("invalid node %s: %w", node.Name, err)
		}
		nodes[node.Name] = node
	}

	directTargets := make(map[string]map[string]struct{}, len(nodes))
	addDirectTarget := func(from, target string) {
		if directTargets[from] == nil {
			directTargets[from] = make(map[string]struct{})
		}
		directTargets[from][target] = struct{}{}
	}
	for _, node := range list {
		if node.Options == nil {
			continue
		}
		seenNext := make(map[string]struct{}, len(node.Options.Next))
		for index, target := range node.Options.Next {
			if strings.TrimSpace(target) == "" {
				return nil, fmt.Errorf("node %s next %d is empty", node.Name, index)
			}
			if _, exists := nodes[target]; !exists {
				return nil, fmt.Errorf("node %s next target not found: %s", node.Name, target)
			}
			if _, exists := seenNext[target]; exists {
				return nil, fmt.Errorf("node %s contains duplicated next target: %s", node.Name, target)
			}
			seenNext[target] = struct{}{}
			addDirectTarget(node.Name, target)
		}
		for target, mapping := range node.Options.Keymaps {
			if _, exists := nodes[target]; !exists {
				return nil, fmt.Errorf("node %s keymap target not found: %s", node.Name, target)
			}
			for sourceKey, targetKey := range mapping {
				// 空目标表示丢掉该字段，不写入下游。空白目标仍然非法。
				// An empty target drops the field instead of writing it downstream. A blank target is still invalid.
				if strings.TrimSpace(sourceKey) == "" || targetKey != "" && strings.TrimSpace(targetKey) == "" {
					return nil, fmt.Errorf("node %s keymap to %s contains empty field", node.Name, target)
				}
			}
		}
	}

	for _, node := range list {
		if node.Router == nil {
			continue
		}
		allowedTargets := map[string]struct{}{}
		if node.Options != nil {
			for _, target := range node.Options.Next {
				allowedTargets[target] = struct{}{}
			}
		}
		for branch, routes := range node.Router.Branches {
			if strings.TrimSpace(branch) == "" {
				return nil, fmt.Errorf("router %s has empty branch name", node.Name)
			}
			seenTarget := map[string]struct{}{}
			for index, route := range routes {
				if err := validateRoute(route); err != nil {
					return nil, fmt.Errorf("router %s branch %s route %d: %w", node.Name, branch, index, err)
				}
				if _, exists := nodes[route.Target]; !exists {
					return nil, fmt.Errorf("router %s branch %s route %d target not found: %s", node.Name, branch, index, route.Target)
				}
				if _, exists := allowedTargets[route.Target]; !exists {
					return nil, fmt.Errorf("router %s branch %s route %d target not in next: %s", node.Name, branch, index, route.Target)
				}
				if nodeIsDock(nodes[route.Target]) {
					continue
				}
				if _, exists := seenTarget[route.Target]; exists {
					return nil, fmt.Errorf("router %s branch %s lists ordinary target %s more than once", node.Name, branch, route.Target)
				}
				seenTarget[route.Target] = struct{}{}
			}
		}
	}

	for source, targets := range asyncBook {
		if strings.TrimSpace(source) == "" {
			return nil, fmt.Errorf("asyncBook has empty source")
		}
		if _, exists := nodes[source]; !exists {
			return nil, fmt.Errorf("asyncBook source not found: %s", source)
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("asyncBook %s has no targets", source)
		}
		seen := map[string]struct{}{}
		for index, target := range targets {
			node, exists := nodes[target]
			if !exists {
				return nil, fmt.Errorf("asyncBook %s target %d not found: %s", source, index, target)
			}
			if !nodeIsDock(node) {
				return nil, fmt.Errorf("asyncBook target must be dock: %s -> %s", source, target)
			}
			if _, exists := directTargets[source][target]; !exists {
				return nil, fmt.Errorf("asyncBook missing route: %s -> %s", source, target)
			}
			if _, exists := seen[target]; exists {
				return nil, fmt.Errorf("asyncBook %s contains duplicated target: %s", source, target)
			}
			seen[target] = struct{}{}
		}
	}
	return nodes, nil
}

func validateTerminalKeymap(name string, mapping map[string]string) error {
	for sourceKey, targetKey := range mapping {
		if strings.TrimSpace(sourceKey) == "" || strings.TrimSpace(targetKey) == "" {
			return fmt.Errorf("%s contains empty field", name)
		}
	}
	return nil
}

func exitReachable(spec Spec, nodes map[string]NodeSpec) bool {
	reached := map[string]struct{}{}
	queue := []string{spec.Entry}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, exists := reached[name]; exists {
			continue
		}
		reached[name] = struct{}{}
		if name == spec.Exit {
			return true
		}
		node := nodes[name]
		if node.Options != nil {
			queue = append(queue, node.Options.Next...)
		}
	}
	return false
}

func ValidateWithCatalog(spec Spec, catalog Catalog) error {
	if err := Validate(spec); err != nil {
		return err
	}
	if err := validateCatalog(catalog); err != nil {
		return err
	}

	contracts := make(map[string]ContractDefinition, len(spec.Nodes))
	for _, node := range spec.Nodes {
		contract, err := resolveNodeContract(node, catalog)
		if err != nil {
			return err
		}
		contracts[node.Name] = contract
		if node.Graph != nil && node.Graph.Inline != nil {
			// 内部边按外层已经替换过的契约检查，$T 不再留在子图输入和输出上。
			// Internal edges use the contract already substituted from the outer type arguments. $T does not remain on the subgraph inputs or outputs.
			inline := *node.Graph.Inline
			inline.Contract = contract
			if err := ValidateWithCatalog(inline, catalog); err != nil {
				return fmt.Errorf("invalid inline graph %s: %w", node.Name, err)
			}
		}
		if node.Component != nil && node.Component.Inline != nil {
			if err := validateInlineComponentCatalog(*node.Component.Inline, catalog); err != nil {
				return fmt.Errorf("invalid inline component %s: %w", node.Name, err)
			}
		}
	}
	if err := validateConnectionTypes(spec, contracts); err != nil {
		return err
	}
	exitContract := contracts[spec.Exit]
	if err := validateOutputContract(spec.Exit, exitContract.Outputs, spec.Contract.Outputs, spec.ExitKeymap); err != nil {
		return err
	}
	return nil
}

func validateConnectionTypes(spec Spec, contracts map[string]ContractDefinition) error {
	if err := checkConnection(contracts, "graph input", spec.Entry, spec.Contract.Inputs, spec.EntryKeymap); err != nil {
		return err
	}
	for _, node := range spec.Nodes {
		if node.Options == nil {
			continue
		}
		if err := checkNodeConnections(node, contracts); err != nil {
			return err
		}
	}
	return nil
}

func checkNodeConnections(node NodeSpec, contracts map[string]ContractDefinition) error {
	nextTargets := make(map[string]struct{}, len(node.Options.Next))
	for _, target := range node.Options.Next {
		nextTargets[target] = struct{}{}
	}
	if node.Router == nil {
		targets := make(map[string]struct{}, len(nextTargets)+len(node.Options.Keymaps))
		for target := range nextTargets {
			targets[target] = struct{}{}
		}
		for target := range node.Options.Keymaps {
			targets[target] = struct{}{}
		}
		for target := range targets {
			if err := checkConnection(contracts, node.Name, target, contracts[node.Name].Outputs, node.Options.Keymaps[target]); err != nil {
				return err
			}
		}
		return nil
	}
	// 路由器节点没有 actor。空 payload 按它收到的输入做类型检查，不把契约上的输出当成已经送出。
	inherited := contracts[node.Name].Inputs
	routedTargets := map[string]struct{}{}
	for _, routes := range node.Router.Branches {
		for _, route := range routes {
			routedTargets[route.Target] = struct{}{}
			fields := inherited
			if route.Payload != nil {
				payload, err := routePayloadFields(node.Name, route.Target, route.Payload, contracts[node.Name].Outputs)
				if err != nil {
					return err
				}
				fields = payload
			}
			if err := checkConnection(contracts, node.Name, route.Target, fields, node.Options.Keymaps[route.Target]); err != nil {
				return err
			}
		}
	}
	for target := range nextTargets {
		if _, routed := routedTargets[target]; routed {
			continue
		}
		if err := checkConnection(contracts, node.Name, target, inherited, node.Options.Keymaps[target]); err != nil {
			return err
		}
	}
	for target, mapping := range node.Options.Keymaps {
		if _, inNext := nextTargets[target]; inNext {
			continue
		}
		if err := checkConnection(contracts, node.Name, target, inherited, mapping); err != nil {
			return err
		}
	}
	return nil
}

func checkConnection(contracts map[string]ContractDefinition, source, target string, fields map[string]FieldDefinition, mapping map[string]string) error {
	targetContract := contracts[target]
	for sourceKey, targetKey := range mapping {
		if targetKey == "" {
			continue
		}
		if _, exists := fields[sourceKey]; !exists {
			return fmt.Errorf("connection %s -> %s maps unknown output field: %s", source, target, sourceKey)
		}
		if _, exists := targetContract.Inputs[targetKey]; !exists {
			return fmt.Errorf("connection %s -> %s maps to unknown input field: %s", source, target, targetKey)
		}
	}
	for sourceKey, sourceField := range fields {
		targetKey := sourceKey
		if mapped, exists := mapping[sourceKey]; exists {
			if mapped == "" {
				continue
			}
			targetKey = mapped
		}
		targetField, exists := targetContract.Inputs[targetKey]
		if !exists {
			continue
		}
		if !typeAssignable(sourceField.TypeDefinition, targetField.TypeDefinition) {
			return fmt.Errorf("connection %s.%s -> %s.%s has incompatible type %s -> %s", source, sourceKey, target, targetKey, formatType(sourceField.TypeDefinition), formatType(targetField.TypeDefinition))
		}
	}
	return nil
}

func validateNodeName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("node name is required")
	}
	if strings.ContainsAny(name, "\"\\'.#$@^%*&(){}[]|;:<>,?`~ ") {
		return fmt.Errorf("invalid node name %q: contains illegal characters", name)
	}
	switch name {
	case "__START__", "__END__", "__SYS__", "__SLOT__", "__SHARE__", "__BUFFER__", "__RACK__":
		return fmt.Errorf("invalid node name %q: reserved name", name)
	}
	return nil
}

func validateNode(node NodeSpec, hasGraphRetry bool) error {
	variants := 0
	if node.Actor != nil {
		variants++
	}
	if node.Router != nil {
		variants++
	}
	if node.Graph != nil {
		variants++
	}
	if node.Component != nil {
		variants++
	}
	if node.Resource != nil {
		variants++
	}
	if variants != 1 {
		return fmt.Errorf("exactly one of actor, router, graph, component, or resource is required")
	}
	if node.Options != nil {
		if err := validateNodePolicy(node.Options.Policy, hasGraphRetry); err != nil {
			return fmt.Errorf("invalid policy: %w", err)
		}
	}
	if node.Contract != nil {
		if node.Contract.AllowCustomInputs || node.Contract.AllowCustomOutputs || len(node.Contract.TypeParams) != 0 {
			return fmt.Errorf("node contract cannot grant custom fields or define type parameters")
		}
		if err := validateContract(*node.Contract); err != nil {
			return fmt.Errorf("invalid contract: %w", err)
		}
	}
	if node.Actor != nil {
		if strings.TrimSpace(node.Actor.Id) == "" {
			return fmt.Errorf("actor id is required")
		}
		return validateJSONValue("actor config", node.Actor.Config)
	}
	if node.Router != nil {
		if strings.TrimSpace(node.Router.Id) == "" {
			return fmt.Errorf("router id is required")
		}
		return validateJSONValue("router config", node.Router.Config)
	}
	if node.Graph != nil {
		hasID := strings.TrimSpace(node.Graph.Id) != ""
		hasInline := node.Graph.Inline != nil
		if hasID == hasInline {
			return fmt.Errorf("graph requires exactly one of id or inline")
		}
		if hasInline {
			if len(node.Graph.Config) != 0 {
				return fmt.Errorf("inline graph does not accept config")
			}
			if err := Validate(*node.Graph.Inline); err != nil {
				return fmt.Errorf("invalid inline graph: %w", err)
			}
			return nil
		}
		return validateJSONValue("graph config", node.Graph.Config)
	}
	if node.Resource != nil {
		if strings.TrimSpace(node.Resource.Id) == "" {
			return fmt.Errorf("resource id is required")
		}
		return validateJSONValue("resource config", node.Resource.Config)
	}
	if node.Options != nil {
		return fmt.Errorf("component does not accept node options")
	}
	hasID := strings.TrimSpace(node.Component.Id) != ""
	hasInline := node.Component.Inline != nil
	if hasID == hasInline {
		return fmt.Errorf("component requires exactly one of id or inline")
	}
	if hasInline {
		if len(node.Component.Config) != 0 {
			return fmt.Errorf("inline component does not accept config")
		}
		if err := validateInlineComponent(*node.Component.Inline, hasGraphRetry); err != nil {
			return fmt.Errorf("invalid inline component: %w", err)
		}
		return nil
	}
	return validateJSONValue("component config", node.Component.Config)
}

func validateInlineComponent(inline IslandSpec, hasGraphRetry bool) error {
	if strings.TrimSpace(inline.Root) == "" {
		return fmt.Errorf("component root is required")
	}
	nodes, err := validateNodeSet(inline.Nodes, inline.AsyncBook, hasGraphRetry)
	if err != nil {
		return err
	}
	root, exists := nodes[inline.Root]
	if !exists {
		return fmt.Errorf("component root not found: %s", inline.Root)
	}
	if !nodeIsDock(root) {
		return fmt.Errorf("component root must be dock: %s", inline.Root)
	}
	return nil
}

func validateInlineComponentCatalog(inline IslandSpec, catalog Catalog) error {
	contracts := make(map[string]ContractDefinition, len(inline.Nodes))
	for _, node := range inline.Nodes {
		contract, err := resolveNodeContract(node, catalog)
		if err != nil {
			return err
		}
		contracts[node.Name] = contract
		if node.Graph != nil && node.Graph.Inline != nil {
			nested := *node.Graph.Inline
			nested.Contract = contract
			if err := ValidateWithCatalog(nested, catalog); err != nil {
				return fmt.Errorf("invalid inline graph %s: %w", node.Name, err)
			}
		}
		if node.Component != nil && node.Component.Inline != nil {
			if err := validateInlineComponentCatalog(*node.Component.Inline, catalog); err != nil {
				return fmt.Errorf("invalid inline component %s: %w", node.Name, err)
			}
		}
	}
	for _, node := range inline.Nodes {
		if node.Options == nil {
			continue
		}
		if err := checkNodeConnections(node, contracts); err != nil {
			return err
		}
	}
	return nil
}

func validateContract(contract ContractDefinition) error {
	seenParams := map[string]struct{}{}
	for _, name := range contract.TypeParams {
		if err := validateTypeParamName(name); err != nil {
			return fmt.Errorf("invalid type parameter %s: %w", name, err)
		}
		if _, exists := seenParams[name]; exists {
			return fmt.Errorf("duplicate type parameter: %s", name)
		}
		seenParams[name] = struct{}{}
	}
	for name, arg := range contract.TypeArgs {
		if err := validateTypeParamName(name); err != nil {
			return fmt.Errorf("invalid type argument %s: %w", name, err)
		}
		if err := validateType(arg); err != nil {
			return fmt.Errorf("invalid type argument %s: %w", name, err)
		}
		if containsTypeParam(arg) {
			return fmt.Errorf("type argument %s cannot reference type parameters", name)
		}
	}
	for direction, fields := range map[string]map[string]FieldDefinition{
		"input":  contract.Inputs,
		"output": contract.Outputs,
	} {
		for name, field := range fields {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("%s field name is empty", direction)
			}
			if err := validateType(field.TypeDefinition); err != nil {
				return fmt.Errorf("invalid %s field %s: %w", direction, name, err)
			}
		}
	}
	return nil
}

func validateTypeParamName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("name is required")
	}
	if strings.HasPrefix(name, "$") {
		return fmt.Errorf("name must not include '$' prefix")
	}
	if strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n") {
		return fmt.Errorf("invalid name: %q", name)
	}
	return nil
}

func isTypeParamReference(spec TypeDefinition) bool {
	return strings.HasPrefix(spec.Type, "$")
}

func containsTypeParam(spec TypeDefinition) bool {
	if isTypeParamReference(spec) {
		return true
	}
	return spec.Element != nil && containsTypeParam(*spec.Element)
}

func validateType(spec TypeDefinition) error {
	if strings.TrimSpace(spec.Type) == "" {
		return fmt.Errorf("type is required")
	}
	if strings.TrimSpace(spec.Type) != spec.Type || strings.ContainsAny(spec.Type, " \t\r\n") {
		return fmt.Errorf("invalid type name: %q", spec.Type)
	}
	if spec.Type == TypeArray {
		if spec.Element == nil {
			return fmt.Errorf("array element type is required")
		}
		if err := validateType(*spec.Element); err != nil {
			return fmt.Errorf("invalid array element: %w", err)
		}
		return nil
	}
	if spec.Element != nil {
		return fmt.Errorf("element is only valid for array")
	}
	return nil
}

func validateCatalog(catalog Catalog) error {
	validateDefinitions := func(kind string, definitions map[string]Definition) error {
		for id, definition := range definitions {
			if strings.TrimSpace(id) == "" || strings.TrimSpace(definition.Id) == "" {
				return fmt.Errorf("%s definition id is required", kind)
			}
			if id != definition.Id {
				return fmt.Errorf("%s definition key %s does not match id %s", kind, id, definition.Id)
			}
			if len(definition.Contract.TypeArgs) != 0 {
				return fmt.Errorf("%s definition %s contract cannot declare type arguments", kind, id)
			}
			if err := validateContract(definition.Contract); err != nil {
				return fmt.Errorf("invalid %s definition %s contract: %w", kind, id, err)
			}
		}
		return nil
	}
	if err := validateDefinitions("actor", catalog.Actors); err != nil {
		return err
	}
	if err := validateDefinitions("graph", catalog.Graphs); err != nil {
		return err
	}
	if err := validateDefinitions("component", catalog.Components); err != nil {
		return err
	}
	if err := validateDefinitions("resource", catalog.Resources); err != nil {
		return err
	}
	for id, definition := range catalog.Routers {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(definition.Id) == "" {
			return fmt.Errorf("router definition id is required")
		}
		if id != definition.Id {
			return fmt.Errorf("router definition key %s does not match id %s", id, definition.Id)
		}
		if len(definition.Contract.TypeArgs) != 0 {
			return fmt.Errorf("router definition %s contract cannot declare type arguments", id)
		}
		if err := validateContract(definition.Contract); err != nil {
			return fmt.Errorf("invalid router definition %s contract: %w", id, err)
		}
	}
	return nil
}

func resolveNodeContract(node NodeSpec, catalog Catalog) (ContractDefinition, error) {
	var contract ContractDefinition
	switch {
	case node.Actor != nil:
		definition, exists := catalog.Actors[node.Actor.Id]
		if !exists {
			return ContractDefinition{}, fmt.Errorf("node %s uses unknown actor: %s", node.Name, node.Actor.Id)
		}
		contract = definition.Contract
	case node.Router != nil:
		definition, exists := catalog.Routers[node.Router.Id]
		if !exists {
			return ContractDefinition{}, fmt.Errorf("node %s uses unknown router: %s", node.Name, node.Router.Id)
		}
		contract = definition.Contract
	case node.Graph != nil:
		if node.Graph.Inline != nil {
			contract = node.Graph.Inline.Contract
		} else {
			definition, exists := catalog.Graphs[node.Graph.Id]
			if !exists {
				return ContractDefinition{}, fmt.Errorf("node %s uses unknown graph: %s", node.Name, node.Graph.Id)
			}
			contract = definition.Contract
		}
	case node.Resource != nil:
		definition, exists := catalog.Resources[node.Resource.Id]
		if !exists {
			return ContractDefinition{}, fmt.Errorf("node %s uses unknown resource: %s", node.Name, node.Resource.Id)
		}
		contract = definition.Contract
	case node.Component != nil:
		if node.Component.Inline != nil {
			// 组件对外就是 root。内联组件没有注册契约，外面连到它时按 root 的契约检查。
			// The component's public face is its root. An inline component has no registered contract, so outside connections use the root contract.
			var root NodeSpec
			found := false
			for _, inner := range node.Component.Inline.Nodes {
				if inner.Name == node.Component.Inline.Root {
					root = inner
					found = true
					break
				}
			}
			if !found {
				return ContractDefinition{}, fmt.Errorf("node %s component root not found: %s", node.Name, node.Component.Inline.Root)
			}
			resolved, err := resolveNodeContract(root, catalog)
			if err != nil {
				return ContractDefinition{}, err
			}
			contract = resolved
		} else {
			definition, exists := catalog.Components[node.Component.Id]
			if !exists {
				return ContractDefinition{}, fmt.Errorf("node %s uses unknown component: %s", node.Name, node.Component.Id)
			}
			contract = definition.Contract
		}
	}
	return mergeNodeContract(node.Name, contract, node.Contract)
}

func cloneFieldDefinitions(fields map[string]FieldDefinition) map[string]FieldDefinition {
	cloned := make(map[string]FieldDefinition, len(fields))
	for name, field := range fields {
		field.TypeDefinition = cloneTypeDefinition(field.TypeDefinition)
		cloned[name] = field
	}
	return cloned
}

func mergeNodeContract(node string, base ContractDefinition, custom *ContractDefinition) (ContractDefinition, error) {
	args, err := resolveTypeArgs(node, base.TypeParams, custom)
	if err != nil {
		return ContractDefinition{}, err
	}
	baseInputs, err := substituteFieldDefinitions(base.Inputs, args)
	if err != nil {
		return ContractDefinition{}, fmt.Errorf("node %s base inputs: %w", node, err)
	}
	baseOutputs, err := substituteFieldDefinitions(base.Outputs, args)
	if err != nil {
		return ContractDefinition{}, fmt.Errorf("node %s base outputs: %w", node, err)
	}
	mergeFields := func(direction string, fixed, declared map[string]FieldDefinition, allowCustom bool) (map[string]FieldDefinition, error) {
		merged := cloneFieldDefinitions(fixed)
		for name, field := range declared {
			field, err := substituteFieldDefinition(field, args)
			if err != nil {
				return nil, fmt.Errorf("node %s %s field %s: %w", node, direction, name, err)
			}
			definition, exists := fixed[name]
			if !exists {
				if !allowCustom {
					return nil, fmt.Errorf("node %s does not allow custom %s field: %s", node, direction, name)
				}
				merged[name] = field
				continue
			}
			if !typeAssignable(field.TypeDefinition, definition.TypeDefinition) {
				return nil, fmt.Errorf("node %s %s field %s cannot refine %s to %s", node, direction, name, formatType(definition.TypeDefinition), formatType(field.TypeDefinition))
			}
			if field.Description == "" {
				field.Description = definition.Description
			}
			merged[name] = field
		}
		return merged, nil
	}
	if custom == nil {
		return ContractDefinition{
			Inputs:  baseInputs,
			Outputs: baseOutputs,
		}, nil
	}
	inputs, err := mergeFields("input", baseInputs, custom.Inputs, base.AllowCustomInputs)
	if err != nil {
		return ContractDefinition{}, err
	}
	outputs, err := mergeFields("output", baseOutputs, custom.Outputs, base.AllowCustomOutputs)
	if err != nil {
		return ContractDefinition{}, err
	}
	return ContractDefinition{Inputs: inputs, Outputs: outputs}, nil
}

func resolveTypeArgs(node string, params []string, custom *ContractDefinition) (map[string]TypeDefinition, error) {
	paramsByName := map[string]struct{}{}
	for _, name := range params {
		paramsByName[name] = struct{}{}
	}
	args := map[string]TypeDefinition{}
	if custom != nil {
		for name, arg := range custom.TypeArgs {
			if _, exists := paramsByName[name]; !exists {
				return nil, fmt.Errorf("node %s declares unknown type argument: %s", node, name)
			}
			args[name] = cloneTypeDefinition(arg)
		}
	}
	for _, name := range params {
		if _, exists := args[name]; !exists {
			return nil, fmt.Errorf("node %s requires type argument: %s", node, name)
		}
	}
	return args, nil
}

func substituteFieldDefinitions(fields map[string]FieldDefinition, args map[string]TypeDefinition) (map[string]FieldDefinition, error) {
	if fields == nil {
		return nil, nil
	}
	result := make(map[string]FieldDefinition, len(fields))
	for name, field := range fields {
		replaced, err := substituteFieldDefinition(field, args)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", name, err)
		}
		result[name] = replaced
	}
	return result, nil
}

func substituteFieldDefinition(field FieldDefinition, args map[string]TypeDefinition) (FieldDefinition, error) {
	replaced, err := substituteTypeDefinition(field.TypeDefinition, args)
	if err != nil {
		return FieldDefinition{}, err
	}
	field.TypeDefinition = replaced
	return field, nil
}

func substituteTypeDefinition(spec TypeDefinition, args map[string]TypeDefinition) (TypeDefinition, error) {
	if isTypeParamReference(spec) {
		name := strings.TrimPrefix(spec.Type, "$")
		arg, exists := args[name]
		if !exists {
			return TypeDefinition{}, fmt.Errorf("unknown type parameter: %s", name)
		}
		result := cloneTypeDefinition(arg)
		if spec.Nullable {
			result.Nullable = true
		}
		return result, nil
	}
	result := cloneTypeDefinition(spec)
	if result.Element != nil {
		element, err := substituteTypeDefinition(*result.Element, args)
		if err != nil {
			return TypeDefinition{}, err
		}
		result.Element = &element
	}
	return result, nil
}

func validateOutputContract(source string, actual, declared map[string]FieldDefinition, mapping map[string]string) error {
	for sourceKey, targetKey := range mapping {
		if _, exists := actual[sourceKey]; !exists {
			return fmt.Errorf("exit node %s maps unknown output field: %s", source, sourceKey)
		}
		if _, exists := declared[targetKey]; !exists {
			return fmt.Errorf("exit node %s maps to unknown graph output field: %s", source, targetKey)
		}
	}
	for sourceKey, sourceField := range actual {
		targetKey := sourceKey
		if mapped, exists := mapping[sourceKey]; exists {
			targetKey = mapped
		}
		if targetKey == "" {
			continue
		}
		target, exists := declared[targetKey]
		if !exists {
			continue
		}
		if !typeAssignable(sourceField.TypeDefinition, target.TypeDefinition) {
			return fmt.Errorf("exit node %s output %s has incompatible type %s -> %s", source, sourceKey, formatType(sourceField.TypeDefinition), formatType(target.TypeDefinition))
		}
	}
	return nil
}

func typeAssignable(source, target TypeDefinition) bool {
	if target.Type == TypeAny {
		return true
	}
	if source.Type == TypeNull {
		return target.Type == TypeNull || target.Nullable
	}
	if source.Nullable && !target.Nullable {
		return false
	}
	if source.Type == TypeAny {
		return target.Type == TypeAny
	}
	if source.Type != target.Type {
		return false
	}
	if source.Type != TypeArray {
		return true
	}
	if source.Element == nil {
		return true
	}
	if target.Element == nil {
		return false
	}
	return typeAssignable(*source.Element, *target.Element)
}

func formatType(spec TypeDefinition) string {
	if spec.Type == TypeNull {
		return TypeNull
	}
	value := spec.Type
	if spec.Type == TypeArray && spec.Element != nil {
		value = "array<" + formatType(*spec.Element) + ">"
	}
	if spec.Nullable {
		value += "?"
	}
	return value
}

func routePayloadFields(source, target string, payload map[string]any, fields map[string]FieldDefinition) (map[string]FieldDefinition, error) {
	payloadFields := inferPayloadContract(payload)
	result := make(map[string]FieldDefinition, len(payloadFields))
	for name, payloadField := range payloadFields {
		field, exists := fields[name]
		if !exists {
			result[name] = payloadField
			continue
		}
		if !typeAssignable(payloadField.TypeDefinition, field.TypeDefinition) {
			return nil, fmt.Errorf("route payload %s.%s -> %s has incompatible type %s -> %s", source, name, target, formatType(payloadField.TypeDefinition), formatType(field.TypeDefinition))
		}
		result[name] = field
	}
	return result, nil
}

func inferPayloadContract(payload map[string]any) map[string]FieldDefinition {
	fields := make(map[string]FieldDefinition, len(payload))
	for name, value := range payload {
		fields[name] = FieldDefinition{TypeDefinition: inferType(value)}
	}
	return fields
}

func inferType(value any) TypeDefinition {
	switch typed := value.(type) {
	case nil:
		return TypeDefinition{Type: TypeNull}
	case bool:
		return TypeDefinition{Type: TypeBoolean}
	case string:
		return TypeDefinition{Type: TypeString}
	case float64:
		return TypeDefinition{Type: TypeNumber}
	case []any:
		if len(typed) == 0 {
			// 空数组没有元素类型，可以赋给任何数组。
			// An empty array has no element type and is assignable to any array.
			return TypeDefinition{Type: TypeArray}
		}
		element := inferType(typed[0])
		for _, item := range typed[1:] {
			element = mergeElementType(element, inferType(item))
		}
		return TypeDefinition{Type: TypeArray, Element: &element}
	case map[string]any:
		return TypeDefinition{Type: TypeObject}
	default:
		return TypeDefinition{Type: TypeAny}
	}
}

// 数组元素收成双方都能赋进去的类型。null 把另一边收成可空，合不拢才是 any。
// Array elements join into a type both can inhabit. Null makes the other side nullable. Anything that still does not fit is any.
func mergeElementType(left, right TypeDefinition) TypeDefinition {
	if sameType(left, right) || typeAssignable(left, right) {
		return right
	}
	if typeAssignable(right, left) {
		return left
	}
	if left.Type == TypeArray && right.Type == TypeArray {
		// 空数组还没有元素类型。结果用另一边的数组，可空取两边的或。
		// An empty array has no element type yet. The result is the other array, and nullability is the union of both sides.
		if left.Element == nil {
			right.Nullable = right.Nullable || left.Nullable
			return right
		}
		if right.Element == nil {
			left.Nullable = left.Nullable || right.Nullable
			return left
		}
		merged := mergeElementType(*left.Element, *right.Element)
		return TypeDefinition{Type: TypeArray, Nullable: left.Nullable || right.Nullable, Element: &merged}
	}
	if left.Type == TypeNull && right.Type != TypeNull && right.Type != TypeAny {
		right.Nullable = true
		return right
	}
	if right.Type == TypeNull && left.Type != TypeNull && left.Type != TypeAny {
		left.Nullable = true
		return left
	}
	return TypeDefinition{Type: TypeAny}
}

func sameType(left, right TypeDefinition) bool {
	if left.Type != right.Type || left.Nullable != right.Nullable {
		return false
	}
	if left.Element == nil || right.Element == nil {
		return left.Element == nil && right.Element == nil
	}
	return sameType(*left.Element, *right.Element)
}

func nodeIsDock(node NodeSpec) bool {
	return node.Component != nil || node.Options != nil && node.Options.Dock
}

func validateJSONValue(name string, value any) error {
	if _, err := json.Marshal(value); err != nil {
		return fmt.Errorf("%s must be valid JSON: %w", name, err)
	}
	return nil
}

func validatePolicy(policy *PolicySpec) error {
	if policy == nil {
		return nil
	}
	if policy.Retry == nil {
		return fmt.Errorf("policy is empty")
	}
	return validateRetry(policy.Retry)
}

func validateNodePolicy(policy *NodePolicySpec, hasGraphRetry bool) error {
	if policy == nil {
		return nil
	}
	switch retry := policy.Retry.(type) {
	case nil:
		return fmt.Errorf("node policy is empty")
	case bool:
		if retry && !hasGraphRetry {
			return fmt.Errorf("graph retry policy is required")
		}
		return nil
	case *RetrySpec:
		if retry == nil {
			return fmt.Errorf("retry policy is nil")
		}
		return validateRetry(retry)
	default:
		return fmt.Errorf("retry must be boolean or policy")
	}
}

func validateRetry(retry *RetrySpec) error {
	if retry == nil {
		return nil
	}
	if retry.MaxAttempts < 1 {
		return fmt.Errorf("maxAttempts must be at least 1")
	}
	if retry.Backoff.Mode != "" && retry.Backoff.Mode != "fixed" && retry.Backoff.Mode != "exponential" {
		return fmt.Errorf("unsupported backoff mode: %s", retry.Backoff.Mode)
	}
	if retry.Backoff.Mode == "exponential" && retry.Backoff.Multiplier == 1 {
		return fmt.Errorf("exponential multiplier must be greater than 1")
	}
	var initialDelay, maxDelay time.Duration
	var err error
	if retry.Backoff.InitialDelay != "" {
		initialDelay, err = time.ParseDuration(retry.Backoff.InitialDelay)
		if err != nil || initialDelay < 0 {
			return fmt.Errorf("invalid initialDelay: %s", retry.Backoff.InitialDelay)
		}
	}
	if retry.Backoff.MaxDelay != "" {
		maxDelay, err = time.ParseDuration(retry.Backoff.MaxDelay)
		if err != nil || maxDelay < 0 {
			return fmt.Errorf("invalid maxDelay: %s", retry.Backoff.MaxDelay)
		}
	}
	if maxDelay > 0 && maxDelay < initialDelay {
		return fmt.Errorf("maxDelay cannot be less than initialDelay")
	}
	return nil
}

func validateRoute(route RouteSpec) error {
	if strings.TrimSpace(route.Target) == "" {
		return fmt.Errorf("target is required")
	}
	if route.As != "" && strings.TrimSpace(route.As) == "" {
		return fmt.Errorf("as is empty")
	}
	if route.Payload != nil {
		if err := validateJSONValue("payload", route.Payload); err != nil {
			return err
		}
	}
	seen := map[string]struct{}{}
	for index, name := range route.Await {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("await %d is empty", index)
		}
		if name == route.As {
			return fmt.Errorf("route cannot await its own promise: %s", name)
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("await contains duplicate name: %s", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}
