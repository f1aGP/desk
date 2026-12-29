package api

import (
	"net/http"
	"strconv"

	"desk/internal/agent"
	"desk/internal/reading"
	"github.com/gin-gonic/gin"
)

func registerStudy(group *gin.RouterGroup, books *reading.Service, runtime *agent.Runtime) {
	group.GET("/study", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		cards, err := doc.StudyCards(c.Request.Context())
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"cards": cards})
	}))
	group.POST("/study", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		var in struct {
			Page      int
			Selection string
			Question  string
		}
		if !readLearningJSON(c, &in) {
			return
		}
		card, err := doc.AddStudy(c.Request.Context(), in.Page, in.Selection, in.Question)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusCreated, card.StudentView())
	}))
	group.POST("/study/:card", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		id, err := strconv.ParseInt(c.Param("card"), 10, 64)
		if err != nil || id < 1 {
			fail(c, http.StatusBadRequest, "无效疑问编号")
			return
		}
		var in agent.StudyAction
		if !readLearningJSON(c, &in) {
			return
		}
		card, err := runtime.Study(c.Request.Context(), doc, id, in)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		if in.Action == "delete" {
			c.Status(http.StatusNoContent)
			return
		}
		c.JSON(http.StatusOK, card)
	}))
}
