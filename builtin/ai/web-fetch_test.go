package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"
	"github.com/wlimbok/sillo/storer"
)

func TestWebFetchToolDef(t *testing.T) {
	definition := runToolDefinition(t, "fetch", WebFetchToolDef{})
	properties, _ := definition.InputSchema["properties"].(map[string]jsonschema.Value)
	urlField, _ := properties["url"]
	required, _ := definition.InputSchema["required"].([]string)
	if definition.Name != "fetch" || definition.InputSchema["type"] != "object" || definition.InputSchema["additionalProperties"] != false || urlField["type"] != "string" || len(required) != 1 || required[0] != "url" || !strings.Contains(definition.Description, "status code") {
		t.Fatalf("unexpected default WebFetch definition: %#v", definition)
	}
	output, err := (WebFetchToolDef{Name: "browse"}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build configured WebFetch definition: %v", err)
	}
	if got := objects.ValueTo[spec.ToolDef](output["toolDef"]).Name; got != "browse" {
		t.Fatalf("unexpected configured WebFetch name: %q", got)
	}
}

func TestWebFetchReturnsBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method: %s", r.Method)
		}
		w.Write([]byte("page"))
	}))
	defer server.Close()

	output, status := runWebFetch(t, `{"url":"`+server.URL+`"}`)
	parts := webFetchParts(output)
	if status != graph.RuntimeStatusCompleted || len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != "200\npage" {
		t.Fatalf("unexpected fetch: status=%q output=%#v", status, output)
	}
}

func TestWebFetchKeepsHTTPStatusInText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer server.Close()

	output, status := runWebFetch(t, `{"url":"`+server.URL+`"}`)
	parts := webFetchParts(output)
	if status != graph.RuntimeStatusCompleted || len(parts) != 1 || parts[0].Content != "404\nmissing\n" {
		t.Fatalf("unexpected status page: status=%q output=%#v", status, output)
	}
}

func TestWebFetchRequestErrorStaysInText(t *testing.T) {
	output, status := runWebFetch(t, `{"url":"http://"}`)
	parts := webFetchParts(output)
	if status != graph.RuntimeStatusCompleted || len(parts) != 1 || !strings.HasPrefix(parts[0].Content, "error:") {
		t.Fatalf("bad url: status=%q output=%#v", status, output)
	}
}

func TestWebFetchInvalidArgumentsStayInText(t *testing.T) {
	output, status := runWebFetch(t, "not-json")
	parts := webFetchParts(output)
	if status != graph.RuntimeStatusCompleted || len(parts) != 1 || !strings.HasPrefix(parts[0].Content, "error:") {
		t.Fatalf("invalid arguments: status=%q output=%#v", status, output)
	}
}

func runWebFetch(t *testing.T, arguments string) (map[string]*objects.Value, string) {
	t.Helper()
	const (
		componentName = "fetch"
		promiseAlias  = "fetched"
		trigger       = "trigger"
		promiseName   = "promiseName"
		promiseNode   = "promise"
	)
	g, err := (&graph.Builder{}).
		AddActor(componentName, WebFetch{}, &graph.NodeOptions{Dock: true}).
		AddActor(trigger, base.Pass{}, &graph.NodeOptions{Next: []string{trigger + "Router"}}).
		AddFuncRouter(trigger+"Router", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: componentName, As: promiseAlias, Payload: map[string]*objects.Value{
					"arguments": objects.NewValue(arguments),
				}},
				{Target: promiseName, Await: []string{promiseAlias}},
			}, nil
		}, &graph.NodeOptions{Next: []string{componentName, promiseName}}).
		AddActor(promiseName, base.Const{Value: promiseAlias}, &graph.NodeOptions{
			Next: []string{promiseNode},
			Keymaps: map[string]map[string]string{
				promiseNode: {"value": "name"},
			},
		}).
		AddActor(promiseNode, runtime.GetPromise{}, nil).
		SetEntry(trigger, nil).
		SetExit(promiseNode, nil).
		Build("web-fetch")
	if err != nil {
		t.Fatalf("build WebFetch graph: %v", err)
	}
	var output map[string]*objects.Value
	var status string
	if err := g.Launch(graph.Config{Storer: storer.NewMemory()}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run WebFetch graph: %v", err)
	}
	return output, status
}

func webFetchParts(output map[string]*objects.Value) []spec.Part {
	result := objects.ValueTo[map[string]any](output["result"])
	return objects.ValueTo[[]spec.Part](objects.NewValue(result["parts"]))
}
