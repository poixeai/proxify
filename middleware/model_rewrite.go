package middleware

import (
	"bytes"
	"io"

	"github.com/gin-gonic/gin"
	"github.com/poixeai/proxify/infra/ctx"
	"github.com/poixeai/proxify/infra/logger"
	"github.com/poixeai/proxify/util"
)

// ModelRewrite rewrites the `model` field in Chat Completions style requests
// based on route-level modelMap configuration.
func ModelRewrite() gin.HandlerFunc {
	return func(c *gin.Context) {
		// get current route config from context
		route := ctx.GetRoute(c)
		if route == nil || len(route.ModelMap) == 0 {
			c.Next()
			return
		}

		// no body, nothing to do
		if c.Request.Body == nil {
			c.Next()
			return
		}

		// read original body (bounded, to avoid unbounded memory use on huge bodies)
		const maxRewriteBody = 8 << 20 // 8 MiB
		bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, maxRewriteBody+1))
		if err != nil {
			logger.Warnf("ModelRewrite: failed to read request body: %v", err)
			c.Next()
			return
		}
		if len(bodyBytes) > maxRewriteBody {
			// body too large to rewrite: restore the full stream and pass through
			origBody := c.Request.Body
			c.Request.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(bodyBytes), origBody), origBody}
			c.Next()
			return
		}

		// attempt to rewrite model
		newBody, rewritten, err := util.RewriteChatCompletionModel(
			bodyBytes,
			route.ModelMap,
		)
		if err != nil {
			logger.Warnf("ModelRewrite: rewrite failed: %v", err)
			// restore original body
			c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			c.Next()
			return
		}

		if rewritten {
			logger.Infof(
				"ModelRewrite: route=%s model rewritten",
				route.Name,
			)
			bodyBytes = newBody
		}

		// IMPORTANT: restore body for downstream handlers
		c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		c.Request.ContentLength = int64(len(bodyBytes))

		c.Next()
	}
}
