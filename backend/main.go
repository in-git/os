package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/common"
	"os-backend/internal/firewall"
	"os-backend/internal/fs"
	"os-backend/internal/server"
)

func main() {
	dataDir := common.EnvOrDefault("OS_DATA_DIR", "data")
	root := strings.TrimSpace(os.Getenv("OS_ROOT"))
	if root == "" {
		root = filepath.Join(dataDir, "files")
	}
	if err := fs.SeedLinuxRoot(root); err != nil {
		log.Fatalf("seed linux root: %v", err)
	}
	host := common.EnvOrDefault("HOST", "127.0.0.1")
	port := common.EnvOrDefault("PORT", "47391")
	dbPath := common.EnvOrDefault("OS_DB", filepath.Join(dataDir, "audit.db"))
	authDBPath := common.EnvOrDefault("OS_AUTH_DB", filepath.Join(dataDir, "auth.db"))
	setupToken := strings.TrimSpace(os.Getenv("OS_SETUP_TOKEN"))
	dist := filepath.Clean(common.EnvOrDefault("OS_DIST", filepath.Join("..", "frontend", "dist")))
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		dist = ""
	}

	auditStore, err := audit.OpenAudit(dbPath)
	if err != nil {
		log.Fatalf("open audit db: %v", err)
	}
	defer auditStore.Close()

	authStore, err := auth.OpenAuth(authDBPath, setupToken, dataDir)
	if err != nil {
		log.Fatalf("open auth db: %v", err)
	}
	defer authStore.Close()

	fw, err := firewall.NewFirewallService(root, dataDir, port)
	if err != nil {
		log.Fatalf("open firewall service: %v", err)
	}
	defer fw.Close()

	srv := server.New(fs.NewFsService(root), authStore, auditStore, fw, dist)
	log.Printf("OS backend listening on http://%s:%s (root: %s)", host, port, root)
	log.Fatal(http.ListenAndServe(host+":"+port, srv.Handler()))
}
