package conversion

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"tex2docx-server/model"
	"tex2docx-server/util"
)

func (s *Service) convert(ctx context.Context, job *model.Conversion) error {
	dir := s.dao.Dir(job.ID)
	p, e := loadProject(filepath.Join(dir, "files"), job.MainFile)
	if e != nil {
		return e
	}
	job.Stats.SourceFiles = len(p.files)
	job.Stats.BibliographyFiles = len(p.bibliographies)
	job.Warnings = append(job.Warnings, "Word 与 LaTeX 的分页、浮动图表位置和子图布局可能不同；公式及引用编号为可编辑内容，修改后需人工核对编号。")
	if len(p.bibliographies) > 0 {
		job.Warnings = append(job.Warnings, "参考文献由 BibTeX/BibLaTeX 数据经 GB/T 7714—2015 CSL 样式重建，不直接执行 .bst；著录细节可能与原论文不同。")
	}
	for _, name := range p.bibliographies {
		data, _ := os.ReadFile(filepath.Join(p.root, name))
		job.Stats.BibliographyEntries += len(regexp.MustCompile(`(?im)^\s*@(?:article|book|inbook|incollection|inproceedings|conference|proceedings|techreport|mastersthesis|phdthesis|thesis|report|manual|misc|online|unpublished|patent|software|dataset)\s*[{(]`).FindAll(data, -1))
	}
	s.stage(job, "parsing", "解析正文、公式和引用")
	sourcePath := filepath.Join(dir, "prepared.tex")
	if e = os.WriteFile(sourcePath, []byte(p.source), 0600); e != nil {
		return e
	}
	data, diagnostic, e := s.engine.Run(ctx, p.root, s.cfg.Pandoc, "--sandbox", "--from=latex", "--to=json", sourcePath)
	if e != nil {
		return e
	}
	addDiagnostics(job, diagnostic)
	var ast map[string]any
	if e = json.Unmarshal(data, &ast); e != nil {
		return fmt.Errorf("无法读取转换中间结果：%w", e)
	}
	meta, ok := ast["meta"].(map[string]any)
	if !ok {
		meta = map[string]any{}
		ast["meta"] = meta
	}
	// All resources are supplied by the service after path validation.
	for _, key := range []string{"bibliography", "csl", "reference-doc", "header-includes", "include-before", "include-after", "nocite"} {
		delete(meta, key)
	}
	meta["tex2docx-has-chapters"] = map[string]any{"t": "MetaBool", "c": p.hasChapters}
	refs := map[string]bool{}
	pdfCache := map[string]string{}
	s.stage(job, "images", "处理插图与 PDF 图片")
	e = walkAST(ast, func(node map[string]any) error {
		kind, _ := node["t"].(string)
		c, ok := node["c"].([]any)
		if !ok {
			return nil
		}
		switch kind {
		case "Math":
			job.Stats.MathExpressions++
			if t, ok := c[0].(map[string]any); ok && t["t"] == "DisplayMath" {
				job.Stats.DisplayEquations++
			}
		case "Cite":
			if citations, ok := c[0].([]any); ok {
				for _, v := range citations {
					if v, ok := v.(map[string]any); ok {
						if id, ok := v["citationId"].(string); ok {
							refs[id] = true
						}
					}
				}
			}
		case "Table":
			job.Stats.Tables++
		case "Link":
			attr, _ := c[0].([]any)
			if len(attr) < 3 {
				return nil
			}
			pairs, _ := attr[2].([]any)
			key, typ := "", ""
			for _, v := range pairs {
				kv, _ := v.([]any)
				if len(kv) != 2 {
					continue
				}
				if kv[0] == "reference" {
					key, _ = kv[1].(string)
				}
				if kv[0] == "reference-type" {
					typ, _ = kv[1].(string)
				}
			}
			if key != "" {
				number, ok := p.labels[key]
				if !ok || number == "" {
					job.Warnings = appendUnique(job.Warnings, "未解析的交叉引用："+key)
				} else {
					if typ == "eqref" {
						number = "(" + number + ")"
					}
					c[1] = []any{map[string]any{"t": "Str", "c": number}}
				}
			}
		case "Figure":
			attr, _ := c[0].([]any)
			if len(attr) == 0 {
				return nil
			}
			id, _ := attr[0].(string)
			if number := p.labels[id]; number != "" {
				prefixCaption(c[1], "图 "+number+"　")
			}
		case "Image":
			job.Stats.Images++
			target, _ := c[2].([]any)
			if len(target) < 1 {
				return fmt.Errorf("图片路径无效")
			}
			name, _ := target[0].(string)
			resolved, e := p.image(name)
			if e != nil {
				return e
			}
			ext := strings.ToLower(filepath.Ext(resolved))
			if ext == ".pdf" {
				job.Stats.PDFImages++
				converted := pdfCache[resolved]
				if converted == "" {
					hash := sha256.Sum256([]byte(resolved))
					base := filepath.Join(dir, "image-"+hex.EncodeToString(hash[:8]))
					_, _, e = s.engine.Run(ctx, p.root, s.cfg.PDFToPPM, "-f", "1", "-singlefile", "-scale-to", "2200", "-png", resolved, base)
					if e != nil {
						return fmt.Errorf("PDF 插图渲染失败：%s：%w", name, e)
					}
					converted = base + ".png"
					pdfCache[resolved] = converted
				}
				resolved = converted
			} else if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".gif" && ext != ".tif" && ext != ".tiff" && ext != ".bmp" {
				return fmt.Errorf("暂不支持插图格式 %s：%s；请提供 PNG/JPEG 或 PDF 版本", ext, name)
			}
			target[0] = resolved
			normalizeImage(c)
		}
		return nil
	})
	if e != nil {
		return e
	}
	job.Stats.CitedEntries = len(refs)
	if len(refs) > 0 && len(p.bibliographies) == 0 {
		return fmt.Errorf("正文含有文献引用，但未找到 \\bibliography 或 \\addbibresource 声明；请将 .bib 文件一起打包")
	}
	// Table numbering is independent of the number of tabular blocks inside one float.
	tableIDs := map[string]int{}
	_ = walkAST(ast, func(node map[string]any) error {
		if node["t"] == "Table" {
			c, _ := node["c"].([]any)
			a, _ := c[0].([]any)
			if len(a) > 0 {
				if id, ok := a[0].(string); ok {
					if id != "" {
						tableIDs[id]++
						if tableIDs[id] > 1 {
							a[0] = fmt.Sprintf("%s-part-%d", id, tableIDs[id])
							c[1] = []any{nil, []any{}}
							return nil
						}
					}
					if n := p.labels[id]; n != "" {
						prefixCaption(c[1], "表 "+n+"　")
					}
				}
			}
		}
		return nil
	})
	astData, e := json.Marshal(ast)
	if e != nil {
		return e
	}
	astPath := filepath.Join(dir, "document.json")
	if e = os.WriteFile(astPath, astData, 0600); e != nil {
		return e
	}
	s.stage(job, "writing", "生成可编辑 Word 与参考文献")
	output := filepath.Join(dir, "result.docx")
	args := []string{"--from=json", "--to=docx", "--standalone", "--metadata=lang:zh-Hans", "--lua-filter=" + filepath.Join(s.cfg.AssetsDir, "document.lua"), "--reference-doc=" + filepath.Join(s.cfg.AssetsDir, "reference.docx"), "--output=" + output}
	if len(p.bibliographies) > 0 {
		args = append(args, "--citeproc", "--csl="+filepath.Join(s.cfg.AssetsDir, "gbt7714-numeric.csl"))
		for _, name := range p.bibliographies {
			args = append(args, "--bibliography="+filepath.Join(p.root, name))
		}
	}
	args = append(args, astPath)
	_, diagnostic, e = s.engine.Run(ctx, p.root, s.cfg.Pandoc, args...)
	if e != nil {
		return e
	}
	addDiagnostics(job, diagnostic)
	if e = polishDOCX(output, &job.Stats); e != nil {
		return e
	}
	if strings.Contains(diagnostic, "Could not convert TeX math") {
		job.Warnings = appendUnique(job.Warnings, "部分公式无法生成 Word 原生公式，已保留为可编辑的 LaTeX 文本，请根据转换报告手工修正。")
	}
	return nil
}

func (s *Service) stage(job *model.Conversion, status, message string) {
	job.Status = "processing"
	job.Stage = message
	_ = s.dao.Save(job)
}
func addDiagnostics(job *model.Conversion, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	for _, part := range strings.Split(text, "[WARNING]") {
		part = strings.TrimSpace(part)
		if part != "" {
			if len(part) > 1400 {
				part = part[:1400]
			}
			job.Warnings = appendUnique(job.Warnings, part)
		}
	}
}
func walkAST(value any, visit func(map[string]any) error) error {
	switch v := value.(type) {
	case map[string]any:
		if e := visit(v); e != nil {
			return e
		}
		for _, x := range v {
			if e := walkAST(x, visit); e != nil {
				return e
			}
		}
	case []any:
		for _, x := range v {
			if e := walkAST(x, visit); e != nil {
				return e
			}
		}
	}
	return nil
}
func prefixCaption(value any, prefix string) {
	c, _ := value.([]any)
	if len(c) < 2 {
		return
	}
	blocks, _ := c[1].([]any)
	if len(blocks) == 0 {
		return
	}
	first, _ := blocks[0].(map[string]any)
	if inlines, ok := first["c"].([]any); ok {
		first["c"] = append([]any{map[string]any{"t": "Str", "c": prefix}}, inlines...)
	}
}
func (p *project) image(name string) (string, error) {
	if decoded, e := url.PathUnescape(name); e == nil {
		name = decoded
	}
	if _, e := util.LocalPath(p.root, name); e != nil {
		return "", e
	}
	for _, dir := range p.graphics {
		base, e := util.LocalPath(p.root, filepath.ToSlash(filepath.Join(dir, name)))
		if e != nil {
			return "", e
		}
		for _, ext := range []string{"", ".png", ".jpg", ".jpeg", ".pdf"} {
			path := base + ext
			if info, e := os.Stat(path); e == nil && !info.IsDir() {
				if info.Size() > 60<<20 {
					return "", fmt.Errorf("图片超过 60 MB：%s", name)
				}
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("缺少图片：%s；请按原相对路径打包", name)
}
func normalizeImage(c []any) {
	attr, _ := c[0].([]any)
	if len(attr) < 3 {
		return
	}
	pairs, _ := attr[2].([]any)
	out := []any{}
	width := "6.1in"
	for _, v := range pairs {
		kv, _ := v.([]any)
		if len(kv) != 2 {
			continue
		}
		key, _ := kv[0].(string)
		value, _ := kv[1].(string)
		if key == "height" {
			continue
		}
		if key == "width" {
			if m := regexp.MustCompile(`^([0-9.]*)\\(?:textwidth|linewidth|columnwidth)$`).FindStringSubmatch(value); m != nil {
				scale := 1.0
				if m[1] != "" {
					scale, _ = strconv.ParseFloat(m[1], 64)
				}
				width = fmt.Sprintf("%.3fin", min(6.1, max(0.5, 6.1*scale)))
			} else if regexp.MustCompile(`^[0-9.]+(?:in|cm|mm|pt|%)$`).MatchString(value) {
				width = value
			}
			continue
		}
		out = append(out, v)
	}
	attr[2] = append(out, []any{"width", width})
}

// Keep drawings inside the printable area. This edits OOXML directly; no Python
// runtime is needed by the running Go service.
func polishDOCX(path string, stats *model.Stats) error {
	z, e := zip.OpenReader(path)
	if e != nil {
		return e
	}
	tmp := path + ".tmp"
	f, e := os.Create(tmp)
	if e != nil {
		z.Close()
		return e
	}
	w := zip.NewWriter(f)
	defer func() { z.Close(); w.Close(); f.Close(); os.Remove(tmp) }()
	for _, entry := range z.File {
		r, e := entry.Open()
		if e != nil {
			return e
		}
		data, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			return e
		}
		if entry.Name == "word/document.xml" {
			stats.EditableMath = strings.Count(string(data), "<m:oMath>")
			data, e = formatWordDocument(data)
			if e != nil {
				return e
			}
		}
		if entry.Name == "word/settings.xml" {
			data = []byte(strings.Replace(string(data), "</w:settings>", `<w:updateFields w:val="true"/></w:settings>`, 1))
		}
		header := entry.FileHeader
		out, e := w.CreateHeader(&header)
		if e != nil {
			return e
		}
		if _, e = out.Write(data); e != nil {
			return e
		}
	}
	if e = w.Close(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = z.Close(); e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
