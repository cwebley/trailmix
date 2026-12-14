# Local checkpoints and ordered publication

Use one branch per independently reviewable slice. Releases group slices; they are not Git branches. The [implementation queue](implementation/README.md) gives the Release 1 order. This is an agent workflow, not an installed Git hook.

## Permission boundaries

- Follow the root `AGENTS.md` before any Git write. No commits on the work Mac or an unidentified machine. Check `git var GIT_AUTHOR_IDENT` and `git var GIT_COMMITTER_IDENT` immediately before **each** commit in its actual checkout. Both emails must match the repository rule exactly. Do not override Git identity or dates.
- The standing request covers local checkpoints for authorized work on the personal Mac only. It does not start the next slice, grant live integration permissions or authorize remote actions. Leave work uncommitted if checks or approval are missing.
- Publication is a separate user decision after work. Confirm the exact approved slices, destination and permitted actions. Permission to prepare a squash does not authorize updating `main` or pushing. A clock time is never permission. Do not schedule automatic pushes.
- Keep personal material, incident handoffs, diagnostics and machine-local notes out of Git. A design document such as this folder's `HANDOFF.md` is a project resume guide, not an incident report. Inspect the actual content before including it.

## 1. Start a local slice

Inspect `git status --short --branch --untracked-files=all`, the index, local branch tips and `git log --graph --decorate --oneline --all`. Record pre-existing dirty paths. Never stash, discard or stage someone else's changes. Stop if paths overlap, the index contains unrelated work, the branch already exists unexpectedly or the intended parent is uncertain.

| Slice | Local branch | Base while stacked |
|---|---|---|
| 000, plan and tooling | `local/trailmix-next-000` | `2eb1503bbdbd21f01447f1c81477abc0385432fb` |
| 001, catalog | `local/r1-001` | Final approved tip of 000 |
| 002, coverage | `local/r1-002` | Final approved tip of 001 |
| Later slices | `local/rN-NNN` | Final approved tip of the immediate predecessor |

If there is no unpublished predecessor, start a fresh stack from verified `main`. Otherwise branch from the last approved unpublished tip. Never move an ancestor once a child depends on it. Use a new follow-up slice or stop to plan a restack. Do not rebase or merge checkpoint branches automatically.

Example for 001 with 000 still local, after authorization and checks:

```sh
base=$(git rev-parse --verify 'refs/heads/local/trailmix-next-000^{commit}') &&
git switch -c local/r1-001 "$base"
```

Record the full base ID in the task handoff until the first checkpoint exists. If resuming without a trustworthy base, ask. Branch names and dates alone do not establish ancestry.

## 2. Checkpoint locally

Run the slice's isolated checks and the [independent review](../../.pi/skills/trailmix-review/SKILL.md) before each checkpoint. Each review covers the pending changes against the current HEAD. Prior checkpoints must already have passed review. Never present one incremental verdict as a review of the entire stack.

The preview digest covers the request, HEAD and working files, **not the index**. Stage only explicit reviewed paths. Require `git diff --cached --no-renames --name-only -z` to match the approved path set exactly, and `git diff --quiet -- <reviewed paths>` to exit 0. Inspect the staged patch, modes and deletions. Where filters or file mode settings could hide differences, compare staged blobs to raw reviewed bytes and executable bits directly. Never accept partial staging. Run `git diff --cached --check` and record `git write-tree` for comparison after commit. Repeat the preview with identical input. If anything changed, stop and review again.

Reconstruct `base` in the current shell every time. For the first checkpoint, require HEAD to equal the verified starting commit from step 1. For later checkpoints, read the single `Slice-Base` trailer on the previous checkpoint as in step 3, checking it against the slice's recorded starting point. Never take the parent's moving tip as a substitute. For the first follow-up to `18bf5f2`, use the explicit 000 base in step 1. Set `digest` to the matching approved SHA-256. Recheck branch and identities. These commands assume Bash and this checkout's SHA-1 commit IDs:

```bash
[[ ${base:-} =~ ^[0-9a-f]{40}$ && ${digest:-} =~ ^[0-9a-f]{64}$ ]] &&
test "$(git rev-parse --verify "$base^{commit}")" = "$base" &&
git merge-base --is-ancestor "$base" HEAD &&
git commit -m 'Describe the reviewed change' \
  -m "Slice-Base: $base
TrailMix-Review: APPROVED $digest"
```

Verify both trailers with `git show -s --format='%(trailers)' HEAD`, the committed tree against the saved index tree, parent against reviewed HEAD, remaining dirty paths and branch. Stop on mismatch. Report branch, full base, checkpoint ID, checks, review outcome and that nothing was pushed. Do not amend checkpoints.

## 3. Reconstruct the publication queue

Start read-only. For each selected local branch substitute its full ref for `branch` and resolve the IDs, not just branch names:

```sh
tip=$(git rev-parse --verify "${branch}^{commit}")
git show -s --format='%(trailers:key=Slice-Base,valueonly)' "$tip"
```

Use the single verified full commit ID from the trailer as `base`, with only the documented 000 exception. Check `git merge-base --is-ancestor "$base" "$tip"`, inspect `git log --format='%H %P %s%n%b' "$base..$tip"` and `git diff --stat "$base" "$tip"`. Require a nonempty linear range with consistent bases, reviewed checkpoints and no merges or unrelated commits. Require exactly one `TrailMix-Review: APPROVED` trailer with a 64-hex digest per checkpoint. This records the implementing agent's assertion, not a signature or a way to reproduce the review from Git alone. The sole legacy exception is `18bf5f2cb201d9b0be4399b4ebc7b4ab8e7c4dfd`, approved before trailers were introduced at packet digest `968e83dc6d18025f140e032976d882c2fcd4eab70be51ab9b793d368e10cf61f`. Confirm this exception with the user at publication. Stop for missing or suspect records. Freeze the verified base and tip IDs for the operation.

Publish a contiguous prefix in dependency order. In an unpublished stack, each next base must equal the previous tip. After squashing, ancestry alone cannot identify a published slice: compare trees and inspect `main`'s publication messages. Use `TrailMix-Slice: r1-001` or `TrailMix-Slice: 000` in the publication commit body. If already published, verify its tree against the retained checkpoint tip and skip it. Stop on duplicate or ambiguous markers, missing dependencies, drift or unexpected remote state. Never guess or replay a previously published range.

## 4. Make one publication commit per slice

Only on explicit authorization, prepare a fresh, clean local publication branch in a separate worktree based on verified `main`. Keep the dirty development checkout untouched. Example with a new unused directory outside this checkout:

```sh
git worktree add -b publish/next-batch "$new_directory" refs/heads/main
```

Run the following in the new worktree's root, **one slice at a time**. Set `base` and `tip` to the verified full IDs. Require a clean status including untracked files. Stop at any error. The current publication tree must exactly match the slice's original base tree, even if their commit IDs differ. If `main` has other changes, stop and plan a separately reviewed integration instead of overwriting them.

```sh
set -o pipefail
test "$(git rev-parse 'HEAD^{tree}')" = "$(git rev-parse "$base^{tree}")" &&
git diff --binary --full-index --no-ext-diff --no-textconv --no-renames "$base" "$tip" | git apply --index - &&
git diff --cached --check &&
test "$(git write-tree)" = "$(git rev-parse "$tip^{tree}")"
```

This stages only the net change for that slice. Do not merge the local branch itself: a normal merge would expose checkpoint history and repeated whole-branch squashes can replay earlier work. Inspect the staged patch, check for excluded artifacts and run the relevant isolated checks. Recheck the index tree against the frozen tip, confirm no worktree drift and verify both identities. If tests or integration require edits, return to development for independent review. Do not enable a new reviewer checkout just for publication.

Commit the verified result with a meaningful subject and slice marker, using the actual publication time. For example:

```sh
git commit -m 'Add read-only meeting discovery' -m 'TrailMix-Slice: r1-001'
```

Verify the new commit has exactly the previous publication HEAD as its sole parent and the same tree as the approved slice tip. Repeat for the next authorized slice only. A failed or interrupted batch stays local. Inspect the clean or partially staged state and completed markers before resuming; never blindly rerun a patch or discard changes.

## 5. Publish only when requested

Show the ordered commits, checks and final diff to the user. Before updating `main`, verify it still points to the batch's starting commit and its checkout is clean. With explicit authorization, fast-forward only via `git merge --ff-only publish/next-batch` from `main`. If switching would disturb unrelated work, stop. With explicit push permission, confirm the intended remote, current remote tip and exact outgoing commits. Push only the approved `main` ref, for example `git push --no-follow-tags origin refs/heads/main:refs/heads/main`. Never push local checkpoint refs, use `--all`, `--mirror` or force, or create remote PRs, tags or releases automatically.

Verify the remote ref against the intended publication commit before calling it published. On uncertainty, reconcile before retrying. Keep the local branches and worktree until verification and explicit cleanup permission. Correct published mistakes with a new reviewed change, never a history rewrite.
