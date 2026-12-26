package terminal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"

	"github.com/gorilla/websocket"
	"os-backend/internal/audit"
	"os-backend/internal/common"
)

const (
	defaultCols = 80
	defaultRows = 24
	maxCols     = 400
	maxRows     = 100
)

type Handler struct {
	audit    *audit.AuditStore
	upgrader websocket.Upgrader
}

func NewHandler(a *audit.AuditStore) *Handler {
	return &Handler{
		audit: a,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     common.SameOrigin,
		},
	}
}

type controlMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func clampSize(cols, rows uint16) (uint16, uint16) {
	if cols < 20 {
		cols = 20
	}
	if cols > maxCols {
		cols = maxCols
	}
	if rows < 5 {
		rows = 5
	}
	if rows > maxRows {
		rows = maxRows
	}
	return cols, rows
}

func workingDir() string {
	if dir := os.Getenv("OS_TERM_CWD"); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "/"
}

func (h *Handler) HandleWS(w http.ResponseWriter, r *http.Request) {
	ip := common.ClientIP(r)
	actor := ip
	if ctx, ok := common.ContextFromRequest(r); ok {
		actor = fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username)
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(64 << 10)

	dir := workingDir()
	ptmx, cmd, err := startPTY(defaultCols, defaultRows, dir)
	if err != nil {
		h.audit.Log(actor, "terminal_connect", dir, 500, err.Error(), ip)
		_ = conn.WriteJSON(map[string]string{"type": "error", "message": err.Error()})
		return
	}
	h.audit.Log(actor, "terminal_connect", dir, 200, "", ip)
	defer func() {
		_ = ptmx.Close()
		terminatePTY(cmd)
		_ = cmd.Wait()
	}()

	var writeMu sync.Mutex
	write := func(data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteMessage(websocket.BinaryMessage, data)
	}

	done := make(chan struct{}, 2)

	go func() {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 4096)
		for {
			n, readErr := ptmx.Read(buf)
			if n > 0 {
				if write(buf[:n]) != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	go func() {
		defer func() { done <- struct{}{} }()
		for {
			messageType, data, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			switch messageType {
			case websocket.BinaryMessage:
				for len(data) > 0 {
					n, writeErr := ptmx.Write(data)
					if writeErr != nil {
						return
					}
					data = data[n:]
				}
			case websocket.TextMessage:
				var msg controlMessage
				if json.Unmarshal(data, &msg) != nil || msg.Type != "resize" {
					continue
				}
				cols, rows := clampSize(msg.Cols, msg.Rows)
				_ = resizePTY(ptmx, cols, rows)
			}
		}
	}()

	<-done
}
