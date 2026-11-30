package middleware

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Called only after TokenAuth has finished every credential and owner check.
func trackTokenConcurrency(c *gin.Context) func() {
	path := c.Request.URL.Path
	// WebSocket handshakes and read-only model/task/usage queries are not generations.
	if c.GetBool("token_concurrency_tracked") || c.Request.Method != http.MethodPost || strings.HasPrefix(path, "/api/") ||
		strings.HasSuffix(path, ":countTokens") || strings.HasSuffix(path, "/list-by-condition") {
		return func() {}
	}
	c.Set("token_concurrency_tracked", true)
	return service.TrackTokenConcurrency(c.Request.Context(), c.GetInt("token_id"))
}
