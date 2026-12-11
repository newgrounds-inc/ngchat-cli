"""Hermetic CSS and thumbnail fixtures. Run with python3 -B -m unittest gen_test."""

import json
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import unittest
import zipfile
import zlib

from gen import build


def image(width, height):
    def chunk(kind, data):
        return (struct.pack(">I", len(data)) + kind + data +
                struct.pack(">I", zlib.crc32(kind + data)))
    header = struct.pack(">2I5B", width, height, 8, 2, 0, 0, 0)
    rows = [b"\0" + bytes((y % 256, 0, 0)) * width for y in range(height)]
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) +
            chunk(b"IDAT", zlib.compress(b"".join(rows))) + chunk(b"IEND", b""))


class GeneratorTest(unittest.TestCase):
    def test_crop_preview_and_reproducibility(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run(["git", "init", "-q", root], check=True)
            subprocess.run(["git", "-C", root, "-c", "user.name=Test",
                            "-c", "user.email=t@example.org", "commit",
                            "--allow-empty", "-qm", "fixture"], check=True)
            css = root / "src/client/css"
            css.mkdir(parents=True)
            (css / "sheet.png").write_bytes(image(25, 75))
            (css / "large.png").write_bytes(image(200, 100))
            shutil.copy(css / "large.png", css / "frame.png")
            (css / "dank_memes_animated").mkdir()
            (css / "dank_memes_animated/w.gif").write_bytes(b"fixture movie")
            rules = {
                "base": ".ng-emoticon {background:url(sheet.png)}"
                        ".ng-emoticon-face {background-position: 0 -50px;}",
                "images": ".ng-emoticon-photo {background:url(large.png)}"
                          ".ng-emoticon-wave {background:url(dank_memes_animated/w.gif)}",
                "frames": ".ng-emoticon-wave-frame {background:url(frame.png)}",
                "random": ".ng-emoticon-ngrandom {background:url(frame.png)}",
            }
            for kind, body in rules.items():
                (css / f"chat-emoticon-{kind}.css").write_text(body)
            out = root / "catalog.zip"
            lib = root / "src/lib"
            lib.mkdir()
            (lib / "emoticons.json").write_text('["wave", "photo"]')
            small = lib / "emoticons-small.json"
            small.write_text('["face"]')
            build(root, out)
            first = out.read_bytes()
            build(root, out)
            self.assertEqual(out.read_bytes(), first)
            with zipfile.ZipFile(out) as archive:
                index = json.loads(archive.read("index.json"))["codes"]
                self.assertEqual(index["wave"], index["photo"])
                for code, size in [("photo", (200, 100)), ("face", (25, 25))]:
                    png = archive.read(index[code])
                    self.assertEqual(struct.unpack(">II", png[16:24]), size)
            small.write_text('["missing"]')
            with self.assertRaises(ValueError):
                build(root, out)
            self.assertEqual(out.read_bytes(), first)
