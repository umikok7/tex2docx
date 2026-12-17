package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"tex2docx-server/api/handler"
	"tex2docx-server/config"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func NewRouter(container *handler.ApiContainer) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.MaxMultipartMemory = 8 << 20
	r.Use(func(c *gin.Context) { c.Header("X-Content-Type-Options", "nosniff"); c.Next() })
	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "engine": "pandoc", "max_upload_mb": 80, "retention_hours": 24})
	})
	h := handler.NewConversionHandler(container.Conversion, config.GetAll().Conversion.MaxUpload)
	v1 := r.Group("/api/v1/conversions")
	{
		v1.POST("", h.Upload)
		v1.GET("/:id", h.Get)
		v1.POST("/:id/start", h.Start)
		v1.GET("/:id/download", h.Download)
		v1.GET("/:id/report", h.Report)
		r.GET("/api/openapi.json", func(c *gin.Context) { c.File(filepath.Join(config.GetAll().Conversion.AssetsDir, "openapi.json")) })
	}
	if gin.Mode() != gin.ReleaseMode {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, ginSwagger.URL("/api/openapi.json")))
	}
	if web := os.Getenv("WEB_DIST"); web != "" {
		r.NoRoute(func(c *gin.Context) {
			if strings.HasPrefix(c.Request.URL.Path, "/api/") {
				c.Status(http.StatusNotFound)
				return
			}
			relative := strings.TrimPrefix(filepath.Clean("/"+c.Request.URL.Path), "/")
			path := filepath.Join(web, relative)
			if info, e := os.Stat(path); e == nil && !info.IsDir() {
				c.File(path)
			} else {
				c.File(filepath.Join(web, "index.html"))
			}
		})
	}
	return r
}
