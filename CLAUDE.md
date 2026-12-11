# Kiln

Rules for all work in this repo, by a person or an agent.

- For work on a card, read `CONTEXT.md` for Kiln's words, and `docs/phases.md`, `docs/open-points.md` and `docs/settled.md`. Then read each decision in `docs/adr/` that the work touches, with its section in `docs/settled.md`.
- Commit messages and pull request titles follow Conventional Commits: `type(scope): summary`, the scope optional.
- The repo is public: code, docs, commit messages and pull requests carry no employer or product names and no secrets.
- A change to `internal/web/` is tried with `go run ./check ui /tmp/ui`, which serves the page with the fixtures of `internal/web/testdata/ui/` in Chromium and WebKit, light and dark, at 1440, 1024 and 800 pixels. Look at least at `worst-*-800.png`, `worst-*-800-board.png`, `worst-*-800-card.png` and `flight-*-800-card-runs.png`, both engines and both schemes, and say in the report or the review what they show (`docs/ui-standard.md`, last section).
