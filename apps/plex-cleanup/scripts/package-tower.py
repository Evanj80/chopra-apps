"""Package only the source files used by the isolated Plex Purge image."""
import hashlib
import io
from pathlib import Path
import subprocess
import sys
import tarfile

root = Path(__file__).resolve().parents[1]
files = set("Dockerfile .dockerignore go.mod package.json package-lock.json index.html tsconfig.json vite.config.ts".split())
# Use the Git index for membership and the working tree for file contents.
# Finder and sync clients can leave duplicate source files next to originals.
tracked = set(subprocess.check_output(
    ["git", "ls-files", "-z", "--", "."], cwd=root
).decode().split("\0"))
for name in tracked:
    path = Path(name)
    if path.suffix == ".go" and not name.endswith("_test.go"):
        if path.parent == Path(".") or name.startswith("internal/"):
            files.add(name)
    elif path.parent == Path("src") and path.suffix in {".ts", ".tsx", ".css"}:
        files.add(name)
if files - tracked:
    sys.exit("Missing tracked inputs: " + ", ".join(sorted(files - tracked)))
for needed in ("insights.go", "removal_executor.go", "src/library.ts", "src/main.tsx"):
    if needed not in files:
        sys.exit("Missing release input: " + needed)
digest = hashlib.sha256()
with tarfile.open(sys.argv[1], "w:gz") as archive:
    for name in sorted(files):
        p = root / name
        if p.resolve() != p or not p.is_file():
            sys.exit("Invalid source path: " + name)
        data = p.read_bytes()
        digest.update(name.encode() + b"\0" + hashlib.sha256(data).digest())
        info = tarfile.TarInfo("apps/plex-cleanup/" + name)
        info.size = len(data)
        archive.addfile(info, io.BytesIO(data))
print(digest.hexdigest()[:40])
