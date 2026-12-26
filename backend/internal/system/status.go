package system

import (
	"fmt"
	"math"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

	"os-backend/internal/common"
	"os-backend/internal/fs"
)

const (
	memTotalBytes  = 16 << 30
	memUsedBytes   = 4 << 30
	memFreeBytes   = 9 << 30
	memCacheBytes  = 3 << 30
	swapTotalBytes = 4 << 30
	cpuCores       = 8
)

type DiskMount struct {
	Device string `json:"device"`
	Path   string `json:"path"`
	FsType string `json:"fsType"`
	Total  int64  `json:"total"`
	Used   int64  `json:"used"`
	Free   int64  `json:"free"`
	Usage  int    `json:"usage"`
}

type HostStatus struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Kernel   string `json:"kernel"`
	Arch     string `json:"arch"`
	User     string `json:"user"`
	Home     string `json:"home"`
	Uptime   int64  `json:"uptime"`
}

type CPUStatus struct {
	Model  string  `json:"model"`
	Cores  int     `json:"cores"`
	Usage  float64 `json:"usage"`
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

type MemoryStatus struct {
	Total     int64   `json:"total"`
	Used      int64   `json:"used"`
	Free      int64   `json:"free"`
	Cached    int64   `json:"cached"`
	Available int64   `json:"available"`
	Usage     float64 `json:"usage"`
}

type SwapStatus struct {
	Total int64   `json:"total"`
	Used  int64   `json:"used"`
	Usage float64 `json:"usage"`
}

type NetInterfaceStatus struct {
	Name    string  `json:"name"`
	Address string  `json:"address"`
	State   string  `json:"state"`
	RxBytes int64   `json:"rxBytes"`
	TxBytes int64   `json:"txBytes"`
	RxSpeed float64 `json:"rxSpeed"`
	TxSpeed float64 `json:"txSpeed"`
}

type NetworkStatus struct {
	Connected  bool                 `json:"connected"`
	Interfaces []NetInterfaceStatus `json:"interfaces"`
}

type ServiceStatus struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	State       string `json:"state"`
	Category    string `json:"category"`
}

type ProcessStatus struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	User   string  `json:"user"`
	CPU    float64 `json:"cpu"`
	Memory int64   `json:"memory"`
	State  string  `json:"state"`
}

type HealthCheck struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	LatencyMs int64  `json:"latencyMs"`
}

type SystemStatus struct {
	Status    string          `json:"status"`
	UpdatedAt string          `json:"updatedAt"`
	Host      HostStatus      `json:"host"`
	CPU       CPUStatus       `json:"cpu"`
	Memory    MemoryStatus    `json:"memory"`
	Swap      SwapStatus      `json:"swap"`
	Disks     []DiskMount     `json:"disks"`
	Network   NetworkStatus   `json:"network"`
	Services  []ServiceStatus `json:"services"`
	Processes []ProcessStatus `json:"processes"`
	Checks    []HealthCheck   `json:"checks"`
}

func uptimeSeconds() int64 {
	return int64(time.Since(serverStartedAt).Seconds())
}

func runtimeArch() string {
	return runtime.GOARCH
}

func diskMountList() []DiskMount {
	specs := []struct {
		device, path, fsType string
		total, used          int64
	}{
		{"/dev/vda1", "/", "ext4", 80 << 30, 24 << 30},
		{"/dev/vdb1", "/home", "ext4", 200 << 30, 62 << 30},
		{"tmpfs", "/tmp", "tmpfs", 7987 << 20, 128 << 20},
	}
	out := make([]DiskMount, 0, len(specs))
	for _, s := range specs {
		out = append(out, DiskMount{
			Device: s.device,
			Path:   s.path,
			FsType: s.fsType,
			Total:  s.total,
			Used:   s.used,
			Free:   s.total - s.used,
			Usage:  int(math.Round(float64(s.used) * 100 / float64(s.total))),
		})
	}
	return out
}

func formatDfSize(b int64) string {
	if b >= 1<<30 {
		if b%(1<<30) == 0 {
			return fmt.Sprintf("%dG", b>>30)
		}
		return fmt.Sprintf("%.1fG", float64(b)/float64(1<<30))
	}
	if b >= 1<<20 {
		mb := float64(b) / float64(1<<20)
		if mb >= 10 {
			return fmt.Sprintf("%.0fM", mb)
		}
		return fmt.Sprintf("%.1fM", mb)
	}
	return fmt.Sprintf("%dK", b>>10)
}

func dfOutput() string {
	rows := []string{"Filesystem      Size  Used Avail Use% Mounted on"}
	for _, m := range diskMountList() {
		rows = append(rows, fmt.Sprintf("%-15s %5s %5s %5s %4d%% %s",
			m.Device, formatDfSize(m.Total), formatDfSize(m.Used), formatDfSize(m.Free), m.Usage, m.Path))
	}
	return strings.Join(rows, "\n")
}

func freeOutput() string {
	return strings.Join([]string{
		"              total        used        free      shared  buff/cache   available",
		fmt.Sprintf("Mem:         %5s %10s %10s %8s %10s %9s", "16Gi", "4.0Gi", "9.0Gi", "240Mi", "3.0Gi", "12Gi"),
		"Swap:         4.0Gi          0B       4.0Gi",
	}, "\n")
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func smoothWave(now time.Time, base, amp, periodSec float64) float64 {
	sec := float64(now.UnixNano()) / float64(time.Second)
	return base + amp*math.Sin(sec/periodSec) + amp*0.35*math.Sin(sec/(periodSec*0.41))
}

func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func collectServices(envStates map[string]string) []ServiceStatus {
	core := []ServiceStatus{
		{Name: "os-backend", Description: "系统管理后端", State: "running", Category: "core"},
		{Name: "sshd", Description: "SSH 远程访问", State: "running", Category: "core"},
		{Name: "firewalld", Description: "防火墙守护进程", State: "running", Category: "core"},
		{Name: "cron", Description: "定时任务", State: "running", Category: "core"},
	}
	known := map[string]bool{}
	for _, s := range core {
		known[s.Name] = true
	}
	names := make([]string, 0, len(envStates))
	for name := range envStates {
		if !known[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		state := envStates[name]
		if state != "running" && state != "installed" && state != "stopped" {
			state = "stopped"
		}
		core = append(core, ServiceStatus{
			Name:        name,
			Description: name + " 服务",
			State:       state,
			Category:    "environment",
		})
	}
	return core
}

func collectProcesses(now time.Time, envStates map[string]string, cpuUsage float64) []ProcessStatus {
	processes := []ProcessStatus{
		{PID: 1, Name: "systemd", User: "root", CPU: 0.2, Memory: 12 << 20, State: "sleeping"},
		{PID: 412, Name: "os-backend", User: "dev", CPU: round1(0.9 + cpuUsage*0.04), Memory: 48 << 20, State: "running"},
		{PID: 745, Name: "sshd", User: "root", CPU: 0.1, Memory: 9 << 20, State: "sleeping"},
		{PID: 760, Name: "cron", User: "root", CPU: 0.0, Memory: 6 << 20, State: "sleeping"},
	}
	memByService := map[string]int64{
		"nginx":  18 << 20,
		"mysql":  412 << 20,
		"redis":  64 << 20,
		"java":   512 << 20,
		"nodejs": 186 << 20,
		"node":   186 << 20,
	}
	pid := 900
	names := make([]string, 0, len(envStates))
	for name, state := range envStates {
		if state == "running" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		pid += 47
		mem, ok := memByService[name]
		if !ok {
			mem = 32 << 20
		}
		processes = append(processes, ProcessStatus{
			PID:    pid,
			Name:   name,
			User:   "dev",
			CPU:    round1(clamp(smoothWave(now.Add(time.Duration(pid)*time.Second), 1.6, 0.9, 23), 0.1, 8)),
			Memory: mem,
			State:  "running",
		})
	}
	sort.Slice(processes, func(i, j int) bool {
		if processes[i].CPU == processes[j].CPU {
			return processes[i].Memory > processes[j].Memory
		}
		return processes[i].CPU > processes[j].CPU
	})
	return processes
}

func collectNetwork(now time.Time, uptime int64) NetworkStatus {
	wave := math.Sin(float64(now.UnixNano()) / float64(19*time.Second))
	ethRxRate := 1840 + wave*520
	ethTxRate := 620 + wave*180
	loRate := 96 + math.Abs(wave)*48
	return NetworkStatus{
		Connected: true,
		Interfaces: []NetInterfaceStatus{
			{
				Name:    "eth0",
				Address: "192.168.1.42/24",
				State:   "up",
				RxBytes: int64(float64(uptime) * ethRxRate),
				TxBytes: int64(float64(uptime) * ethTxRate),
				RxSpeed: round1(ethRxRate / 1024),
				TxSpeed: round1(ethTxRate / 1024),
			},
			{
				Name:    "lo",
				Address: "127.0.0.1/8",
				State:   "up",
				RxBytes: int64(float64(uptime) * loRate),
				TxBytes: int64(float64(uptime) * loRate),
				RxSpeed: round1(loRate / 1024),
				TxSpeed: round1(loRate / 1024),
			},
		},
	}
}

func CollectStatus(svc *fs.FsService, env ...EnvCommandProvider) SystemStatus {
	started := time.Now()
	now := time.Now().UTC()
	uptime := uptimeSeconds()
	_, envStates := collectEnvInfo(env)
	disks := diskMountList()

	cpuUsage := round1(clamp(smoothWave(now, 21, 6, 37), 3, 95))
	load1 := round1(0.35 + cpuUsage/60)
	memUsage := round1(float64(memUsedBytes) * 100 / float64(memTotalBytes))
	available := int64(memFreeBytes + memCacheBytes)
	services := collectServices(envStates)

	checks := []HealthCheck{
		{Name: "后端接口", Status: "ok", Detail: "API 正常响应"},
	}
	fsStart := time.Now()
	_, fsErr := svc.Stat("/")
	fsLatency := time.Since(fsStart).Milliseconds()
	if fsErr != nil {
		checks = append(checks, HealthCheck{Name: "虚拟文件系统", Status: "error", Detail: "根目录访问失败", LatencyMs: fsLatency})
	} else {
		checks = append(checks, HealthCheck{Name: "虚拟文件系统", Status: "ok", Detail: "根目录可访问", LatencyMs: fsLatency})
	}

	stoppedCore := 0
	for _, s := range services {
		if s.Category == "core" && s.State != "running" {
			stoppedCore++
		}
	}
	coreStatus, coreDetail := "ok", "核心服务全部运行中"
	if stoppedCore > 0 {
		coreStatus, coreDetail = "warning", fmt.Sprintf("%d 个核心服务未运行", stoppedCore)
	}
	checks = append(checks, HealthCheck{Name: "核心服务", Status: coreStatus, Detail: coreDetail})

	memStatus, memDetail := "ok", fmt.Sprintf("已用 %.1f%%", memUsage)
	if memUsage >= 85 {
		memStatus = "warning"
	}
	checks = append(checks, HealthCheck{Name: "内存容量", Status: memStatus, Detail: memDetail})

	peak := disks[0]
	for _, d := range disks {
		if d.Usage > peak.Usage {
			peak = d
		}
	}
	diskStatus, diskDetail := "ok", fmt.Sprintf("最高挂载点 %s 已用 %d%%", peak.Path, peak.Usage)
	if peak.Usage >= 85 {
		diskStatus = "warning"
	}
	checks = append(checks, HealthCheck{Name: "存储空间", Status: diskStatus, Detail: diskDetail})

	overall := "healthy"
	for _, c := range checks {
		if c.Status == "error" {
			overall = "critical"
			break
		}
		if c.Status == "warning" {
			overall = "warning"
		}
	}

	apiLatency := time.Since(started).Milliseconds()
	if apiLatency < 1 {
		apiLatency = 1
	}
	checks[0].LatencyMs = apiLatency

	return SystemStatus{
		Status:    overall,
		UpdatedAt: now.Format(time.RFC3339),
		Host: HostStatus{
			Hostname: Hostname,
			OS:       simOS,
			Kernel:   simKernel,
			Arch:     runtimeArch(),
			User:     simUser,
			Home:     Home,
			Uptime:   uptime,
		},
		CPU: CPUStatus{
			Model:  "Intel Core i7-13700 @ 2.10GHz",
			Cores:  cpuCores,
			Usage:  cpuUsage,
			Load1:  load1,
			Load5:  round1(load1 * 0.84),
			Load15: round1(load1 * 0.71),
		},
		Memory: MemoryStatus{
			Total:     memTotalBytes,
			Used:      memUsedBytes,
			Free:      memFreeBytes,
			Cached:    memCacheBytes,
			Available: available,
			Usage:     memUsage,
		},
		Swap: SwapStatus{
			Total: swapTotalBytes,
			Used:  0,
			Usage: 0,
		},
		Disks:     disks,
		Network:   collectNetwork(now, uptime),
		Services:  services,
		Processes: collectProcesses(now, envStates, cpuUsage),
		Checks:    checks,
	}
}

func Register(mux *http.ServeMux, fsSvc *fs.FsService, env ...EnvCommandProvider) {
	mux.HandleFunc("GET /api/system/ping", wrap("ping", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return map[string]string{
			"status":    "connected",
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		}, nil
	}))

	mux.HandleFunc("GET /api/system/info", wrap("info", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return SystemInfo{
			Hostname:    Hostname,
			OS:          simOS,
			Kernel:      simKernel,
			Arch:        runtimeArch(),
			User:        simUser,
			Home:        Home,
			Uptime:      uptimeSeconds(),
			MemoryTotal: memTotalBytes,
			MemoryFree:  memFreeBytes,
			RootLabel:   "/",
		}, nil
	}))

	mux.HandleFunc("GET /api/system/status", wrap("status", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return CollectStatus(fsSvc, env...), nil
	}))

	mux.HandleFunc("POST /api/terminal/exec", wrap("terminal", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body TerminalExecRequest
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return Exec(fsSvc, body.Command, body.Cwd, env...), nil
	}))
}
