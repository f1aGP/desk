package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
	"desk/internal/domain"
)

func askTutor(tutor *agent.Tutor) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			Question string `json:"question"`
		}
		if !readLearningJSON(c, &input) {
			return
		}
		if tutor == nil {
			fail(c, http.StatusServiceUnavailable, "学习辅导模型未配置")
			return
		}

		answer, err := tutor.Ask(c.Request.Context(), input.Question)
		if err != nil {
			var invalid domain.InvalidInput
			if errors.As(err, &invalid) {
				fail(c, http.StatusBadRequest, invalid.Error())
			} else {
				fail(c, http.StatusBadGateway, "辅导模型未能回答，请稍后重试")
			}
			return
		}
		c.JSON(http.StatusOK, gin.H{"answer": answer})
	}
}
