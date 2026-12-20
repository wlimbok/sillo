package ir

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed catalog/actors.json
var builtinActorDefinitionData []byte

//go:embed catalog/routers.json
var builtinRouterDefinitionData []byte

//go:embed catalog/resources.json
var builtinResourceDefinitionData []byte

var builtinActorDefinitions map[string]Definition
var builtinRouterDefinitions map[string]RouterDefinition
var builtinResourceDefinitions map[string]Definition

func init() {
	builtinActorDefinitions = make(map[string]Definition)
	if err := json.Unmarshal(builtinActorDefinitionData, &builtinActorDefinitions); err != nil {
		panic(fmt.Sprintf("load builtin actor definitions: %v", err))
	}
	builtinRouterDefinitions = make(map[string]RouterDefinition)
	if err := json.Unmarshal(builtinRouterDefinitionData, &builtinRouterDefinitions); err != nil {
		panic(fmt.Sprintf("load builtin router definitions: %v", err))
	}
	builtinResourceDefinitions = make(map[string]Definition)
	if err := json.Unmarshal(builtinResourceDefinitionData, &builtinResourceDefinitions); err != nil {
		panic(fmt.Sprintf("load builtin resource definitions: %v", err))
	}
}

func NewBuiltin() *Compiler {
	compiler := New()
	registerBuiltins(compiler)
	return compiler
}

func registerBuiltins(compiler *Compiler) {
	registerBaseBuiltins(compiler)
	registerRuntimeBuiltins(compiler)
	registerActionBuiltins(compiler)
	registerAIBuiltins(compiler)
}
