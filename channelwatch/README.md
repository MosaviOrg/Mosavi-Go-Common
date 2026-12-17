# Channel watch contract

The HTTP NDJSON subscription protocol of the channel service. Path, Request, Record, Encode and Decode are the single cross-service wire definition. Callers only validate the record order and the generic frame target; they do not compute membership.

ready must be the first record and carries cleanupFrame; frame is handed to the bound Relay as is; heartbeat is not forwarded; end terminates the current stream, with reason taken from the `Reason*` constants. Every new request fetches the full state again; there is no membership delta or business version synchronization.

ready / frame also carry `channels`: it is the data form of the `#p` in frame, and the server must derive both from the same set in one go; CLOSE corresponds to `[]`, and other records do not carry it. `Data.CheckChannels` verifies that the two agree; it is used by the contract tests on both sides and by consumers that check records before indexing them, and Decode does not enforce it. A consumer that only forwards frame can ignore channels; a consumer that keeps its own subscription index (such as Mosavi-WsGateway-Service) uses channels directly. Because the same set appears twice, about 3800 64-character channel IDs fit within the single-line limit.

When `permanent` of end is true the caller must not retry (e.g. `capacity_exceeded`); if it is missing, the end is treated as retryable, so a server that forgets to set it cannot stop a subscription permanently.

The timing conventions (`ReadyTimeout` / `HeartbeatInterval` / `IdleTimeout`) are shared by both ends: the server produces the first record within at most ReadyTimeout and, when idle, writes at least one record every HeartbeatInterval; the caller considers the stream dead when no record arrives for longer than IdleTimeout.

Compatibility rules: Decode tolerates unknown fields, so the server may ship new fields first; adding a type or reason, or changing its meaning, is still a protocol change. MaxRecordBytes is the Relay's inbound single-frame limit (512000); re-check the Relay configuration before changing it. HTTP errors are expressed with the status code before the response starts (400/401/403/422 are not retried, the others are retried with backoff), and the response body uses the server's existing error envelope.
