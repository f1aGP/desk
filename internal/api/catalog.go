package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"desk/internal/domain"
	"desk/internal/reading"
)

func chapterContext(store *reading.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		chapter, err := strconv.Atoi(c.Param("chapter"))
		if err != nil || chapter < 1 {
			fail(c, http.StatusBadRequest, "章节编号必须是正整数")
			return
		}
		result, err := store.GetChapterContext(c.Request.Context(), c.Param("id"), chapter)
		switch {
		case errors.Is(err, domain.ErrMissing):
			fail(c, http.StatusNotFound, "科目或章节不存在")
		case err != nil:
			readError(c, err)
		default:
			c.JSON(http.StatusOK, result)
		}
	}
}

func readingProgress(store *reading.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ctx := c.Param("id"), c.Request.Context()
		if _, err := store.GetSubjectTitle(ctx, id); err != nil {
			if errors.Is(err, domain.ErrMissing) {
				fail(c, http.StatusNotFound, "科目不存在")
			} else {
				readError(c, err)
			}
			return
		}
		progress, err := store.GetReadingProgress(ctx, id)
		switch {
		case errors.Is(err, domain.ErrMissing):
			c.JSON(http.StatusOK, gin.H{"progress": nil})
		case err != nil:
			readError(c, err)
		default:
			c.JSON(http.StatusOK, gin.H{"progress": progress})
		}
	}
}

func readError(c *gin.Context, err error) {
	log.Printf("read study data: %v", err)
	fail(c, http.StatusInternalServerError, "无法读取学习数据")
}
