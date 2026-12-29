"""Build chapter boundaries and keyword terms in one pass over layout rows."""
from collections import Counter, defaultdict
import re

CHAPTER = re.compile(r'^(?:第\s*([一二三四五六七八九十0-9]+)\s*章|([一二三四五六七八九十]+)、|chapter\s+(\d+)\b)', re.I)
SECTION = re.compile(r'^(\d{1,2})[.．](\d{1,2})(?:\s|[\u4e00-\u9fff]|$)')


def chapter_number(title):
    match = CHAPTER.match(title.strip())
    if not match:
        return None
    value = next(x for x in match.groups() if x)
    if value.isdigit() and len(value) <= 2:
        return int(value)
    digits = '一二三四五六七八九'
    if len(value) == 1 and value in digits:
        return digits.index(value) + 1
    if re.fullmatch('[一二三四五六七八九]?十[一二三四五六七八九]?', value):
        a, b = value.split('十')
        return 10 * (digits.index(a) + 1 if a else 1) + (digits.index(b) + 1 if b else 0)
    return None


def normalized(text):
    return ''.join(text.casefold().split())


def chapter_boundaries(doc, entries, body_size):
    def valid(rows):
        numbers = [n for n, _, _ in rows]
        starts = {n: (p, y) for n, p, y in rows}
        if len(numbers) < 2 or numbers != sorted(starts):
            return None
        if any(a[1] >= b[1] for a, b in zip(rows, rows[1:])):
            return None
        return starts

    titles = [r for r in entries if not r['section']]
    toc = [(n, p, 0) for _, title, p in doc.get_toc() if 1 <= p <= len(doc) and (n := chapter_number(title))]
    if starts := valid(toc):
        for n, (p, _) in starts.items():
            matches = [r for r in titles if r['page'] == p and r['chapter'] == n]
            if matches:
                starts[n] = (p, max(matches, key=lambda r: r['size'])['y'])
        return starts
    levels = defaultdict(list)
    for r in titles:
        if r['size'] > body_size:
            levels[r['size']].append((r['chapter'], r['page'], r['y']))
    for size in sorted(levels, reverse=True):
        if starts := valid(levels[size]):
            return starts
    return {}


class BookIndex:
    def __init__(self):
        self.body = Counter()
        self.entries, self.terms = [], []
        self.remaining = 8_000_000

    def add(self, page, rows):
        text = normalized(''.join(row['text'] for row in rows))
        self.terms.append(text if len(text) <= self.remaining else None)
        self.remaining = max(0, self.remaining - len(text))
        for row in rows:
            title, size, y = row['text'].strip(), row['size'], row['y']
            self.body[size] += len(title)
            if len(title) > 100:
                continue
            m = SECTION.match(title)
            n = int(m[1]) if m else chapter_number(title)
            if n:
                self.entries.append(dict(page=page.number+1, y=y, top=round(y / page.cropbox.height, 6),
                                         size=size, text=title, chapter=n, section=int(m[2]) if m else 0))

    def finish(self, doc):
        body_size = self.body.most_common(1)[0][0] if self.body else 0
        chapters = chapter_boundaries(doc, self.entries, body_size)
        result = []
        for n, (p, y) in chapters.items():
            stop = chapters.get(n+1, (len(doc)+1, 0))
            group = [r for r in self.entries if r['chapter'] == n and (p, y) <= (r['page'], r['y']) < stop]
            chapter = next((r for r in group if not r['section'] and (r['page'], r['y']) == (p, y)), None)
            result.append(chapter or dict(chapter=n, section=0, page=p, y=y, top=0, text=f'第 {n} 章'))
            # Reject inline decimals, running headers and ambiguous section sequences.
            candidates = [r for r in group if r['section'] and r['size'] > body_size
                          and (not chapter or r['size'] <= chapter['size'])]
            if not candidates:
                continue
            size = max(r['size'] for r in candidates)
            sections = sorted((r for r in candidates if r['size'] == size), key=lambda r: (r['page'], r['y']))
            ids = [r['section'] for r in sections]
            if ids == sorted(set(ids)):
                result.extend(sections)
        return dict(entries=result, terms=self.terms)


def layout_rows(page):
    # Legacy books and pages beyond the glyph budget still need complete
    # boundaries. Never build an index from a truncated prefix.
    import pymupdf
    rows = []
    for block in page.get_text('dict', flags=pymupdf.TEXTFLAGS_BLOCKS, sort=True)['blocks']:
        for line in block.get('lines', []):
            spans = line['spans']
            text = ''.join(s['text'] for s in spans).strip()
            if text:
                rows.append(dict(text=text, y=line['bbox'][1], size=round(max(s['size'] for s in spans), 1)))
    return rows
