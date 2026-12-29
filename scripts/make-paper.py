"""Bake DEsk draw.c's paper_tile_make into a PNG; see docs/assets.md."""

from math import floor, sin
from pathlib import Path
from struct import pack
from zlib import compress, crc32


def hash21(x, y):
    s = sin(x * 127.1 + y * 311.7) * 43758.5453
    return s - floor(s)


def noise(x, y, px, py):
    ix, iy = floor(x), floor(y)
    u, v = x - ix, y - iy
    u, v = u * u * (3 - 2 * u), v * v * (3 - 2 * v)
    a, b = hash21(ix % px, iy % py), hash21((ix + 1) % px, iy % py)
    c, d = hash21(ix % px, (iy + 1) % py), hash21((ix + 1) % px, (iy + 1) % py)
    top, bottom = a + (b - a) * u, c + (d - c) * u
    return top + (bottom - top) * v


def pixel(x, y, size):
    u, v = x * 20 / size, y * 20 / size
    fibre = sum(noise(u * 5 * f, v * 2 * f, 100 * f, 40 * f) * (0.5 / f) for f in (1, 2, 4, 8, 16))
    speck = noise(u * 30, v * 30, 600, 600) ** 6
    k = 0.965 + fibre * 0.055 - speck * 0.10
    return bytes(int(c * k * 255 + 0.5) for c in (0.947, 0.933, 0.902))


def chunk(kind, data):
    return pack('>I', len(data)) + kind + data + pack('>I', crc32(kind + data))


if __name__ == '__main__':
    n = 256
    rows = b''.join(b'\0' + b''.join(pixel(x, y, n) for x in range(n)) for y in range(n))
    png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', pack('>IIBBBBB', n, n, 8, 2, 0, 0, 0))
    png += chunk(b'IDAT', compress(rows, 9)) + chunk(b'IEND', b'')
    (Path(__file__).resolve().parents[1] / 'src/assets/paper.png').write_bytes(png)
