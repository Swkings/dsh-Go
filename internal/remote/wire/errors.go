package wire

import (
	"errors"
	"strings"

	"github.com/coder/websocket"
)

// A gateway may echo a token in an error code, message, or close reason.
func socketError(err error) error {
	e, ok := errors.AsType[websocket.CloseError](err)
	if !ok {
		return failed()
	}
	reason := strings.TrimSpace(e.Reason)
	switch {
	case (e.Code == 4001 || e.Code == 4009 || e.Code == 1013) && reason == "server shutdown":
		return &Error{Code: "SERVER_SHUTDOWN", Retryable: true}
	case e.Code == 4009 && reason == "heartbeat timeout" || e.Code == 4001 && reason == "CONNECTION_FAILED":
		return &Error{Code: "HEARTBEAT_TIMEOUT", Retryable: true}
	case e.Code == 4001 && (reason == "AUTH_INVALID" || reason == "TOKEN_EXPIRED" || reason == "DEVICE_REVOKED"):
		return &Error{Code: reason}
	case e.Code == 4002:
		return &Error{Code: "AUTH_INVALID"}
	case e.Code == 4003:
		return &Error{Code: "CONNECTION_REPLACED"}
	case e.Code == 4004:
		return &Error{Code: "DEVICE_REVOKED"}
	case e.Code == 4011:
		return &Error{Code: "UNSUPPORTED_VERSION"}
	default:
		return failed()
	}
}

func peerError(p object) *Error {
	code := str(p["code"])
	retry, explicit := p["retryable"].(bool)
	switch code {
	case "ACCOUNT_AUTH_REQUIRED", "AUTH_INVALID", "AUTH_REQUIRED", "CAPABILITY_NOT_SUPPORTED",
		"CONNECTION_REJECTED", "CONNECTION_REPLACED", "DEVICE_NOT_FOUND", "DEVICE_OWNERSHIP_REQUIRED",
		"DEVICE_REVOKED", "FORBIDDEN", "FRAME_TOO_LARGE", "MEMBERSHIP_REQUIRED", "PEER_IDENTITY_MISMATCH",
		"PERMISSION_DENIED", "PROTOCOL_MISMATCH", "TOKEN_EXPIRED", "UNSUPPORTED_VERSION":
		retry = false
	case "HOST_OFFLINE", "CONNECTION_FAILED", "RATE_LIMITED", "GATEWAY_UNAVAILABLE", "RELAY_UNAVAILABLE", "SLOW_CONSUMER":
		if !explicit {
			retry = true
		}
	case "AGENT_BUSY", "BAD_REQUEST", "CONNECTION_NOT_FOUND", "DSH_NOT_AVAILABLE", "DSH_PROXY_ERROR",
		"FEATURE_NOT_SUPPORTED", "HARNESS_VERSION_INCOMPATIBLE", "HEARTBEAT_TIMEOUT", "HISTORY_MODE_CHANGED",
		"HOST_NOT_TRUSTED", "HOST_ONLY", "IMPORT_INVALID_HISTORY", "INVALID_ARGUMENT", "INVALID_KEY", "INVALID_MESSAGE", "INVALID_PARAMS",
		"METHOD_NOT_ALLOWED", "METHOD_NOT_FOUND", "NOT_FOUND", "RECOVERY_REJECTED", "REQUEST_FAILED", "RESPONSE_TOO_LARGE",
		"RPC_ERROR", "RPC_TIMEOUT", "SECURE_CHANNEL_FAILED", "SERVER_SHUTDOWN", "SESSION_NOT_FOUND", "SESSION_TRANSFER_INTEGRITY",
		"SESSION_TRANSFER_TOO_LARGE", "SESSION_TRANSFER_WRITE_FAILED", "TRANSPORT_CLOSED", "UNSUPPORTED", "UPLOAD_INVALID_NAME", "UPLOAD_LIMIT", "UPLOAD_WORKSPACE_CHANGED",
		"VALIDATION_ERROR", "WORKSPACE_CHANGED", "WORKSPACE_TOO_LARGE", "WORKSPACE_UPLOAD_TOO_LARGE",
		"WORKSPACE_UPLOAD_UNSUPPORTED", "gateway/invocation-unavailable":
	default:
		return &Error{Code: "INVALID_MESSAGE"}
	}
	return &Error{Code: code, Retryable: retry}
}

func rpcError(p object) error {
	retry, ok := p["retryable"].(bool)
	if _, present := p["retryable"]; present && !ok || str(p["code"]) == "" || str(p["message"]) == "" {
		return invalid()
	}
	e := peerError(p)
	// A redacted, unknown code must not become an explicit INVALID_MESSAGE refusal.
	if e.Code != str(p["code"]) {
		return invalid()
	}
	e.Retryable = retry
	e.Remote = true
	e.Details, _ = p["details"].(object)
	return e
}
