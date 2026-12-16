package util

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

// ExtractRoute splits "/openai/v1/chat" → "openai", "v1/chat"
func ExtractRoute(path string) (string, string) {
	path = strings.TrimPrefix(path, "/")
	parts := strings.SplitN(path, "/", 2)
	top := parts[0]
	if len(parts) == 2 {
		return top, "/" + parts[1]
	}
	return top, ""
}

// JoinURL joins base and sub path, ensuring there is only one "/" between them
func JoinURL(base, sub string) string {
	base = strings.TrimRight(base, "/")
	sub = strings.TrimLeft(sub, "/")
	return base + "/" + sub
}

// BuildUpstreamURL joins base and subPath into an upstream URL.
// Dot-segments in subPath are normalized (path.Clean) and the resulting path
// must remain inside base's path prefix; otherwise an error is returned.
// Query parameters are taken from rawQuery, never from the path itself.
func BuildUpstreamURL(base, subPath, rawQuery string) (string, error) {
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid target endpoint: %w", err)
	}
	if (baseURL.Scheme != "http" && baseURL.Scheme != "https") || baseURL.Host == "" {
		return "", fmt.Errorf("invalid target endpoint: %q", base)
	}

	basePath := path.Clean("/" + strings.TrimPrefix(baseURL.Path, "/"))
	joined := path.Clean(path.Join(basePath, subPath))
	if basePath != "/" {
		if joined != basePath && !strings.HasPrefix(joined, basePath+"/") {
			return "", fmt.Errorf("path escapes target prefix: %q", subPath)
		}
	}

	u := *baseURL
	u.Path = joined
	u.RawPath = ""
	u.RawQuery = rawQuery
	u.Fragment = ""
	return u.String(), nil
}
