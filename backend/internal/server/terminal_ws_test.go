package server

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestTerminalWebSocketAuthAndSession(t *testing.T) {
	_, ts, _ := newAuthTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/terminal/ws"

	res, err := http.Post(ts.URL+"/api/auth/setup", "application/json", strings.NewReader(
		`{"username":"admin","password":"`+testPassword+`","confirmPassword":"`+testPassword+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	cookie := cookieFrom(res)
	if cookie == nil {
		t.Fatal("missing session cookie")
	}

	origin := ts.URL
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": {origin}})
	if err == nil {
		t.Fatal("unauthenticated WebSocket should be rejected")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upgrade status: %v", resp)
	}

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{
		"Origin": {origin},
		"Cookie": {cookie.String()},
	})
	if err != nil {
		t.Fatalf("authenticated upgrade failed: %v (%v)", err, resp)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	if runtime.GOOS != "linux" {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if mt != websocket.TextMessage {
			t.Fatalf("expected error frame on non-linux, got type %d", mt)
		}
		var msg map[string]string
		if err := json.Unmarshal(data, &msg); err != nil || msg["type"] != "error" {
			t.Fatalf("unexpected error frame: %s", data)
		}
		return
	}

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo pty-ok\r")); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for output.Len() < 1024 && !strings.Contains(output.String(), "pty-ok") {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read pty output: %v", err)
		}
		if mt != websocket.BinaryMessage {
			t.Fatalf("expected binary pty output, got type %d: %s", mt, data)
		}
		output.Write(data)
	}
	if !strings.Contains(output.String(), "pty-ok") {
		t.Fatalf("pty output missing command result: %q", output.String())
	}
}
