package llms

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

func urlToBase64(url string) (typ, format, content string, err error) {
	resp, err := http.Get(url)
	if err != nil {
		err = fmt.Errorf("failed to fetch url content: %s %s ", url, err.Error())
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = fmt.Errorf("failed to read url content: %s %s ", url, err.Error())
		return
	}
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("failed to fetch url content: %s %s %s", url, resp.Status, body)
		return
	}
	content = base64.StdEncoding.EncodeToString(body)
	contType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	parts := strings.SplitN(contType, "/", 2)
	typ = parts[0]
	format = parts[len(parts)-1]
	return
}
