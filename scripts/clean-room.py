"""Remove baked-in props from the pinned DEsk renders. Requires numpy and Pillow.

Usage: python scripts/clean-room.py ORIGINAL_TRYIT_DIR public/tryit
"""
from pathlib import Path
import json
import sys

import numpy as np
from PIL import Image, ImageDraw, ImageFilter


def smoothpatch(image, patch, origin, outline, blur=3):
    mask = Image.new('L', image.size)
    ImageDraw.Draw(mask).polygon(outline, fill=255)
    layer = image.copy()
    layer.paste(patch, origin)
    image.paste(layer, mask=mask.filter(ImageFilter.GaussianBlur(blur)))


def clean_desk(image):
    # Reverse the vertical grain just beneath the box, keeping its x position.
    patch = image.crop((1042, 80, 1312, 164)).transpose(Image.Transpose.FLIP_TOP_BOTTOM)
    smoothpatch(image, patch, (1042, 0), [(1051, -10), (1306, -10), (1306, 83), (1050, 83)], 5)
    return image


def slots():
    return json.loads((Path(__file__).resolve().parents[1] / 'src/binder/binder-slots.json').read_text())


def empty_slots(shelf):
    # A separate plate lets the original render show through everywhere except
    # the footprint of the catalogue currently in the reader's hand.
    layer = Image.new('RGB', shelf.size)
    for slot in slots():
        outline = slot['face']
        x, y = map(min, zip(*outline))
        end, foot = map(max, zip(*outline))
        w, h = end - x, foot - y
        wood = shelf.crop((934, 441, 1160, 507)).resize((w, h))
        v, u = np.mgrid[0:1:complex(h), 0:1:complex(w)]
        dark = .58 + .22*np.sin(np.pi*u) - .28*np.exp(-v*9)
        layer.paste(Image.fromarray(np.uint8(np.array(wood)*dark[:, :, None])), (x, y))
        rest = shelf.crop((1084, 660, 1166, 678)).resize((w, 19))
        layer.paste(rest, (x, foot-19 if foot < 400 else 389))
        if foot > 400:
            layer.paste(shelf.crop((553, 406, 577, 421)).resize((w, 15)), (x, 408))
    return layer


def clean_shelf(image):
    # The join between the shelf, shadowed apron and desktop is at the same
    # height a little to the right. Sample them together, not just one material.
    patch = image.crop((1087, 575, 1175, 760)).resize((151, 185), Image.Resampling.LANCZOS)
    smoothpatch(image, patch, (938, 575), [(943, 587), (1076, 586), (1091, 748), (940, 749)], 5)

    positions = slots()
    # Change the navy index into a tenth catalogue: leave its silhouette and head intact.
    cloth = np.array(image.crop((998, 288, 1038, 358)).resize((111, 251)), dtype=float)
    cloth = Image.fromarray(np.uint8(np.clip(cloth.mean(axis=2)[:, :, None] * [.78, .94, 1.30], 0, 255)))
    smoothpatch(image, cloth, (1154, 145), positions[-1]['face'], 1)

    # The old printed text is baked into the render. Refill only the inside of
    # each original label; keep the pocket's edge and the original lighting.
    paper = image.crop((365, 548, 450, 602))
    for i, slot in enumerate(positions):
        quad = slot['card']
        x, y = map(min, zip(*quad))
        r, b = map(max, zip(*quad))
        base = np.array(paper.resize((r-x, b-y)), dtype=float)
        v, u = np.mgrid[0:1:complex(b-y), 0:1:complex(r-x)]
        shade = .94 - .055*u - .055*v + .018*np.sin((u+i)*6 + v*3)
        label = Image.fromarray(np.uint8(base * shade[:, :, None]))
        smoothpatch(image, label, (x,y), quad, .65)
    return image


def clean_console_film(image):
    # Only the first few frames see the post box, at the right of the clock.
    for i, (left, top, right, bottom) in enumerate([
        (238, 0, 289, 9), (254, 0, 312, 24), (270, 0, 321, 35),
        (289, 3, 344, 46), (302, 15, 358, 58), (310, 27, 360, 70),
        (302, 39, 360, 95), (324, 46, 360, 108), (339, 53, 360, 113),
    ]):
        y = i * 226
        patch = image.crop((left-10, y + top, left-4, y + bottom)).resize((right-left, bottom-top))
        smoothpatch(image, patch, (left, y + top), [(left+2, y+top), (right, y+top), (right, y+bottom-2), (left+2, y+bottom-2)], 1)
    return image


if __name__ == '__main__':
    source, dest = map(Path, sys.argv[1:])
    for name, edit in [('zh/view-shelf.webp', clean_shelf), ('common/room.webp', clean_desk),
                       ('common/film-console.webp', clean_console_film)]:
        image = Image.open(source / name).convert('RGB')
        edit(image).save(dest / name, quality=94)
        if name.endswith('view-shelf.webp'):
            empty_slots(image).save(dest / 'zh/shelf-empties.webp', quality=93)
