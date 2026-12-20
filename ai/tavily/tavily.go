// Package tavily 是 Tavily 搜索的客户端。不经过工具也能调用。
// Package tavily is the Tavily search client. It can be called without a tool.
package tavily

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// Addr 是 Tavily 搜索的官方地址。
	// Addr is the official Tavily search endpoint.
	Addr = "https://api.tavily.com/search"
)

// Hit 是一条搜索命中。Score 为 0 时仍然编码。
// Hit is one search hit. A Score of 0 is still encoded.
type Hit struct {
	Title         string  `json:"title,omitempty"`
	URL           string  `json:"url,omitempty"`
	Content       string  `json:"content,omitempty"`
	Score         float64 `json:"score"`
	RawContent    string  `json:"raw_content,omitempty"`
	PublishedDate string  `json:"published_date,omitempty"`
	Favicon       string  `json:"favicon,omitempty"`
	ID            string  `json:"id,omitempty"`
}

// Client 是 Tavily 搜索客户端。ApiKey 为空也会写 Authorization。
// Client is a Tavily search client. An empty ApiKey still sends Authorization.
type Client struct {
	ApiKey string
}

// Search 用 query 和 topic 搜索。topic 为空则不写入请求。
// 返回命中列表。状态不是 200、正文无法读取或无法解析时返回错误。
// Search searches with query and topic. An empty topic is omitted from the request.
// It returns the hits. A non-200 status, a body that cannot be read, or a body that cannot be parsed returns an error.
func (client Client) Search(ctx context.Context, query, topic string) ([]Hit, error) {
	payload, err := json.Marshal(struct {
		Query string `json:"query"`
		Topic string `json:"topic,omitempty"`
	}{Query: query, Topic: topic})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, Addr, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+client.ApiKey)
	request.Header.Set("Content-Type", "application/json")
	httpClient := http.Client{Timeout: 30 * time.Second}
	response, err := httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, resultError(body)
	}
	var decoded struct {
		Results []Hit `json:"results"`
	}
	if err = json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	return decoded.Results, nil
}

func resultError(body []byte) error {
	var decoded struct {
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(body, &decoded) != nil || len(decoded.Detail) == 0 {
		return fmt.Errorf("%s", strings.TrimSpace(string(body)))
	}
	var message struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(decoded.Detail, &message) == nil && message.Error != "" {
		return fmt.Errorf("%s", message.Error)
	}
	var failures []struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(decoded.Detail, &failures) == nil {
		texts := make([]string, 0, len(failures))
		for _, failure := range failures {
			if failure.Msg != "" {
				texts = append(texts, failure.Msg)
			}
		}
		if len(texts) > 0 {
			return fmt.Errorf("%s", strings.Join(texts, "; "))
		}
	}
	return fmt.Errorf("%s", strings.TrimSpace(string(body)))
}
