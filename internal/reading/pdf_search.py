"""Local retrieval. Model-proposed terms are data, never chapter permissions."""
from collections import Counter
import math
import re

if '__file__' in globals():
    from pdf_pages import extract
    from pdf_index import normalized


def features(queries):
    weights = {}
    for query in queries:
        for word in re.findall(r'[\u3400-\u9fff]+|[a-z0-9][a-z0-9_+#.-]*', query.casefold()):
            if len(word) < 2:
                continue
            if len(word) <= 24:
                weights[word] = 3.0
            if '\u3400' <= word[0] <= '\u9fff':
                for i in range(len(word)-1):
                    weights.setdefault(word[i:i+2], 1.0)
    return weights


def ranked_pages(doc, index, pages, weights, focus):
    # BM25 on the revision-bound text index, followed by paragraph reranking.
    stats, frequency, length = [], Counter(), 0
    for p in pages:
        text = index['terms'][p-1]
        if text is None:
            text = normalized(doc[p-1].get_text('text', sort=True))
        counts = {word: n for word in weights if (n := text.count(word))}
        frequency.update(counts.keys())
        length += len(text)
        if counts:
            stats.append((p, len(text), counts))
    avg = max(1, length / max(1, len(pages)))
    idf = {w: weights[w] * math.log(1 + (len(pages)-df+.5)/(df+.5)) for w, df in frequency.items()}
    titles = {r['page'] for r in index['entries'] if any(w in normalized(r['text']) for w in idf)}
    def score(item):
        p, size, counts = item
        bm25 = sum(idf[w] * n * 2.2 / (n + 1.2 * (.25 + .75 * size / avg)) for w, n in counts.items())
        return bm25 * (1 + .3 * (p in titles) + .15 * (p == focus))
    return {item[0]: score(item) for item in sorted(stats, key=score, reverse=True)[:12]}


def retrieve(doc, index, page, first, last, request, locate):
    chapters = [r for r in index['entries'] if not r['section']]
    starts = {h['chapter']: (h['page'], h['y']) for h in chapters}
    anchor = request.get('anchor')
    pos = (page, anchor['y'] if anchor else float('inf'))
    begin, end = (1, 0), (len(doc)+1, 0)
    if not request.get('book'):
        if not first:
            first = last = max((n for n, start in starts.items() if start <= pos), default=0)
        if not first:
            begin, end = (page, 0), min([v for v in starts.values() if v[0] == page] or [(page+1, 0)])
        elif not all(n in starts for n in range(first, last+1)) or (last < max(starts) and last+1 not in starts):
            return []
        else:
            begin, end = starts[first], starts.get(last+1, end)
    pages = range(begin[0], min(end[0] + (end[1] > 0), len(doc)+1))
    weights = features(request['queries'])
    scores = ranked_pages(doc, index, pages, weights, page)
    if anchor:
        scores.setdefault(page, 0)
    candidates = []
    for p, page_score in scores.items():
        rows = [r for r in extract(doc[p-1]) if begin <= (p, r['y']) < end]
        for i, row in enumerate(rows):
            if anchor and p == page and anchor['first'] <= row['id'] <= anchor['last']:
                continue  # The exact selection is already registered separately.
            near = anchor and p == page and row['id'] in (anchor['first']-1, anchor['last']+1)
            text = normalized(row['text'])
            following = normalized(rows[i+1]['text']) if i+1 < len(rows) else ''
            score = sum(weight for word, weight in weights.items() if 0 <= (text+following).find(word) < len(text))
            if not score and not near:
                continue
            candidates.append((score + .25*page_score + (12 if near else 0), p, row, rows))
    result, used, per_page = [], set(), Counter()
    for _, p, row, rows in sorted(candidates, key=lambda item: -item[0]):
        key = (p, row['block'] or -row['id'])
        if key in used or request.get('book') and per_page[p] >= 2:
            continue
        used.add(key)
        # Retain nearby lines as individually citable evidence, not an opaque
        # passage string. Never cross the authorized boundary or include the anchor twice.
        group = [r for r in rows if abs(r['id'] - row['id']) <= 1 and r['block'] == row['block']
                 and not (anchor and p == page and anchor['first'] <= r['id'] <= anchor['last'])]
        if request.get('book'):
            group = sorted(group, key=lambda r: abs(r['id'] - row['id']))[:2-per_page[p]]
        for r in sorted(group, key=lambda r: r['id']):
            chapter = next((h['chapter'] for h in reversed(chapters) if (h['page'], h['y']) <= (p, r['y'])), 0)
            heading = next((h for h in index['entries'] if h['page'] == p and h['y'] == r['y']
                            and h['text'] == r['text'].strip()), None)
            if heading:
                r['section'] = heading['section']
            per_page[p] += 1
            result.append(locate(r, rows, p, chapter))
        if len(used) == 5:
            break
    return result
