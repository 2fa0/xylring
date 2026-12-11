#!/usr/bin/env python3
"""Build a local macOS preview with the MyGo beta runtime and the 0.11 UI."""

import argparse
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parent.parent
MYGO = "github.com/egoist/mygo"
MYGO_VERSION = "v1.0.0-beta.11"
LEGACY_SOURCE_TAG = "v0.12.2"  # Last release using the 0.11 UI API.
LEGACY_UI = f"{MYGO}/legacyui"
LOBE = "github.com/lobehub/lobe-mygo"
LUCIDE = f"{LOBE}/pkg/lucide"


def output(*args, cwd=ROOT):
    return subprocess.check_output(args, cwd=cwd, text=True).strip()


def module_dir(module):
    return Path(json.loads(output("go", "mod", "download", "-json", module))["Dir"])


def edit(path, old, new):
    source = path.read_text()
    if old not in source:
        raise ValueError(f"Expected preview patch no longer matches {path.name}")
    path.write_text(source.replace(old, new))


def stage_source(stage):
    paths = ("go.mod", "go.sum", "LICENSE", "NOTICE", "CHANGELOG.md",
             "third_party", "internal", "cmd", "scripts")
    archive = subprocess.check_output(["git", "archive", LEGACY_SOURCE_TAG, *paths], cwd=ROOT)
    subprocess.run(["tar", "-xf", "-", "-C", str(stage)], input=archive, check=True)


def copy_module_tree(source, target):
    shutil.copytree(source, target, copy_function=shutil.copyfile)
    for directory, _, _ in os.walk(target):
        Path(directory).chmod(0o755)


def copy_legacy_ui(stage):
    source = module_dir(f"{MYGO}@v0.11.1")
    legacy = stage / "legacyui"
    copy_module_tree(source / "ui", legacy)
    shutil.copyfile(source / "LICENSE", legacy / "LICENSE")
    (legacy / "go.mod").write_text(f"module {LEGACY_UI}\n\ngo 1.27.3\n")

    # The beta still provides the window, renderer, and text system. Adapt
    # the calls into those internals while preserving 0.11 glyph hinting.
    edit(legacy / "devstate.go", f'\n\t"{MYGO}/internal/surface"', "")
    edit(legacy / "devstate.go", "surface.DevLaunched", "h.conn.DevTools")
    for filename, calls in {
        "glyphs.go": [
            "sys.Glyph(g.font, g.id, s, pen, shade, p.opaque)",
            "sys.Glyph(g.Font, g.ID, s, pen, shade, p.opaque)",
        ],
        "morph.go": ["sys.Glyph(g.Font, g.ID, s*q, at, shade, p.opaque && q == 1)"],
        "paint.go": [
            "sys.Glyph(g.Font, g.ID, s, pen, glyphShade, p.opaque && !moves)",
            "p.rt.text.GlyphRun(r.font, r.ids, r.pens, r.scale, r.shade, p.opaque)",
        ],
    }.items():
        for call in calls:
            edit(legacy / filename, call, call[:-1] + ", true)")

    for method, parameter in (("StrokeGlyph", "width"), ("ShadowGlyph", "sigma")):
        edit(
            legacy / "paint.go", f"(*text.System).{method},",
            f"func(sys *text.System, font *text.Font, id uint32, scale, x float32, "
            f"shade text.Shade, opaque bool, {parameter} float32) text.GlyphImage {{\n"
            f"\t\t\t\treturn sys.{method}(font, id, scale, x, shade, opaque, true, {parameter})\n"
            "\t\t\t},",
        )
    return legacy


def configure_preview(stage, legacy):
    # Keep the comparison build on its pinned source instead of self-updating.
    updates = stage / "internal" / "app" / "updates.go"
    edit(updates, f'\n\t"{MYGO}/plugins/updater/native"', "")
    edit(updates, "func useUpdater() {\n"
         "\tmygo.Use(native.New(updater.Options{Icon: updateIcon}))\n"
         "\tupdaterReady.Store(true)\n}", "func useUpdater() {}")

    lucide = stage / "lucide"
    copy_module_tree(module_dir(LOBE) / "pkg" / "lucide", lucide)
    (lucide / "go.mod").write_text(f"module {LUCIDE}\n\ngo 1.27.3\n")
    for directory in (legacy, lucide, stage / "internal", stage / "cmd"):
        for path in directory.rglob("*.go"):
            source = path.read_bytes()
            routed = source.replace(f'"{MYGO}/ui'.encode(), f'"{LEGACY_UI}'.encode())
            if source != routed:
                path.write_bytes(routed)
    subprocess.run(
        ["go", "mod", "edit", f"-droprequire={LOBE}",
         f"-require={MYGO}@{MYGO_VERSION}",
         f"-require={LUCIDE}@v0.0.0", f"-replace={LUCIDE}=./lucide",
         f"-require={LEGACY_UI}@v0.0.0", f"-replace={LEGACY_UI}=./legacyui"],
        cwd=stage, check=True,
    )
    subprocess.run(["go", "mod", "download", MYGO], cwd=stage, check=True)
    edit(
        stage / "cmd" / "xylring-main" / "resources" / "THIRD_PARTY_NOTICES.txt",
        "MyGo v0.11.1\n",
        f"MyGo {MYGO_VERSION} and v0.11.1 UI compatibility layer\n",
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--test", action="store_true", help="run the tests before packaging")
    args = parser.parse_args()
    arch = {"arm64": "arm64", "x86_64": "amd64"}.get(platform.machine())
    if platform.system() != "Darwin" or arch is None:
        parser.error("this preview builder requires macOS")
    if output("go", "list", "-m", "-f", "{{.Version}}", MYGO) != MYGO_VERSION:
        parser.error(f"the project must use MyGo {MYGO_VERSION}")

    with tempfile.TemporaryDirectory(prefix="xylring-mygo-preview-") as tmp:
        stage = Path(tmp)
        stage_source(stage)
        configure_preview(stage, copy_legacy_ui(stage))
        app_dir = stage / "cmd" / "xylring-main"
        config = json.loads((app_dir / "mygo.json").read_text())
        dest = ROOT / "release-dev" / f"mygo-{MYGO_VERSION}" / config["version"]
        if args.test:
            subprocess.run(["go", "test", "./..."], cwd=stage, check=True)
        env = os.environ.copy()
        env.pop("MYGO_UPDATER_PRIVATE_KEY", None)
        subprocess.run(
            ["go", "tool", "mygo", "build", "-platform", f"darwin/{arch}",
             "-skip-dmg", "-skip-notarize", "-o", str(dest)],
            cwd=app_dir, env=env, check=True,
        )
    print(dest / f"darwin-{arch}" / f"{config['name']}.app")


if __name__ == "__main__":
    main()
