package envpack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitJob(t *testing.T, s *Service, id int64) Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := s.job(id)
		if err != nil {
			t.Fatalf("job %d: %v", id, err)
		}
		if j.Status == "succeeded" || j.Status == "failed" {
			return j
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %d timed out", id)
	return Job{}
}

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	if err := os.MkdirAll(filepath.Join(root, "var", "log"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENV_BACKEND", "simulate")
	t.Setenv("OS_ENV_DB", filepath.Join(dir, "envpack.db"))
	s, err := NewService(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, root
}

func TestCatalogIntegrity(t *testing.T) {
	list := Catalog()
	ids := map[string]bool{}
	for _, p := range list {
		if ids[p.ID] {
			t.Fatalf("duplicate id: %s", p.ID)
		}
		ids[p.ID] = true
	}
	for _, p := range list {
		for _, dep := range p.DependsOn {
			if !ids[dep] {
				t.Fatalf("%s depends on unknown %s", p.ID, dep)
			}
		}
		for _, conflict := range p.ConflictsWith {
			if !ids[conflict] {
				t.Fatalf("%s conflicts with unknown %s", p.ID, conflict)
			}
		}
	}
	for _, id := range CoreBundle() {
		if !ids[id] {
			t.Fatalf("core bundle references unknown %s", id)
		}
	}
}

func TestSimulateInstallAndUninstall(t *testing.T) {
	s, root := newTestService(t)

	job, err := s.Submit("openjdk-21", "install", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, s, job.ID); got.Status != "succeeded" {
		t.Fatalf("install jdk failed: %+v", got)
	}
	if output := s.Commands()["java"]; output == "" {
		t.Fatal("java command should be unlocked")
	}
	if _, err := os.Stat(filepath.Join(root, "opt", "dev-env", "openjdk-21", ".installed")); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "profile.d", "jdk.sh")); err != nil {
		t.Fatalf("config missing: %v", err)
	}

	job, err = s.Submit("mysql-8.4", "install", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, s, job.ID); got.Status != "succeeded" {
		t.Fatalf("install mysql failed: %+v", got)
	}
	data, err := os.ReadFile(filepath.Join(root, "etc", "os-firewall", "ports.json"))
	if err != nil {
		t.Fatalf("ports file missing: %v", err)
	}
	var ports []portEntry
	if err := json.Unmarshal(data, &ports); err != nil {
		t.Fatal(err)
	}
	found3306 := false
	for _, p := range ports {
		if p.Port == 3306 && p.Address == "127.0.0.1" {
			found3306 = true
		}
	}
	if !found3306 {
		t.Fatalf("expected loopback 3306 in ports.json: %s", string(data))
	}

	job, err = s.Submit("mysql-8.4", "uninstall", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, s, job.ID); got.Status != "succeeded" {
		t.Fatalf("uninstall mysql failed: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "var", "lib", "mysql")); err != nil {
		t.Fatalf("mysql data directory should be preserved: %v", err)
	}
	if _, ok := s.Commands()["mysql"]; ok {
		t.Fatal("mysql command should be removed after uninstall")
	}
}

func TestDependencyConflictAndBundle(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.Submit("maven", "install", false); err == nil {
		t.Fatal("maven should require a JDK")
	}
	job, err := s.Submit("core-bundle", "bundle", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, s, job.ID); got.Status != "succeeded" {
		t.Fatalf("bundle failed: %+v", got)
	}
	for _, id := range CoreBundle() {
		installed, err := s.installed()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := installed[id]; !ok {
			t.Fatalf("bundle did not install %s", id)
		}
	}
	if _, err := s.Submit("mariadb-10.11", "install", false); err == nil {
		t.Fatal("mariadb should conflict with installed mysql")
	}
}
