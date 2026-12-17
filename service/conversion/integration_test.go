package conversion

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"github.com/beevik/etree"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tex2docx-server/config"
	"tex2docx-server/dao"
)

func TestRealPandocPreservesMathBibliographyAndMainSelection(t *testing.T) {
	if _, e := exec.LookPath("pandoc"); e != nil {
		t.Skip("install pandoc to run integration test")
	}
	if _, e := exec.LookPath("pdftoppm"); e != nil {
		t.Skip("install poppler to run integration test")
	}
	ctx, cancel := context.WithCancel(context.Background())
	assets, e := filepath.Abs("../../assets")
	if e != nil {
		t.Fatal(e)
	}
	cfg := config.Conversion{DataDir: t.TempDir(), AssetsDir: assets, Pandoc: "pandoc", PDFToPPM: "pdftoppm", MaxUpload: 1 << 20, MaxExpanded: 2 << 20, MaxFiles: 20, Workers: 1, Timeout: 30 * time.Second, Retention: time.Hour}
	s, e := NewService(ctx, cfg, dao.NewConversionDAO(cfg.DataDir), dao.NewEngine())
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	defer func() { cancel(); s.Wait() }()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, content := range map[string]string{
		"paper/main.tex":  `\documentclass{book}\usepackage{amsmath}\begin{document}\chapter{可编辑正文}\begin{equation}E=mc^2\label{eq:energy}\end{equation}式\eqref{eq:energy}见文献\cite{example}. Unsupported $\notarealmacro{x}$.\begin{table}\caption{Native result}\label{tab:result}\begin{tabular}{lr}\toprule\shortstack{训练时间/步\\（ms）}&Value\\\midrule Run&$1\pm2$\\\bottomrule\end{tabular}\end{table}\bibliography{refs}\appendix\chapter{附录内容}\end{document}`,
		"paper/other.tex": `\documentclass{article}\begin{document}Other\end{document}`,
		"paper/refs.bib":  `@article{example, author={Ada Lovelace},title={Editable Research},journal={Example Journal},year={2024},volume={1},pages={1--4}}`,
	} {
		entry, e := w.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		_, _ = entry.Write([]byte(content))
	}
	_ = w.Close()
	job, e := s.Create(ctx, "paper.zip", bytes.NewReader(archive.Bytes()))
	if e != nil {
		t.Fatal(e)
	}
	if job.Status != "needs_main" {
		t.Fatalf("expected main selection, got %s", job.Status)
	}
	if _, e = s.Start(job.ID, "../other.tex"); e == nil {
		t.Fatal("invalid main accepted")
	}
	job, e = s.Start(job.ID, "paper/main.tex")
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		job, e = s.Get(job.ID)
		if e != nil {
			t.Fatal(e)
		}
		if job.Status == "completed" || job.Status == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if job.Status != "completed" {
		t.Fatalf("conversion failed: %+v", job)
	}
	path, _, e := s.Download(job.ID)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.OpenReader(path)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	var xml string
	for _, f := range z.File {
		if f.Name == "word/document.xml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			xml = string(b)
		}
	}
	content := xmlText(xml)
	if !strings.Contains(xml, "<m:oMath>") {
		t.Error("no native Word formula")
	}
	for _, want := range []string{"Editable Research", "参考文献", "附录 A", "(1.1)", `\notarealmacro{x}`, "训练时间/步", "（ms）", "Native result"} {
		if !strings.Contains(content, want) {
			t.Errorf("DOCX missing %q", want)
		}
	}
	if strings.Contains(xml, "[eq:energy]") {
		t.Error("unresolved equation reference")
	}
	parsed := etree.NewDocument()
	if e = parsed.ReadFromString(xml); e != nil {
		t.Fatal(e)
	}
	bookmarks := map[string]bool{}
	for _, b := range parsed.FindElements("//w:bookmarkStart") {
		bookmarks[b.SelectAttrValue("w:name", "")] = true
	}
	for _, link := range parsed.FindElements("//w:hyperlink") {
		anchor := link.SelectAttrValue("w:anchor", "")
		if anchor != "" && !bookmarks[anchor] {
			t.Errorf("broken equation/heading hyperlink: %s", anchor)
		}
	}
	if strings.Index(content, "Editable Research") > strings.LastIndex(content, "附录 A") {
		t.Error("bibliography moved past appendix")
	}
	if job.Stats.CitedEntries != 1 || job.Stats.EditableMath < 1 {
		t.Fatalf("incorrect stats: %+v", job.Stats)
	}
	if !strings.Contains(strings.Join(job.Warnings, "\n"), "部分公式无法生成 Word 原生公式") {
		t.Error("unsupported math was not reported for manual editing")
	}
}

func xmlText(value string) string {
	decoder := xml.NewDecoder(strings.NewReader(value))
	var out strings.Builder
	for {
		token, e := decoder.Token()
		if e != nil {
			break
		}
		if data, ok := token.(xml.CharData); ok {
			out.Write(data)
		}
	}
	return out.String()
}
