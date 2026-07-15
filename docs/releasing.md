# Releasing yin

This guide is for maintainers publishing a tagged yin version. User-facing compatibility policy remains in the [README](../README.md#releases-and-compatibility); the automation is defined by the [release workflow](../.github/workflows/release.yml).

## What the workflow does

A push of any tag matching `v*` starts the release workflow. The workflow then:

1. requires a complete Semantic Versioning tag such as `v0.2.0` or `v0.2.0-beta.1`;
2. classifies tags with a prerelease suffix as GitHub prereleases;
3. checks formatting, runs `go test ./...`, and runs `go vet ./...`; and
4. creates a GitHub release for the verified tag with generated release notes.

A `v0.x` release without a prerelease suffix is a regular GitHub release, but yin remains experimental and pre-1.0.

## Prepare `main`

Use the Go version declared by `go.mod` and the workflows. Start from a clean, current `main` branch and run the same checks as the release workflow:

```sh
git switch main
git pull --ff-only origin main

test -z "$(git status --porcelain)"
test "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)"
test -z "$(gofmt -l -- *.go examples/*/*.go)"
go test ./...
go vet ./...
```

Confirm that the latest CI run for `main` also succeeded, either on the [Actions page](https://github.com/iamseth/yin/actions/workflows/ci.yml) or with GitHub CLI:

```sh
gh run list --workflow ci.yml --branch main --limit 1
```

Do not push a release tag until these checks pass. A pushed Go module version must be treated as immutable even if the GitHub release has not been created yet.

## Choose and push the version

Fetch existing tags before selecting the next version:

```sh
git fetch --tags origin
git tag --list 'v*' --sort=-version:refname
```

Use a full `vMAJOR.MINOR.PATCH` tag. For example, use `v0.2.0` for a regular release or `v0.2.0-beta.1` for a prerelease. Follow the pre-1.0 versioning policy in the [README](../README.md#releases-and-compatibility).

Create an annotated tag on the prepared commit, inspect it, and push only that tag:

```sh
version=v0.2.0 # Replace with the version being released.

git tag -a "$version" -m "Release $version" HEAD
git show --no-patch --decorate "$version"
git push origin "refs/tags/$version"
```

Do not use `git push --tags`, which could publish unrelated local tags. The tag push starts the workflow; do not also run `gh release create`.

## Verify the release

After the run appears, use its ID to watch it complete:

```sh
gh run list --workflow release.yml --branch "$version" --limit 1
gh run watch RUN_ID --exit-status
gh release view "$version" --web
```

On the release page, confirm that the tag and target commit are correct, prerelease classification matches the version, and the generated notes are useful. Release notes may be edited without changing the tag.

## If the workflow fails

Inspect the failed step before taking action. A transient failure can be retried with:

```sh
gh run rerun RUN_ID --failed
```

Never move, delete, or reuse a version tag after pushing it. Go tooling may discover the tag before the GitHub release exists. If the tagged contents need correction, fix `main`, repeat the checks, and publish a new SemVer version. If release creation itself fails after validation, preserve the tag while investigating or retrying the release job.
