# TeX to Word · Go 后端

将 UTF-8 LaTeX 工程 ZIP / 单个 TeX 转为可编辑 DOCX。Go + Gin 提供上传、任务队列、状态查询和下载；Pandoc 解析内容、生成原生 Word 公式，Poppler 处理 PDF 插图。转换过程不调用外部转换 API。

项目按指定 `go-service-scaffold` 的层次组织：`api/handler → service/conversion → dao`，容器统一组装依赖，`dto/model/config/util/errs` 各自负责请求、领域数据、配置和基础能力。第一版使用文件 DAO、本地配置及定时清理，不依赖数据库、Redis 或 Apollo。

## 本地启动

需要 Go ≥ 1.24、Pandoc 3.x（实际验收 3.14）、Poppler。前端需要 Node ≥ 24、pnpm 11。

```sh
brew install pandoc poppler
go mod download
go run .
```

默认仅监听 `127.0.0.1:8080`。开发 API 文档：<http://127.0.0.1:8080/swagger/index.html>。

前端独立开发：在相邻的 `../tex2docx-web` 执行 `pnpm install && pnpm dev`，访问 <http://127.0.0.1:5173>，Vite 将 `/api` 代理至后端。

也可将前端构建后交给 Go 同源提供：

```sh
make app
# 打开 http://127.0.0.1:8080
```

Word、Python、TeX Live 都不是服务运行依赖。Microsoft Word 仅用于本次交付的打开和导出 PDF 检查；打包和审计脚本只需要 Python 标准库。

## ZIP 输入契约

推荐内容：

```text
thesis.tex                      # 含 \documentclass 和 document 环境
chapters/chapter1.tex            # 所有 \input / \include 引用的章节
figures/figure.png               # 所有 \includegraphics 引用的图片
references/references.bib        # \bibliography / \addbibresource 声明的文献库
local-template.cls              # 可附带，供保存原始工程
local-style.sty
references/style.bst
```

规则：

1. 保留文件原有的相对目录结构。主文件可以在 ZIP 顶层，也可在一个工程文件夹内；路径以所选主文件所在目录为根。
2. TeX、Bib 文件和 ZIP 文件名必须为 UTF-8。使用 `\input{chapters/chapter1}` 等带花括号、相对路径的写法；支持 `\graphicspath`。
3. 主文件须含 `\documentclass`。只有一个候选时自动转换，有多个时由前端明确选择。不要同时打包无关论文入口或旧版主文件。
4. 含 `\cite` 等引用时，必须带上声明的 `.bib`；只提供 `.bbl` 不支持。文献库含所有引用键。服务采用 GB/T 7714—2015 顺序编码制 CSL 重新生成正文引用和文末文献。
5. 图片支持 PNG、JPEG、GIF、TIFF、BMP、PDF。PDF 取第一页渲染为 PNG（长边 2200 像素）；SVG/EPS/TikZ 请先导出 PNG/JPEG/PDF 并在 TeX 中引用。
6. 源码中定义的常见宏由 Pandoc 尽量展开。转换不加载自定义 `.sty/.cls` 来执行排版；自定义包中承载正文语义的宏，应在主 TeX 中提供简单定义。包内模板可保留，但 `.bst` 不会被执行。
7. 不需要 `.git`、`build/`、`.aux`、`.log`、`.synctex.gz`、旧 PDF、历史图片、实验数据或脚本。单文件 `.tex` 仅适合没有外部资源的内容。
8. 上传上限 80 MiB，解压上限 300 MiB，最多 2000 条目；不允许符号链接、路径越界、绝对路径、远程图片。单个 TeX/Bib 上限 8 MiB，展开源码上限 12 MiB。

### 生成最小输入 ZIP

```sh
python3 tools/pack_project.py /path/to/latex-project thesis.tex /path/to/thesis-source.zip
```

递归收集实际引用的 TeX、图片、Bib 和本地模板文件，同时输出带 SHA-256 的 `.manifest.json`；不会修改源工程。该脚本面向常规花括号引用，不执行 TeX 条件分支和动态路径宏。

## 转换质量与边界

- 正文、标题、表格、参考文献输出为 Word 内容；支持的数学公式写为 OMML 原生公式，转换失败时保留可编辑的 LaTeX 文本并记录 Pandoc 警告。
- 支持常见 `equation/align/gather/multline/eqnarray`、章节和附录编号，重写图表和公式交叉引用；编号为可编辑文字，不是会自动重排的 Word SEQ/REF 域。
- 使用论文样式：A4、左边距 30 mm、其余 25 mm、宋体 12 pt、Times New Roman、1.5 倍行距，章节分页。可修改 `assets/reference.docx` 调整默认样式。
- 目录保留在原位置，带链接和 Word TOC 域。打开时可更新；若 Word 未自动刷新，请右键目录“更新域 / 更新整个目录”获取当前页码。
- 参考文献保留在源文件的 bibliography 位置，正文引用和文末条目可编辑；不是 Zotero/EndNote 的动态引用域。CSL 与原 `.bst` 的著录细节可能不同。
- 子图顺序展开，保留图片和子题注；浮动位置、分页、复杂表格宽度与原 PDF 不保证一致。原图本身仍是图片。
- 这是面向论文项目的结构转换器，不是完整 TeX 编译器；自定义计数器、复杂宏包、条件编译、可执行命令和外部资源可能需要先整理源文件。

## API

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/health` | 服务状态 |
| POST | `/api/v1/conversions` | multipart `file` 上传，返回任务和主文件候选 |
| GET | `/api/v1/conversions/{id}` | 状态、统计、警告 |
| POST | `/api/v1/conversions/{id}/start` | 多入口工程提交 `{"main_file":"thesis.tex"}` |
| GET | `/api/v1/conversions/{id}/download` | 下载 DOCX，仅完成后可用 |
| GET | `/api/v1/conversions/{id}/report` | 下载 JSON 转换报告 |

状态：`needs_main → queued → processing → completed / failed`。已完成的任务不会因重复 start 重新运行。服务重启后，中断任务标记为失败，既有结果仍可下载。

```sh
curl -F 'file=@thesis-source.zip' http://127.0.0.1:8080/api/v1/conversions
curl http://127.0.0.1:8080/api/v1/conversions/JOB_ID
curl -o thesis.docx http://127.0.0.1:8080/api/v1/conversions/JOB_ID/download
```

## 配置

| 环境变量 | 默认值 |
| --- | --- |
| `LISTEN_ADDR` | `127.0.0.1:8080` |
| `DATA_DIR` | 当前目录 `data/` |
| `ASSETS_DIR` | 当前目录 `assets/` |
| `PANDOC_BIN` | `pandoc` |
| `PDFTOPPM_BIN` | `pdftoppm` |
| `CONVERSION_TIMEOUT_SECONDS` | `300` |
| `WEB_DIST` | 空；设置后提供构建后的前端 |
| `GIN_MODE` | 开发模式；`release` 隐藏 Swagger UI |

两名转换 worker，最多 16 个排队任务；任务及上传文件保留 24 小时，每小时清理一次。请求进程使用独立工作目录、受限 ZIP 解压、无 shell 的命令参数和 Pandoc 解析沙箱。

## 检查与交付样本

```sh
go test -race ./...
go vet ./...
go build -o bin/tex2docx .
python3 tools/audit_docx.py artifacts/thesis-editable.docx
```

集成测试调用真实 Pandoc，验证原生公式、参考文献位置、多主文件选择和非法路径；缺少 Pandoc/Poppler 时明确跳过。

`artifacts/` 下保存本机论文 ZIP、DOCX、报告与预览，不纳入 Git。代码、模板、锁文件、测试和说明纳入 Git；未向远程仓库推送。

## 依赖及样式来源

- [Pandoc](https://pandoc.org/MANUAL.html)：通用结构转换引擎，保留结构优先，不能保证所有 LaTeX 版式。
- [Poppler](https://poppler.freedesktop.org/)：PDF 插图渲染。
- `assets/gbt7714-numeric.csl` 来自 [CSL styles](https://github.com/citation-style-language/styles/blob/master/china-national-standard-gb-t-7714-2015-numeric.csl)，作者、贡献者及 CC BY-SA 3.0 许可保留于文件内，未修改。
- `assets/reference.docx` 从 Pandoc 默认样式生成并作中文论文样式调整，开发重建脚本为 `tools/create_reference.py`（需要 python-docx）。
