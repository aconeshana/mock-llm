package mockllm

import "net/http"

// EmbeddedWebUIHandler returns the embedded Studio WebUI handler when built, or nil before web/dist is generated.
var embeddedWebUIHandlerFn func() http.Handler

func EmbeddedWebUIHandler() http.Handler {
	if embeddedWebUIHandlerFn != nil {
		return embeddedWebUIHandlerFn()
	}
	return nil
}
