GitHub REST API responses for the push check's tests, recorded with `gh api`
on 2026-12-06 from a scratch repo set up with each rule, then deleted. The
`repo*.json` and `ruleset-*.json` files keep only the fields that matter;
`repo-no-push.json` is `cli/cli` read by an account with no write access.

`rules-merge-queue.json` is the one not recorded: GitHub refused a
`merge_queue` rule on a personal account's repo, so it is the recorded
`pull_request` rule's shape with the rule's type and parameters from the
REST docs, under the `restrict` ruleset (`ruleset-restrict.json`).

Pushing to the scratch repo as its admin confirmed what the check assumes:
classic protection's pull request, signed commits and lock rules let an admin
through unless `enforce_admins` is on, a ruleset bypassed in `exempt` mode
lets the push through, and one bypassed only by pull request refuses it.
