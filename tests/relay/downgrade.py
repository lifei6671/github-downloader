"""Replay new SQLite task checkpoints with the released v0.7.1 engine, offline."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
from zipfile import ZipFile

root = Path(__file__).resolve().parents[2]
with tempfile.TemporaryDirectory() as work:
    tmp = Path(work)
    old = tmp / "previous"
    archive = tmp / "previous.zip"
    subprocess.run(["git", "archive", "--format=zip", "-o", archive, "v0.7.1"], cwd=root, check=True)
    with ZipFile(archive) as files:
        files.extractall(old)
    overlay = tmp / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        "internal/downloader/relay_downgrade_test.go": str(root / "tests/relay/testdata/downgrade_test.go"),
        "internal/app/old_settings_test.go": str(root / "tests/relay/testdata/old_settings_test.go")
    }}), encoding="utf-8")
    for source, phase in ((root, "prepare"), (old, "recover"), (root, "verify")):
        subprocess.run(["go", "test", "-count=1", "-overlay=" + str(overlay), "./internal/downloader",
                        "-run", "^TestRelayDowngrade$", "-v"], cwd=source, check=True,
                       env=dict(os.environ, RELAY_TEST_DIR=work, RELAY_TEST_PHASE=phase))
    binary = tmp / "settings.test.exe"
    subprocess.run(["go", "test", "-c", "-overlay=" + str(overlay), "-o", binary, "./internal/app"],
                   cwd=old, check=True)
    subprocess.run(["go", "test", "-count=1", "-overlay=tests/relay/overlay.json", "./internal/app",
                    "-run", "^TestSignedRelayDowngrade$", "-v"], cwd=root, check=True,
                   env=dict(os.environ, RELAY_OLD_SETTINGS=str(binary)))
