"""Make the local handwriting WOFF2 file from Xiaolai-Regular.ttf (OFL)."""
import sys
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont

ROOT = Path(__file__).resolve().parents[1]
TEXT_FILES = ('index.html', 'catalog/courses.json', 'src/binder/collections.js',
              'src/binder/chapter-noteshelf.js')


def save(source, characters):
    font = TTFont(source)
    options = subset.Options()
    options.name_IDs = ['*']  # Keep the original attribution and license metadata.
    options.hinting = False
    sub = subset.Subsetter(options)
    sub.populate(unicodes=characters)
    sub.subset(font)
    family = 'Desk Hand'
    names = font['name']
    for record in list(names.names):
        if record.nameID in (1, 3, 4, 6, 16, 18, 21):
            name = family.replace(' ', '') if record.nameID == 6 else family
            names.setName(name, record.nameID, record.platformID, record.platEncID, record.langID)
    font.flavor = 'woff2'
    font.save(ROOT / 'src' / 'assets' / 'desk-hand.woff2')


if __name__ == '__main__':
    ui = set(range(0x20, 0x7F))
    for path in TEXT_FILES:
        ui.update(map(ord, (ROOT / path).read_text(encoding='utf-8')))
    save(sys.argv[1], ui)
