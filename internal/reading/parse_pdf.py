"""Desk adapter for the PyMuPDF4LLM engine used by DeepTutor."""
import json
from pathlib import Path
import sys

import pymupdf
import pymupdf4llm

if '__file__' in globals():  # When run directly instead of embedded by Go.
    from pdf_pages import page_data, save_page
    from pdf_index import BookIndex, layout_rows


def parse(source):
    Path('images').mkdir()
    info = Path(source).stat()
    stamp = [info.st_size, info.st_mtime_ns]
    with pymupdf.open(source) as document:
        if not document.is_pdf or document.needs_pass or not len(document):
            raise ValueError('Expected an unencrypted PDF with at least one page')
        chunks = pymupdf4llm.to_markdown(
            document, page_chunks=True, show_progress=False, use_ocr=False,
            write_images=True, image_path='images', image_format='png', dpi=150,
        )
    # The Markdown engine can normalize rotations in its document. Always
    # bind geometry to an unmodified handle, never to the converted layout.
    Path('blocks').mkdir()
    with pymupdf.open(source) as original:
        result = {
            'outline': [{'level': level, 'title': title, 'page': page}
                        for level, title, page in original.get_toc() if page >= 1],
            'pages': [],
        }
        index = BookIndex()
        for page, chunk in zip(original, chunks, strict=True):
            number = page.number + 1
            blocks, data = page_data(page)
            index.add(page, layout_rows(page) if data['truncated'] else data['lines'])
            Path(f'blocks/{number}.json').write_text(json.dumps(blocks, ensure_ascii=False), encoding='utf-8')
            save_page(Path('.'), data, stamp, chunk['text'])
            result['pages'].append({'page': number, 'markdown': chunk['text']})
        cached = index.finish(original)
        cached['stamp'] = [*stamp, len(original)]
        Path('index.json').write_text(json.dumps(cached, ensure_ascii=False), encoding='utf-8')
        Path('index.json').chmod(0o600)
    Path('pages.json').write_text(json.dumps(result, ensure_ascii=False), encoding='utf-8')
    if not any(Path('images').iterdir()):
        Path('images').rmdir()


if __name__ == '__main__':
    parse(sys.argv[1])
