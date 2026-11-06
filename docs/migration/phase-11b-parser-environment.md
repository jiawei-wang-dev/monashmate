# Phase 11B Parser Environment Recovery

## Status

`STAGE A: PASS`

## Approved dependency source

The repository's `workers/parser-python/requirements.txt` pins the parser runtime to:

- `pypdf==6.1.1`
- `python-docx==1.2.0`
- `lxml==6.1.3`

The Docker build also installs this exact requirements file. No dependency version was inferred or upgraded.

## Isolated environment

- Requested path: `/tmp/watchops-phase11b-parser-venv`
- Resolved macOS path: `/private/tmp/watchops-phase11b-parser-venv`
- Python: `/private/tmp/watchops-phase11b-parser-venv/bin/python`
- Base interpreter: Python 3.13.5 from the user's existing pyenv installation
- System and global Python packages: unchanged

Installed versions verified by direct import:

```text
pypdf: 6.1.1
python-docx: 1.2.0
lxml: 6.1.3
```

`sys.prefix` is the isolated venv and differs from `sys.base_prefix`, confirming isolation.

## Runtime configuration

For this execution only, `WATCHOPS_CAMPUS_PARSER_PYTHON` is treated as:

```text
/tmp/watchops-phase11b-parser-venv/bin/python
```

No shell profile, global environment variable, requirements file, lockfile or parser source was modified.

## Git and safety

- The venv is outside the repository.
- No secret was used or recorded.
- No staging, commit or push occurred.
- Existing worktree changes and protected files remain untouched.
