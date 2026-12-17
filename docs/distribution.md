# Source and image distribution

[Deployment](deployment.md) · [Development](development.md) · [Legal notices](legal/README.md)

Official Docker images are published to `cynosure159/mediagrap` (configurable via `DOCKERHUB_IMAGE`), with matching source archives hosted on `Cynosure159/MediaGrap` GitHub Releases.

## Build contract

Release builds always export a clean tracked context from an existing tag (`vX.Y.Z` for stable or `vX.Y.Z-rc.N` for RC) matching `HEAD`, excluding local state, `.git`, `node_modules`, and credentials:

```sh
# Export clean context for an existing release tag
python3 scripts/release-context.py --tag "$TAG" --output /absolute/new/context

# Build runtime image and export matching source/binary artifacts locally
docker build -t mediagrap:review /absolute/new/context
docker build --target artifacts --output type=local,dest=/absolute/new/artifacts /absolute/new/context

# Verify image metadata, notices, non-root startup, and /source redirect
python3 scripts/verify-image.py mediagrap:review \
  --source-directory /absolute/new/artifacts/distribution --output /absolute/new/evidence
```

- For local non-release tests, use `--test-snapshot` (or `make docker-build`); add untracked files explicitly with `--test-extra <path>`.
- **Source delivery (`/source`)**: Official builds bake only a small HTTPS locator, SHA256, and architecture into the binary. `GET`/`HEAD /source` returns a `307` redirect to the exact GitHub Release asset (`mediagrap-source-<version>-<commit>-linux-<arch>.tar.gz`) with `X-Source-SHA256`. Development binaries without a baked locator return `503`.
- **Alpine builder policy**: The `alpine:3.22` stage accepts package revisions (`-r*`) of `musl 1.2.5` and verifies the upstream `musl-1.2.5.tar.gz`, `ffmpeg-7.1.1.tar.xz`, and `ca-certificates` source archives against pinned SHA256 checksums. If `musl.libc.org` is unreachable, the build falls back to the identically checksummed `musl-1.2.5.tar.gz` on `distfiles.alpinelinux.org`.
- `/usr/share/mediagrap` inside the runtime image retains the project license, third-party notices, `ffprobe` build info, and component hashes; the heavy source tarballs live in the external Release archive.

## Native builds and rebuild limits

- `make build` creates a local development binary (`/source` returns 503).
- For a standalone Linux binary with matching source archive, export the Docker `artifacts` target above (retaining `ffprobe` and legal notices).
- To rebuild from a downloaded release archive:
  ```sh
  python3 scripts/rebuild-source.py source.tar.gz --output /absolute/new/rebuild
  ```
  Then build `/absolute/new/rebuild` with its archived `Dockerfile`. Rebuilding requires network access for npm/Go/Alpine packages.
- To rebuild standalone `ffprobe`, run `scripts/build-ffprobe.sh` in the recorded Alpine toolchain environment.

## Vue and router preferred source

The source archive includes both `third-party/npm` (exact npm build inputs) and `third-party/frontend-upstream` (complete upstream tarballs for Vue 3.5.42 and vue-router 4.6.4, pinned in [frontend-sources.json](legal/frontend-sources.json)).

To rebuild them from upstream source (after verifying SHA256):

```sh
# Vue 3.5.42 (Node >=20, pnpm 11.19.0)
pnpm install --frozen-lockfile && pnpm run build

# vue-router 4.6.4 (Node >=22.18, pnpm 10.18.2)
pnpm install --frozen-lockfile && pnpm --filter vue-router run build
```

## GitHub checks and DockerHub tags

[ci.yml](../.github/workflows/ci.yml) runs three required checks on PRs, `dev`/`main` pushes, and release tags:
- `Go and web checks` (`make check`)
- `Docker (amd64)` and `Docker (arm64)` (native runners, build + non-root runtime/source verification)

Publication rules:
- **PRs and `dev`/`main` pushes**: Verification only—no Releases or DockerHub pushes.
- **RC tag (`vX.Y.Z-rc.N` on `dev` tip)**: Publishes a GitHub prerelease + source archives, then pushes Docker tags `X.Y.Z-rc.N` and `preview` (never `latest`).
- **Stable tag (`vX.Y.Z` on `main` tip)**: Publishes a GitHub Release + source archives, then pushes Docker tags `X.Y.Z` and `latest`.
- Source archives are uploaded and anonymously verified over HTTPS **before** any DockerHub login or push. Required repo secrets: `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`. Keep public Release source assets available as long as corresponding images are distributed.

## Manual short-tag release

Pushing a version tag triggers publication. Choose a new unused version (never reuse or force-move existing tags):

```sh
set -eu
TAG=v1.0.1-rc.1   # For stable: TAG=v1.0.1
BRANCH=dev        # For stable: BRANCH=main

test -z "$(git status --porcelain)"
git fetch origin "$BRANCH" --tags
COMMIT=$(git rev-parse "refs/remotes/origin/$BRANCH^{commit}")
git show --no-patch --format=fuller "$COMMIT"
git tag -a "$TAG" "$COMMIT" -m "$TAG"
git push origin "refs/tags/$TAG"
```

## Release acceptance

Before promoting a release, verify both `amd64` and `arm64` CI artifacts, confirm `/source` redirects to the live GitHub Release asset, and test a clean rebuild from the downloaded source archive. Remember that fresh instances still require isolated network setup until first-admin bootstrap hardening ships.
