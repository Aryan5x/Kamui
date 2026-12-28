# Packaging

Kamui versioned releases are published by `.github/workflows/release.yml`.
Installers, the docs site, and `kamui` self-update all read the latest release
from `https://github.com/Sakshamcozykun/Kamui/releases/latest`.

## Version rules

- Only feature PRs create a new version automatically.
- A PR counts as a feature when its title starts with `feat:` or `feat(scope):`,
  or when it has the `feature` or `enhancement` label.
- Merging a feature PR to `main` publishes the next minor version:
  `v0.4.0` becomes `v0.5.0`.
- Other merges (`docs`, `fix`, `chore`, `refactor`, and so on) do not change the
  version and do not publish a release.
- Maintainers can run the Release workflow manually with `patch`, `minor`,
  `major`, or `skip` when a non-feature change needs a release.
- Tags use `vMAJOR.MINOR.PATCH`. The newest feature release is marked as GitHub's
  latest release. The old rolling `latest` build is removed on the next
  versioned release.

## Package managers

After a versioned release is published, the same workflow updates the separate
repos automatically:

- Homebrew tap: https://github.com/Sakshamcozykun/homebrew-kamui
- Scoop bucket: https://github.com/Sakshamcozykun/scoop-kamui

This requires a repository action secret named `PACKAGING_TOKEN` with write
access to both repos. A fine-grained personal access token with
`Contents: Read and write` on `homebrew-kamui` and `scoop-kamui` is enough.
If that secret expires or is missing, `update-package-managers` fails visibly
and the tap and bucket must be updated manually for that release.
