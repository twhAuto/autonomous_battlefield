# Releases

A merge into `main` [builds a signed release](ci.md#main-build) and deploys nothing. To
deploy one, or to go back to an earlier one, change the
[release pin](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#release-pin) in `ordinalfrontier-infra`.
The pin cannot go back [past a migration](#changes-to-the-database-schema).

## Versions and image names

The build tags each application image with the full Git commit SHA it was built from and
adds OCI labels for the revision, version and source. Clean builds identify their source
revision; local dirty builds require an explicit opt-in and must not be published as
release evidence.

`VERSION` contains the release line in semantic `major.minor.patch` form. Local and pull
request builds that have a CI build number also give the image a readable alias. A
[main build](ci.md#main-build) publishes the commit tag only.

```text
autonomous-battlefield-backend:<full-git-sha>
autonomous-battlefield-backend:0.1.0-build.27
```

Jenkins supplies `BUILD_NUMBER` automatically. GitHub Actions supplies
`GITHUB_RUN_NUMBER` and `GITHUB_RUN_ATTEMPT`; the script recognizes both CI systems.
`CI_BUILD_NUMBER` and `CI_BUILD_ATTEMPT` are provider-neutral explicit overrides.

The local cluster runs the full-SHA tag loaded into Kind. Production runs verified
`repository@sha256:...` references from GHCR. Build-number aliases are for human
navigation, not for finding a release or deploying one.

Do not create a Git tag for every CI build. Create an annotated tag only for an
intentional release, using the value in `VERSION`:

```bash
git tag -a "v$(<VERSION)" -m "OrdinalFrontier v$(<VERSION)"
git push origin "v$(<VERSION)"
```

The tag can then be used to create a GitHub Release. Increment `VERSION` deliberately:
patch for compatible fixes, minor for compatible features, and major for breaking
releases.

## Image reuse

A `main` build reuses an image from the latest signed [release file](#release-file) when
neither its folder (`backend/` or `frontend/`) nor `scripts/ci/publish-images.sh` has
changed since the revision the image was built from. A reused image keeps its digest,
source revision and signed evidence. Without a release file whose signature verifies, the
build makes both images. The `Publish immutable images` log gives the decision for each
image.

Building an image also installs the current system packages, which a reused image does not
get. Every build therefore scans both images. If the scan of a reused image fails, run the
`main` pipeline with `REBUILD_IMAGES` to build both again.

## Release file

Each `main` build publishes a release file, the GHCR package
`autonomous-battlefield-release`, tagged with the Git revision and signed with the image
key. It lists that revision, the newest database migration, and the digest reference and
source revision of both images, new or [reused](#image-reuse). The `latest` tag names the
newest one. Always verify a release file by digest: a tag can move, and the signature
covers only the digest. Jenkins archives the file and its full reference in
`artifacts/release/`. Production is deployed only from a release file, so a failure to
publish one fails the build.

Jenkins also archives reports, SBOM copies, provenance summaries, AI manifests and test
evidence, but no image tarballs. `ordinalfrontier-infra` owns
[how long registry artifacts are kept](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/supply-chain-runbook.md#artifact-identity-and-retention),
[signing-key rotation](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/supply-chain-runbook.md#signing-key-rotation) and
[admission](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/supply-chain-runbook.md#admission-verification).

## AI manifest

`scripts/ci/generate-ai-manifest.sh` needs the backend Go toolchain and module
dependencies. It runs `go run ./cmd/aieval -mode metadata` from `backend/` to obtain the
runtime prompt version (including its content digest), the SHA-256 of the battle prompts as
assembled for a fixed sample session (`promptSourceSha256`), the tool schema version, and
the digest of the game content embedded in the binary (`gameDataBundleSha256`), under schema
`battlefield.ai-build-manifest.v3`. It does not run evaluations or call a model provider.

`evaluationBundleSha256` hashes the Git-tracked files under `backend/evals` (contents and
relative filenames, byte-sorted). Identical committed corpora produce the same digest across
checkout paths; untracked local files are ignored, and changing a tracked file's content or
name changes the digest. The generator fails if no evaluation files are tracked. Other schema
versions hash the files differently, so compare digests only between manifests with the same
schema version.

## Changes to battle rules

The engine keeps no previous implementations. A retry, restart or resumed lease
re-simulates an unfinished battle from its frozen scenario with the deployed
engine, so a release that changes engine behavior (movement, combat, construction,
training or unit locks) changes how that battle continues. Frozen scenario JSON
preserves data, not the old executable's behavior. A PR that changes engine
behavior says so in its description, so the release operator can find it.

Before deploying such a release, or rolling back across one:

1. Arrange a maintenance window that prevents new battle creation.
2. Let every queued or running battle finish on the current engine. Resume paused
   battles so they can finish; stopping unfinished battles instead requires the
   owner's agreement.
3. Verify that no queued or running rows remain (paused battles can have either
   status) before replacing the engine. Worker claim-draining alone is
   insufficient: it can leave queued battles behind.

If the creation freeze or empty-queue condition cannot be established, postpone the
release; ordinary rolling deployment is not sufficient. A rollback needs the same
care in the other direction: an older engine ignores rule fields it does not know,
such as `requiresUpgradeId` unit locks, and its validation can reject a newer
ruleset, so finish or stop battles on the newer ruleset first.

Completed battle snapshots and event history stay readable. A
[replay](../architecture/api.md#battle-replay) re-simulates the ticks between
stored checkpoints with the deployed engine, so after such a release those ticks of an
earlier battle can differ from what was played, although every checkpoint tick stays
exact. A battle whose final attempt stored no checkpoints has no replay.

## Changes to the database schema

A delivery migrates the database while the previous release still runs. A migration that
drops or moves what that release uses, as `00032` and `00033` do, therefore needs the same
maintenance window and empty queue as a [change to battle rules](#changes-to-battle-rules).
The window must also cover running leagues, whose scheduler starts battles by itself. Until
the new workloads are ready, the previous release answers some requests with errors, and a
battle that starts in that time can fail. `00032` and `00033` refuse to run while a battle,
a decision or a task is open.

Changing the release pin does not undo a migration, and a delivery refuses a release that
does not know the newest one in the database. Correct a faulty release with a newer one.
Restoring the backup from before the migration also returns the previous schema, but loses
everything written since.
