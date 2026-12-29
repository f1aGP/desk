package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"desk/internal/domain"
	"desk/internal/reading"
)

// Leave room for the multipart boundary and headers in addition to the PDF.
const maxUploadBytes = reading.MaxPDFBytes + (64 << 10)

func listMaterials(catalog *reading.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		materials, err := catalog.ListPDFs(c.Request.Context(), c.Param("id"))
		if err != nil {
			log.Printf("list materials: %v", err)
			fail(c, http.StatusInternalServerError, "无法读取收藏夹")
			return
		}
		c.JSON(http.StatusOK, gin.H{"materials": materials})
	}
}

func uploadMaterial(books *reading.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.ContentType() != "multipart/form-data" {
			c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "需要 multipart/form-data 请求"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)
		form, err := c.MultipartForm()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "上传请求过大"})
			} else {
				c.JSON(http.StatusBadRequest, gin.H{"error": "无效的上传表单"})
			}
			return
		}
		defer form.RemoveAll()
		files := form.File["file"]
		if len(files) != 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请通过 file 字段上传一个文件"})
			return
		}
		header := files[0]
		if header.Size > reading.MaxPDFBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": reading.ErrPDFTooLarge.Error()})
			return
		}
		file, err := header.Open()
		if err != nil {
			materialUploadError(c, err)
			return
		}
		defer file.Close()

		result, err := books.ImportPDF(c.Request.Context(), c.Param("id"), header.Filename, file)
		switch {
		case errors.Is(err, domain.ErrMissing):
			c.JSON(http.StatusNotFound, gin.H{"error": "科目不存在"})
		case errors.Is(err, reading.ErrInvalidPDF):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, reading.ErrPDFTooLarge):
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": reading.ErrPDFTooLarge.Error()})
		case err != nil:
			materialUploadError(c, err)
		default:
			c.JSON(http.StatusCreated, result)
		}
	}
}

func materialUploadError(c *gin.Context, err error) {
	log.Printf("upload material: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "无法保存教材"})
}
