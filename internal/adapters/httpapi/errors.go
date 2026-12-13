package httpapi

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// Error codes of the public API.
const (
	codeValidation  = "validation_error"
	codeNotFound    = "not_found"
	codeConflict    = "conflict"
	codeRateLimited = "rate_limited"
	codeInternal    = "internal"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeError(c *gin.Context, status int, code, message string, fields map[string]string) {
	c.AbortWithStatusJSON(status, errorBody{Error: errorDetail{Code: code, Message: message, Fields: fields}})
}

// fail maps a service error to the public error contract. notFoundMsg names the
// resource a 404 refers to.
func (h *handler) fail(c *gin.Context, err error, notFoundMsg string) {
	var ve *domain.ValidationError
	var rl *app.RateLimitedError
	switch {
	case errors.As(err, &ve):
		writeError(c, http.StatusUnprocessableEntity, codeValidation, "Hay datos inválidos en la solicitud.", ve.Fields)
	case errors.Is(err, domain.ErrNotFound):
		writeError(c, http.StatusNotFound, codeNotFound, notFoundMsg, nil)
	case errors.Is(err, domain.ErrQuizNotReady):
		writeError(c, http.StatusConflict, codeConflict, "El cuestionario no está listo para recibir respuestas.", nil)
	case errors.Is(err, domain.ErrConflict):
		writeError(c, http.StatusConflict, codeConflict, "La operación no es posible en el estado actual del recurso.", nil)
	case errors.As(err, &rl):
		secs := retryAfterSeconds(rl.RetryAfter)
		c.Header("Retry-After", strconv.Itoa(secs))
		writeError(c, http.StatusTooManyRequests, codeRateLimited, rateLimitMessage(secs), nil)
	default:
		h.log.Error("request failed", "method", c.Request.Method, "path", c.Request.URL.Path, "error", err)
		writeError(c, http.StatusInternalServerError, codeInternal, "Ocurrió un error interno. Intenta de nuevo más tarde.", nil)
	}
}

// retryAfterSeconds rounds up to whole seconds, never below 1: "Retry-After: 0"
// would invite an immediate retry that is denied again.
func retryAfterSeconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}

func rateLimitMessage(secs int) string {
	mins := (secs + 59) / 60
	unit := "minutos"
	if mins == 1 {
		unit = "minuto"
	}
	return fmt.Sprintf("Alcanzaste el límite de generaciones por hora. Intenta de nuevo en %d %s.", mins, unit)
}
