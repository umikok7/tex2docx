"""Pack only files referenced by a LaTeX entry point. No source is modified.
Usage: python3 tools/pack_project.py PROJECT_DIR MAIN.tex OUTPUT.zip
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import zipfile

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('project', type=Path)
parser.add_argument('main')
parser.add_argument('output', type=Path)
args = parser.parse_args()
root = args.project.resolve()
selected = {}
active = set()
graphics = ['.']

def local(name, extensions=('',)):
    for extension in extensions:
        p = (root / (name + extension)).resolve()
        if not p.is_relative_to(root): raise ValueError(f'路径越出项目：{name}')
        if p.is_file(): return p
    raise FileNotFoundError(f'缺少资源：{name}')

def add(p, role):
    selected[p.relative_to(root).as_posix()] = role

def visit(name):
    p = local(name, ('', '.tex'))
    if p in active: raise ValueError(f'循环章节引用：{name}')
    if p.relative_to(root).as_posix() in selected: return
    active.add(p); add(p, 'tex')
    text = re.sub(r'(?<!\\)%[^\n]*', '', p.read_text(encoding='utf-8'))
    for match in re.finditer(r'\\graphicspath\s*\{((?:\{[^{}]+\}\s*)+)\}', text):
        graphics.extend(re.findall(r'\{([^{}]+)\}', match[1]))
    for match in re.finditer(r'\\(include|input|includegraphics|bibliography|addbibresource|bibliographystyle|documentclass|usepackage)\*?\s*(?:\[[^\]]*\])?\s*\{([^{}]+)\}', text):
        command, value = match.groups()
        if command in ('input', 'include'): visit(value)
        elif command == 'includegraphics':
            image = None
            for directory in graphics:
                try: image = local(str(Path(directory) / value), ('', '.png', '.jpg', '.jpeg', '.pdf')); break
                except FileNotFoundError: pass
            if image is None: raise FileNotFoundError(value)
            add(image, 'image')
        elif command in ('bibliography', 'addbibresource'):
            for name in value.split(','): add(local(name.strip(), ('', '.bib')), 'bibliography')
        else:
            # Preserve local styles/classes for source portability, but exclude system packages.
            extension = {'bibliographystyle': '.bst', 'documentclass': '.cls', 'usepackage': '.sty'}[command]
            for name in value.split(','):
                try: add(local(name.strip(), ('', extension)), 'style')
                except FileNotFoundError: pass
    active.remove(p)

visit(args.main)
manifest = {'main_file': args.main, 'files': [
    {'path': name, 'role': role, 'bytes': (root/name).stat().st_size,
     'sha256': hashlib.sha256((root/name).read_bytes()).hexdigest()}
    for name, role in sorted(selected.items())]}
args.output.parent.mkdir(parents=True, exist_ok=True)
with zipfile.ZipFile(args.output, 'w', zipfile.ZIP_DEFLATED) as archive:
    for name in sorted(selected): archive.write(root/name, name)
manifest_path = args.output.with_suffix('.manifest.json')
manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding='utf-8')
print(json.dumps({'zip': str(args.output), 'manifest': str(manifest_path), 'files': len(selected),
                  'bytes': args.output.stat().st_size}, ensure_ascii=False))
