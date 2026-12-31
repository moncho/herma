# Webhook dispatcher

Keep the Dispatch signature. Retry any send error up to three times (four
attempts total). Wait 100 ms, 300 ms, then 900 ms using the supplied wait
function and original context. Return a wait error immediately. Check context
cancellation before each send. Return nil on success or the final send error
when exhausted. Never sleep directly.

The scheduler is a pure function RetryDelay(retry int) (time.Duration, bool).
Retries are numbered 1 through 3. Return (0, false) outside that range.
