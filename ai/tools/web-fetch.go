package tools

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/jsonschema"
)

// WebFetch 用 GET 读取 url，把状态码和响应正文放进一段文本。
// WebFetch reads url with GET and returns the status code and response body as one text.
//
// 参数不合法、url 为空或请求失败时，结果是一段文本错误。HTTP 错误状态码仍是状态码加正文，不是这段错误文本。
// Invalid arguments, an empty url, or a failed request is one text error. An HTTP error status stays the status code and the body, not that error text.
type WebFetch struct{}

func (WebFetch) Def() spec.ToolDef {
	return spec.ToolDef{
		Name:        "webFetch",
		Description: "Fetch an http or https URL with GET. The result text is the status code, a newline, then the body. An HTTP error status is still that text, not a failure.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"url": jsonschema.String("http or https address to fetch").Value(),
		}).WithRequired([]string{"url"}).WithAdditionalBool(false).Value(),
	}
}

func (WebFetch) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		URL string `json:"url"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if strings.TrimSpace(args.URL) == "" {
		return toolError(fmt.Errorf("url is required"))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, args.URL, nil)
	if err != nil {
		return toolError(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return toolError(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return toolError(err)
	}
	return textResult(strconv.Itoa(response.StatusCode) + "\n" + string(body))
}
