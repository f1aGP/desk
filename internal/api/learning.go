package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
	"desk/internal/domain"
	"desk/internal/memory"
	"desk/internal/reading"
)

const historyPageSize = 60

type learningAPI struct {
	catalog *reading.Store
	records *memory.Store
	runtime *agent.Runtime
	demo    bool
}

func (h learningAPI) requireSubject(c *gin.Context) {
	title, err := h.catalog.GetSubjectTitle(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Abort()
		if errors.Is(err, domain.ErrMissing) {
			fail(c, http.StatusNotFound, "科目不存在")
		} else {
			learningError(c, err)
		}
		return
	}
	c.Set("subjectTitle", title)
	c.Next()
}

func (h learningAPI) session(c *gin.Context) {
	raw := c.Query("before")
	if raw == "" {
		h.respondState(c, nil)
		return
	}
	before, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || before <= 0 {
		fail(c, http.StatusBadRequest, "历史页码无效")
		return
	}
	messages, next, err := h.records.History(c.Request.Context(), c.Param("id"), before, historyPageSize)
	if err != nil {
		learningError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": messages, "before": next})
}

func (h learningAPI) turn(c *gin.Context) {
	var input agent.TurnInput
	if readLearningJSON(c, &input) {
		h.respondState(c, h.runtime.Turn(c.Request.Context(), c.Param("id"), c.GetString("subjectTitle"), input))
	}
}

func (h learningAPI) preferences(c *gin.Context) {
	var input memory.Preferences
	if readLearningJSON(c, &input) {
		h.respondState(c, h.runtime.SavePreferences(c.Request.Context(), c.Param("id"), input))
	}
}

func (h learningAPI) addEntry(c *gin.Context) {
	var input memory.Entry
	if readLearningJSON(c, &input) {
		h.respondState(c, h.records.AddEntry(c.Request.Context(), c.Param("id"), input))
	}
}

func (h learningAPI) changeEntry(c *gin.Context) {
	var input struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
	}
	if readLearningJSON(c, &input) {
		h.respondState(c, h.records.ChangeEntry(c.Request.Context(), c.Param("id"), input.ID, input.Action))
	}
}

func (h learningAPI) respondState(c *gin.Context, err error) {
	if err != nil {
		learningError(c, err)
		return
	}
	state, err := h.records.State(c.Request.Context(), c.Param("id"), historyPageSize)
	if err != nil {
		learningError(c, err)
		return
	}
	c.JSON(http.StatusOK, struct {
		memory.State
		Demo bool `json:"demo"`
	}{state, h.demo})
}

func readLearningJSON(c *gin.Context, out any) bool {
	media, _, _ := mime.ParseMediaType(c.Request.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(c, http.StatusUnsupportedMediaType, "需要 JSON 请求")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil || decoder.Decode(new(any)) != io.EOF {
		fail(c, http.StatusBadRequest, "请求格式无效")
		return false
	}
	return true
}

func learningError(c *gin.Context, err error) {
	var invalid domain.InvalidInput
	switch {
	case errors.As(err, &invalid):
		fail(c, http.StatusBadRequest, invalid.Error())
	case errors.Is(err, domain.ErrMissing):
		fail(c, http.StatusNotFound, domain.ErrMissing.Error())
	case errors.Is(err, agent.ErrBusy):
		fail(c, http.StatusConflict, agent.ErrBusy.Error())
	case errors.Is(err, agent.ErrTurnFailed):
		log.Printf("study turn failed: %T", err)
		fail(c, http.StatusBadGateway, agent.ErrTurnFailed.Error())
	default:
		log.Printf("study storage error: %v", err)
		fail(c, http.StatusInternalServerError, "无法读写本地学习档案")
	}
}
