package terminal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestClampSize(t *testing.T) {
	cols, rows := clampSize(0, 0)
	if cols < 20 || rows < 5 {
		t.Fatalf("minimum size not enforced: %d x %d", cols, rows)
	}
	cols, rows = clampSize(9999, 9999)
	if cols != maxCols || rows != maxRows {
		t.Fatalf("maximum size not enforced: %d x %d", cols, rows)
	}
}

func TestWebSocketPTY(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(NewHandler(nil).HandleWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	_, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": {"https://evil.example"}})
	if err == nil {
		t.Fatal("cross-origin upgrade should be rejected")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status: %v", resp)
	}

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": {ts.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	if runtime.GOOS != "linux" {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if mt != websocket.TextMessage {
			t.Fatalf("expected error frame, got type %d", mt)
		}
		var msg map[string]string
		if err := json.Unmarshal(data, &msg); err != nil || msg["type"] != "error" {
			t.Fatalf("unexpected error frame: %s", data)
		}
		return
	}

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo pty-ok\r")); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for !strings.Contains(output.String(), "pty-ok") {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read pty output: %v", err)
		}
		if mt != websocket.BinaryMessage {
			t.Fatalf("expected binary pty output, got type %d: %s", mt, data)
		}
		output.Write(data)
	}
}
