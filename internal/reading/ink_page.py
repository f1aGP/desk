"""Resolve the requested page locally, including PDFs imported before ink support."""
from collections import defaultdict
import json
import os
from pathlib import Path
import tempfile
import re
import sys

import pymupdf


if '__file__' in globals():
    from pdf_pages import extract, IncompletePage
    from pdf_search import retrieve
    from pdf_index import BookIndex, layout_rows, chapter_number, SECTION, normalized


def book_index(doc):
    if hasattr(doc, '_desk_index'):
        return doc._desk_index
    path = Path(doc.name)
    info = path.stat()
    stamp = [info.st_size, info.st_mtime_ns, len(doc)]
    target = Path(doc.name + '.parsed') / 'index.json'
    if not target.exists():
        target = path.with_suffix('.pdf.desk-index-v1.json')
    try:
        data = json.loads(target.read_text(encoding='utf-8'))
        if (data['stamp'] == stamp and isinstance(data['entries'], list)
                and isinstance(data['terms'], list) and len(data['terms']) == len(doc)):
            doc._desk_index = data
            return data
    except (OSError, ValueError, TypeError, KeyError):
        pass
    index = BookIndex()
    for page in doc:
        index.add(page, layout_rows(page))
    data = index.finish(doc)
    data['stamp'] = stamp
    doc._desk_index = data
    # Cache failure must not make a read-only material unusable.
    try:
        with tempfile.NamedTemporaryFile('w', dir=target.parent, encoding='utf-8', delete=False) as tmp:
            json.dump(data, tmp, ensure_ascii=False)
        os.replace(tmp.name, target)
    except OSError:
        if 'tmp' in locals():
            Path(tmp.name).unlink(missing_ok=True)
    return data


def chapter_starts(doc, first, last):
    starts = {r['chapter']: (r['page'], r['y']) for r in book_index(doc)['entries'] if not r['section']}
    if first and (not all(n in starts for n in range(first, last+1)) or (last < max(starts) and last+1 not in starts)):
        return None
    return starts


def section_lines(doc, chapter, section):
    # Bound a physical slice by two actual headings, never a page count or
    # a keyword hit. A matching contents entry is not a body heading.
    starts = chapter_starts(doc, chapter, chapter)
    if not starts:
        return []
    end = starts.get(chapter + 1, (len(doc) + 1, 0))

    def number(text):
        if (m := SECTION.match(text)) and int(m[1]) == chapter:
            return int(m[2])

    headings = [(r['page'], r['y'], r['section'], r['size']) for r in book_index(doc)['entries']
                if r['chapter'] == chapter and r['section']]
    matches = [i for i, h in enumerate(headings) if h[2] == section]
    if len(matches) != 1:
        return []
    i = matches[0]
    start, stop = headings[i][:2], end
    if i + 1 < len(headings):
        p, y, n, size = headings[i + 1]
        if n != section + 1 or size != headings[i][3]:
            return []
        stop = p, y
    if stop[0] - start[0] > 24:
        return []
    result = []
    for p in range(start[0], min(len(doc), stop[0]) + 1):
        sheet = doc[p - 1]
        rows = extract(sheet)
        for row in rows:
            pos = (p, row['y'])
            if not start <= pos < stop:
                continue
            if pos != start and not 0.055 < row['y'] / sheet.cropbox.height < 0.95:
                continue
            row['id'] = len(result) + 1
            result.append(locate_row(row, rows, p, chapter))
            if len(result) > 400:
                return result  # Rejected by the caller, never sent as the full section.
    if not result or number(result[0]['text'].strip()) != section:
        return []
    return result


def sample(items, count):
    if len(items) <= count:
        return items
    return [items[round(i * (len(items) - 1) / (count - 1))] for i in range(count)]


def locate_row(row, rows, page, chapter):
    row.update(page=page, chapter=chapter)
    y = (row['boxes'][0][1] + row['boxes'][0][3]) / 2
    row['line_end'] = max(box[2] for line in rows for box in line['boxes'] if box[1] <= y <= box[3])
    return row


def contents_samples(doc, number, first, last):
    # Only printed contents entries are targets. A chapter title in the body
    # is not a substitute for a missing entry in the contents.
    nearby = range(number, max(0, number - 5), -1)
    for start in dict.fromkeys([*nearby, *range(1, min(len(doc), 12) + 1)]):
        rows = extract(doc[start - 1])
        if any(re.fullmatch(r'目录|(?:tableof)?contents', ''.join(r['text'].lower().split())) for r in rows[:6]):
            break
    else:
        return []

    overview = first == 0
    if overview:
        first, last = 1, 5
    titles, sections = defaultdict(list), defaultdict(list)
    for page in range(start, min(len(doc), start + 4) + 1):
        if page != start:
            rows = extract(doc[page - 1])
        entries = 0
        finished = False
        for row in rows:
            text = row['text'].strip()
            section = SECTION.match(text)
            n = int(section[1]) if section else chapter_number(text)
            if not n:
                continue
            entries += 1
            if (section and n > last) or (not section and sections.get(n)):
                finished = True
                break
            if not first <= n <= last or len(text) > 60:
                continue
            if section:
                sections[n].append(locate_row(row, rows, page, n))
            else:
                titles[n].append(locate_row(row, rows, page, n))
        if finished or not entries or (not sections and len(titles) == last - first + 1):
            break

    result = []
    for n in range(first, last + 1):
        # Front matter may use 一、二、三、 too. Prefer the heading directly
        # preceding its numbered subsections, never an ambiguous list item.
        if overview and not titles[n]:
            break
        if not titles[n] or (not sections[n] and len(titles[n]) != 1):
            return []
        result.extend([titles[n][-1], *sample(sections[n], 20)])
    positions = [(r['page'], r['id']) for r in result]
    if positions != sorted(positions):
        return []
    for i, row in enumerate(result, 1):
        row['id'] = i
    return result


def chapter_samples(doc, first, last, current=None, query=''):
    starts = chapter_starts(doc, first, last)
    if not first:
        # A shared page belongs to the chapter whose heading starts on it.
        # Before the first chapter, keep keyword searches on the open page.
        candidates = [n for n, (p, _) in (starts or {}).items() if p <= current]
        if not candidates:
            return page_search(doc[current - 1], query) if query else []
        first = last = max(candidates)
        if last < max(starts) and last + 1 not in starts:
            return []
    if not starts:
        return []
    if query:
        return chapter_search(doc, starts, first, last, query)
    indexed = {(r['page'], r['y']): r['section'] for r in book_index(doc)['entries'] if r['section']}
    result = []
    for chapter in range(first, last + 1):
        start = starts[chapter]
        stop = starts.get(chapter + 1, (len(doc) + 1, 0))
        # Keep a bounded sample of headings and prose from across this chapter.
        headings, prose = [], []
        for page in range(start[0], min(stop[0], len(doc)) + 1):
            sheet = doc[page - 1]
            rows = extract(sheet)
            taken = 0
            for row in rows:
                text = row['text'].strip()
                if not start <= (page, row['y']) < stop or len(text) > 140:
                    continue
                section = indexed.get((page, row['y']))
                if chapter_number(text) == chapter or section:
                    if section:
                        row['section'] = section
                    headings.append(row)
                elif taken < 2 and len(text) >= 10 and 0.07 < row['y'] / sheet.cropbox.height < 0.94:
                    prose.append(row)
                    taken += 1
                else:
                    continue
                locate_row(row, rows, page, chapter)
        if not headings and not prose:
            return []
        selected = sample(headings, 12) + sample(prose, 16)
        for row in sorted(selected, key=lambda item: (item['page'], item['id'])):
            row['id'] = len(result) + 1
            result.append(row)
    return result


def outline_lines(doc, first, last):
    # An index is a locator, not evidence. Match each title to page glyphs.
    result = []
    current, rows = None, []
    for entry in book_index(doc)['entries']:
        n, p = entry['chapter'], entry['page']
        if first and not first <= n <= last:
            continue
        if current != p:
            rows = extract(doc[p - 1])
            current = p
        matches = [r for r in rows if r['y'] == entry['y'] and r['text'].strip() == entry['text']]
        if len(matches) == 1:
            row = locate_row(matches[0], rows, p, n)
            row['section'] = entry['section']
            result.append(row)
    return result


def book_search(doc, query):
    # Local ranking only. Prefer headings and multiple occurrences; expose
    # at most two matches per page, never the page-text index itself.
    index, needle = book_index(doc), normalized(query)
    if not needle:
        return []
    titles = {r['page'] for r in index['entries'] if needle in normalized(r['text'])}
    scores = []
    for p, text in enumerate(index['terms'], 1):
        if text is None:
            text = normalized(doc[p-1].get_text('text'))
        hits = text.count(needle)
        if hits:
            scores.append((-(min(hits, 8) + 6 * (p in titles)), p))
    result = []
    for _, p in sorted(scores)[:12]:
        hits = page_search(doc[p-1], query)
        for row in hits[:2]:
            for entry in reversed(index['entries']):
                if (entry['page'], entry['y']) <= (p, row['y']):
                    row['chapter'] = entry['chapter']
                    if (entry['page'], entry['y']) == (p, row['y']):
                        row['section'] = entry['section']
                    break
            result.append(row)
        if len(result) >= 10:
            break
    return result[:10]


def page_search(sheet, query, chapter=0, start=0, stop=float('inf')):
    rows = extract(sheet)
    allowed = [r for r in rows if start <= r['y'] < stop]
    matches = []
    needle = normalized(query)
    for i, row in enumerate(allowed):
        text = normalized(row['text'])
        following = normalized(allowed[i+1]['text']) if i+1 < len(allowed) else ''
        hit = (text + following).find(needle)
        if not needle or not 0 <= hit < len(text):
            continue
        matches.append(i)
        if len(matches) == 3:
            break
    result, used = [], set(matches)
    for i in matches:
        row = allowed[i]
        nearby = [j for j in (i-1, i+1) if 0 <= j < len(allowed) and j not in used]
        row['context'] = '\n'.join(allowed[j]['text'] for j in nearby)[:600]
        used.update(nearby)
        result.append(locate_row(row, rows, sheet.number + 1, chapter))
    return result


def chapter_search(doc, starts, first, last, query):
    hits = []
    terms, needle = book_index(doc)['terms'], normalized(query)
    for n in range(first, last + 1):
        begin, top = starts[n]
        end, bottom = starts.get(n+1, (len(doc)+1, 0))
        found = []
        for p in range(begin, min(len(doc), end) + 1):
            if terms[p-1] is not None and needle not in terms[p-1]:
                continue
            found.extend(page_search(doc[p-1], query, n, top if p == begin else 0, bottom if p == end else float('inf')))
            if len(found) >= 8:
                break
        hits.extend(found[:max(2, 10 // (last-first+1))])
    return hits


def run(doc):
    number = int(sys.argv[2])
    result = None
    if 1 <= number <= len(doc):
        if len(sys.argv) == 4 and sys.argv[3] == 'page_count':
            result = len(doc)
        elif len(sys.argv) == 4 and sys.argv[3] == 'index':
            result = book_index(doc)['entries']
        elif len(sys.argv) == 5 and sys.argv[3] == 'book':
            result = book_search(doc, sys.argv[4])
        elif len(sys.argv) == 6 and sys.argv[5] == 'ranked':
            result = retrieve(doc, book_index(doc), number, int(sys.argv[3]), int(sys.argv[4]), json.loads(sys.stdin.read()), locate_row)
        elif len(sys.argv) == 6 and sys.argv[5] == 'outline':
            result = outline_lines(doc, int(sys.argv[3]), int(sys.argv[4]))
        elif len(sys.argv) == 6 and sys.argv[5] == 'section':
            result = section_lines(doc, int(sys.argv[3]), int(sys.argv[4]))
        elif len(sys.argv) >= 6 and sys.argv[5] == 'contents':
            result = contents_samples(doc, number, int(sys.argv[3]), int(sys.argv[4]))
        elif len(sys.argv) == 7 and sys.argv[5] == 'chapter':
            result = chapter_samples(doc, int(sys.argv[3]), int(sys.argv[4]), number, sys.argv[6])
        elif len(sys.argv) == 5:
            result = chapter_samples(doc, int(sys.argv[3]), int(sys.argv[4]))
        else:
            result = extract(doc[number - 1])
    return result


if __name__ == '__main__':
    with pymupdf.open(sys.argv[1]) as doc:
        try:
            output = run(doc)
        except IncompletePage as err:
            output = {'incomplete': err.args[0]}
    print(json.dumps(output, ensure_ascii=False))
