package ir

import "github.com/wlimbok/sillo/internal/jsonschema"

const (
	TypeAny     = "any"
	TypeNull    = "null"
	TypeBoolean = "boolean"
	TypeString  = "string"
	TypeNumber  = "number"
	TypeArray   = "array"
	TypeObject  = "object"
)

type Spec struct {
	Version     string              `json:"version,omitempty"`
	Id          string              `json:"id,omitempty"`
	Name        string              `json:"name,omitempty"`
	Entry       string              `json:"entry"`
	EntryKeymap map[string]string   `json:"entryKeymap,omitempty"`
	Exit        string              `json:"exit"`
	ExitKeymap  map[string]string   `json:"exitKeymap,omitempty"`
	Policy      *PolicySpec         `json:"policy,omitempty"`
	Contract    ContractDefinition  `json:"contract"`
	Nodes       []NodeSpec          `json:"nodes,omitempty"`
	AsyncBook   map[string][]string `json:"asyncBook,omitempty"`
}

type PolicySpec struct {
	Retry *RetrySpec `json:"retry,omitempty"`
}

type NodeSpec struct {
	Name      string              `json:"name"`
	Actor     *ActorSpec          `json:"actor,omitempty"`
	Router    *RouterSpec         `json:"router,omitempty"`
	Graph     *GraphSpec          `json:"graph,omitempty"`
	Component *ComponentSpec      `json:"component,omitempty"`
	Resource  *ResourceSpec       `json:"resource,omitempty"`
	Contract  *ContractDefinition `json:"contract,omitempty"`
	Options   *NodeOptionsSpec    `json:"options,omitempty"`
}

type ActorSpec struct {
	Id     string         `json:"id"`
	Config map[string]any `json:"config,omitempty"`
}

type RouterSpec struct {
	Id       string                 `json:"id"`
	Branches map[string][]RouteSpec `json:"branches,omitempty"`
	Config   map[string]any         `json:"config,omitempty"`
}

type GraphSpec struct {
	Id     string         `json:"id,omitempty"`
	Inline *Spec          `json:"inline,omitempty"`
	Config map[string]any `json:"config,omitempty"`
}

type ComponentSpec struct {
	Id     string         `json:"id,omitempty"`
	Inline *IslandSpec    `json:"inline,omitempty"`
	Config map[string]any `json:"config,omitempty"`
}

// IslandSpec 是一份组件。它不是一张图：没有 entry、exit 和 contract。
// IslandSpec is one component. It is not a graph: there is no entry, exit, or contract.
type IslandSpec struct {
	Root      string              `json:"root"`
	Nodes     []NodeSpec          `json:"nodes"`
	AsyncBook map[string][]string `json:"asyncBook,omitempty"`
}

type ResourceSpec struct {
	Id     string         `json:"id"`
	Config map[string]any `json:"config,omitempty"`
}

type NodeOptionsSpec struct {
	Dock    bool                         `json:"dock,omitempty"`
	Next    []string                     `json:"next,omitempty"`
	Keymaps map[string]map[string]string `json:"keymaps,omitempty"`
	Policy  *NodePolicySpec              `json:"policy,omitempty"`
}

type NodePolicySpec struct {
	Retry any `json:"retry,omitempty"`
}

type RetrySpec struct {
	MaxAttempts uint             `json:"maxAttempts"` // 不包含首次正常执行，只计算额外retry attempt。
	Backoff     RetryBackoffSpec `json:"backoff,omitempty"`
}

type RetryBackoffSpec struct {
	Mode         string `json:"mode,omitempty"`
	InitialDelay string `json:"initialDelay,omitempty"`
	MaxDelay     string `json:"maxDelay,omitempty"`
	Multiplier   uint   `json:"multiplier,omitempty"`
}

type RouteSpec struct {
	Target  string         `json:"target"`
	Payload map[string]any `json:"payload,omitzero"`
	As      string         `json:"as,omitempty"`
	Await   []string       `json:"await,omitempty"`
}

type Definition struct {
	Id           string                       `json:"id"`
	Title        string                       `json:"title"`
	Description  string                       `json:"description,omitempty"`
	Category     []string                     `json:"category,omitempty"`
	ConfigSchema jsonschema.Value             `json:"configSchema"`
	Contract     ContractDefinition           `json:"contract"`
	I18n         map[string]map[string]string `json:"i18n,omitempty"`
}

type RouterDefinition struct {
	Definition
	BranchesSchema jsonschema.Value `json:"branchesSchema,omitempty"`
}

type TypeDefinition struct {
	Type     string          `json:"type"`
	Element  *TypeDefinition `json:"element,omitempty"`
	Nullable bool            `json:"nullable,omitempty"`
}

type FieldDefinition struct {
	TypeDefinition
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type ContractDefinition struct {
	Inputs             map[string]FieldDefinition `json:"inputs,omitempty"`
	Outputs            map[string]FieldDefinition `json:"outputs,omitempty"`
	AllowCustomInputs  bool                       `json:"allowCustomInputs,omitempty"`
	AllowCustomOutputs bool                       `json:"allowCustomOutputs,omitempty"`
	TypeParams         []string                   `json:"typeParams,omitempty"`
	TypeArgs           map[string]TypeDefinition  `json:"typeArgs,omitempty"`
}

type Catalog struct {
	Actors     map[string]Definition       `json:"actors"`
	Routers    map[string]RouterDefinition `json:"routers"`
	Graphs     map[string]Definition       `json:"graphs"`
	Components map[string]Definition       `json:"components"`
	Resources  map[string]Definition       `json:"resources"`
}
