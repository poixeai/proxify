package controller

import (
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/poixeai/proxify/infra/ctx"
	"github.com/poixeai/proxify/infra/logger"
	"github.com/poixeai/proxify/infra/response"
	"github.com/poixeai/proxify/infra/stream"
	"github.com/poixeai/proxify/util"
)

var proxyClient = &http.Client{
	Timeout: 0, // no timeout, let ctx control it
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DisableCompression:  true, // disable gzip, avoid stream cache
		MaxIdleConnsPerHost: 50,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		// Never follow upstream redirects; return them to the client as-is.
		return http.ErrUseLastResponse
	},
}

// hop-by-hop headers must not be forwarded by a proxy (RFC 7230 §6.1)
var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Proxy-Connection":    true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

func isHopByHop(h http.Header, key string) bool {
	if hopByHopHeaders[http.CanonicalHeaderKey(key)] {
		return true
	}
	for _, v := range h.Values("Connection") {
		for token := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(token), key) {
				return true
			}
		}
	}
	return false
}

func ProxyHandler(c *gin.Context) {
	// build target URL (dot-segments normalized, must stay within target prefix)
	targetEndpoint := c.GetString(ctx.TargetEndpoint)
	subPath := c.GetString(ctx.SubPath)
	targetURL, err := util.BuildUpstreamURL(targetEndpoint, subPath, c.Request.URL.RawQuery)
	if err != nil {
		logger.Warnf("Rejected upstream URL: endpoint=%q sub=%q query=%q err=%v",
			targetEndpoint, subPath, c.Request.URL.RawQuery, err)
		response.RespondBadRequestError(c)
		return
	}
	c.Set(ctx.TargetURL, targetURL)

	// construct new request
	reqCtx := c.Request.Context()
	req, err := http.NewRequestWithContext(reqCtx, c.Request.Method, targetURL, c.Request.Body)
	if err != nil {
		logger.Errorf("Failed to create new request: %v", err)
		response.RespondInternalError(c)
		return
	}

	// copy headers (skip hop-by-hop headers)
	for k, v := range c.Request.Header {
		if isHopByHop(c.Request.Header, k) {
			continue
		}
		req.Header[k] = append([]string(nil), v...)
	}

	// do request
	resp, err := proxyClient.Do(req)
	if err != nil {
		logger.Errorf("Failed to do request to target: %v", err)
		response.RespondInternalError(c)
		return
	}
	defer resp.Body.Close()

	// copy response headers (skip hop-by-hop headers)
	for k, v := range resp.Header {
		if isHopByHop(resp.Header, k) {
			continue
		}
		c.Writer.Header()[k] = v
	}

	// set status code
	c.Status(resp.StatusCode)

	// determine if response is a stream
	if isStreamResponse(resp) {
		// stream copy with optional smoothing
		if os.Getenv("STREAM_SMOOTHING_ENABLED") == "true" {
			stream.Smoothing(c, resp)
		} else {
			streamCopy(c, resp)
		}
	} else {
		io.Copy(c.Writer, resp.Body)
	}
}

// stream support SSE / chunked
func streamCopy(c *gin.Context, resp *http.Response) {
	ctx := c.Request.Context()
	buf := make([]byte, 4096)
	writer := c.Writer

	for {
		select {
		case <-ctx.Done():
			logger.Warnf("client disconnected, stop streaming")
			return
		default:
			n, err := resp.Body.Read(buf)
			if n > 0 {
				_, writeErr := writer.Write(buf[:n])
				if writeErr != nil {
					logger.Warnf("failed to write to client: %v", writeErr)
					return // client disconnected
				}
				writer.Flush() // keep flushing to client
			}
			if err != nil {
				if err == io.EOF {
					return
				}
				logger.Errorf("stream read error: %v", err)
				return
			}
		}
	}
}

// isStreamResponse checks if the response is a stream based on headers
func isStreamResponse(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	te := strings.ToLower(resp.Header.Get("Transfer-Encoding"))

	// clearly SSE
	if strings.Contains(ct, "text/event-stream") {
		return true
	}

	// HTTP/1.1 chunked
	if strings.Contains(te, "chunked") && !strings.Contains(ct, "application/json") {
		return true
	}

	// other known stream content types
	if strings.Contains(ct, "application/octet-stream") ||
		strings.Contains(ct, "application/x-ndjson") ||
		strings.Contains(ct, "application/stream+json") {
		return true
	}

	return false
}
