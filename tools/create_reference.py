"""Development-only helper. The Go service uses the committed DOCX directly.
Requires python-docx; run with an interpreter providing it.
"""
from pathlib import Path
from io import BytesIO
import subprocess
from docx import Document
from docx.shared import Cm, Pt, RGBColor
from docx.enum.style import WD_STYLE_TYPE
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml import OxmlElement
from docx.oxml.ns import qn

root = Path(__file__).resolve().parents[1]
doc = Document(BytesIO(subprocess.check_output(['pandoc', '--print-default-data-file', 'reference.docx'])))
section = doc.sections[0]
section.page_width, section.page_height = Cm(21), Cm(29.7)
section.left_margin, section.right_margin = Cm(3), Cm(2.5)
section.top_margin = section.bottom_margin = Cm(2.5)

def font(style, size=12, east='宋体', latin='Times New Roman', bold=False):
    style.font.name = latin
    style.font.size = Pt(size)
    style.font.bold = bold
    style.font.italic = False
    style.font.color.rgb = RGBColor(0, 0, 0)
    fonts = style.element.get_or_add_rPr().get_or_add_rFonts()
    fonts.set(qn('w:eastAsia'), east)
    fonts.set(qn('w:ascii'), latin)
    fonts.set(qn('w:hAnsi'), latin)

for style in doc.styles:
    if style.type == WD_STYLE_TYPE.PARAGRAPH:
        font(style)
normal = doc.styles['Normal']
normal.paragraph_format.line_spacing = 1.5
normal.paragraph_format.space_after = Pt(0)
normal.paragraph_format.first_line_indent = Pt(24)
for name in ['Body Text', 'First Paragraph']:
    if name in doc.styles:
        doc.styles[name].paragraph_format.first_line_indent = Pt(24)
        doc.styles[name].paragraph_format.space_after = Pt(0)
        doc.styles[name].paragraph_format.line_spacing = 1.5
for i in range(1, 7):
    style = doc.styles[f'Heading {i}']
    font(style, [16, 14, 12, 12, 12, 12][i-1], east='黑体', bold=True)
    pf = style.paragraph_format
    pf.first_line_indent = Pt(0)
    pf.keep_with_next = True
    pf.space_before, pf.space_after = Pt(12), Pt(8)
    pf.line_spacing = 1.3
    if i == 1:
        pf.page_break_before = True
        pf.alignment = WD_ALIGN_PARAGRAPH.CENTER
for name in ['Caption', 'Image Caption', 'Table Caption']:
    if name in doc.styles:
        style = doc.styles[name]
        font(style, 10.5)
        style.paragraph_format.first_line_indent = Pt(0)
        style.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.CENTER
for name in ['Bibliography', 'Footnote Text']:
    if name in doc.styles:
        font(doc.styles[name], 10.5)
        pf = doc.styles[name].paragraph_format
        pf.first_line_indent = Pt(0)
        pf.line_spacing = 1.2
        pf.space_after = Pt(4)

for name, size, before, after in [('Cover Title', 22, 90, 45), ('Cover Subtitle', 18, 0, 100), ('Cover Info', 14, 0, 14), ('Equation', 12, 6, 6), ('TOC 1', 12, 4, 4), ('TOC 2', 11, 2, 2)]:
    style = doc.styles[name] if name in doc.styles else doc.styles.add_style(name, WD_STYLE_TYPE.PARAGRAPH)
    style.base_style = normal
    font(style, size, east='黑体' if name == 'Cover Title' else '宋体', bold=name == 'Cover Title')
    pf = style.paragraph_format
    pf.first_line_indent = Pt(0)
    pf.space_before, pf.space_after = Pt(before), Pt(after)
    pf.line_spacing = 1.3
    if name.startswith('Cover') or name == 'Equation': pf.alignment = WD_ALIGN_PARAGRAPH.CENTER
    if name.startswith('TOC'): pf.left_indent = Pt(0 if name == 'TOC 1' else 18)

toc_heading = doc.styles['TOC Heading'] if 'TOC Heading' in doc.styles else doc.styles.add_style('TOC Heading', WD_STYLE_TYPE.PARAGRAPH)
toc_heading.base_style = normal
font(toc_heading, 16, east='黑体', bold=True)
toc_heading.paragraph_format.page_break_before = True
toc_heading.paragraph_format.alignment = WD_ALIGN_PARAGRAPH.CENTER
toc_heading.paragraph_format.first_line_indent = Pt(0)
toc_heading.paragraph_format.space_after = Pt(12)
outline = OxmlElement('w:outlineLvl'); outline.set(qn('w:val'), '9')
toc_heading.element.get_or_add_pPr().append(outline)
if 'Hyperlink' in doc.styles:
    doc.styles['Hyperlink'].font.color.rgb = RGBColor(0, 0, 0)
    doc.styles['Hyperlink'].font.underline = False

footer = section.footer.paragraphs[0]
footer.alignment = WD_ALIGN_PARAGRAPH.CENTER
footer.paragraph_format.first_line_indent = Pt(0)
field = OxmlElement('w:fldSimple'); field.set(qn('w:instr'), 'PAGE')
footer._p.append(field)
doc.save(root / 'assets/reference.docx')
print(root / 'assets/reference.docx')
