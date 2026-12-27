#!/usr/bin/env python3
"""Add the owned test to the shared driver package without copying its source."""
import json
import os
import shutil
from pathlib import Path
import subprocess
import sys
import tempfile

root = Path(__file__).resolve().parents[4]
os.chdir(root)
(root / ".agent/tmp").mkdir(parents=True, exist_ok=True)
with tempfile.TemporaryDirectory(prefix="isolation-driver.", dir=root / ".agent/tmp") as temporary:
    mode = sys.argv[1] if len(sys.argv) > 1 else "run"
    sources = {"isolation_owned_test.go": "driver.go.txt"}
    if mode in ("lint", "build", "test-assist"):
        sources.update({"isolation_assist_test.go": "assist.go.txt",
                        "isolation_assist_offline_test.go": "assist_offline_test.go.txt"})
    overlay = Path(temporary) / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(root / "tests/e2e" / target): str(root / "tests/e2e/at/isolation" / source) for target, source in sources.items()}}))
    env = dict(os.environ, TMPDIR=temporary, GOTMPDIR=temporary, GOTOOLCHAIN="local", CGO_ENABLED="0")
    # Pass this only to the top-level command. The live driver builds a
    # separate probe in tests/e2e, where a relative GOFLAGS overlay breaks.
    env["GOFLAGS"] = ""
    overlay_arg = "-overlay=" + str(overlay)
    if mode == "lint":
        subprocess.run(["go", "vet", overlay_arg, "-tags", "e2e", "./tests/e2e"], env=env, check=True)
        # Staticcheck's parser does not honor GOFLAGS overlays for virtual
        # filenames. Analyze an ephemeral copy under our owned package instead.
        with tempfile.TemporaryDirectory(prefix=".lint-", dir=root / "tests/e2e/at/isolation") as lintdir:
            for source in (root / "tests/e2e").glob("*.go"):
                shutil.copyfile(source, Path(lintdir) / source.name)
            for target, source in sources.items():
                shutil.copyfile(root / "tests/e2e/at/isolation" / source, Path(lintdir) / target)
            result = subprocess.run(["go", "run", "honnef.co/go/tools/cmd/staticcheck@v0.8.2", "-tags", "e2e", "./" + str(Path(lintdir).relative_to(root))], env=env)
        raise SystemExit(result.returncode)
    elif mode == "build":
        commands = [["go", "test", overlay_arg, "-c", "-tags", "e2e", "-o", temporary+"/driver.test", "./tests/e2e"]]
    elif mode == "test-assist":
        commands = [["go", "test", overlay_arg, "-tags", "e2e", "-count=1", "-timeout=60s", "-run=^(TestAPI01_IsolationAssist|TestENR02_CloneRuntimeReadiness|TestAT10_IsolationNestedBuild)$", "-v", "./tests/e2e"]]
    else:
        env.update(FVPN_E2E="1", FVPN_E2E_PREFIX="w4-isolation", FVPN_E2E_PORT_BASE="36000", FVPN_E2E_STATE=str(root/".agent/e2e-state-w4-isolation"))
        test = "TestIsolationRecoverySampling" if mode == "sample-recovery" else "TestIsolationAssembled"
        commands = [["go", "test", overlay_arg, "-tags", "e2e", "-count=1", "-timeout=55m", "-run=^" + test + "$", "-v", "./tests/e2e"]]
    for command in commands:
        result = subprocess.run(command, env=env)
        if result.returncode:
            raise SystemExit(result.returncode)
