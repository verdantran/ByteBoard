# ByteBoard

One repository for a 64×32 LED matrix display. Read the CLAUDE.md in the folder you are working in as well.

- `server/`: Go API and Svelte dashboard. Rules and commands in `server/CLAUDE.md`, including the contract
  between server and firmware.
- `firmware/`: firmware for the Adafruit MatrixPortal S3, a fork of tidbyt/hdk. Rules in `firmware/CLAUDE.md`;
  most files there came from upstream and need a modification notice when changed.
- `enclosure/`: `enclosure.py` generates the case's STL files (needs `numpy` and `manifold3d`). The finished case,
  `byteboard_enclosure.stl`, is kept in git: regenerate and commit it whenever the script changes. Other STL files
  (test pieces) are not kept.
- `docs/`: contributing, support, security and code of conduct, for the whole repository.
- `.github/workflows/firmware.yaml`: builds the firmware when `firmware/` changes.
- `.github/workflows/firmware-release.yaml`: a tag `firmware-v1.2.3` builds, signs and publishes that firmware.
  The private signing key exists only as the repository secret `FIRMWARE_SIGNING_KEY`; never commit it.

## Rules for the whole repository

- Everything is under the Apache License 2.0 (`LICENSE`). Keep `firmware/LICENSE` and every `COPYING`, `PATENTS`
  and notice file where it is. Check a new dependency's licence before adding it; ask before GPL, LGPL or AGPL.
- Never use "Tidbyt" in the product name, wordmark, page titles, image names, repo names or logos. Saying the
  firmware is a fork of tidbyt/hdk, or that the server renders pixlet apps, is fine and must stay.
- A change to how the server and firmware talk to each other goes in one pull request that changes both.
- Commit or push only when asked. Work goes in PRs off `main` unless the user says otherwise.
- The repository may be public: don't commit personal emails, internal hostnames, passwords, tokens or WiFi
  details, and keep `server/star_modules/` and `server/data/` out of git.
