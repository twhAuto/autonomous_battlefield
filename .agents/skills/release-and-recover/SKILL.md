---
name: release-and-recover
description: Guide Autonomous Battlefield dev-to-main promotion and the release it publishes, and hand production delivery, rollback and recovery to the ordinalfrontier-infra repository. Use for "promote", "release", "deploy production", "roll back", or "recover a failed release".
---

# Release and recover

1. For promotion, compare the exact `dev` and `main` commits, verify required PR gates, and create a promotion PR targeting `main`. Do it only when the user asks for it.
2. Watch the `main` build after the merge. It publishes a signed release and deploys nothing. Record the release commit and the reference in `artifacts/release/reference.txt`. Do not confuse PR verification with a completed `main` build.
3. To deploy that release, go back to an earlier one, or recover production, continue in a checkout of `ordinalfrontier-infra` and follow the skill of the same name there. Never deliver from this repository or with its copies of the delivery scripts.
4. Report the promotion PR, the release commit and reference, the build result, and whether the release is deployed.
