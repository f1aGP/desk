package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
	"desk/internal/domain"
	"desk/internal/reading"
)

func listInk(c *gin.Context, doc *reading.Document) {
	batches, err := doc.Ink(c.Request.Context())
	if err != nil {
		pdfReadError(c, err, "未找到笔迹")
		return
	}
	c.JSON(http.StatusOK, gin.H{"batches": batches})
}

func coachPDF(runtime *agent.Runtime) func(*gin.Context, *reading.Document) {
	return func(c *gin.Context, doc *reading.Document) {
		page, err := strconv.Atoi(c.Param("page"))
		if err != nil || page < 1 {
			fail(c, http.StatusBadRequest, "无效 PDF 页码")
			return
		}
		var input agent.PDFQuestion
		if !readLearningJSON(c, &input) {
			return
		}
		// A normal client keeps HTTP status + JSON. The reader can opt into
		// live, completed steps followed by exactly one reply or error event.
		enc := json.NewEncoder(c.Writer)
		if c.GetHeader("Accept") == "application/x-ndjson" {
			input.Progress = func(step string) {
				if !c.Writer.Written() {
					c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
					c.Header("Cache-Control", "no-store")
					c.Header("X-Accel-Buffering", "no")
				}
				_ = enc.Encode(gin.H{"step": step})
				c.Writer.Flush()
			}
		}
		reply, err := runtime.CoachPDF(c.Request.Context(), doc, page, input)
		if c.Writer.Written() {
			if err != nil {
				code, message := pdfFailure(err)
				_ = enc.Encode(gin.H{"error": message, "status": code})
			} else {
				_ = enc.Encode(gin.H{"reply": reply})
			}
			return
		}
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, reply)
	}
}

func markPage(runtime *agent.Runtime) func(*gin.Context, *reading.Document) {
	return func(c *gin.Context, doc *reading.Document) {
		page, err := strconv.Atoi(c.Param("page"))
		if err != nil || page < 1 {
			fail(c, http.StatusBadRequest, "无效 PDF 页码")
			return
		}
		var input agent.InkRequest
		if !readLearningJSON(c, &input) {
			return
		}
		batch, err := runtime.MarkPage(c.Request.Context(), doc, page, input)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, batch)
	}
}

func pdfCoachError(c *gin.Context, err error) {
	code, message := pdfFailure(err)
	fail(c, code, message)
}

func pdfFailure(err error) (int, string) {
	var invalid domain.InvalidInput
	var status agent.ProviderStatusError
	var issue *agent.InkIssue
	switch {
	case errors.As(err, &issue):
		return http.StatusBadGateway, issue.Error() + "未添加笔迹。"
	case errors.Is(err, agent.ErrBusy):
		return http.StatusConflict, "这本教材正在回复，请稍后重试"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "教材伴学超时，请重试"
	case errors.As(err, &status):
		return modelFailure(status, "模型接口拒绝了本次请求，请检查模型名称及工具调用支持")
	case errors.Is(err, agent.ErrInkUnconfigured):
		return http.StatusServiceUnavailable, agent.ErrInkUnconfigured.Error()
	case errors.As(err, &invalid):
		return http.StatusUnprocessableEntity, invalid.Error()
	case errors.Is(err, domain.ErrMissing):
		return http.StatusNotFound, "找不到这一页"
	}
	for _, safe := range []error{agent.ErrModelFiltered, agent.ErrModelTruncated, agent.ErrInvalidTool, agent.ErrInvalidSource, agent.ErrQuizFormat, agent.ErrQuizSource, agent.ErrQuizReview, agent.ErrToolBudget, agent.ErrInkRequest, agent.ErrInkNoTool, agent.ErrInkNoMatch, agent.ErrInkFailed, agent.ErrPoints} {
		if errors.Is(err, safe) {
			return http.StatusBadGateway, safe.Error()
		}
	}
	if errors.Is(err, agent.ErrTurnFailed) {
		return http.StatusBadGateway, "伴学未能回答，请稍后重试"
	}
	return http.StatusInternalServerError, "无法处理教材，请检查 PDF 与本地 PyMuPDF 环境"
}

func deleteInk(c *gin.Context, doc *reading.Document) {
	id, err := strconv.ParseInt(c.Param("batch"), 10, 64)
	if err != nil || id < 1 {
		fail(c, http.StatusBadRequest, "无效笔迹编号")
		return
	}
	if err := doc.DeleteInk(c.Request.Context(), id); err != nil {
		pdfReadError(c, err, "未找到笔迹")
		return
	}
	c.Status(http.StatusNoContent)
}
