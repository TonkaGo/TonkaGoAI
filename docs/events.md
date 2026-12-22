# Lifecycle events

Metered user requests emit `ai.request.started` after reservation,
`ai.request.completed` on settlement and `ai.request.failed` when released.
A quota refusal emits `ai.quota.exceeded`. The `ai.request` hook runs before
reservation. Events identify the user and feature. Provider credentials,
prompts and responses are omitted. Unmetered system calls are excluded.
