@README.md

## Request idempotency

All endpoints must be idempotent with respect to business effects. Retrying a request must not create duplicate
torrents or restart the same download while it is already active. Repeating deletion must leave the torrent and
its files removed.

Idempotency does not require identical HTTP status codes or response bodies. A repeated request may report that a
torrent already exists or is already absent.

Do not introduce exceptions without explicit user approval.
