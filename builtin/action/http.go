package action

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// HTTPRequest 按 method 和 url 发送请求，可以带 headers 和 body，返回状态码、响应体和响应头。
// HTTPRequest sends a request with method and url, optionally with headers and body, and returns the status, body, and headers.
//
// method、url、headers 和 body 都 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// method, url, headers, and body are all config defaults. are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 合并后 method 或 url 仍然是空白时直接失败，不会再被改成 GET，也不会回退到结构体里的另一个值。headers 是对象，每个值是字符串数组。null 和空对象不写入请求。不是这种对象就失败，不会发出请求。响应头按收到的多段原样返回，不拼成一个字符串。
// A merged method or url that is still blank fails immediately. It is not rewritten as GET, and it does not fall back to another struct value. headers is an object whose values are arrays of strings. Null and an empty object are not written onto the request. Any other shape fails before the request is sent. Response headers keep each received value and are not joined into one string.
type HTTPRequest struct {
	Method  string              `json:"method"` // GET POST PUT DELETE PATCH
	URL     string              `json:"url"`
	Headers map[string][]string `json:"headers,omitempty"`
	Body    string              `json:"body,omitempty"`
}

func (n HTTPRequest) Perform(ctx context.Context, input map[string]*objects.Value) (output map[string]*objects.Value, err error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"method":  objects.NewValue(n.Method),
		"url":     objects.NewValue(n.URL),
		"headers": objects.NewValue(n.Headers),
		"body":    objects.NewValue(n.Body),
	})
	method := strings.ToUpper(strings.TrimSpace(objects.ValueTo[string](input["method"])))
	if method == "" {
		return nil, fmt.Errorf("input %q is required", "method")
	}
	url := objects.ValueTo[string](input["url"])
	if strings.TrimSpace(url) == "" {
		return nil, fmt.Errorf("input %q is required", "url")
	}
	body := objects.ValueTo[string](input["body"])
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewBufferString(body))
	if err != nil {
		return nil, err
	}
	headers, err := validation.RequireInputType[map[string][]string](input, "headers", "object")
	if err != nil {
		return nil, err
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	respHeaders := make(map[string][]string, len(resp.Header))
	for key, values := range resp.Header {
		respHeaders[key] = append([]string(nil), values...)
	}
	output = map[string]*objects.Value{
		"status":  objects.NewValue(resp.StatusCode),
		"body":    objects.NewValue(string(respBody)),
		"headers": objects.NewValue(respHeaders),
	}
	return
}
