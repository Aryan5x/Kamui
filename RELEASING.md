# Releasing Kamui

Releases are automatic. You do not need to create tags by hand.

## Rules for PRs

- **Feature PR:** title starts with `feat:` or `feat(scope):`, or the PR has the
  `feature` or `enhancement` label. Merging it to `main` creates the next minor
  version, for example `v0.5.0`.
- **Any other PR:** docs, fixes, chores, and refactors do not change the version
  and do not create a release. They stay on `main` until the next feature
  release.
- Use `feat` in the PR title for new features. Example:
  `feat(music): add inline terminal visualizer`.
- If a non-feature change must ship as a version, a maintainer can run the
  **Release** workflow from the Actions tab and choose `patch`, `minor`,
  `major`, or `skip`. `auto` follows the normal feature-only rule.

## What happens on a feature merge

1. The Release workflow checks the merged PR title, labels, and commits.
2. For a feature, it bumps the minor version, builds all binaries, Linux
   packages, and the Windows installer, then publishes `vX.Y.Z`.
3. That release is marked as latest, so the Windows/Linux download links,
   `scripts/install.sh`, `scripts/install.ps1`, and self-update pick it up.
4. The Homebrew tap and Scoop bucket are updated with the new version, URLs, and
   SHA256 hashes.
5. The old rolling `latest` release is removed.

## Required secret

The packaging update step needs a repository secret named `PACKAGING_TOKEN`.
Create a fine-grained personal access token with `Contents: Read and write` on
`Sakshamcozykun/homebrew-kamui` and `Sakshamcozykun/scoop-kamui`, then add it in
the repository settings under **Secrets and variables > Actions**.
