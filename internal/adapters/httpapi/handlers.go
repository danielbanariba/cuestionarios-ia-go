package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

const (
	defaultLimit = 20
	msgLesson404 = "La lección no existe."
	msgQuiz404   = "El cuestionario no existe."
)

type handler struct {
	svc *app.Service
	log *slog.Logger
}

func (h *handler) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok", "llm": h.svc.GeneratorName()})
}

func (h *handler) createLesson(c *gin.Context) {
	var in struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if !decodeBody(c, &in, false) {
		return
	}
	lesson, err := h.svc.CreateLesson(c.Request.Context(), in.Title, in.Content)
	if err != nil {
		h.fail(c, err, msgLesson404)
		return
	}
	c.JSON(http.StatusCreated, toLessonDTO(lesson))
}

func (h *handler) listLessons(c *gin.Context) {
	limit, offset := defaultLimit, 0
	fields := map[string]string{}
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			fields["limit"] = "El límite debe ser un número entero entre 1 y 100."
		}
		limit = n
	}
	if raw := c.Query("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			fields["offset"] = "El desplazamiento debe ser un número entero mayor o igual a 0."
		}
		offset = n
	}
	if len(fields) > 0 {
		h.fail(c, &domain.ValidationError{Fields: fields}, "")
		return
	}
	items, total, err := h.svc.ListLessons(c.Request.Context(), limit, offset)
	if err != nil {
		h.fail(c, err, msgLesson404)
		return
	}
	c.JSON(http.StatusOK, toLessonListDTO(items, total))
}

func (h *handler) getLesson(c *gin.Context) {
	// Per the API contract this is the one route where a malformed id is a 422.
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.fail(c, &domain.ValidationError{Fields: map[string]string{"id": "El identificador no es un UUID válido."}}, "")
		return
	}
	lesson, err := h.svc.GetLesson(c.Request.Context(), id.String())
	if err != nil {
		h.fail(c, err, msgLesson404)
		return
	}
	c.JSON(http.StatusOK, toLessonDTO(lesson))
}

func (h *handler) requestQuiz(c *gin.Context) {
	id, ok := h.idOr404(c, msgLesson404)
	if !ok {
		return
	}
	var in struct {
		NumQuestions *int `json:"num_questions"`
	}
	if !decodeBody(c, &in, true) {
		return
	}
	n := domain.DefaultQuestions
	if in.NumQuestions != nil {
		n = *in.NumQuestions
	}
	quiz, err := h.svc.RequestQuiz(c.Request.Context(), id, n, clientKey(c))
	if err != nil {
		h.fail(c, err, msgLesson404)
		return
	}
	c.JSON(http.StatusAccepted, toQuizDTO(quiz))
}

func (h *handler) listQuizzes(c *gin.Context) {
	id, ok := h.idOr404(c, msgLesson404)
	if !ok {
		return
	}
	items, err := h.svc.ListQuizzesByLesson(c.Request.Context(), id)
	if err != nil {
		h.fail(c, err, msgLesson404)
		return
	}
	c.JSON(http.StatusOK, toQuizListDTO(items))
}

func (h *handler) getQuiz(c *gin.Context) {
	id, ok := h.idOr404(c, msgQuiz404)
	if !ok {
		return
	}
	quiz, err := h.svc.GetQuiz(c.Request.Context(), id)
	if err != nil {
		h.fail(c, err, msgQuiz404)
		return
	}
	c.JSON(http.StatusOK, toQuizDTO(quiz))
}

func (h *handler) submitAttempt(c *gin.Context) {
	id, ok := h.idOr404(c, msgQuiz404)
	if !ok {
		return
	}
	var in struct {
		Answers []struct {
			QuestionID    string `json:"question_id"`
			SelectedIndex *int   `json:"selected_index"`
		} `json:"answers"`
	}
	if !decodeBody(c, &in, false) {
		return
	}
	answers := make([]domain.Answer, 0, len(in.Answers))
	for _, a := range in.Answers {
		// A missing selected_index becomes an out-of-range index, which the domain
		// rejects; defaulting it to 0 would silently pick the first option.
		idx := -1
		if a.SelectedIndex != nil {
			idx = *a.SelectedIndex
		}
		answers = append(answers, domain.Answer{QuestionID: a.QuestionID, SelectedIndex: idx})
	}
	attempt, err := h.svc.SubmitAttempt(c.Request.Context(), id, answers)
	if err != nil {
		h.fail(c, err, msgQuiz404)
		return
	}
	c.JSON(http.StatusCreated, toAttemptDTO(attempt))
}

// idOr404 returns the canonical path id; a malformed UUID cannot exist, so it is a 404.
func (h *handler) idOr404(c *gin.Context, notFoundMsg string) (string, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeError(c, http.StatusNotFound, codeNotFound, notFoundMsg, nil)
		return "", false
	}
	return id.String(), true
}

// clientKey identifies the caller for rate limiting. CF-Connecting-IP is
// honoured only when the direct peer is the local tunnel or a private proxy;
// from anyone else it is ignored, or a client could pick its own key and
// bypass the limit. Otherwise it is the address Gin resolves.
func clientKey(c *gin.Context) string {
	if peer, err := netip.ParseAddr(c.RemoteIP()); err == nil && (peer.IsLoopback() || peer.IsPrivate()) {
		if v := strings.TrimSpace(c.GetHeader("CF-Connecting-IP")); v != "" {
			if addr, err := netip.ParseAddr(v); err == nil {
				return addr.String()
			}
		}
	}
	return c.ClientIP()
}

// decodeBody reads one JSON value into dst and writes the error response itself
// when that fails. With allowEmpty, a missing body leaves dst untouched.
func decodeBody(c *gin.Context, dst any, allowEmpty bool) bool {
	dec := json.NewDecoder(c.Request.Body)
	err := dec.Decode(dst)
	if err == nil {
		// Anything after the first value (other than whitespace) is not a valid body.
		if _, extra := dec.Token(); !errors.Is(extra, io.EOF) {
			err = extra // a MaxBytesError, a syntax error, or nil when another token follows
			if err == nil {
				err = errors.New("trailing data after the JSON value")
			}
		}
	}
	if err == nil {
		return true
	}

	var tooLarge *http.MaxBytesError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		writePayloadTooLarge(c)
	case errors.Is(err, io.EOF) && allowEmpty:
		return true
	case errors.Is(err, io.EOF):
		writeError(c, http.StatusUnprocessableEntity, codeValidation, "El cuerpo de la solicitud es obligatorio.", nil)
	case errors.As(err, &typeErr) && typeErr.Field != "":
		writeError(c, http.StatusUnprocessableEntity, codeValidation, "Hay datos inválidos en la solicitud.",
			map[string]string{typeErr.Field: "El tipo de dato no es válido."})
	default:
		writeError(c, http.StatusUnprocessableEntity, codeValidation, "El cuerpo de la solicitud no es un JSON válido.", nil)
	}
	return false
}
