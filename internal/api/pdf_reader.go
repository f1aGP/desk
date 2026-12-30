package api

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
	"desk/internal/domain"
	"desk/internal/reading"
)

func registerPDFReader(subjects *gin.RouterGroup, books *reading.Service, catalog *reading.Store, runtime *agent.Runtime) {
	subjects.GET("/:id/materials/latest", func(c *gin.Context) {
		material, err := books.LatestPDF(c.Request.Context(), c.Param("id"))
		if err != nil {
			pdfReadError(c, err, "科目不存在")
			return
		}
		c.JSON(http.StatusOK, gin.H{"material": material})
	})

	byPDF := subjects.Group("/:id/materials/:material")
	registerStudy(byPDF, books, runtime)
	byPDF.GET("/threads", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		threads, err := doc.Threads(c.Request.Context())
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"threads": threads})
	}))
	byPDF.Match([]string{http.MethodGet, http.MethodDelete}, "/threads/:thread", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		id, err := strconv.ParseInt(c.Param("thread"), 10, 64)
		if err != nil || id < 1 {
			fail(c, http.StatusBadRequest, "无效便签编号")
			return
		}
		if c.Request.Method == http.MethodDelete {
			if err := doc.DeleteThread(c.Request.Context(), id); err != nil {
				pdfCoachError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		turns, err := doc.ThreadTurns(c.Request.Context(), id, nil)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"turns": turns})
	}))
	byPDF.Match([]string{http.MethodGet, http.MethodPut, http.MethodDelete}, "/pins/:message", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		id, err := strconv.ParseInt(c.Param("message"), 10, 64)
		if err != nil || id < 1 {
			fail(c, http.StatusBadRequest, "无效回复编号")
			return
		}
		ctx := c.Request.Context()
		if c.Request.Method == http.MethodDelete {
			if err := doc.Unpin(ctx, id); err != nil {
				pdfCoachError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		turn, _, err := runtime.BookAnswer(ctx, doc, id)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		if c.Request.Method == http.MethodGet {
			c.JSON(http.StatusOK, gin.H{"turns": []agent.PDFTurn{turn}})
			return
		}
		var placement *reading.PinPlacement
		if c.Request.ContentLength != 0 {
			placement = new(reading.PinPlacement)
			if !readLearningJSON(c, placement) {
				return
			}
		}
		pin, err := doc.Pin(ctx, id, turn.Question, turn.Sources, placement)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"thread": pin})
	}))
	byPDF.GET("/file", withPDF(books, pdfFile))
	byPDF.GET("/outline", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		headings, err := doc.Outline(c.Request.Context())
		if err != nil {
			pdfReadError(c, err, "未找到教材目录")
			return
		}
		c.JSON(http.StatusOK, gin.H{"headings": headings})
	}))
	byPDF.GET("/position", pdfPosition(catalog))
	byPDF.PUT("/position", pdfPosition(catalog))
	byPDF.GET("/ink", withPDF(books, listInk))
	byPDF.POST("/ink/sources", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		var in agent.SourceChoice
		if !readLearningJSON(c, &in) {
			return
		}
		batches, err := runtime.CircleSources(c.Request.Context(), doc, in)
		if err != nil {
			pdfCoachError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"batches": batches})
	}))
	byPDF.POST("/pages/:page/ink", withPDF(books, markPage(runtime)))
	byPDF.GET("/coach/history", withPDF(books, func(c *gin.Context, doc *reading.Document) {
		turns, err := runtime.PDFHistory(c.Request.Context(), doc)
		if err != nil {
			pdfReadError(c, err, "未找到会话")
			return
		}
		c.JSON(http.StatusOK, gin.H{"turns": turns})
	}))
	byPDF.POST("/pages/:page/coach", withPDF(books, coachPDF(runtime)))
	byPDF.DELETE("/ink/:batch", withPDF(books, deleteInk))
	byPDF.GET("/pages/:page", withPDF(books, pdfPage))
	byPDF.GET("/pages/:page/nearby/:block", withPDF(books, pdfPage))
}

func withPDF(books *reading.Service, handle func(*gin.Context, *reading.Document)) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("material"), 10, 64)
		if err != nil || id < 1 {
			fail(c, http.StatusBadRequest, "无效教材 ID")
			return
		}
		doc, err := books.Document(c.Request.Context(), c.Param("id"), id)
		if err != nil {
			pdfReadError(c, err, "当前科目没有这份教材")
			return
		}
		handle(c, doc)
	}
}

func pdfPosition(catalog *reading.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("material"), 10, 64)
		if err != nil || id < 1 {
			fail(c, http.StatusBadRequest, "无效教材 ID")
			return
		}
		ctx, subject := c.Request.Context(), c.Param("id")
		if c.Request.Method == http.MethodGet {
			p, err := catalog.GetReadingPosition(ctx, subject, id)
			if err != nil {
				learningError(c, err)
				return
			}
			c.JSON(http.StatusOK, p)
			return
		}
		var p reading.ReadingPosition
		if !readLearningJSON(c, &p) {
			return
		}
		p.MaterialID = id
		if err := catalog.SaveReadingPosition(ctx, subject, p); err != nil {
			learningError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func pdfFile(c *gin.Context, doc *reading.Document) {
	file, err := doc.Open()
	if err != nil {
		pdfReadError(c, err, "PDF 文件不存在")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		pdfReadError(c, err, "PDF 文件不存在")
		return
	}
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", "attachment")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, "material.pdf", info.ModTime(), file)
}

func pdfPage(c *gin.Context, doc *reading.Document) {
	page, err := strconv.Atoi(c.Param("page"))
	if err != nil || page < 1 {
		fail(c, http.StatusBadRequest, "无效 PDF 页码")
		return
	}
	const missingPage = "此页暂无段落坐标；旧教材可重新上传"
	if c.Param("block") == "" {
		anchors, err := doc.Anchors(page)
		if err != nil {
			pdfReadError(c, err, missingPage)
			return
		}
		c.JSON(http.StatusOK, gin.H{"page": page, "blocks": anchors})
		return
	}
	id, err := strconv.Atoi(c.Param("block"))
	if err != nil || id < 1 {
		fail(c, http.StatusBadRequest, "无效段落 ID")
		return
	}
	passage, err := doc.Nearby(page, id)
	if errors.Is(err, domain.ErrMissing) {
		fail(c, http.StatusNotFound, "此页没有该段落")
		return
	}
	if err != nil {
		pdfReadError(c, err, missingPage)
		return
	}
	c.JSON(http.StatusOK, passage)
}

func pdfReadError(c *gin.Context, err error, missing string) {
	if errors.Is(err, domain.ErrMissing) || errors.Is(err, os.ErrNotExist) {
		fail(c, http.StatusNotFound, missing)
		return
	}
	log.Printf("read PDF: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取教材"})
}
