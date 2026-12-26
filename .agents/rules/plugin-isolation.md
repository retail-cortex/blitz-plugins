---
paths:
  - "plugins/**"
---

Every plugin under `plugins/<name>/` must remain completely self-contained.
- Never import code at runtime from sibling plugins or shared directories outside `plugins/<name>/`.
- Never add `pyproject.toml` inside Python plugins; `cli.toml` is the single source of truth for Python dependencies.
- Never commit compiled binaries under `plugins/*/bin/`.
