"""Raise the Python client's dependency floors after generation.

openapi-generator writes floors that allow vulnerable releases, and it rewrites
these files on every run, so release-sync.yml runs this right after it.
"""

import pathlib
import re

root = pathlib.Path(__file__).resolve().parent.parent / "clients" / "python"

REPLACEMENTS = {
    "pyproject.toml": [
        (r'requires-python = ">=3\.9"', 'requires-python = ">=3.10"'),
        (r"urllib3 \(>=[\d.]+,", "urllib3 (>=2.8.0,"),
        (r'pytest = ">= [\d.]+"', 'pytest = ">= 9.0.3"'),
        (r'tox = ">= [\d.]+"\n', ""),
    ],
    "setup.py": [(r"urllib3 >= [\d.]+,", "urllib3 >= 2.8.0,")],
    "requirements.txt": [(r"urllib3 >= [\d.]+,", "urllib3 >= 2.8.0,")],
    "test-requirements.txt": [
        (r"pytest >= [\d.]+", "pytest >= 9.0.3"),
        (r"tox >= [\d.]+\n", ""),
    ],
}

for name, rules in REPLACEMENTS.items():
    path = root / name
    text = path.read_text()
    for pattern, new in rules:
        text = re.sub(pattern, new, text)
    path.write_text(text)
