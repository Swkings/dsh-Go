package testengine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
)

// MCPServer follows the runtime's MCP envelope. Discovery uses JSON and
// listing uses the event stream transport, without executing any tools.
type MCPServer struct {
	T                  *testing.T
	Requests, Listings atomic.Int32
}

func (m *MCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.Requests.Add(1)
	var call struct {
		ID     any
		Method string
	}
	if r.Method != http.MethodPost || r.URL.Path != "/mcp" || json.NewDecoder(r.Body).Decode(&call) != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	type row = map[string]any
	result := row{"resultType": "complete", "ttlMs": 0, "cacheScope": "private"}
	reply := row{"jsonrpc": "2.0", "id": call.ID, "result": result}
	switch call.Method {
	case "server/discover":
		result["supportedVersions"] = []string{"2026-07-28"}
		result["capabilities"] = row{"tools": row{}}
		result["_meta"] = row{"io.modelcontextprotocol/serverInfo": row{"name": "local-test", "version": "1"}}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	case "tools/list":
		m.Listings.Add(1)
		result["tools"] = []row{{"name": "harbor", "inputSchema": row{"type": "object", "properties": row{}}}}
		data, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
	default:
		m.T.Error("unexpected request outside discovery and listing")
		w.WriteHeader(http.StatusBadRequest)
	}
}
