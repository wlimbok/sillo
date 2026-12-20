package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func withTavilyTransport(t *testing.T, fn roundTripFunc) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = fn
	t.Cleanup(func() { http.DefaultTransport = original })
}

func TestTavilySearchToolDef(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddActor("search", TavilySearchToolDef{}, nil).
		SetEntry("search", nil).
		SetExit("search", nil).
		Build()
	if err != nil {
		t.Fatalf("build Tavily tool definition graph: %v", err)
	}
	var definition spec.ToolDef
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			definition = objects.ValueTo[spec.ToolDef](output["toolDef"])
		}
	})
	properties, _ := definition.InputSchema["properties"].(map[string]jsonschema.Value)
	query, _ := properties["query"]
	if definition.Name != "search" || definition.Description == "" || definition.InputSchema["additionalProperties"] != false || query["type"] != "string" {
		t.Fatalf("unexpected default Tavily tool definition: %#v", definition)
	}

	output, err := (TavilySearchToolDef{Name: "customSearch"}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build configured Tavily tool definition: %v", err)
	}
	definition = objects.ValueTo[spec.ToolDef](output["toolDef"])
	if definition.Name != "customSearch" {
		t.Fatalf("unexpected configured Tavily tool name: %q", definition.Name)
	}
}

func TestTavilySearch(t *testing.T) {
	var authorization, contentType, requestBody, requestURL string
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		authorization = request.Header.Get("Authorization")
		contentType = request.Header.Get("Content-Type")
		requestURL = request.URL.String()
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		requestBody = string(body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"results":[{"title":"Limbo"}],"ignored":"value"}`)),
			Header:     make(http.Header),
		}, nil
	})

	arguments := `{"query":"limbo","topic":"general"}`
	output, err := (TavilySearch{}).Perform(context.Background(), map[string]*objects.Value{
		"apiKey":    objects.NewValue("secret"),
		"arguments": objects.NewValue(arguments),
	})
	if err != nil {
		t.Fatalf("execute Tavily search: %v", err)
	}
	if requestURL != "https://api.tavily.com/search" || authorization != "Bearer secret" || contentType != "application/json" || requestBody != arguments {
		t.Fatalf("unexpected Tavily request: url=%q authorization=%q contentType=%q body=%q", requestURL, authorization, contentType, requestBody)
	}
	parts := objects.ValueTo[[]spec.Part](output["parts"])
	if len(parts) != 1 || !strings.Contains(parts[0].Content, `"title":"Limbo"`) || strings.Contains(parts[0].Content, "ignored") || strings.Contains(parts[0].Content, `"results"`) {
		t.Fatalf("unexpected Tavily parts: %#v", parts)
	}
}

func TestTavilySearchUsesEmptyDefaults(t *testing.T) {
	called := false
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader("unauthorized")),
			Header:     make(http.Header),
		}, nil
	})

	output, err := (TavilySearch{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("execute Tavily search with defaults: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](output["parts"])
	if called || len(parts) != 1 || !strings.Contains(parts[0].Content, "invalid arguments") {
		t.Fatalf("unexpected empty-default result: called=%v parts=%#v", called, parts)
	}
}

func TestTavilySearchReturnsHTTPErrorAsToolResult(t *testing.T) {
	withTavilyTransport(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader("unauthorized")),
			Header:     make(http.Header),
		}, nil
	})

	output, err := (TavilySearch{}).Perform(context.Background(), map[string]*objects.Value{
		"apiKey":    objects.NewValue("secret"),
		"arguments": objects.NewValue(`{"query":"limbo"}`),
	})
	if err != nil {
		t.Fatalf("execute Tavily search: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](output["parts"])
	if len(parts) != 1 || parts[0].Content != "error: unauthorized" {
		t.Fatalf("unexpected Tavily tool error result: %#v", parts)
	}
}

func TestTavilySearchUsesStructAPIKeyUntilInputOverrides(t *testing.T) {
	var authorizations []string
	withTavilyTransport(t, func(request *http.Request) (*http.Response, error) {
		authorizations = append(authorizations, request.Header.Get("Authorization"))
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"results":[]}`)),
			Header:     make(http.Header),
		}, nil
	})

	arguments := `{"query":"limbo"}`
	_, err := (TavilySearch{ApiKey: "struct-key"}).Perform(context.Background(), map[string]*objects.Value{
		"arguments": objects.NewValue(arguments),
	})
	if err != nil {
		t.Fatalf("execute with struct API key: %v", err)
	}
	_, err = (TavilySearch{ApiKey: "struct-key"}).Perform(context.Background(), map[string]*objects.Value{
		"apiKey":    objects.NewValue("input-key"),
		"arguments": objects.NewValue(arguments),
	})
	if err != nil {
		t.Fatalf("execute with input API key: %v", err)
	}
	if len(authorizations) != 2 || authorizations[0] != "Bearer struct-key" || authorizations[1] != "Bearer input-key" {
		t.Fatalf("unexpected authorization headers: %#v", authorizations)
	}
	_, err = (TavilySearch{ApiKey: "struct-key"}).Perform(context.Background(), map[string]*objects.Value{
		"apiKey":    objects.NewValue(1),
		"arguments": objects.NewValue(arguments),
	})
	if err != nil {
		t.Fatalf("wrong apiKey type: %v", err)
	}
	if len(authorizations) != 3 || authorizations[2] != "Bearer " {
		t.Fatalf("wrong apiKey type was not treated as an empty key: %#v", authorizations)
	}
}
