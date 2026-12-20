package action_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/builtin/action"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestHTTPRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Fatalf("unexpected method: %s", request.Method)
		}
		if got := request.Header.Values("X-Test"); len(got) != 2 || got[0] != "yes" || got[1] != "also" {
			t.Fatalf("unexpected header: %#v", got)
		}
		writer.Header().Add("Set-Cookie", "a=1; Expires=Wed, 21 Oct 2015 07:28:00 GMT")
		writer.Header().Add("Set-Cookie", "b=2")
		_, _ = writer.Write([]byte("ok"))
	}))
	defer server.Close()

	output, err := (action.HTTPRequest{}).Perform(context.Background(), map[string]*objects.Value{
		"method":  objects.NewValue("POST"),
		"url":     objects.NewValue(server.URL),
		"headers": objects.NewValue(map[string][]string{"X-Test": {"yes", "also"}}),
		"body":    objects.NewValue("hello"),
	})
	if err != nil {
		t.Fatalf("perform request: %v", err)
	}
	if got := objects.ValueTo[int](output["status"]); got != http.StatusOK {
		t.Fatalf("unexpected status: %d", got)
	}
	if got := objects.ValueTo[string](output["body"]); got != "ok" {
		t.Fatalf("unexpected body: %q", got)
	}
	cookies := objects.ValueTo[map[string][]string](output["headers"])["Set-Cookie"]
	if len(cookies) != 2 || cookies[0] != "a=1; Expires=Wed, 21 Oct 2015 07:28:00 GMT" || cookies[1] != "b=2" {
		t.Fatalf("unexpected cookies: %#v", cookies)
	}
}

func TestHTTPRequestRejectsNonStringHeader(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	defer server.Close()

	_, err := (action.HTTPRequest{}).Perform(context.Background(), map[string]*objects.Value{
		"method":  objects.NewValue("GET"),
		"url":     objects.NewValue(server.URL),
		"headers": objects.NewValue(map[string]any{"X-Count": 1}),
	})
	if err == nil || !strings.Contains(err.Error(), "headers") {
		t.Fatalf("non-string header: %v", err)
	}
	if called {
		t.Fatal("request was sent")
	}
}
func TestHTTPRequestUsesStructDefault(t *testing.T) {
	var gotMethod string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotMethod = request.Method
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	_, err := (action.HTTPRequest{Method: "post", URL: server.URL}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("perform request: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("omitted method: got=%s want=POST", gotMethod)
	}
	_, err = (action.HTTPRequest{Method: "post", URL: server.URL}).Perform(context.Background(), map[string]*objects.Value{
		"method": objects.NewValue(""),
	})
	if err == nil || !strings.Contains(err.Error(), "method") {
		t.Fatalf("empty method should stay empty, got %v", err)
	}
	_, err = (action.HTTPRequest{URL: server.URL}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "method") {
		t.Fatalf("zero method should not become GET, got %v", err)
	}
}
