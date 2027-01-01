package contract

// PlatformNodeHeartbeatRoute and PlatformNodeRevokeRoute are the internal
// node lifecycle routes introduced in #731; kept outside generated.go so
// cmd/contractgen regenerates platform-core.yaml routes cleanly.
const (
	PlatformNodeHeartbeatRoute = "/api/v1/platform-nodes/heartbeats"
	PlatformNodeRevokeRoute    = "/api/v1/platform-nodes/{node_id}/revocations"
)
