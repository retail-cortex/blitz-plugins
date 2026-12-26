---
when: after_agent
action: revise
description: Ensure plugin edits satisfy scripts/validate_plugins.py and unit tests
---

If any file under `plugins/` was created or modified, confirm that `python3 scripts/validate_plugins.py` and the affected plugin's unit tests (`go test -race ./...` or `pytest`) were run and passed before finishing.
