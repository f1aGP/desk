package api

import (
	"database/sql"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
	"desk/internal/memory"
	"desk/internal/reading"
)

func NewRouter(db *sql.DB, provider *agent.Provider, materialsDir string) *gin.Engine {
	catalog := reading.NewStore(db)
	books := reading.NewService(catalog, materialsDir)
	records := memory.NewStore(db)
	runtime := agent.NewRuntime(catalog, records, provider)

	router := gin.Default()
	router.MaxMultipartMemory = 1 << 20
	router.NoRoute(func(c *gin.Context) { fail(c, http.StatusNotFound, "接口不存在") })

	subjects := router.Group("/api/subjects", protectAPI)
	subjects.POST("", createSubject(catalog))
	subjects.POST("/:id/materials", uploadMaterial(books))
	registerPDFReader(subjects, books, catalog, runtime)
	subjects.GET("/:id/chapters/:chapter/context", chapterContext(catalog))
	subjects.GET("/:id/progress", readingProgress(catalog))

	learning := learningAPI{catalog: catalog, records: records, runtime: runtime, demo: provider == nil}
	bySubject := subjects.Group("/:id", learning.requireSubject)
	bySubject.GET("/materials", listMaterials(catalog))
	bySubject.GET("/session", learning.session)
	bySubject.POST("/turn", learning.turn)
	var tutor *agent.Tutor
	if provider != nil {
		tutor = agent.NewTutor(provider)
	}
	bySubject.POST("/tutor/ask", askTutor(tutor))
	router.POST("/api/tutor/test", protectAPI, testModelConnection(tutor))
	bySubject.PUT("/preferences", learning.preferences)
	bySubject.POST("/entries", learning.addEntry)
	bySubject.PATCH("/entries", learning.changeEntry)
	return router
}

// Preserve same-origin requests through the frontend proxy without opening the local API to other sites.
func protectAPI(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !sameOrigin(c.Request) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "不允许跨站访问学习档案"})
		return
	}
	c.Next()
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

func fail(c *gin.Context, code int, detail string) {
	c.JSON(code, gin.H{"error": detail})
}
