package server

import (
	"os-backend/internal/audit"
	"os-backend/internal/fs"
	"os-backend/internal/system"
)

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupLinuxRoot(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	if err := fs.SeedLinuxRoot(root); err != nil {
		t.Fatal(err)
	}
	audit, err := audit.OpenAudit(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { audit.Close() })
	return New(fs.NewFsService(root), nil, audit, nil, ""), root
}

func TestSeedLinuxRoot(t *testing.T) {
	srv, root := setupLinuxRoot(t)

	if _, err := os.Stat(filepath.Join(root, fs.SeededMarker)); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	listed, err := srv.Fs.List("/")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, e := range listed.Entries {
		names[e.Name] = true
		if e.Name == fs.SeededMarker {
			t.Fatal("seeded marker leaked into listing")
		}
		if e.Owner != "dev" || e.Group != "dev" {
			t.Fatalf("unexpected owner/group: %+v", e)
		}
	}
	for _, dir := range []string{"home", "etc", "var", "opt", "tmp"} {
		if !names[dir] {
			t.Fatalf("missing top-level dir %s", dir)
		}
	}

	projects, err := srv.Fs.List("/home/dev/projects")
	if err != nil {
		t.Fatal(err)
	}
	if len(projects.Entries) != 2 {
		t.Fatalf("unexpected projects: %+v", projects.Entries)
	}

	read, err := srv.Fs.Read("/etc/hostname")
	if err != nil || read.Content != "linux-node-01\n" {
		t.Fatalf("read hostname: %v %q", err, read.Content)
	}
	hostStat, err := srv.Fs.Stat("/etc/hostname")
	if err != nil || hostStat.Mode != "644" {
		t.Fatalf("unexpected file mode: %v %+v", err, hostStat)
	}
	dirStat, err := srv.Fs.Stat("/home/dev/projects")
	if err != nil || dirStat.Mode != "755" {
		t.Fatalf("unexpected dir mode: %v %+v", err, dirStat)
	}
	if _, err := srv.Fs.Chmod("/etc/hostname", "600"); err != nil {
		t.Fatal(err)
	}
	reopened := fs.NewFsService(root)
	hostStat, err = reopened.Stat("/etc/hostname")
	if err != nil || hostStat.Mode != "600" {
		t.Fatalf("chmod did not persist: %v %+v", err, hostStat)
	}

	found, err := srv.Fs.Search("/", "seeded")
	if err != nil || len(found.Entries) != 0 {
		t.Fatalf("marker leaked into search: %v %+v", err, found.Entries)
	}

	if err := os.WriteFile(filepath.Join(root, "home/dev/keep.txt"), []byte("local edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fs.SeedLinuxRoot(root); err != nil {
		t.Fatal(err)
	}
	read, err = srv.Fs.Read("/home/dev/keep.txt")
	if err != nil || read.Content != "local edit" {
		t.Fatalf("seed overwrote existing root: %v %q", err, read.Content)
	}
}

func TestSystemAndTerminalEndpoints(t *testing.T) {
	srv, _ := setupLinuxRoot(t)
	mux := http.NewServeMux()
	system.Register(mux, srv.Fs)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	status, res := doGet(t, ts, "/api/system/ping")
	if status != 200 || !res.OK {
		t.Fatalf("ping: %d %s", status, res.Error)
	}
	status, res = doGet(t, ts, "/api/system/info")
	if status != 200 {
		t.Fatalf("info: %d %s", status, res.Error)
	}
	var info system.SystemInfo
	if err := json.Unmarshal(res.Data, &info); err != nil {
		t.Fatal(err)
	}
	if info.Hostname != system.Hostname || info.Home != system.Home || info.RootLabel != "/" {
		t.Fatalf("unexpected info: %+v", info)
	}

	status, res = doGet(t, ts, "/api/system/status")
	if status != 200 || !res.OK {
		t.Fatalf("status: %d %s", status, res.Error)
	}
	var snap system.SystemStatus
	if err := json.Unmarshal(res.Data, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Status != "healthy" || snap.Host.Hostname != info.Hostname || snap.Memory.Total != info.MemoryTotal || snap.Memory.Free != info.MemoryFree {
		t.Fatalf("unexpected status snapshot: %+v", snap)
	}
	if len(snap.Disks) != 3 || len(snap.Checks) < 4 || len(snap.Services) < 4 || len(snap.Processes) < 3 {
		t.Fatalf("incomplete status snapshot: %+v", snap)
	}
	for _, d := range snap.Disks {
		if d.Free != d.Total-d.Used || d.Free < 0 || d.Usage < 0 || d.Usage > 100 {
			t.Fatalf("invalid disk mount: %+v", d)
		}
	}
	for _, c := range snap.Checks {
		if c.Status != "ok" {
			t.Fatalf("unexpected check %s: %+v", c.Name, c)
		}
	}

	var exec system.TerminalExecResponse
	status, res = doPost(t, ts, "/api/terminal/exec", system.TerminalExecRequest{Command: "df", Cwd: "/home/dev"})
	if status != 200 {
		t.Fatalf("terminal df: %d %s", status, res.Error)
	}
	if err := json.Unmarshal(res.Data, &exec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exec.Stdout, "80G") || !strings.Contains(exec.Stdout, "30% /") {
		t.Fatalf("df inconsistent with status: %q", exec.Stdout)
	}

	status, res = doPost(t, ts, "/api/terminal/exec", system.TerminalExecRequest{Command: "ls /home/dev", Cwd: "/home/dev"})
	if status != 200 {
		t.Fatalf("terminal ls: %d %s", status, res.Error)
	}
	if err := json.Unmarshal(res.Data, &exec); err != nil {
		t.Fatal(err)
	}
	if exec.ExitCode != 0 || exec.Cwd != "/home/dev" || exec.Stdout == "" {
		t.Fatalf("unexpected terminal result: %+v", exec)
	}

	status, res = doPost(t, ts, "/api/terminal/exec", system.TerminalExecRequest{Command: "mkdir -p /home/dev/newdir/sub", Cwd: "/home/dev"})
	if status != 200 {
		t.Fatalf("terminal mkdir: %d %s", status, res.Error)
	}
	if err := json.Unmarshal(res.Data, &exec); err != nil {
		t.Fatal(err)
	}
	if exec.ExitCode != 0 {
		t.Fatalf("mkdir failed: %+v", exec)
	}
	if _, err := srv.Fs.Stat("/home/dev/newdir/sub"); err != nil {
		t.Fatalf("terminal and file manager do not share root: %v", err)
	}
}

func TestTerminalCommandsOnLinuxRoot(t *testing.T) {
	srv, _ := setupLinuxRoot(t)

	cases := []struct {
		cmd      string
		cwd      string
		contains string
		exitCode int
	}{
		{"pwd", "/home/dev", "/home/dev", 0},
		{"cat /etc/hostname", "/home/dev", "linux-node-01", 0},
		{"grep Nginx /var/log/syslog", "/home/dev", "Nginx", 0},
		{"stat /etc/hostname", "/home/dev", "dev:dev", 0},
		{"cd /etc/nginx", "/home/dev", "", 0},
		{"rm /etc", "/home/dev", "是目录", 1},
		{"unknowncmd", "/home/dev", "未找到命令", 127},
	}
	for _, tc := range cases {
		res := system.Exec(srv.Fs, tc.cmd, tc.cwd)
		if res.ExitCode != tc.exitCode {
			t.Fatalf("%q: exitCode=%d stderr=%q", tc.cmd, res.ExitCode, res.Stderr)
		}
		if tc.contains != "" && !(strings.Contains(res.Stdout, tc.contains) || strings.Contains(res.Stderr, tc.contains)) {
			t.Fatalf("%q: expected %q in stdout=%q stderr=%q", tc.cmd, tc.contains, res.Stdout, res.Stderr)
		}
		if tc.cmd == "cd /etc/nginx" && res.Cwd != "/etc/nginx" {
			t.Fatalf("cd cwd: %q", res.Cwd)
		}
	}
}
