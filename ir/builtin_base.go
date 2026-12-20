package ir

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/internal/utils"
)

func registerBaseBuiltins(compiler *Compiler) {
	registerActor[base.Pass](compiler, "Pass", allow())
	registerActor[base.InputPick](compiler, "InputPick", allow("keys").present("keys"))
	registerActor[base.UUID](compiler, "UUID", allow())
	registerActor[base.ValueOr](compiler, "ValueOr", allow())
	registerActor[base.ValueSwitch](compiler, "ValueSwitch", allow("condition"))
	registerActor[base.ValueGetPath](compiler, "ValueGetPath", allow("value", "path"))
	registerActor[base.ValueMatchesWhere](compiler, "ValueMatchesWhere", allow("value", "where"))
	registerActor[base.Const](compiler, "Const", allow("value").present("value"))
	registerActor[base.TypeOf](compiler, "TypeOf", allow("value"))
	registerActor[base.RequireString](compiler, "RequireString", allow("value"))
	registerActor[base.RequireNumber](compiler, "RequireNumber", allow("value"))
	registerActor[base.RequireBoolean](compiler, "RequireBoolean", allow("value"))
	registerActor[base.RequireObject](compiler, "RequireObject", allow("value"))
	registerActor[base.RequireArray](compiler, "RequireArray", allow("value"))
	registerActor[base.RequireStringArray](compiler, "RequireStringArray", allow("value"))
	registerActor[base.RequireNumberArray](compiler, "RequireNumberArray", allow("value"))
	registerActor[base.RequireBooleanArray](compiler, "RequireBooleanArray", allow("value"))
	registerActor[base.RequireObjectArray](compiler, "RequireObjectArray", allow("value"))
	registerActor[base.RequireNullArray](compiler, "RequireNullArray", allow("value"))
	registerActor[base.RequireNull](compiler, "RequireNull", allow("value"))
	registerActor[base.StringFromNumber](compiler, "StringFromNumber", allow("value"))
	registerActor[base.StringFromBoolean](compiler, "StringFromBoolean", allow("value"))
	registerActor[base.NumberFromString](compiler, "NumberFromString", allow("value"))
	registerActor[base.NumberFromBoolean](compiler, "NumberFromBoolean", allow("value"))
	registerActor[base.BooleanFromString](compiler, "BooleanFromString", allow("value"))
	registerActor[base.BooleanFromNumber](compiler, "BooleanFromNumber", allow("value"))
	registerActor[base.ParseJSON](compiler, "ParseJSON", allow("value"))
	registerActor[base.StringifyJSON](compiler, "StringifyJSON", allow("value"))
	registerActor[base.ObjectFrom](compiler, "ObjectFrom", allow())
	registerActor[base.ObjectExpand](compiler, "ObjectExpand", allow("object"))
	registerActor[base.ObjectGetField](compiler, "ObjectGetField", allow("object", "key"))
	registerActor[base.ObjectSetField](compiler, "ObjectSetField", allow("object", "key", "value"))
	registerActor[base.ObjectSetFields](compiler, "ObjectSetFields", allow("object", "fields"))
	registerActor[base.ObjectDeleteField](compiler, "ObjectDeleteField", allow("object", "key"))
	registerActor[base.ObjectDeleteFields](compiler, "ObjectDeleteFields", allow("object", "keys"))
	registerActor[base.ObjectGetKeys](compiler, "ObjectGetKeys", allow("object"))
	registerActor[base.ObjectGetValues](compiler, "ObjectGetValues", allow("object"))
	registerActor[base.ObjectEntries](compiler, "ObjectEntries", allow("object"))
	registerActor[base.ObjectFromEntries](compiler, "ObjectFromEntries", allow("entries"))
	registerActor[base.ObjectPickFields](compiler, "ObjectPickFields", allow("object", "keys"))
	registerActor[base.ObjectHasField](compiler, "ObjectHasField", allow("object", "key"))
	registerActor[base.ObjectMerge](compiler, "ObjectMerge", allow("left", "right"))
	registerActor[base.ArrayFrom](compiler, "ArrayFrom", allow())
	registerActor[base.ArrayGetItem](compiler, "ArrayGetItem", allow("array", "index"))
	registerActor[base.ArraySetItem](compiler, "ArraySetItem", allow("array", "index", "value"))
	registerActor[base.ArrayDeleteItem](compiler, "ArrayDeleteItem", allow("array", "index"))
	registerActor[base.ArrayAppendItem](compiler, "ArrayAppendItem", allow("array"))
	registerActor[base.ArrayConcat](compiler, "ArrayConcat", allow())
	registerActor[base.ArrayDifference](compiler, "ArrayDifference", allow())
	registerActor[base.ArrayIntersection](compiler, "ArrayIntersection", allow())
	registerActor[base.ArraySlice](compiler, "ArraySlice", allow("array", "start", "end"))
	registerActor[base.ArraySplit](compiler, "ArraySplit", allow("array", "index"))
	registerActor[base.ArrayReverse](compiler, "ArrayReverse", allow("array"))
	registerActor[base.ArrayMap](compiler, "ArrayMap", allow("mapper", "array").nonBlank("mapper"))
	registerActor[base.ArrayFilter](compiler, "ArrayFilter", allow("predicate", "array").nonBlank("predicate"))
	registerActor[base.ArrayFind](compiler, "ArrayFind", allow("predicate", "array").nonBlank("predicate"))
	registerActor[base.ArraySome](compiler, "ArraySome", allow("predicate", "array").nonBlank("predicate"))
	registerActor[base.ArrayEvery](compiler, "ArrayEvery", allow("predicate", "array").nonBlank("predicate"))
	registerActor[base.ArrayReduce](compiler, "ArrayReduce", allow("reducer", "array", "initial").nonBlank("reducer"))
	registerActor[base.ArraySomeWhere](compiler, "ArraySomeWhere", allow("array", "where"))
	registerActor[base.ArrayEveryWhere](compiler, "ArrayEveryWhere", allow("array", "where"))
	registerActor[base.ArrayFilterWhere](compiler, "ArrayFilterWhere", allow("array", "where"))
	registerActor[base.ArrayFindWhere](compiler, "ArrayFindWhere", allow("array", "where"))
	registerActor[base.StringConcat](compiler, "StringConcat", allow())
	registerActor[base.StringTrim](compiler, "StringTrim", allow("value"))
	registerActor[base.StringReplace](compiler, "StringReplace", allow("value", "old", "new"))
	registerActor[base.StringSplit](compiler, "StringSplit", allow("value", "separator"))
	registerActor[base.StringJoin](compiler, "StringJoin", allow("values", "separator"))
	registerActor[base.PathAbs](compiler, "PathAbs", allow("path"))
	registerActor[base.Negate](compiler, "Negate", allow("left"))
	registerActor[base.Abs](compiler, "Abs", allow("left"))
	registerActor[base.Floor](compiler, "Floor", allow("left"))
	registerActor[base.Ceil](compiler, "Ceil", allow("left"))
	registerActor[base.Round](compiler, "Round", allow("left"))
	registerActor[base.Add](compiler, "Add", allow("left", "right"))
	registerActor[base.Subtract](compiler, "Subtract", allow("left", "right"))
	registerActor[base.Multiply](compiler, "Multiply", allow("left", "right"))
	registerActor[base.Divide](compiler, "Divide", allow("left", "right"))
	registerActor[base.Modulo](compiler, "Modulo", allow("left", "right"))
	registerActor[base.Power](compiler, "Power", allow("left", "right"))
	registerActor[base.Minimum](compiler, "Minimum", allow("left", "right"))
	registerActor[base.Maximum](compiler, "Maximum", allow("left", "right"))
	registerActor[base.StringLength](compiler, "StringLength", allow("value"))
	registerActor[base.ArrayLength](compiler, "ArrayLength", allow("value"))
	registerActor[base.ObjectLength](compiler, "ObjectLength", allow("value"))
	registerActor[base.And](compiler, "And", allow("left", "right"))
	registerActor[base.Or](compiler, "Or", allow("left", "right"))
	registerActor[base.All](compiler, "All", allow())
	registerActor[base.Any](compiler, "Any", allow())
	registerActor[base.Not](compiler, "Not", allow("left"))
	registerActor[base.Equal](compiler, "Equal", allow("left", "right"))
	registerActor[base.NotEqual](compiler, "NotEqual", allow("left", "right"))
	registerActor[base.NumberGreaterThan](compiler, "NumberGreaterThan", allow("left", "right"))
	registerActor[base.NumberGreaterOrEqual](compiler, "NumberGreaterOrEqual", allow("left", "right"))
	registerActor[base.NumberLessThan](compiler, "NumberLessThan", allow("left", "right"))
	registerActor[base.NumberLessOrEqual](compiler, "NumberLessOrEqual", allow("left", "right"))
	registerActor[base.Between](compiler, "Between", allow("value", "min", "max", "minInclusive", "maxInclusive"))
	registerActor[base.StringGreaterThan](compiler, "StringGreaterThan", allow("left", "right"))
	registerActor[base.StringGreaterOrEqual](compiler, "StringGreaterOrEqual", allow("left", "right"))
	registerActor[base.StringLessThan](compiler, "StringLessThan", allow("left", "right"))
	registerActor[base.StringLessOrEqual](compiler, "StringLessOrEqual", allow("left", "right"))
	registerActor[base.StringContains](compiler, "StringContains", allow("left", "right"))
	registerActor[base.ArrayContains](compiler, "ArrayContains", allow("left", "right"))
	registerActor[base.ObjectContains](compiler, "ObjectContains", allow("left", "right"))
	registerActor[base.StringEmpty](compiler, "StringEmpty", allow("value"))
	registerActor[base.ArrayEmpty](compiler, "ArrayEmpty", allow("value"))
	registerActor[base.ObjectEmpty](compiler, "ObjectEmpty", allow("value"))
	registerActor[base.Select](compiler, "Select", allow("condition", "whenTrue", "whenFalse"))
	registerActor[base.Assert](compiler, "Assert", allow("message", "condition"))
	registerRouter[base.BoolRouter](compiler, "BoolRouter", allow("value"), branches("true", "false"))
	registerRouter[base.NullRouter](compiler, "NullRouter", allow("value"), branches("null", "nonNull"))
	registerRouter[base.EmptyRouter](compiler, "EmptyRouter", allow("value"), branches("empty", "nonEmpty"))
	registerSwitchRouter(compiler)
	registerRouter[base.PassRouter](compiler, "PassRouter", allow(), branches("_").only())
	registerRouter[base.RoutesRouter](compiler, "RoutesRouter", allow("routes"), noBranches())
	registerRouter[base.MapRoutesRouter](compiler, "MapRoutesRouter", allow("routes"), branches("_"))
}

func registerSwitchRouter(compiler *Compiler) {
	compiler.RegisterRouter(builtinRouterDefinitions["SwitchRouter"], func(spec RouterSpec) (graph.Router, error) {
		if err := utils.RejectUnknownKeysMap(spec.Config, "SwitchRouter config has an unknown key", "sourceValueType", "value"); err != nil {
			return nil, err
		}
		if err := utils.RequireAllowedKeyValueMap(spec.Config,
			"SwitchRouter config only accepts 'sourceValueType' key with allowed values",
			"sourceValueType", "string", "number"); err != nil {
			return nil, err
		}
		configured := spec.Config["value"]
		if configured != nil {
			switch spec.Config["sourceValueType"] {
			case "number":
				if _, ok := configured.(float64); !ok {
					return nil, fmt.Errorf("SwitchRouter value must be a number")
				}
			case "string":
				if _, ok := configured.(string); !ok {
					return nil, fmt.Errorf("SwitchRouter value must be a string")
				}
			}
		}
		built, err := prepareBranches("SwitchRouter", spec.Branches, branches("_"))
		if err != nil {
			return nil, err
		}
		switch spec.Config["sourceValueType"] {
		case "number":
			normalized := make(map[string][]graph.Route, len(built))
			normalized["_"] = built["_"]
			// 分支名收成十进制。同一个数的两种写法不能各留一条路由。
			// Branch names are stored in decimal form. Two spellings of the same number cannot each keep a route.
			seen := map[string]string{}
			for rawMatch, routes := range built {
				if rawMatch == "_" {
					continue
				}
				match, err := strconv.ParseFloat(rawMatch, 64)
				if err != nil {
					return nil, fmt.Errorf("SwitchRouter has invalid numeric branch %q: %w", rawMatch, err)
				}
				key := strconv.FormatFloat(match, 'f', -1, 64)
				if previous, exists := seen[key]; exists {
					return nil, fmt.Errorf("SwitchRouter numeric branches %q and %q are the same number", previous, rawMatch)
				}
				seen[key] = rawMatch
				normalized[key] = routes
			}
			return base.SwitchRouter[float64]{Branches: normalized, Value: configured}, nil
		case "string":
			return base.SwitchRouter[string]{Branches: built, Value: configured}, nil
		default:
			return nil, fmt.Errorf("SwitchRouter has invalid source value type %q", spec.Config["sourceValueType"])
		}
	})
}

func validRouteSpecs(routes []RouteSpec) bool {
	for _, route := range routes {
		if strings.TrimSpace(route.Target) == "" {
			return false
		}
	}
	return true
}

func buildRouterBranches(branches map[string][]RouteSpec) (map[string][]graph.Route, error) {
	if branches == nil {
		return nil, nil
	}
	result := make(map[string][]graph.Route, len(branches))
	for branch, routeSpecs := range branches {
		routes := make([]graph.Route, len(routeSpecs))
		for i, routeSpec := range routeSpecs {
			payload, err := utils.ConvertByJSON[map[string]*objects.Value](routeSpec.Payload)
			if err != nil {
				return nil, fmt.Errorf("router branch %s route %d payload: %w", branch, i, err)
			}
			routes[i] = graph.Route{
				Target:  routeSpec.Target,
				Payload: payload,
				As:      routeSpec.As,
				Await:   slices.Clone(routeSpec.Await),
			}
		}
		result[branch] = routes
	}
	return result, nil
}
