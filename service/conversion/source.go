package conversion

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"tex2docx-server/util"
)

const bibliographyMarker = "TEX2DOCXBIBLIOGRAPHYPLACEHOLDER"
const appendixMarker = "TEX2DOCXAPPENDIXPLACEHOLDER"
const tocMarker = "TEX2DOCXTOCPLACEHOLDER"

type project struct {
	root           string
	files          map[string]bool
	bibliographies []string
	graphics       []string
	labels         map[string]string
	warnings       []string
	source         string
	hasChapters    bool
}

// command reads one control sequence, its optional argument, and first braced argument.
// Keeping balanced braces avoids breaking headings and paths with nested groups.
type command struct {
	name, arg, option string
	start, end        int
	star              bool
}

func readCommand(s string, i int) command {
	c := command{start: i, end: i + 1}
	if i >= len(s) || s[i] != '\\' {
		return c
	}
	j := i + 1
	for j < len(s) && ((s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= 'a' && s[j] <= 'z') || s[j] == '@') {
		j++
	}
	if j == i+1 && j < len(s) {
		j++
	}
	c.name = s[i+1 : j]
	if j < len(s) && s[j] == '*' {
		c.star = true
		j++
	}
	for j < len(s) && strings.ContainsRune(" \t\r\n", rune(s[j])) {
		j++
	}
	if j < len(s) && s[j] == '[' {
		if end := balanced(s, j, '[', ']'); end > j {
			c.option = s[j+1 : end-1]
			j = end
			for j < len(s) && strings.ContainsRune(" \t\r\n", rune(s[j])) {
				j++
			}
		}
	}
	if j < len(s) && s[j] == '{' {
		if end := balanced(s, j, '{', '}'); end > j {
			c.arg = s[j+1 : end-1]
			j = end
		}
	}
	c.end = j
	return c
}
func balanced(s string, start int, left, right byte) int {
	depth := 0
	for i := start; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == left {
			depth++
		}
		if s[i] == right {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return start
}
func stripComments(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			b.WriteByte(s[i])
			i++
			b.WriteByte(s[i])
			continue
		}
		if s[i] == '%' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func discover(root string) ([]string, error) {
	out := []string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "__MACOSX" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(filepath.Ext(p)) != ".tex" {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if info.Size() > 8<<20 {
			return fmt.Errorf("单个 TeX 文件超过 8 MB")
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		if !utf8.Valid(b) {
			return fmt.Errorf("TeX 文件必须是 UTF-8：%s", d.Name())
		}
		if regexp.MustCompile(`\\documentclass(?:\s*\[[^\]]*\])?\s*\{`).MatchString(stripComments(string(b))) {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func loadProject(filesRoot, main string) (*project, error) {
	mainPath, e := util.LocalPath(filesRoot, main)
	if e != nil {
		return nil, e
	}
	p := &project{root: filepath.Dir(mainPath), files: map[string]bool{}, labels: map[string]string{}, graphics: []string{"."}}
	s, e := p.expand(filepath.Base(mainPath), map[string]bool{}, 0)
	if e != nil {
		return nil, e
	}
	// Pandoc is a structural reader, not a TeX engine. Loading arbitrary local .sty
	// files can introduce expansion loops (e.g. placeins); keep source-defined macros.
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		c := readCommand(s, i)
		switch c.name {
		case "usepackage", "RequirePackage", "FloatBarrier":
			i = c.end
			continue
		case "shortstack", "makecell", "thead":
			// A raw \\\\ inside an unsupported cell macro can be misread as a
			// table-row separator, dropping the first line. Preserve all text
			// in one editable cell and let Word wrap it to the available width.
			content := regexp.MustCompile(`\\\\(?:\[[^\]]*\])?`).ReplaceAllString(c.arg, " ")
			b.WriteString("{" + content + "}")
			i = c.end
			continue
		case "graphicspath":
			for _, m := range regexp.MustCompile(`\{([^{}]+)\}`).FindAllStringSubmatch(c.arg, -1) {
				if _, e := util.LocalPath(p.root, m[1]); e != nil {
					return nil, e
				}
				p.graphics = append(p.graphics, m[1])
			}
			i = c.end
			continue
		case "bibliography", "addbibresource":
			for _, name := range strings.Split(c.arg, ",") {
				name = strings.TrimSpace(name)
				if filepath.Ext(name) == "" {
					name += ".bib"
				}
				path, e := util.LocalPath(p.root, name)
				if e != nil {
					return nil, e
				}
				data, e := os.ReadFile(path)
				if e != nil {
					return nil, fmt.Errorf("找不到参考文献文件 %s", name)
				}
				if len(data) > 8<<20 || !utf8.Valid(data) {
					return nil, fmt.Errorf("参考文献文件必须为 UTF-8，且不超过 8 MB")
				}
				p.bibliographies = appendUnique(p.bibliographies, name)
			}
			if c.name == "bibliography" {
				b.WriteString("\n\\chapter*{参考文献}\n\n" + bibliographyMarker + "\n\n")
			}
			i = c.end
			continue
		case "printbibliography":
			b.WriteString("\n\\chapter*{参考文献}\n\n" + bibliographyMarker + "\n\n")
			i = c.end
			continue
		case "tableofcontents":
			b.WriteString("\n\n" + tocMarker + "\n\n")
			i = c.end
			continue
		case "begin", "end":
			if c.arg == "titlepage" {
				marker := "TEX2DOCXCOVERSTART"
				if c.name == "end" {
					marker = "TEX2DOCXCOVEREND"
				}
				b.WriteString("\n\n" + marker + "\n\n")
				i = c.end
				continue
			}
		case "input", "include", "includeonly", "openin", "read", "write", "write18", "catcode", "directlua", "special":
			return nil, fmt.Errorf("不支持此输入命令：\\%s，请使用 ZIP 内相对路径及花括号参数", c.name)
		}
		// Copy one control sequence, not its argument, so nested commands are visited.
		b.WriteByte(s[i])
		i++
	}
	p.source = p.number(b.String())
	// Keep the first longtable caption/header. A repeated caption can otherwise
	// replace the real title with its continuation title in the LaTeX reader.
	p.source = regexp.MustCompile(`(?s)\\endfirsthead.*?\\endhead`).ReplaceAllString(p.source, `\endhead`)
	return p, nil
}

func (p *project) expand(name string, active map[string]bool, depth int) (string, error) {
	if depth > 32 {
		return "", fmt.Errorf("章节嵌套超过 32 层")
	}
	path, e := util.LocalPath(p.root, name)
	if e != nil {
		return "", e
	}
	if filepath.Ext(path) == "" {
		path += ".tex"
	}
	if strings.ToLower(filepath.Ext(path)) != ".tex" {
		return "", fmt.Errorf("input/include 仅支持 .tex 文件")
	}
	if active[path] {
		return "", fmt.Errorf("循环引用章节：%s", name)
	}
	active[path] = true
	defer delete(active, path)
	data, e := os.ReadFile(path)
	if e != nil {
		return "", fmt.Errorf("章节文件缺失：%s", name)
	}
	if len(data) > 8<<20 || !utf8.Valid(data) {
		return "", fmt.Errorf("章节文件必须是 UTF-8，且不超过 8 MB：%s", name)
	}
	p.files[path] = true
	s := stripComments(string(data))
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		c := readCommand(s, i)
		if c.name == "input" || c.name == "include" {
			if c.arg == "" {
				return "", fmt.Errorf("请使用 \\%s{相对路径} 写法", c.name)
			}
			chunk, e := p.expand(c.arg, active, depth+1)
			if e != nil {
				return "", e
			}
			b.WriteString("\n" + chunk + "\n")
			i = c.end
		} else {
			b.WriteByte(s[i])
			i++
		}
		if b.Len() > 12<<20 {
			return "", fmt.Errorf("展开后的 LaTeX 源码超过 12 MB")
		}
	}
	return b.String(), nil
}

func appendUnique(values []string, value string) []string {
	for _, v := range values {
		if v == value {
			return values
		}
	}
	return append(values, value)
}

type envNumber struct {
	name, number string
	sub          int
}

func (p *project) number(s string) string {
	chapter, fig, table, eq := 0, 0, 0, 0
	sections := [5]int{}
	appendix := false
	last := ""
	stack := []envNumber{}
	hasChapters := regexp.MustCompile(`\\chapter\s*\{`).MatchString(s)
	p.hasChapters = hasChapters
	prefix := func() string {
		if !hasChapters || chapter == 0 {
			return ""
		}
		if appendix {
			return string(rune('A'+chapter-1)) + "."
		}
		return strconv.Itoa(chapter) + "."
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		c := readCommand(s, i)
		switch c.name {
		case "appendix":
			appendix = true
			chapter = 0
			b.WriteString("\n\n" + appendixMarker + "\n\n")
			i = c.end
			continue
		case "chapter":
			if !c.star {
				chapter++
				fig = 0
				table = 0
				eq = 0
				sections = [5]int{}
				last = strings.TrimSuffix(prefix(), ".")
			}
		case "section", "subsection", "subsubsection":
			if !c.star {
				level := map[string]int{"section": 0, "subsection": 1, "subsubsection": 2}[c.name]
				sections[level]++
				for k := level + 1; k < len(sections); k++ {
					sections[k] = 0
				}
				parts := []string{}
				for k := 0; k <= level; k++ {
					parts = append(parts, strconv.Itoa(sections[k]))
				}
				last = prefix() + strings.Join(parts, ".")
			}
		case "begin":
			name := strings.TrimSuffix(c.arg, "*")
			if isEquation(name) {
				endToken := "\\end{" + c.arg + "}"
				end := strings.Index(s[c.end:], endToken)
				if end >= 0 {
					body := s[c.end : c.end+end]
					numbered := !strings.HasSuffix(c.arg, "*")
					rows := []string{body}
					var anchors strings.Builder
					if name == "align" || name == "gather" || name == "eqnarray" {
						rows = splitRows(body)
					}
					for k, row := range rows {
						number := ""
						if numbered && !strings.Contains(row, "\\notag") && !strings.Contains(row, "\\nonumber") && strings.TrimSpace(row) != "" {
							eq++
							number = prefix() + strconv.Itoa(eq)
						}
						if m := regexp.MustCompile(`\\tag\*?\{([^}]+)\}`).FindStringSubmatch(row); m != nil {
							number = m[1]
						}
						for _, m := range regexp.MustCompile(`\\label\s*\{([^}]+)\}`).FindAllStringSubmatch(row, -1) {
							p.labels[m[1]] = number
							anchors.WriteString("\\hypertarget{" + m[1] + "}{}\n")
						}
						row = regexp.MustCompile(`\\(?:label|tag)\*?\s*\{[^}]+\}|\\(?:notag|nonumber)\b`).ReplaceAllString(row, "")
						if number != "" {
							row += "\\qquad\\text{(" + number + ")}"
						}
						rows[k] = row
					}
					body = strings.Join(rows, "\\\\\n")
					if len(rows) > 1 || name == "align" || name == "eqnarray" {
						body = "\\begin{aligned}\n" + body + "\n\\end{aligned}"
					}
					b.WriteString("\n\n" + anchors.String() + "\n\\[\n" + body + "\n\\]\n")
					i = c.end + end + len(endToken)
					continue
				}
			}
			number := ""
			if name == "figure" {
				fig++
				number = prefix() + strconv.Itoa(fig)
			}
			if name == "table" || name == "longtable" {
				table++
				number = prefix() + strconv.Itoa(table)
			}
			if name == "subfigure" {
				for k := len(stack) - 1; k >= 0; k-- {
					if stack[k].name == "figure" {
						stack[k].sub++
						number = stack[k].number + "(" + string(rune('a'+stack[k].sub-1)) + ")"
						break
					}
				}
			}
			stack = append(stack, envNumber{name: c.arg, number: number})
		case "end":
			if len(stack) > 0 && stack[len(stack)-1].name == c.arg {
				stack = stack[:len(stack)-1]
			}
		case "label":
			number := last
			for k := len(stack) - 1; k >= 0; k-- {
				if stack[k].number != "" {
					number = stack[k].number
					break
				}
			}
			if number != "" {
				p.labels[c.arg] = number
			}
		}
		// Numbering commands are handled as whole tokens to avoid revisiting them.
		b.WriteString(s[i:c.end])
		i = c.end
	}
	return b.String()
}
func isEquation(name string) bool {
	switch name {
	case "equation", "align", "gather", "multline", "eqnarray":
		return true
	}
	return false
}

func splitRows(s string) []string {
	rows := []string{}
	start, braces, envs := 0, 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			braces++
		}
		if s[i] == '}' {
			braces--
		}
		if s[i] != '\\' {
			continue
		}
		if strings.HasPrefix(s[i:], "\\begin{") {
			envs++
		}
		if strings.HasPrefix(s[i:], "\\end{") {
			envs--
		}
		if i+1 < len(s) && s[i+1] == '\\' {
			if braces == 0 && envs == 0 {
				rows = append(rows, s[start:i])
				i++
				start = i + 1
				if start < len(s) && s[start] == '[' {
					end := balanced(s, start, '[', ']')
					if end > start {
						start = end
						i = end - 1
					}
				}
			} else {
				i++
			}
		}
	}
	rows = append(rows, s[start:])
	return rows
}
