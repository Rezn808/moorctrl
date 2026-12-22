package api_test

import (
	"net/http"
	"testing"
)

// TestWorkflowBlockLayoutCoordinates covers the optional canvas coordinates
// stored on workflow blocks for the visual sequence composer.
func TestWorkflowBlockLayoutCoordinates(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	x1, y1 := 120.5, -40.0
	status, created := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, map[string]any{
		"name": "Layout workflow", "start_canonical": false,
		"blocks": []map[string]any{
			{"id": "stage-listen", "type": "stage", "stage": "listen", "label": "01 Listen", "x": x1, "y": y1},
			{"id": "gate-review", "type": "gate", "label": "Human review", "x": 0, "y": 0},
			{"id": "stage-learn", "type": "stage", "stage": "learn", "label": "11 Learn"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow with coordinates = %d %v", status, created)
	}
	wf := mustObject(t, created, "workflow")
	wfID := wf["id"].(string)
	blocks := wf["blocks"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks, got %v", blocks)
	}
	first := blocks[0].(map[string]any)
	if first["x"] != 120.5 || first["y"] != -40.0 {
		t.Fatalf("first block coordinates not stored: %v", first)
	}
	second := blocks[1].(map[string]any)
	if x, ok := second["x"]; !ok || x != 0.0 {
		t.Fatalf("explicit zero coordinate must be preserved: %v", second)
	}
	if y, ok := second["y"]; !ok || y != 0.0 {
		t.Fatalf("explicit zero coordinate must be preserved: %v", second)
	}
	third := blocks[2].(map[string]any)
	if _, hasX := third["x"]; hasX {
		t.Fatalf("blocks without coordinates should omit x/y: %v", third)
	}
	if _, hasY := third["y"]; hasY {
		t.Fatalf("blocks without coordinates should omit x/y: %v", third)
	}

	// Partial coordinate and out-of-range values are rejected.
	for name, body := range map[string]map[string]any{
		"x without y": {"name": "Bad layout", "start_canonical": false, "blocks": []map[string]any{
			{"type": "stage", "stage": "listen", "x": 10},
		}},
		"out of range": {"name": "Bad layout", "start_canonical": false, "blocks": []map[string]any{
			{"type": "stage", "stage": "listen", "x": 10, "y": 10001},
		}},
	} {
		if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, body); status != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d %v", name, status, resp)
		}
	}

	// Updating a workflow persists moved block positions in the new version.
	status, updated := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID, token, map[string]any{
		"blocks": []map[string]any{
			{"id": "stage-listen", "type": "stage", "stage": "listen", "label": "01 Listen", "x": -35.0, "y": 210.0},
			{"id": "gate-review", "type": "gate", "label": "Human review", "x": 0, "y": 0},
			{"id": "stage-learn", "type": "stage", "stage": "learn", "label": "11 Learn", "x": 60.0, "y": 330.0},
		},
		"change_note": "Arrange sequence canvas",
	})
	if status != http.StatusOK {
		t.Fatalf("update workflow coordinates = %d %v", status, updated)
	}
	updatedWF := mustObject(t, updated, "workflow")
	if updatedWF["version"].(float64) != 2 {
		t.Fatalf("expected version 2 after layout update: %v", updatedWF["version"])
	}
	moved := updatedWF["blocks"].([]any)[0].(map[string]any)
	if moved["x"] != -35.0 || moved["y"] != 210.0 {
		t.Fatalf("moved coordinates not persisted: %v", moved)
	}
	last := updatedWF["blocks"].([]any)[2].(map[string]any)
	if last["x"] != 60.0 || last["y"] != 330.0 {
		t.Fatalf("second moved block coordinates not persisted: %v", last)
	}

	// The single-block add endpoint accepts coordinates too.
	status, added := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+wfID+"/blocks", token, map[string]any{
		"type": "gate", "label": "Second gate", "x": 15.0, "y": 420.0,
	})
	if status != http.StatusOK {
		t.Fatalf("add block with coordinates = %d %v", status, added)
	}
	block := mustObject(t, added, "block")
	if block["x"] != 15.0 || block["y"] != 420.0 {
		t.Fatalf("added block coordinates not stored: %v", block)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+wfID+"/blocks", token, map[string]any{
		"type": "gate", "label": "Bad gate", "x": 5.0,
	}); status != http.StatusBadRequest {
		t.Fatalf("add block with partial coordinates = %d, want 400 (%v)", status, resp)
	}
}
