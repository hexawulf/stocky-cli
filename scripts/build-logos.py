#!/usr/bin/env python3
"""Rasterise official OS SVG logos into deterministic RGBA PNGs and manifest.json."""

import hashlib
import json
import os
import struct
import subprocess
import sys


def main() -> None:
    with open("/sources.json", "r", encoding="utf-8") as f:
        entries = json.load(f)

    entries.sort(key=lambda e: e["id"])
    max_png = int(os.environ["MAX_PNG_BYTES"])
    max_total = int(os.environ["MAX_TOTAL_BYTES"])

    expected_pngs = {e["id"] + ".png" for e in entries}
    for name in os.listdir("/out"):
        if name.endswith(".png") and name not in expected_pngs:
            os.remove(os.path.join("/out", name))

    manifest = []
    total_bytes = 0

    for e in entries:
        os_id = e["id"]
        src_path = os.path.join("/src", e["srcFile"])
        if not os.path.isfile(src_path):
            sys.exit(f"missing source file: {src_path}")
        max_dim = int(e.get("maxDim", 1024))
        if max_dim < 64 or max_dim > 1024:
            sys.exit(f"invalid maxDim for {os_id}: {max_dim}")

        out_path = os.path.join("/out", f"{os_id}.png")
        tmp_path = os.path.join("/tmp", f"{os_id}.png")

        subprocess.run(
            [
                "rsvg-convert",
                "-f", "png",
                "-b", "none",
                "-a",
                "-w", str(max_dim),
                "-h", str(max_dim),
                "-o", tmp_path,
                src_path,
            ],
            check=True,
        )
        subprocess.run(
            [
                "oxipng",
                "-o", "4",
                "--strip", "all",
                "--alpha",
                "--nc",
                "--threads", "1",
                "--quiet",
                tmp_path,
            ],
            check=True,
        )

        with open(tmp_path, "rb") as f:
            png_bytes = f.read()
        if len(png_bytes) > max_png:
            sys.exit(
                f"{os_id}.png exceeds per-PNG budget: {len(png_bytes)} > {max_png} bytes"
            )
        total_bytes += len(png_bytes)

        if png_bytes[:8] != b"\x89PNG\r\n\x1a\n":
            sys.exit(f"{os_id}.png invalid PNG header")
        width, height = struct.unpack(">II", png_bytes[16:24])
        color_type = png_bytes[25]
        if color_type != 6:
            sys.exit(f"{os_id}.png expected RGBA (color type 6), got {color_type}")
        if max(width, height) > 1024:
            sys.exit(f"{os_id}.png exceeds 1024px long edge: {width}x{height}")

        with open(out_path, "wb") as f:
            f.write(png_bytes)

        with open(src_path, "rb") as f:
            src_sha = hashlib.sha256(f.read()).hexdigest()
        png_sha = hashlib.sha256(png_bytes).hexdigest()

        print(f"built {os_id}.png: {width}x{height} RGBA, {len(png_bytes)} B, sha256={png_sha}")
        manifest.append(
            {
                "id": os_id,
                "brand": e["brand"],
                "owner": e["owner"],
                "homepage": e["homepage"],
                "trademark": e["trademark"],
                "variant": e["variant"],
                "badge": e["badge"],
                "artworkURL": e["artworkURL"],
                "policyURL": e["policyURL"],
                "licence": e["licence"],
                "retrieved": e["retrieved"],
                "srcSHA256": src_sha,
                "pngSHA256": png_sha,
                "width": width,
                "height": height,
            }
        )

    if total_bytes > max_total:
        sys.exit(f"total PNG size exceeds budget: {total_bytes} > {max_total} bytes")

    manifest_path = os.path.join("/out", "manifest.json")
    with open(manifest_path, "w", encoding="utf-8") as f:
        json.dump({"logos": manifest}, f, indent=2, sort_keys=True, ensure_ascii=False)
        f.write("\n")

    print(f"manifest written: {len(manifest)} logos, total {total_bytes} bytes")


if __name__ == "__main__":
    main()
