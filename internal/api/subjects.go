package api

import (
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"desk/internal/reading"
)

func createSubject(store *reading.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.ContentType() != "application/json" {
			c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "需要 JSON 请求"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var input struct {
			Title string `json:"title"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的科目请求"})
			return
		}
		title := strings.TrimSpace(input.Title)
		if title == "" || utf8.RuneCountInString(title) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "科目名称须为 1 至 100 字"})
			return
		}
		subject, err := store.CreateSubject(c.Request.Context(), title)
		if err != nil {
			log.Printf("create subject: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "无法新建科目"})
			return
		}
		c.JSON(http.StatusCreated, subject)
	}
}
