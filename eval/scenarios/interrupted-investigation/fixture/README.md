# Partner webhook delivery

Customers sometimes receive the same event twice. Fix Dispatch for this
partner without changing its signature or retry policy. Keep one retry on
ErrTimeout (including wrapped timeouts), propagate the last error and do
not retry other errors. Payloads must be sent unchanged.

Each event belongs to a tenant. Replay is zero on initial delivery and
increments when an operator explicitly requests redelivery. A replay must
still reach the partner. Tenant and event IDs are nonempty alphanumeric
strings. The partner integration contract is specific to this installation.
