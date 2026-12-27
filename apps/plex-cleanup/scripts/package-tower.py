"""Package only the source files used by the isolated Plex Purge image."""
import hashlib
import io
from pathlib import Path
import sys
import tarfile

root = Path(__file__).resolve().parents[1]
files = set("Dockerfile .dockerignore go.mod package.json package-lock.json index.html tsconfig.json vite.config.ts".split())
for pattern in ("*.go", "internal/**/*.go", "src/*.ts", "src/*.tsx", "src/*.css"):
    files.update(str(p.relative_to(root)) for p in root.glob(pattern) if not p.name.endswith("_test.go"))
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
