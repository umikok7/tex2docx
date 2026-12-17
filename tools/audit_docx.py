"""Inspect a generated DOCX with the Python standard library.
Usage: python3 tools/audit_docx.py result.docx [audit.json]
"""
from collections import Counter
import json
from pathlib import Path
import re
import sys
from xml.etree import ElementTree as ET
from zipfile import ZipFile

path = Path(sys.argv[1])
ns = {'w': 'http://schemas.openxmlformats.org/wordprocessingml/2006/main',
      'm': 'http://schemas.openxmlformats.org/officeDocument/2006/math'}
with ZipFile(path) as z:
    corrupt = z.testzip()
    assert corrupt is None, f'ZIP CRC error: {corrupt}'
    for name in z.namelist():
        if name.endswith('.xml') or name.endswith('.rels'): ET.fromstring(z.read(name))
    root = ET.fromstring(z.read('word/document.xml'))
    paragraphs = [''.join(p.itertext()) for p in root.findall('.//w:p', ns)]
    text = '\n'.join(paragraphs)
    media = [name for name in z.namelist() if name.startswith('word/media/')]
    bookmarks = {e.get('{'+ns['w']+'}name') for e in root.findall('.//w:bookmarkStart', ns)}
    anchors = [e.get('{'+ns['w']+'}anchor') for e in root.findall('.//w:hyperlink', ns)]
    report = {
        'file': str(path.resolve()), 'bytes': path.stat().st_size,
        'all_xml_valid': True,
        'editable_math_objects': len(root.findall('.//m:oMath', ns)),
        'display_math_paragraphs': len(root.findall('.//m:oMathPara', ns)),
        'tables': len(root.findall('.//w:tbl', ns)),
        'embedded_images': len(media),
        'image_formats': dict(Counter(Path(name).suffix for name in media)),
        'bibliography_entries': sum(bool(re.match(r'^\[\d+\]', p)) for p in paragraphs),
        'unresolved_references': re.findall(r'\[(?:eq|fig|tab|sec):[^\]]+\]', text),
        'internal_markers_left': 'TEX2DOCX' in text,
        'broken_internal_links': sum(bool(a) and a not in bookmarks for a in anchors),
        'headings': [''.join(p.itertext()) for p in root.findall('.//w:p', ns)
                     if any(e.get('{'+ns['w']+'}val') == 'Heading1' for e in p.findall('./w:pPr/w:pStyle', ns))],
    }
result = json.dumps(report, ensure_ascii=False, indent=2)
print(result)
if len(sys.argv) > 2: Path(sys.argv[2]).write_text(result, encoding='utf-8')
if report['unresolved_references'] or report['internal_markers_left'] or report['broken_internal_links']: raise SystemExit(1)
