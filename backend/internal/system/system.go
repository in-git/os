package system

import (
	"os-backend/internal/common"
	"os-backend/internal/fs"
)

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	Hostname  = "linux-node-01"
	simOS     = "Ubuntu 24.04 LTS"
	simKernel = "6.8.0-generic"
	simUser   = "dev"
	Home      = "/home/dev"
)

var serverStartedAt = time.Now()

type SystemInfo struct {
	Hostname    string `json:"hostname"`
	OS          string `json:"os"`
	Kernel      string `json:"kernel"`
	Arch        string `json:"arch"`
	User        string `json:"user"`
	Home        string `json:"home"`
	Uptime      int64  `json:"uptime"`
	MemoryTotal int64  `json:"memoryTotal"`
	MemoryFree  int64  `json:"memoryFree"`
	RootLabel   string `json:"rootLabel"`
}

type TerminalExecRequest struct {
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
}

type TerminalExecResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
	Cwd      string `json:"cwd"`
}

type EnvCommandProvider interface {
	Commands() map[string]string
	ServiceStates() map[string]string
}

func collectEnvInfo(providers []EnvCommandProvider) (map[string]string, map[string]string) {
	commands := map[string]string{}
	states := map[string]string{}
	for _, p := range providers {
		if p == nil {
			continue
		}
		for k, v := range p.Commands() {
			commands[k] = v
		}
		for k, v := range p.ServiceStates() {
			states[k] = v
		}
	}
	return commands, states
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
			Arch:        runtime.GOARCH,
			User:        simUser,
			Home:        Home,
			Uptime:      int64(time.Since(serverStartedAt).Seconds()),
			MemoryTotal: 16 << 30,
			MemoryFree:  9 << 30,
			RootLabel:   "/",
		}, nil
	}))

	mux.HandleFunc("POST /api/terminal/exec", wrap("terminal", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body TerminalExecRequest
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return Exec(fsSvc, body.Command, body.Cwd, env...), nil
	}))
}

func tokenizeCommand(line string) []string {
	var tokens []string
	var current strings.Builder
	var quote rune
	for _, ch := range line {
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				current.WriteRune(ch)
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case ' ', '\t', '\n':
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func terminalPath(cwd, target string) string {
	if target == "" || target == "~" {
		return Home
	}
	if strings.HasPrefix(target, "/") {
		return common.NormalizeVirtualPath(target)
	}
	return common.NormalizeVirtualPath(path.Join(cwd, target))
}

func terminalFail(cwd, msg string) TerminalExecResponse {
	return TerminalExecResponse{Stderr: msg, ExitCode: 1, Cwd: cwd}
}

func terminalOk(cwd, stdout string) TerminalExecResponse {
	return TerminalExecResponse{Stdout: stdout, Cwd: cwd}
}

func Exec(svc *fs.FsService, rawCommand, cwdInput string, env ...EnvCommandProvider) TerminalExecResponse {
	cwd := common.NormalizeVirtualPath(cwdInput)
	if cwd == "" || cwd == "/" && cwdInput == "" {
		cwd = Home
	}
	trimmed := strings.TrimSpace(rawCommand)
	if trimmed == "" {
		return terminalOk(cwd, "")
	}
	tokens := tokenizeCommand(trimmed)
	cmd, args := tokens[0], tokens[1:]
	envCommands, envStates := collectEnvInfo(env)

	switch cmd {
	case "pwd":
		return terminalOk(cwd, cwd)
	case "whoami":
		return terminalOk(cwd, simUser)
	case "hostname":
		return terminalOk(cwd, Hostname)
	case "uname":
		if containsArg(args, "-a") {
			return terminalOk(cwd, "Linux "+Hostname+" "+simKernel+" #42-Ubuntu SMP x86_64 GNU/Linux")
		}
		return terminalOk(cwd, "Linux")
	case "date":
		return terminalOk(cwd, time.Now().Format("2006-01-02 15:04:05"))
	case "echo":
		return terminalOk(cwd, strings.Join(args, " "))
	case "help":
		lines := []string{
			"可用命令: ls, cd, pwd, cat, head, tail, mkdir, touch, rm, cp, mv, echo, find, grep, stat, uname, whoami, hostname, date, df, free, clear, systemctl",
		}
		if len(envCommands) > 0 {
			names := make([]string, 0, len(envCommands))
			for name := range envCommands {
				names = append(names, name)
			}
			sort.Strings(names)
			lines = append(lines, "已安装开发工具命令: "+strings.Join(names, ", ")+" (使用 -version 查看版本)")
		} else {
			lines = append(lines, "尚未安装开发工具，可在桌面「软件中心」安装 Java / Node.js / MySQL / Nginx 等")
		}
		return terminalOk(cwd, strings.Join(lines, "\n"))
	case "df":
		return terminalOk(cwd, strings.Join([]string{
			"Filesystem      Size  Used Avail Use% Mounted on",
			"/dev/vda1        80G   24G   56G  30% /",
			"/dev/vdb1       200G   62G  138G  31% /home",
			"tmpfs           7.8G  128M  7.7G   2% /tmp",
		}, "\n"))
	case "free":
		return terminalOk(cwd, strings.Join([]string{
			"              total        used        free      shared  buff/cache   available",
			"Mem:           16Gi       4.2Gi       8.9Gi       240Mi       2.9Gi        11Gi",
			"Swap:         4.0Gi          0B       4.0Gi",
		}, "\n"))
	case "cd":
		next := terminalPath(cwd, firstPositional(args))
		info, err := svc.Stat(next)
		if err != nil {
			return terminalFail(cwd, "cd: "+firstPositional(args)+": "+err.Error())
		}
		if info.Type != "directory" {
			return terminalFail(cwd, "cd: "+firstPositional(args)+": 不是目录")
		}
		return terminalOk(next, "")
	case "ls":
		return terminalList(svc, cwd, args)
	case "cat", "head", "tail":
		return terminalRead(svc, cwd, cmd, args)
	case "mkdir":
		return terminalMkdir(svc, cwd, args)
	case "touch":
		return terminalTouch(svc, cwd, args)
	case "rm":
		return terminalRemove(svc, cwd, args)
	case "cp", "mv":
		return terminalCopyMove(svc, cwd, cmd, args)
	case "stat":
		if len(args) == 0 {
			return terminalFail(cwd, "stat: 缺少目标路径")
		}
		target := terminalPath(cwd, args[0])
		info, err := svc.Stat(target)
		if err != nil {
			return terminalFail(cwd, "stat: "+err.Error())
		}
		return terminalOk(cwd, strings.Join([]string{
			"  Path: " + info.Path,
			"  Type: " + info.Type,
			"  Size: " + strconv.FormatInt(info.Size, 10) + " bytes",
			"  Mode: " + info.Mode + " (" + info.Owner + ":" + info.Group + ")",
			"Modify: " + info.ModifiedAt,
		}, "\n"))
	case "find":
		return terminalFind(svc, cwd, args)
	case "grep":
		return terminalGrep(svc, cwd, args)
	case "systemctl":
		return terminalSystemctl(cwd, args, envStates)
	default:
		if output, ok := envCommands[cmd]; ok {
			return terminalOk(cwd, output)
		}
		return TerminalExecResponse{Stderr: cmd + ": 未找到命令", ExitCode: 127, Cwd: cwd}
	}
}

func terminalSystemctl(cwd string, args []string, states map[string]string) TerminalExecResponse {
	if len(args) == 0 {
		rows := []string{"UNIT                LOAD   ACTIVE   SUB    DESCRIPTION"}
		for name, state := range states {
			active, sub := "inactive", "dead"
			if state == "running" {
				active, sub = "active", "running"
			} else if state == "installed" {
				active, sub = "inactive", "exited"
			}
			rows = append(rows, fmt.Sprintf("%-20s loaded %-8s %-6s -", name+" .service", active, sub))
		}
		return terminalOk(cwd, strings.Join(rows, "\n"))
	}
	sub, target := args[0], ""
	if len(args) > 1 {
		target = strings.TrimSuffix(args[1], ".service")
	}
	switch sub {
	case "status":
		if target == "" {
			return terminalFail(cwd, "systemctl status: 缺少服务名")
		}
		state, ok := states[target]
		if !ok {
			return terminalFail(cwd, "Unit "+target+" could not be found.")
		}
		if state == "running" {
			return terminalOk(cwd, fmt.Sprintf("● %s.service - %s\n     Loaded: loaded (/etc/systemd/system/%s.service)\n     Active: active (running)", target, target, target))
		}
		return terminalOk(cwd, fmt.Sprintf("○ %s.service - %s\n     Loaded: loaded (/etc/systemd/system/%s.service)\n     Active: inactive (dead)", target, target, target))
	case "start", "stop", "restart", "enable", "disable":
		if target == "" {
			return terminalFail(cwd, "systemctl "+sub+": 缺少服务名")
		}
		if _, ok := states[target]; !ok {
			return terminalFail(cwd, "Unit "+target+" could not be found.")
		}
		return terminalFail(cwd, "systemctl "+sub+": 请在桌面「软件中心」管理开发环境服务")
	default:
		return terminalFail(cwd, "systemctl: 不支持的参数 "+sub)
	}
}

func containsArg(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func firstPositional(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func positionalArgs(args []string) []string {
	var out []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}
	return out
}

func terminalList(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	flags := ""
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags += strings.TrimPrefix(a, "-")
		}
	}
	showAll := strings.Contains(flags, "a")
	longFmt := strings.Contains(flags, "l")
	target := terminalPath(cwd, firstPositional(args))
	listed, err := svc.List(target)
	if err != nil {
		return terminalFail(cwd, "ls: "+err.Error())
	}
	entries := listed.Entries
	if !showAll {
		filtered := entries[:0]
		for _, e := range entries {
			if !strings.HasPrefix(e.Name, ".") {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	if !longFmt {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name)
		}
		return terminalOk(cwd, strings.Join(names, "  "))
	}
	rows := make([]string, 0, len(entries))
	for _, e := range entries {
		typeChar := "-"
		if e.Type == "directory" {
			typeChar = "d"
		} else if e.Type == "symlink" {
			typeChar = "l"
		}
		mtime := e.ModifiedAt
		if len(mtime) >= 16 {
			mtime = strings.ReplaceAll(mtime[:16], "T", " ")
		}
		rows = append(rows, fmt.Sprintf("%s %s %s %s %8d %s %s",
			typeChar, e.Mode, e.Owner, e.Group, e.Size, mtime, e.Name))
	}
	return terminalOk(cwd, strings.Join(rows, "\n"))
}

func terminalRead(svc *fs.FsService, cwd, cmd string, args []string) TerminalExecResponse {
	targetArg := firstPositional(args)
	if targetArg == "" {
		return terminalFail(cwd, cmd+": 缺少文件路径")
	}
	target := terminalPath(cwd, targetArg)
	res, err := svc.Read(target)
	if err != nil {
		return terminalFail(cwd, cmd+": "+targetArg+": "+err.Error())
	}
	if cmd == "cat" {
		text := res.Content
		if len(text) > 16000 {
			text = text[:16000]
		}
		return terminalOk(cwd, text)
	}
	lines := strings.Split(res.Content, "\n")
	if cmd == "head" && len(lines) > 10 {
		lines = lines[:10]
	}
	if cmd == "tail" && len(lines) > 10 {
		lines = lines[len(lines)-10:]
	}
	return terminalOk(cwd, strings.Join(lines, "\n"))
}

func terminalMkdir(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	targets := positionalArgs(args)
	if len(targets) == 0 {
		return terminalFail(cwd, "mkdir: 缺少目录名")
	}
	recursive := strings.Contains(strings.Join(args, ""), "p")
	for _, t := range targets {
		vp := terminalPath(cwd, t)
		if recursive {
			cur := ""
			for _, part := range strings.Split(strings.Trim(vp, "/"), "/") {
				if part == "" {
					continue
				}
				next := path.Join(cur, part)
				if _, err := svc.Stat(next); errors.Is(err, os.ErrNotExist) {
					if _, err := svc.Mkdir(cur, part); err != nil {
						return terminalFail(cwd, "mkdir: "+t+": "+err.Error())
					}
				} else if err != nil {
					return terminalFail(cwd, "mkdir: "+t+": "+err.Error())
				}
				cur = next
			}
			continue
		}
		parent, name := path.Split(vp)
		if _, err := svc.Mkdir(strings.TrimSuffix(parent, "/"), name); err != nil {
			return terminalFail(cwd, "mkdir: "+t+": "+err.Error())
		}
	}
	return terminalOk(cwd, "")
}

func terminalTouch(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	targets := positionalArgs(args)
	if len(targets) == 0 {
		return terminalFail(cwd, "touch: 缺少文件名")
	}
	for _, t := range targets {
		vp := terminalPath(cwd, t)
		if _, err := svc.Stat(vp); err == nil {
			continue
		}
		parent, name := path.Split(vp)
		if _, err := svc.Touch(strings.TrimSuffix(parent, "/"), name, ""); err != nil {
			return terminalFail(cwd, "touch: "+t+": "+err.Error())
		}
	}
	return terminalOk(cwd, "")
}

func terminalRemove(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	flagStr := ""
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flagStr += strings.TrimPrefix(a, "-")
		}
	}
	recursive := strings.ContainsAny(flagStr, "rR")
	targets := positionalArgs(args)
	if len(targets) == 0 {
		return terminalFail(cwd, "rm: 缺少目标路径")
	}
	for _, t := range targets {
		vp := terminalPath(cwd, t)
		if vp == "/" {
			return terminalFail(cwd, "rm: 不能删除根目录")
		}
		info, err := svc.Stat(vp)
		if err != nil {
			return terminalFail(cwd, "rm: "+t+": "+err.Error())
		}
		if info.Type == "directory" && !recursive {
			return terminalFail(cwd, "rm: "+t+": 是目录，请使用 -r")
		}
		if _, err := svc.Remove([]string{vp}); err != nil {
			return terminalFail(cwd, "rm: "+t+": "+err.Error())
		}
	}
	return terminalOk(cwd, "")
}

func terminalCopyMove(svc *fs.FsService, cwd, cmd string, args []string) TerminalExecResponse {
	targets := positionalArgs(args)
	if len(targets) < 2 {
		return terminalFail(cwd, cmd+": 需要源路径与目标路径")
	}
	srcArg, dstArg := targets[0], targets[1]
	srcV := terminalPath(cwd, srcArg)
	dstV := terminalPath(cwd, dstArg)
	if srcV == "/" {
		return terminalFail(cwd, cmd+": 不能操作根目录")
	}
	dstInfo, err := svc.Stat(dstV)
	dstIsDir := err == nil && dstInfo.Type == "directory"
	if dstIsDir {
		if cmd == "mv" {
			_, err = svc.Move([]string{srcV}, dstV)
		} else {
			_, err = svc.Copy([]string{srcV}, dstV)
		}
		if err != nil {
			return terminalFail(cwd, cmd+": "+err.Error())
		}
		return terminalOk(cwd, "")
	}
	dstParent := path.Dir(dstV)
	dstBase := path.Base(dstV)
	if cmd == "mv" && dstParent == path.Dir(srcV) {
		if _, err := svc.Rename(srcV, dstBase); err != nil {
			return terminalFail(cwd, cmd+": "+err.Error())
		}
		return terminalOk(cwd, "")
	}
	if cmd == "mv" {
		if _, err := svc.Move([]string{srcV}, dstParent); err != nil {
			return terminalFail(cwd, cmd+": "+err.Error())
		}
		moved := path.Join(dstParent, path.Base(srcV))
		if moved != dstV {
			if _, err := svc.Rename(moved, dstBase); err != nil {
				return terminalFail(cwd, cmd+": "+err.Error())
			}
		}
		return terminalOk(cwd, "")
	}
	copied, err := svc.Copy([]string{srcV}, dstParent)
	if err != nil {
		return terminalFail(cwd, cmd+": "+err.Error())
	}
	if len(copied.Entries) > 0 && copied.Entries[0].Name != dstBase {
		if _, err := svc.Rename(copied.Entries[0].Path, dstBase); err != nil {
			return terminalFail(cwd, cmd+": "+err.Error())
		}
	}
	return terminalOk(cwd, "")
}

func terminalFind(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	baseArg := firstPositional(args)
	baseV := terminalPath(cwd, baseArg)
	if _, err := svc.Stat(baseV); err != nil {
		return terminalFail(cwd, "find: "+err.Error())
	}
	found := make([]string, 0, 60)
	var walk func(dirV string)
	walk = func(dirV string) {
		if len(found) >= 60 {
			return
		}
		listed, err := svc.List(dirV)
		if err != nil {
			return
		}
		for _, e := range listed.Entries {
			found = append(found, e.Path)
			if len(found) >= 60 {
				return
			}
			if e.Type == "directory" {
				walk(e.Path)
			}
		}
	}
	walk(baseV)
	sort.Strings(found)
	return terminalOk(cwd, strings.Join(found, "\n"))
}

func terminalGrep(svc *fs.FsService, cwd string, args []string) TerminalExecResponse {
	if len(args) < 2 {
		return terminalFail(cwd, "grep: 用法 grep <关键词> <文件>")
	}
	pattern, fileArg := args[0], args[1]
	res, err := svc.Read(terminalPath(cwd, fileArg))
	if err != nil {
		return terminalFail(cwd, "grep: "+err.Error())
	}
	var matched []string
	for idx, line := range strings.Split(res.Content, "\n") {
		if strings.Contains(line, pattern) {
			matched = append(matched, fmt.Sprintf("%d: %s", idx+1, line))
		}
	}
	return TerminalExecResponse{Stdout: strings.Join(matched, "\n"), ExitCode: 0, Cwd: cwd}
}

func wrap(action string, fn common.Handler) http.HandlerFunc {
	return common.Wrap(action, fn, nil)
}
