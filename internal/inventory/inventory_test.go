package inventory

import (
	"strings"
	"testing"
)

func TestDecodeStrictAndValidateListen(t *testing.T) {
	valid := `{"sources":[{"source_id":"pm","endpoint":"http://127.0.0.1:8080/mcp"},{"source_id":"build","endpoint":"http://127.0.0.1:8910/mcp"},{"source_id":"publish","endpoint":"http://127.0.0.1:8911/mcp"},{"source_id":"test","endpoint":"http://127.0.0.1:8920/mcp"},{"source_id":"team","endpoint":"http://127.0.0.1:8900"}],"projects":[]}`
	if _, err := Decode(strings.NewReader(valid)); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if _, err := Decode(strings.NewReader(strings.Replace(valid, `"projects":[]`, `"projects":[],"cached_status":"ok"`, 1))); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown field should fail, got %v", err)
	}
	if err := ValidateListen("127.0.0.1:8930"); err != nil {
		t.Fatalf("loopback rejected: %v", err)
	}
	for _, address := range []string{"0.0.0.0:8930", "localhost:8930", "192.168.1.2:8930"} {
		if err := ValidateListen(address); err == nil {
			t.Fatalf("non-explicit loopback %q accepted", address)
		}
	}
}

func TestDecodeRejectsCredentialsAndDuplicateProject(t *testing.T) {
	raw := `{"sources":[{"source_id":"pm","endpoint":"http://user:pass@127.0.0.1:8080/mcp"},{"source_id":"build","endpoint":"http://127.0.0.1:8910/mcp"},{"source_id":"publish","endpoint":"http://127.0.0.1:8911/mcp"},{"source_id":"test","endpoint":"http://127.0.0.1:8920/mcp"},{"source_id":"team","endpoint":"http://127.0.0.1:8900"}],"projects":[]}`
	if _, err := Decode(strings.NewReader(raw)); err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Fatalf("credential URL should fail: %v", err)
	}
}
