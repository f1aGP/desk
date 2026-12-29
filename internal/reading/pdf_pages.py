"""Shared, page-local PDF evidence. Embedded before both Python workers by Go."""
from collections import Counter
from itertools import groupby
import json
import os
from pathlib import Path
import re
import tempfile

import pymupdf


def normalized_rect(rect, frame):
    return [round(value, 6) for value in (
        (rect.x0 - frame.x0) / frame.width, (rect.y0 - frame.y0) / frame.height,
        (rect.x1 - frame.x0) / frame.width, (rect.y1 - frame.y0) / frame.height,
    )]


def page_data(page):
    # Share the same TextPage and original (unrotated) block numbers between
    # sticky notes, quotes and glyph boxes. Only display rectangles are rotated.
    frame, matrix = page.rect, page.rotation_matrix
    reading_frame = frame * page.derotation_matrix
    layout = page.get_textpage(clip=reading_frame, flags=pymupdf.TEXTFLAGS_BLOCKS)
    blocks, ids = [], {}
    for x0, y0, x1, y1, text, number, kind in page.get_text('blocks', textpage=layout, sort=True):
        reading = pymupdf.Rect(x0, y0, x1, y1) & reading_frame
        if kind != 0 or not text.strip() or reading.is_empty:
            continue
        ids[number] = len(blocks) + 1
        block = dict(id=ids[number], text=text.strip()[:3000], rect=normalized_rect(reading * matrix, frame))
        if page.rotation:
            block['reading_rect'] = normalized_rect(reading, reading_frame)
        blocks.append(block)

    lines = []
    data = dict(page=page.number + 1, lines=lines, truncated=False)
    remaining = 16000
    for block in page.get_text('rawdict', textpage=layout, sort=True)['blocks']:
        for line in block.get('lines', []):
            text, boxes = [], []
            for span in line['spans']:
                for char in span['chars']:
                    value = char['c']
                    rect = (pymupdf.Rect(char['bbox']) * matrix) & frame
                    if value and not rect.is_empty:
                        text.append(value)
                        boxes.extend([normalized_rect(rect, frame)] * len(value))
            value = ''.join(text)
            if not value.strip():
                continue
            remaining -= len(value)
            if remaining < 0 or len(lines) >= 320 or len(value) > 600 or '\ufffd' in value:
                data['truncated'] = True
                return blocks, data
            lines.append(dict(id=len(lines) + 1, block=ids.get(block['number'], 0), text=value,
                              boxes=boxes, y=line['bbox'][1], size=round(max(s['size'] for s in line['spans']), 1)))
    return blocks, data


def attach_markdown(lines, markdown):
    # Only transfer formatting for a unique, exact line. A Markdown table,
    # merged paragraph or image path must never widen a section's scope.
    def compact(value):
        return ''.join(value.split())

    candidates = {}
    for fragment in markdown.splitlines():
        fragment = fragment.strip()
        if not fragment or len(fragment) > 800 or '](' in fragment or '<' in fragment:
            continue
        plain = re.sub(r'^#{1,6}\s+', '', fragment)
        plain = re.sub(r'\*\*(.+?)\*\*|`([^`]+)`', r'\1\2', plain).strip()
        key = compact(plain)
        candidates[key] = fragment if key not in candidates else None
    counts = Counter(compact(row['text']) for row in lines)
    for row in lines:
        key = compact(row['text'])
        if counts[key] == 1 and (match := candidates.get(key)):
            row['markdown'] = match

    # A paragraph can be reflowed into a single Markdown line. Only split it
    # back when its entire plain text matches one consecutive block, without
    # dropping punctuation, introducing markup or pulling in its neighbours.
    for block, group in groupby(lines, key=lambda row: row['block']):
        rows = list(group)
        if not block or len(rows) < 2 or any('markdown' in r for r in rows):
            continue
        keys = [compact(r['text']) for r in rows]
        key = ''.join(keys)
        match = candidates.get(key)
        if not match or compact(match) != key or any(counts[k] != 1 for k in keys):
            continue
        positions = [i for i, ch in enumerate(match) if not ch.isspace()]
        offset = 0
        for row, part in zip(rows, keys):
            row['markdown'] = match[positions[offset]:positions[offset + len(part)-1]+1]
            offset += len(part)


def save_page(root, data, stamp, markdown):
    data['stamp'] = stamp
    attach_markdown(data['lines'], markdown)
    directory = root / 'evidence-v1'
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    tmp = tempfile.NamedTemporaryFile('w', dir=directory, encoding='utf-8', delete=False)
    try:
        with tmp:
            tmp.write(json.dumps(data, ensure_ascii=False, separators=(',', ':')))
        os.replace(tmp.name, directory / f"{data['page']}.json")
    finally:
        Path(tmp.name).unlink(missing_ok=True)


def old_markdown(doc, root, number, stamp):
    if not hasattr(doc, '_desk_markdown'):
        doc._desk_markdown = {}
        path = root / 'pages.json'
        try:
            if stamp[1] <= path.stat().st_mtime_ns and path.stat().st_size <= 64 << 20:
                pages = json.loads(path.read_text(encoding='utf-8'))['pages']
                doc._desk_markdown = {p['page']: p['markdown'] for p in pages if isinstance(p['markdown'], str)}
        except (OSError, ValueError, KeyError, TypeError):
            pass  # A legacy or failed import can still use original PDF text.
    return doc._desk_markdown.get(number, '')


class IncompletePage(Exception):
    pass


def extract(page):
    doc, number = page.parent, page.number + 1
    path = Path(doc.name)
    root = Path(str(path) + '.parsed')
    info = path.stat()
    stamp = [info.st_size, info.st_mtime_ns]
    try:
        data = json.loads((root / 'evidence-v1' / f'{number}.json').read_text(encoding='utf-8'))
        if (data['stamp'] != stamp or data['page'] != number or not isinstance(data['truncated'], bool)
                or not isinstance(data['lines'], list) or not all(
                    row['id'] == i and len(row['text']) == len(row['boxes']) and row['boxes']
                    and 'y' in row and 'size' in row for i, row in enumerate(data['lines'], 1))):
            raise ValueError('invalid page cache')
    except (OSError, ValueError, KeyError, TypeError):
        _, data = page_data(page)
        try:
            save_page(root, data, stamp, old_markdown(doc, root, number, stamp))
        except OSError:
            pass  # Read-only legacy materials remain usable.
    if data['truncated']:
        raise IncompletePage(number)
    return data['lines']
