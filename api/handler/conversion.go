package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
	"tex2docx-server/dto"
	"tex2docx-server/errs"
	"tex2docx-server/model"
)

type ConversionService interface {
	Create(context.Context, string, io.Reader) (*model.Conversion, error)
	Start(string, string) (*model.Conversion, error)
	Get(string) (*model.Conversion, error)
	Download(string) (string, string, error)
}
type ConversionHandler struct {
	svc       ConversionService
	maxUpload int64
}

func NewConversionHandler(svc ConversionService, maxUpload int64) *ConversionHandler {
	return &ConversionHandler{svc: svc, maxUpload: maxUpload}
}

// Upload accepts a complete UTF-8 LaTeX project, then starts an asynchronous conversion.
// @Summary Upload LaTeX project
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "LaTeX ZIP or TeX"
// @Success 202 {object} model.Conversion
// @Router /api/v1/conversions [post]
func (h *ConversionHandler) Upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxUpload+(1<<20))
	if e := c.Request.ParseMultipartForm(8 << 20); e != nil {
		var large *http.MaxBytesError
		if errors.As(e, &large) {
			failure(c, &errs.Error{Code: "too_large", Message: "上传文件超过 80 MB 限制", Status: 413})
		} else {
			failure(c, errs.Invalid("无法读取上传文件，请使用 multipart/form-data"))
		}
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	file, header, e := c.Request.FormFile("file")
	if e != nil {
		failure(c, errs.Invalid("请选择要上传的文件"))
		return
	}
	defer file.Close()
	job, e := h.svc.Create(c.Request.Context(), header.Filename, file)
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(http.StatusAccepted, job)
}
func (h *ConversionHandler) Get(c *gin.Context) {
	job, e := h.svc.Get(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, job)
}
func (h *ConversionHandler) Start(c *gin.Context) {
	var request dto.StartRequest
	if e := c.ShouldBindJSON(&request); e != nil {
		failure(c, errs.Invalid("请提供 main_file"))
		return
	}
	job, e := h.svc.Start(c.Param("id"), request.MainFile)
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(202, job)
}
func (h *ConversionHandler) Download(c *gin.Context) {
	path, name, e := h.svc.Download(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	c.Header("Cache-Control", "no-store")
	c.File(path)
}
func (h *ConversionHandler) Report(c *gin.Context) {
	job, e := h.svc.Get(c.Param("id"))
	if e != nil {
		failure(c, e)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="conversion-report.json"`)
	c.Header("Cache-Control", "no-store")
	c.JSON(200, job)
}
func failure(c *gin.Context, e error) {
	var app *errs.Error
	if errors.As(e, &app) {
		c.JSON(app.Status, gin.H{"error": dto.APIError{Code: app.Code, Message: app.Message}})
		return
	}
	slog.Error("request failed", "error", e)
	c.JSON(500, gin.H{"error": dto.APIError{Code: "internal_error", Message: "服务处理失败，请查看后端日志"}})
}
