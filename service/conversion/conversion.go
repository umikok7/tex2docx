package conversion

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tex2docx-server/config"
	"tex2docx-server/dao"
	"tex2docx-server/errs"
	"tex2docx-server/model"
	"tex2docx-server/util"
)

type Service struct {
	cfg    config.Conversion
	dao    dao.ConversionDAO
	engine dao.Engine
	ctx    context.Context
	queue  chan string
	mu     sync.Mutex
	wg     sync.WaitGroup
}

func NewService(ctx context.Context, cfg config.Conversion, store dao.ConversionDAO, engine dao.Engine) (*Service, error) {
	for _, program := range []string{cfg.Pandoc, cfg.PDFToPPM} {
		if _, e := exec.LookPath(program); e != nil {
			return nil, fmt.Errorf("缺少 %s，请先安装 Pandoc 和 Poppler：%w", program, e)
		}
	}
	for _, name := range []string{"reference.docx", "document.lua", "gbt7714-numeric.csl"} {
		if _, e := os.Stat(filepath.Join(cfg.AssetsDir, name)); e != nil {
			return nil, e
		}
	}
	s := &Service{cfg: cfg, dao: store, engine: engine, ctx: ctx, queue: make(chan string, 16)}
	jobs, e := store.List()
	if e != nil {
		return nil, e
	}
	for _, job := range jobs {
		if job.Status == "queued" || job.Status == "processing" {
			job.Status = "failed"
			job.Error = "服务已重启，请重新上传文件"
			job.Stage = "转换中断"
			job.UpdatedAt = time.Now()
			if e = store.Save(job); e != nil {
				return nil, e
			}
		}
	}
	for i := 0; i < cfg.Workers; i++ {
		s.wg.Add(1)
		go s.worker()
	}
	s.wg.Add(1)
	go s.cleanup()
	return s, nil
}
func (s *Service) Wait() { s.wg.Wait() }
func (s *Service) Create(ctx context.Context, filename string, input io.Reader) (job *model.Conversion, err error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".zip" && ext != ".tex" {
		return nil, errs.Invalid("仅支持 .zip 和 .tex 文件")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	id := make([]byte, 16)
	if _, e := rand.Read(id); e != nil {
		return nil, e
	}
	key := hex.EncodeToString(id)
	dir := s.dao.Dir(key)
	if e := os.MkdirAll(filepath.Join(dir, "files"), 0700); e != nil {
		return nil, e
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	uploadPath := filepath.Join(dir, "upload"+ext)
	f, e := os.OpenFile(uploadPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	n, e := io.Copy(f, io.LimitReader(input, s.cfg.MaxUpload+1))
	closeErr := f.Close()
	if e != nil {
		return nil, e
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if n > s.cfg.MaxUpload {
		return nil, &errs.Error{Code: "too_large", Message: "文件超过 80 MB 限制", Status: 413}
	}
	if ext == ".zip" {
		if e = util.ExtractZIP(uploadPath, filepath.Join(dir, "files"), s.cfg.MaxExpanded, s.cfg.MaxFiles); e != nil {
			return nil, errs.Invalid("%s", e)
		}
	} else {
		if e = os.Rename(uploadPath, filepath.Join(dir, "files", "main.tex")); e != nil {
			return nil, e
		}
	}
	candidates, e := discover(filepath.Join(dir, "files"))
	if e != nil {
		return nil, errs.Invalid("%s", e)
	}
	if len(candidates) == 0 {
		return nil, errs.Invalid("未找到包含 \\documentclass 的 TeX 主文件；请上传完整 LaTeX 工程")
	}
	job = &model.Conversion{ID: key, Filename: filepath.Base(filename), Status: "needs_main", Stage: "请选择主文件", Candidates: candidates, Warnings: []string{}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if len(candidates) == 1 {
		job.MainFile = candidates[0]
		job.Status = "queued"
		job.Stage = "等待转换"
	}
	if e = s.dao.Save(job); e != nil {
		return nil, e
	}
	if job.Status == "queued" {
		if e = s.enqueue(job.ID); e != nil {
			return nil, e
		}
	}
	return job, nil
}
func (s *Service) enqueue(id string) error {
	select {
	case <-s.ctx.Done():
		return fmt.Errorf("服务正在关闭")
	case s.queue <- id:
		return nil
	default:
		return &errs.Error{Code: "busy", Message: "转换队列已满，请稍后重试", Status: 503}
	}
}
func (s *Service) Start(id, main string) (*model.Conversion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, e := s.dao.Get(id)
	if e != nil {
		return nil, e
	}
	if job.Status != "needs_main" {
		return nil, &errs.Error{Code: "invalid_state", Message: "此任务已提交转换", Status: 409}
	}
	found := false
	for _, candidate := range job.Candidates {
		if main == candidate {
			found = true
			break
		}
	}
	if !found {
		return nil, errs.Invalid("请选择候选列表中的主文件")
	}
	job.MainFile = main
	job.Status = "queued"
	job.Stage = "等待转换"
	job.UpdatedAt = time.Now()
	if e = s.dao.Save(job); e != nil {
		return nil, e
	}
	if e = s.enqueue(id); e != nil {
		job.Status = "needs_main"
		_ = s.dao.Save(job)
		return nil, e
	}
	return job, nil
}
func (s *Service) Get(id string) (*model.Conversion, error) { return s.dao.Get(id) }
func (s *Service) Download(id string) (string, string, error) {
	job, e := s.dao.Get(id)
	if e != nil {
		return "", "", e
	}
	if job.Status != "completed" {
		return "", "", &errs.Error{Code: "not_ready", Message: "转换尚未完成", Status: 409}
	}
	name := strings.TrimSuffix(filepath.Base(job.MainFile), filepath.Ext(job.MainFile)) + ".docx"
	return filepath.Join(s.dao.Dir(id), "result.docx"), name, nil
}
func (s *Service) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.queue:
			s.run(id)
		}
	}
}
func (s *Service) run(id string) {
	job, e := s.dao.Get(id)
	if e != nil {
		slog.Error("load job", "error", e)
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.cfg.Timeout)
	defer cancel()
	// Catch malformed-document bugs without taking down the HTTP server.
	defer func() {
		if v := recover(); v != nil {
			slog.Error("conversion panic", "job", id, "panic", v)
			job.Status = "failed"
			job.Error = "处理文档时发生内部错误，请检查输入文件或查看服务日志"
			job.Stage = "转换失败"
			job.UpdatedAt = time.Now()
			_ = s.dao.Save(job)
		}
	}()
	e = s.convert(ctx, job)
	job.UpdatedAt = time.Now()
	if e != nil {
		job.Status = "failed"
		job.Stage = "转换失败"
		job.Error = e.Error()
		if errors.Is(e, context.DeadlineExceeded) {
			job.Error = "转换超过时间限制，请减少图片大小或拆分工程"
		}
		if errors.Is(e, context.Canceled) {
			job.Error = "服务已停止，请重新上传"
		}
	} else {
		job.Status = "completed"
		job.Stage = "转换完成"
	}
	if e = s.dao.Save(job); e != nil {
		slog.Error("save result", "job", id, "error", e)
	}
}
func (s *Service) cleanup() {
	defer s.wg.Done()
	s.purge()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.purge()
		}
	}
}
func (s *Service) purge() {
	jobs, e := s.dao.List()
	if e != nil {
		return
	}
	for _, job := range jobs {
		if job.Status != "processing" && job.Status != "queued" && time.Since(job.UpdatedAt) > s.cfg.Retention {
			if e = s.dao.Delete(job.ID); e != nil {
				slog.Warn("cleanup", "error", e)
			}
		}
	}
}
