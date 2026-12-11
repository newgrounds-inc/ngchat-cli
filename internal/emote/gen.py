"""Build the offline thumbnail catalog from the CSS at NGCHAT_UPSTREAM."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import struct
import tempfile
import zipfile


def mappings(root):
    """Resolve the upstream sprite-sheet cascade and standalone previews."""
    result = {}
    movies = {}
    css = root / "src/client/css"
    sheets = {}
    for kind in ("base", "images", "frames", "random"):
        source = (css / f"chat-emoticon-{kind}.css").read_text()
        source = re.sub(r"/\*.*?\*/", "", source, flags=re.S)
        for selector, body in re.findall(r"([^{}]+)\{([^{}]*)\}", source):
            selector = selector.strip()
            url = re.search(r"url\(([^)]+)\)", body)
            path = (css / url[1]).resolve() if url else None
            if selector == ".ng-emoticon":
                sheets[""] = path
                continue
            group = re.fullmatch(r'\[class\^="ng-emoticon-(\w+)"\]', selector)
            if group:
                sheets[group[1]] = path
                continue
            match = re.fullmatch(r"\.ng-emoticon-([\w-]+)", selector)
            if not match:
                continue
            code = match[1].removesuffix("-frame")
            offset = re.search(r"background-position:\s*0\s+(-?\d+)(?:px)?;", body)
            if offset:
                sheet = next((p for key, p in sheets.items()
                              if key and code.startswith(key)), sheets[""])
                result[code] = (sheet, f"25x25+0+{-int(offset[1])}")
            elif path and "dank_memes_animated" in path.parts:
                movies[code] = path
            elif path:
                result[code] = (path, None)
    return result, movies


def thumbnail(source):
    """Return the first frame or sprite crop as an aspect-fit PNG."""
    path, crop = source
    args = ["convert", str(path) + "[0]"]
    if crop:
        args.extend(["-crop", crop, "+repage"])
    return subprocess.check_output(args + ["-thumbnail", "200x200>", "-strip",
                                          "-define", "png:exclude-chunk=time,date",
                                          "png:-"])


def build(root, output):
    """Replace output after converting every code in the site's catalogs."""
    available, movies = mappings(root)
    expected = {"ngrandom"}
    for filename in ("emoticons.json", "emoticons-small.json"):
        expected.update(json.loads((root / "src/lib" / filename).read_text()))
    codes = {}
    blobs = {}
    dimensions = {}
    animations = {}
    for code in sorted(expected):
        if code not in available:
            raise ValueError(f"no upstream image mapping for {code}")
        data = thumbnail(available[code])
        width, height = struct.unpack(">II", data[16:24])
        path, crop = available[code]
        extension = ".png"
        if not crop and path.suffix.lower() in (".webp", ".jpg", ".jpeg"):
            original = path.read_bytes()
            if len(original) < len(data):
                original_size = subprocess.check_output(
                    ["identify", "-ping", "-format", "%wx%h", str(path) + "[0]"],
                    text=True)
                if original_size == f"{width}x{height}":
                    data, extension = original, path.suffix.lower()
        name = hashlib.sha256(data).hexdigest()
        codes[code] = name + extension
        blobs[name + extension] = data
        dimensions[code] = (width, height)
        if code in movies:
            source = movies[code]
            digest = hashlib.sha256(source.read_bytes()).hexdigest()
            animations[code] = dict(file=f"{source.stem}-{digest[:20]}{source.suffix}",
                                    sha256=digest, size=source.stat().st_size)
    rev = subprocess.check_output(["git", "-C", root, "rev-parse", "HEAD"],
                                  text=True).strip()
    blobs["index.json"] = json.dumps({"revision": rev, "codes": codes,
                                     "dimensions": dimensions, "animations": animations},
                                     sort_keys=True).encode()
    with tempfile.TemporaryDirectory(dir=output.parent) as stage:
        dest = Path(stage) / "catalog.zip"
        with zipfile.ZipFile(dest, "w") as archive:
            for name, data in sorted(blobs.items()):
                archive.writestr(zipfile.ZipInfo(name), data,
                                 compress_type=zipfile.ZIP_DEFLATED)
        os.replace(dest, output)
    print(f"{len(codes)} codes, {len(blobs)-1} unique images, "
          f"{output.stat().st_size} embedded bytes")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=Path("art/catalog.zip"))
    args = parser.parse_args()
    build(Path(os.environ["NGCHAT_UPSTREAM"]).resolve(), args.output)
