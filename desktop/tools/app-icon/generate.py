#!/usr/bin/env python3
"""Showcard app icon generator (macOS squircle geometry, breakout-card safe).

Input:  resources/icon-source.png           (square, full-bleed seal-blue + centered medallion & breakout cards)
Output: resources/icon.png                  1024x1024 Apple squircle RGBA with soft drop shadow
        resources/AppIcon.icon/             Icon Composer document for macOS (actool)
        resources/AppIcon.icns              macOS .icns icon bundle (iconutil)
"""

import json
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

import numpy as np
from PIL import Image, ImageChops, ImageDraw, ImageFilter

ROOT = Path(__file__).resolve().parents[2]
SOURCE = ROOT / "resources/icon-source.png"
ICON_DIR = ROOT / "resources/AppIcon.icon"
PNG_OUT = ROOT / "resources/icon.png"
ICNS_OUT = ROOT / "resources/AppIcon.icns"

# Apple macOS icon grid (fitted squircle constants)
CANVAS = 1024
BODY = 824
MARGIN = (CANVAS - BODY) // 2
CORNER_EXTENT = 235.0
CORNER_CTRL = 0.27

SHADOW_DY = 8
SHADOW_BLUR = 24
SHADOW_OPACITY = 0.28

DISC_SCALE = 1.00
MIN_SQUIRCLE_INSET = 38  # px minimum blue margin inside the 824px squircle edge
CARD_LIFT_DY = 6
CARD_LIFT_BLUR = 14
CARD_LIFT_OPACITY = 0.18
BG_TOLERANCE = 34
BG_SEED = 20261210


def squircle_polygon(x0, y0, size, extent, ctrl, steps=96):
    a = extent
    k = a * ctrl
    pts = []

    def bez(p0, p1, p2, p3):
        for i in range(steps + 1):
            t = i / steps
            u = 1 - t
            pts.append(
                (
                    u**3 * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t**3 * p3[0],
                    u**3 * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t**3 * p3[1],
                )
            )

    x1, y1 = x0 + size, y0 + size
    bez((x0 + a, y0), (x0 + k, y0), (x0, y0 + k), (x0, y0 + a))
    bez((x0, y1 - a), (x0, y1 - k), (x0 + k, y1), (x0 + a, y1))
    bez((x1 - a, y1), (x1 - k, y1), (x1, y1 - k), (x1, y1 - a))
    bez((x1, y0 + a), (x1, y0 + k), (x1 - k, y0), (x1 - a, y0))
    return pts


def squircle_alpha(canvas, x0, size, extent=None, ss=8):
    extent = CORNER_EXTENT if extent is None else extent
    big = Image.new("L", (canvas * ss, canvas * ss), 0)
    poly = squircle_polygon(x0 * ss, x0 * ss, size * ss, extent * ss, CORNER_CTRL)
    ImageDraw.Draw(big).polygon(poly, fill=255)
    return big.resize((canvas, canvas), Image.BOX)


def save_png(img, path):
    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path, format="PNG", optimize=False, compress_level=9)


def disc_mask(src):
    arr = np.asarray(src, dtype=np.float64)
    h, w, _ = arr.shape
    bg = np.median(
        np.concatenate([
            arr[:20, :20].reshape(-1, 3),
            arr[:20, -20:].reshape(-1, 3),
            arr[-20:, :20].reshape(-1, 3),
            arr[-20:, -20:].reshape(-1, 3),
        ]),
        axis=0,
    )
    near = np.linalg.norm(arr - bg, axis=2) <= BG_TOLERANCE
    m = Image.fromarray(np.where(near, 1, 0).astype(np.uint8)).copy()
    for p in [(0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1)]:
        if m.getpixel(p) == 0:
            sys.exit(f"corner {p} is not background color")
        if m.getpixel(p) == 1:
            ImageDraw.floodfill(m, p, 2)
    inside = Image.fromarray(np.where(np.asarray(m) == 2, 0, 255).astype(np.uint8)).copy()
    inside = inside.filter(ImageFilter.MinFilter(3))
    inside = inside.filter(ImageFilter.GaussianBlur(0.7))
    return inside, bg


def fit_foreground_scale(alpha):
    """Ensure the foreground (including breakout card corners) stays cleanly inside the squircle."""
    safe_body = BODY - 2 * MIN_SQUIRCLE_INSET
    safe_margin = MARGIN + MIN_SQUIRCLE_INSET
    safe_extent = CORNER_EXTENT * (safe_body / BODY)
    safe_mask = np.asarray(squircle_alpha(CANVAS, safe_margin, safe_body, extent=safe_extent)) >= 128

    scale = DISC_SCALE
    for _ in range(25):
        side = round(CANVAS * scale)
        resized = alpha.resize((side, side), Image.LANCZOS)
        placed = Image.new("L", (CANVAS, CANVAS), 0)
        off = (CANVAS - side) // 2
        placed.paste(resized, (off, off))
        # Map placed 1024 canvas onto the 824 squircle body inside the 1024 output grid
        in_body = placed.resize((BODY, BODY), Image.LANCZOS)
        grid = Image.new("L", (CANVAS, CANVAS), 0)
        grid.paste(in_body, (MARGIN, MARGIN))
        fg = np.asarray(grid) > 16
        if not np.any(fg & ~safe_mask):
            return scale
        scale -= 0.015
    sys.exit("foreground breakout pixels could not fit inside safe squircle margin")


def build_layers(src):
    alpha, bg = disc_mask(src)
    resample = Image.LANCZOS

    card_layer = src.convert("RGBA")
    card_layer.putalpha(alpha)
    scale = fit_foreground_scale(alpha)
    side = round(CANVAS * scale)
    small = card_layer.resize((side, side), resample)
    card_out = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    off = (CANVAS - side) // 2
    card_out.paste(small, (off, off))

    arr = np.asarray(src, dtype=np.float64)
    noise_std = arr[:20, 100:400].reshape(-1, 3).std(axis=0)
    rng = np.random.default_rng(BG_SEED)
    fill = np.clip(np.round(bg + rng.normal(0, 1, arr.shape) * noise_std), 0, 255)
    cover = alpha.point(lambda v: 255 if v > 0 else 0)
    cover = cover.filter(ImageFilter.MaxFilter(7))
    c = (np.asarray(cover) > 0)[..., None]
    base = np.where(c, fill, arr).astype(np.uint8)
    base_out = Image.fromarray(base).resize((CANVAS, CANVAS), resample)
    return base_out, card_out, bg, scale


def squircle_icon(base, card_layer):
    # Subtle tactile lift shadow under the foreground medallion + breakout card
    fg_alpha = card_layer.split()[3]
    lift_alpha = ImageChops.offset(fg_alpha, 0, CARD_LIFT_DY).filter(
        ImageFilter.GaussianBlur(CARD_LIFT_BLUR / 2)
    )
    lift_alpha = lift_alpha.point(lambda v: round(v * CARD_LIFT_OPACITY))
    lift_shadow = Image.new("RGBA", (CANVAS, CANVAS), (18, 36, 52, 0))
    lift_shadow.putalpha(lift_alpha)

    flat = Image.alpha_composite(
        Image.alpha_composite(base.convert("RGBA"), lift_shadow),
        card_layer,
    ).convert("RGB")
    body = flat.resize((BODY, BODY), Image.LANCZOS)
    mask = squircle_alpha(CANVAS, MARGIN, BODY)
    tile = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    tile.paste(body, (MARGIN, MARGIN))
    tile.putalpha(mask)

    shadow_alpha = ImageChops.offset(mask, 0, SHADOW_DY).filter(
        ImageFilter.GaussianBlur(SHADOW_BLUR / 2)
    )
    shadow_alpha = shadow_alpha.point(lambda v: round(v * SHADOW_OPACITY))
    shadow = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
    shadow.putalpha(shadow_alpha)
    return Image.alpha_composite(shadow, tile)


def build_icns(png_img, out_path):
    specs = [
        ("icon_16x16.png", 16),
        ("icon_16x16@2x.png", 32),
        ("icon_32x32.png", 32),
        ("icon_32x32@2x.png", 64),
        ("icon_128x128.png", 128),
        ("icon_128x128@2x.png", 256),
        ("icon_256x256.png", 256),
        ("icon_256x256@2x.png", 512),
        ("icon_512x512.png", 512),
        ("icon_512x512@2x.png", 1024),
    ]
    with tempfile.TemporaryDirectory() as tmp:
        iconset = Path(tmp) / "AppIcon.iconset"
        iconset.mkdir()
        for fname, px in specs:
            png_img.resize((px, px), Image.LANCZOS).save(iconset / fname, format="PNG")
        out_path.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(
            ["/usr/bin/iconutil", "-c", "icns", str(iconset), "-o", str(out_path)],
            check=True,
        )


def main():
    src_path = Path(sys.argv[1]) if len(sys.argv) > 1 else SOURCE
    preview_out = Path(sys.argv[2]) if len(sys.argv) > 2 else None

    src = Image.open(src_path).convert("RGB")
    if src.size[0] != src.size[1]:
        side = min(src.size)
        left = (src.size[0] - side) // 2
        top = (src.size[1] - side) // 2
        src = src.crop((left, top, left + side, top + side))

    base, card_layer, bg, scale = build_layers(src)
    sq = squircle_icon(base, card_layer)

    if preview_out is not None:
        save_png(sq, preview_out)
        print(f"preview wrote {preview_out} (scale={scale:.3f})")
        return

    if ICON_DIR.exists():
        shutil.rmtree(ICON_DIR)
    save_png(base, ICON_DIR / "Assets/base.png")
    save_png(card_layer, ICON_DIR / "Assets/card.png")
    icon_json = {
        "fill": {"solid": "srgb:" + ",".join(f"{v / 255:.5f}" for v in bg) + ",1.00000"},
        "groups": [
            {
                "layers": [{"image-name": "card.png", "name": "card", "glass": True}],
                "lighting": "individual",
                "shadow": {"kind": "neutral", "opacity": 0.5},
                "specular": True,
                "translucency": {"enabled": False, "value": 0.5},
            },
            {
                "layers": [{"image-name": "base.png", "name": "base", "glass": False}],
                "shadow": {"kind": "none", "opacity": 0.5},
                "specular": False,
                "translucency": {"enabled": False, "value": 0.5},
            },
        ],
        "supported-platforms": {"squares": ["macOS"]},
    }
    (ICON_DIR / "icon.json").write_text(json.dumps(icon_json, indent=2) + "\n")

    save_png(sq, PNG_OUT)
    build_icns(sq, ICNS_OUT)
    print(f"wrote {PNG_OUT.relative_to(ROOT)} {ICNS_OUT.relative_to(ROOT)} {ICON_DIR.relative_to(ROOT)} (scale={scale:.3f})")


if __name__ == "__main__":
    main()
