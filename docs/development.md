# Development

## Tests

    nix develop .#test
    go test ./...       # everything
    scripts/coverage.sh # and how much of the code that reaches

`internal/app/window_test.go` starts the real program in its sandbox, in windows that
nobody sees, and types what a user would. It needs `sway` and `wtype`, which are in that
shell. Elsewhere it is skipped without them. To see what is on the screen, set
`CBZREAD_SHOTS` to a folder; that needs `grim`.

GitHub runs all of it for every pull request, with the race detector, and builds both Nix
packages; see [tests.yml](../.github/workflows/tests.yml).

## Dependencies

They are in `vendor`, so the Nix package needs no hash of them, and a change to them can
be seen. After a change to `go.mod`, run `go mod tidy && go mod vendor`.

[Renovate](https://docs.renovatebot.com) updates them, `flake.lock` and the GitHub Actions
on Monday mornings. It waits until a release is a week old, except for security fixes, and
merges its pull requests when the tests pass. `devenv.lock` is only for working on cbzread;
`devenv update` changes that.

This needs some settings on GitHub:

- The Renovate app may use this repository.
- Settings → General: "Allow auto-merge" is on.
- Settings → Rules: `master` requires the status checks `Tests` and `Nix package`, and no
  approval. Without required checks, nothing would wait for the tests.
