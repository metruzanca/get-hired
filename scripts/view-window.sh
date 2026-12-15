#!/usr/bin/env python3
"""Print a bounded window around a string in app.go."""
from pathlib import Path
import sys

if len(sys.argv) < 2:
    raise SystemExit("usage: scripts/view-window.sh TEXT [BEFORE_CHARS] [AFTER_CHARS]")

needle = sys.argv[1]
before = int(sys.argv[2]) if len(sys.argv) > 2 else 300
after = int(sys.argv[3]) if len(sys.argv) > 3 else 500
root = Path(__file__).resolve().parent.parent
text = (root / "app.go").read_text(encoding="utf-8")
index = text.find(needle)
if index < 0:
    raise SystemExit(f"not found in app.go: {needle}")
start = max(0, index - before)
end = min(len(text), index + len(needle) + after)
print(text[start:end])
