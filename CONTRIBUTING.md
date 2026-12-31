# Contributing to Kamui

Thanks for helping improve Kamui. Keep changes small, focused, and easy to review.

## Expectations

- Understand and be able to explain every part of your change.
- Use AI tools as assistants if you want, but review every line. Do not submit large generated patches you cannot explain or maintain.
- Keep each pull request focused on one feature, fix, or documentation change.
- Read the surrounding code first and follow the existing patterns.
- Run tests locally before opening a pull request:

  ```sh
  go test ./...
  go vet ./...
  go build ./...
  ```

- Update the README or docs when behavior changes.
- Do not include unrelated refactors, formatting changes, or generated files.

## Pull requests

In the pull request description, explain:

- What changed and why.
- The important design choices and tradeoffs.
- What you tested and how.
- Any edge cases, limitations, or parts you are unsure about.

Small pull requests are easier to review and merge. Large changes may be split or sent back for a simpler approach.

Opening a pull request does not guarantee it will be merged. Maintainers may ask questions, request changes, or close changes that are too large, unclear, or cannot be explained by the author.

## Using AI tools

AI tools can help with drafting, debugging, or learning. They are allowed as assistants, not as a replacement for understanding your code.

If you use them:

- Read and verify every line before submitting.
- Remove code you do not understand.
- Make sure you can explain how the change works and why it is needed.
- Keep the pull request small enough for a human to review carefully.

## Commit and pull request titles

Use a short conventional prefix so release automation works correctly:

- `feat:` for a new feature. Merged feature pull requests create a versioned release.
- `fix:` for a bug fix.
- `docs:` for documentation.
- `refactor:`, `ci:`, or `chore:` for maintenance.

Do not use direct pushes to `main`. Open a pull request instead.
