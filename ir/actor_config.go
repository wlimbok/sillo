package ir

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/utils"
)

// configSpec 描述一份 config 接受哪些字段。
// present 的字段必须出现，值可以是 null、0 或空。nonBlank 的字段解码后必须是非空白字符串。
// configSpec describes which config fields are accepted.
// A present field must appear; its value may be null, 0, or empty. A nonBlank field must decode to a non-blank string.
type configSpec struct {
	keys         []string
	presentKeys  []string
	nonBlankKeys []string
}

func allow(keys ...string) configSpec {
	return configSpec{keys: append([]string{}, keys...)}
}

func (spec configSpec) present(keys ...string) configSpec {
	spec.keys = append(append([]string{}, spec.keys...), keys...)
	spec.presentKeys = append([]string{}, keys...)
	return spec
}

func (spec configSpec) nonBlank(keys ...string) configSpec {
	spec.keys = append(append([]string{}, spec.keys...), keys...)
	spec.nonBlankKeys = append([]string{}, keys...)
	return spec
}

// registerActor 用结构体字段承载 config。没有额外约束且未配置时使用零值，零值也是默认值。
// registerActor stores config in struct fields. With no extra constraint, an empty config uses the zero value, and the zero value is a default.
func registerActor[T graph.Actor](compiler *Compiler, id string, spec configSpec) {
	compiler.RegisterActor(builtinActorDefinitions[id], func(actorSpec ActorSpec) (graph.Actor, error) {
		actor, err := decodeConfig[T](id, actorSpec.Config, spec)
		if err != nil {
			return nil, err
		}
		return actor, nil
	})
}

func registerResource[T graph.Resource](compiler *Compiler, id string, spec configSpec) {
	compiler.RegisterResource(builtinResourceDefinitions[id], func(resourceSpec ResourceSpec) (graph.Resource, error) {
		resource, err := decodeConfig[T](id, resourceSpec.Config, spec)
		if err != nil {
			return nil, err
		}
		return resource, nil
	})
}

// branchSpec 描述 router 接受哪些分支。names 里的分支必须出现。only 为真时不接受除此之外的分支。none 为真时不接受任何分支。
// branchSpec describes which branches a router accepts. Named branches must appear. only rejects any other branch. none rejects every branch.
type branchSpec struct {
	names     []string
	exclusive bool
	none      bool
}

func branches(names ...string) branchSpec {
	return branchSpec{names: append([]string{}, names...)}
}

func (spec branchSpec) only() branchSpec {
	spec.exclusive = true
	return spec
}

func noBranches() branchSpec {
	return branchSpec{none: true}
}

// registerRouter 解码 config，并把分支表写入 Branches 字段。
// registerRouter decodes config and writes the branch table into the Branches field.
func registerRouter[T graph.Router](compiler *Compiler, id string, config configSpec, branches branchSpec) {
	compiler.RegisterRouter(builtinRouterDefinitions[id], func(routerSpec RouterSpec) (graph.Router, error) {
		node, err := decodeConfig[T](id, routerSpec.Config, config)
		if err != nil {
			return nil, err
		}
		if branches.none {
			if len(routerSpec.Branches) != 0 {
				return nil, fmt.Errorf("%s does not accept branches", id)
			}
			return node, nil
		}
		built, err := prepareBranches(id, routerSpec.Branches, branches)
		if err != nil {
			return nil, err
		}
		if err := setRouterBranches(&node, built); err != nil {
			return nil, err
		}
		return node, nil
	})
}

func prepareBranches(id string, src map[string][]RouteSpec, spec branchSpec) (map[string][]graph.Route, error) {
	if err := utils.RequireValidValueMap(src, fmt.Sprintf("%s requires valid branch mappings", id), validRouteSpecs, spec.names...); err != nil {
		return nil, err
	}
	if spec.exclusive {
		if err := utils.RejectUnknownKeysMap(src, fmt.Sprintf("%s has an unknown branch", id), spec.names...); err != nil {
			return nil, err
		}
	}
	return buildRouterBranches(src)
}

func setRouterBranches[T any](node *T, branches map[string][]graph.Route) error {
	field := reflect.ValueOf(node).Elem().FieldByName("Branches")
	if !field.IsValid() || !field.CanSet() || field.Type() != reflect.TypeOf(branches) {
		return fmt.Errorf("router has no Branches field")
	}
	if branches == nil {
		field.Set(reflect.Zero(field.Type()))
		return nil
	}
	field.Set(reflect.ValueOf(branches))
	return nil
}

func decodeConfig[T any](id string, config map[string]any, spec configSpec) (T, error) {
	var zero T
	if len(config) == 0 && len(spec.presentKeys) == 0 && len(spec.nonBlankKeys) == 0 {
		return zero, nil
	}
	if len(config) > 0 {
		if len(spec.keys) == 0 {
			return zero, fmt.Errorf("%s does not accept config", id)
		}
		if err := utils.RejectUnknownKeysMap(config, fmt.Sprintf("%s config has an unknown key", id), spec.keys...); err != nil {
			return zero, err
		}
	}
	for _, key := range spec.presentKeys {
		if _, ok := config[key]; !ok {
			return zero, fmt.Errorf("%s requires %s config", id, key)
		}
	}
	decoded := zero
	if len(config) > 0 {
		converted, err := utils.ConvertByJSON[T](config)
		if err != nil {
			return zero, err
		}
		decoded = converted
	}
	for _, key := range spec.nonBlankKeys {
		value, ok := configString(decoded, key)
		if !ok {
			return zero, fmt.Errorf("%s config field %s is not a string", id, key)
		}
		if strings.TrimSpace(value) == "" {
			return zero, fmt.Errorf("%s requires %s config", id, key)
		}
	}
	return decoded, nil
}

func configString(value any, key string) (string, bool) {
	reflected := reflect.ValueOf(value)
	if reflected.Kind() == reflect.Pointer {
		if reflected.IsNil() {
			return "", false
		}
		reflected = reflected.Elem()
	}
	if reflected.Kind() != reflect.Struct {
		return "", false
	}
	typed := reflected.Type()
	for _, field := range validation.StructObjectFields(typed) {
		if field.Name != key {
			continue
		}
		structField := typed.Field(field.Index)
		if structField.Type.Kind() != reflect.String {
			return "", false
		}
		return reflected.Field(field.Index).String(), true
	}
	return "", false
}
