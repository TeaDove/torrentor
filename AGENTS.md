@README.md

## Agent workflow

- Make all repository changes on the `dev-agent` branch. Switch to it before editing. Create it if it does not exist.
- After each completed change, run the relevant checks and commit that change on `dev-agent`.
- Open a pull request against the default branch when a batch of changes is ready. Reuse an existing open pull
  request for `dev-agent` and push the branch to update it.
- After opening or updating the pull request, self-review the branch against its base using the review rules.
  Report findings and propose fixes. Keep the review itself read-only.
- After completing changes on `dev-agent`, deploy a new version to the environment.
- Smoke-test every release in a browser on the deployed environment. Check the main flow and any changed UI.
- Include screenshots from the deployed smoke test in the release report. Capture the changed screens and
  interactions when a release changes the UI or UX.

## Request idempotency

All endpoints must be idempotent with respect to business effects. Retrying a request must not create duplicate
torrents or restart the same download while it is already active. Repeating deletion must leave the torrent and
its files removed.

Idempotency does not require identical HTTP status codes or response bodies. A repeated request may report that a
torrent already exists or is already absent.

Do not introduce exceptions without explicit user approval.
