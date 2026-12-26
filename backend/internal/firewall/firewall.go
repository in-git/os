package firewall

import (
	"os-backend/internal/common"
	"os-backend/internal/auth"
)


import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	firewallTable     = "inet os_firewall"
	firewallComment   = "osfw:"
	firewallMaxRules  = 200
	firewallMaxAddr   = 20
	defaultInputDrop  = "drop"
	defaultOutputPass = "accept"
)

var firewallCommentChars = regexp.MustCompile(`^[\p{Han}a-zA-Z0-9 _.-]*$`)

var sensitivePorts = map[int]string{
	22: "SSH", 3389: "远程桌面", 3306: "MySQL", 5432: "PostgreSQL",
	6379: "Redis", 27017: "MongoDB", 9200: "Elasticsearch",
}

type FirewallRule struct {
	ID        string   `json:"id"`
	Direction string   `json:"direction"`
	Port      int      `json:"port"`
	PortEnd   int      `json:"portEnd"`
	Protocol  string   `json:"protocol"`
	Action    string   `json:"action"`
	Addresses []string `json:"addresses"`
	Comment   string   `json:"comment"`
	Enabled   bool     `json:"enabled"`
	Priority  int      `json:"priority"`
	Builtin   bool     `json:"builtin"`
	UpdatedAt string   `json:"updatedAt"`
}

type ListeningPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Process  string `json:"process"`
	State    string `json:"state"`
	Exposed  bool   `json:"exposed"`
}

type FirewallStatus struct {
	Mode          string `json:"mode"`
	Host          string `json:"host"`
	DefaultInput  string `json:"defaultInput"`
	DefaultOutput string `json:"defaultOutput"`
	RuleCount     int    `json:"ruleCount"`
	PortCount     int    `json:"portCount"`
	CanApply      bool   `json:"canApply"`
	Version       int    `json:"version"`
	UpdatedAt     string `json:"updatedAt"`
}

type FirewallChange struct {
	ID        int64          `json:"id"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	Target    string         `json:"target"`
	Status    int            `json:"status"`
	Error     string         `json:"error"`
	CreatedAt string         `json:"createdAt"`
	Before    []FirewallRule `json:"before,omitempty"`
	After     []FirewallRule `json:"after,omitempty"`
}

type FirewallSnapshot struct {
	Status FirewallStatus  `json:"status"`
	Rules  []FirewallRule  `json:"rules"`
	Ports  []ListeningPort `json:"ports"`
}

type FirewallProvider interface {
	Name() string
	Host() string
	Apply(rules []FirewallRule, inputPolicy, outputPolicy string) error
	Ports(rules []FirewallRule) ([]ListeningPort, error)
	Close() error
}

type FirewallService struct {
	mu           sync.Mutex
	db           *sql.DB
	provider     FirewallProvider
	root         string
	writeLimit   *common.RateLimiter
	adminPorts   []int
	rules        []FirewallRule
	inputPolicy  string
	outputPolicy string
	version      int
	updatedAt    string
}

func firewallNow() string { return time.Now().UTC().Format(time.RFC3339) }

func parseAdminPorts(extra string, servicePort string) []int {
	seen := map[int]bool{}
	for _, raw := range strings.Split(extra+","+servicePort, ",") {
		p, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && p >= 1 && p <= 65535 {
			seen[p] = true
		}
	}
	seen[22] = true
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}

func NewFirewallService(root, dataDir, servicePort string) (*FirewallService, error) {
	dbPath := envOrDefault("OS_FIREWALL_DB", filepath.Join(dataDir, "firewall.db"))
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS firewall_rules (
		id TEXT PRIMARY KEY,
		direction TEXT NOT NULL,
		port INTEGER NOT NULL,
		port_end INTEGER NOT NULL,
		protocol TEXT NOT NULL,
		action TEXT NOT NULL,
		addresses TEXT NOT NULL DEFAULT '[]',
		comment TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		priority INTEGER NOT NULL DEFAULT 100,
		builtin INTEGER NOT NULL DEFAULT 0,
		updated_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS firewall_changes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		before_json TEXT NOT NULL DEFAULT '[]',
		after_json TEXT NOT NULL DEFAULT '[]',
		status INTEGER NOT NULL,
		error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}

	backend := envOrDefault("FIREWALL_BACKEND", "auto")
	adminPorts := parseAdminPorts(os.Getenv("OS_FIREWALL_ADMIN_PORTS"), servicePort)
	svc := &FirewallService{
		db:           db,
		root:         root,
		writeLimit:   common.NewRateLimiter(30, time.Minute, time.Minute),
		adminPorts:   adminPorts,
		inputPolicy:  defaultInputDrop,
		outputPolicy: defaultOutputPass,
		updatedAt:    firewallNow(),
	}
	svc.provider, err = createFirewallProvider(backend, root, servicePort)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := svc.load(); err != nil {
		svc.provider.Close()
		db.Close()
		return nil, err
	}
	return svc, nil
}

func createFirewallProvider(backend, root, servicePort string) (FirewallProvider, error) {
	sshHost := strings.TrimSpace(os.Getenv("OS_SSH_HOST"))
	switch backend {
	case "disabled":
		return &disabledFirewallProvider{}, nil
	case "simulate":
		return &simulatedFirewallProvider{root: root}, nil
	case "nftables", "ssh", "auto":
		if sshHost != "" && backend != "simulate" {
			return newSSHNftProvider(sshHost)
		}
		if backend == "nftables" || backend == "ssh" {
			return nil, fmt.Errorf("未配置 OS_SSH_HOST，无法连接远程 Linux")
		}
		return &simulatedFirewallProvider{root: root}, nil
	default:
		return nil, fmt.Errorf("不支持的 FIREWALL_BACKEND: %s", backend)
	}
}

func (s *FirewallService) Close() error {
	if s == nil {
		return nil
	}
	if s.provider != nil {
		_ = s.provider.Close()
	}
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *FirewallService) load() error {
	rows, err := s.db.Query(`SELECT id, direction, port, port_end, protocol, action, addresses, comment, enabled, priority, builtin, updated_at FROM firewall_rules ORDER BY priority, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	rules := []FirewallRule{}
	for rows.Next() {
		var r FirewallRule
		var addresses string
		var enabled, builtin int
		if err := rows.Scan(&r.ID, &r.Direction, &r.Port, &r.PortEnd, &r.Protocol, &r.Action,
			&addresses, &r.Comment, &enabled, &r.Priority, &builtin, &r.UpdatedAt); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(addresses), &r.Addresses)
		if r.Addresses == nil {
			r.Addresses = []string{}
		}
		r.Enabled = enabled != 0
		r.Builtin = builtin != 0
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(rules) == 0 {
		rules = defaultFirewallRules(s.adminPorts)
		if err := s.saveAllLocked(rules, defaultInputDrop, defaultOutputPass); err != nil {
			return err
		}
	}
	s.rules = rules
	return nil
}

func defaultFirewallRules(adminPorts []int) []FirewallRule {
	now := firewallNow()
	rules := []FirewallRule{}
	priority := 0
	for _, port := range adminPorts {
		name := "管理端口"
		if port == 22 {
			name = "SSH 管理"
		}
		rules = append(rules, FirewallRule{
			ID:        fmt.Sprintf("builtin-%d", port),
			Direction: "ingress",
			Port:      port,
			PortEnd:   port,
			Protocol:  "tcp",
			Action:    "accept",
			Addresses: []string{},
			Comment:   name,
			Enabled:   true,
			Priority:  priority,
			Builtin:   true,
			UpdatedAt: now,
		})
		priority++
	}
	return rules
}

func (s *FirewallService) saveAllLocked(rules []FirewallRule, inputPolicy, outputPolicy string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM firewall_rules`); err != nil {
		_ = tx.Rollback()
		return err
	}
	for _, r := range rules {
		addr, _ := json.Marshal(r.Addresses)
		enabled, builtin := 0, 0
		if r.Enabled {
			enabled = 1
		}
		if r.Builtin {
			builtin = 1
		}
		if _, err := tx.Exec(`INSERT INTO firewall_rules (id, direction, port, port_end, protocol, action, addresses, comment, enabled, priority, builtin, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Direction, r.Port, r.PortEnd, r.Protocol, r.Action, string(addr), r.Comment,
			enabled, r.Priority, builtin, r.UpdatedAt); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.rules = rules
	s.inputPolicy = inputPolicy
	s.outputPolicy = outputPolicy
	s.version++
	s.updatedAt = firewallNow()
	return nil
}

func (s *FirewallService) logChange(actor, action, target string, before, after []FirewallRule, status int, errMsg string) {
	beforeJSON, _ := json.Marshal(before)
	afterJSON, _ := json.Marshal(after)
	_, _ = s.db.Exec(`INSERT INTO firewall_changes (actor, action, target, before_json, after_json, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, actor, action, target, string(beforeJSON), string(afterJSON), status, errMsg, firewallNow())
}

func validateFirewallRule(r *FirewallRule) *common.ApiError {
	switch r.Direction {
	case "ingress", "egress":
	default:
		return common.NewAPIError(400, "方向无效")
	}
	switch r.Protocol {
	case "tcp", "udp":
	default:
		return common.NewAPIError(400, "协议无效")
	}
	switch r.Action {
	case "accept", "drop", "reject":
	default:
		return common.NewAPIError(400, "动作无效")
	}
	if r.Port < 1 || r.Port > 65535 {
		return common.NewAPIError(400, "起始端口需在 1-65535 之间")
	}
	if r.PortEnd == 0 {
		r.PortEnd = r.Port
	}
	if r.PortEnd < r.Port || r.PortEnd > 65535 {
		return common.NewAPIError(400, "结束端口需大于或等于起始端口且不超过 65535")
	}
	if len(r.Addresses) > firewallMaxAddr {
		return common.NewAPIError(400, "IP 地址最多 20 个")
	}
	clean := make([]string, 0, len(r.Addresses))
	for _, raw := range r.Addresses {
		addr := strings.TrimSpace(raw)
		if addr == "" {
			continue
		}
		if strings.Contains(addr, "/") {
			_, ipNet, err := net.ParseCIDR(addr)
			if err != nil {
				return common.NewAPIError(400, "IP 段格式无效: "+addr)
			}
			addr = ipNet.String()
		} else {
			ip := net.ParseIP(addr)
			if ip == nil {
				return common.NewAPIError(400, "IP 地址格式无效: "+addr)
			}
			addr = ip.String()
		}
		clean = append(clean, addr)
	}
	r.Addresses = clean
	if len(r.Comment) > 64 || !firewallCommentChars.MatchString(r.Comment) {
		return common.NewAPIError(400, "备注最多 64 字符，仅支持中英文、数字、空格及 -_.")
	}
	return nil
}

func ruleKey(r FirewallRule) string {
	addrs := append([]string{}, r.Addresses...)
	sort.Strings(addrs)
	return fmt.Sprintf("%s|%s|%d-%d|%s|%s", r.Direction, r.Protocol, r.Port, r.PortEnd, r.Action, strings.Join(addrs, ","))
}

func portInRange(r FirewallRule, port int) bool {
	return port >= r.Port && port <= r.PortEnd
}

func addressMatches(addr string, common.ClientIP string) bool {
	if addr == "" {
		return true
	}
	ip := net.ParseIP(common.ClientIP)
	if ip == nil {
		return false
	}
	if strings.Contains(addr, "/") {
		_, ipNet, err := net.ParseCIDR(addr)
		return err == nil && ipNet.Contains(ip)
	}
	return net.ParseIP(addr) != nil && net.ParseIP(addr).Equal(ip)
}

func ruleMatchesAddress(r FirewallRule, common.ClientIP string) bool {
	if len(r.Addresses) == 0 {
		return true
	}
	for _, a := range r.Addresses {
		if addressMatches(a, common.ClientIP) {
			return true
		}
	}
	return false
}

func sortedRules(rules []FirewallRule) []FirewallRule {
	out := append([]FirewallRule{}, rules...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func checkFirewallConflict(rules []FirewallRule, candidate FirewallRule, excludeID string) *common.ApiError {
	for _, r := range rules {
		if r.ID == excludeID {
			continue
		}
		if ruleKey(r) == ruleKey(candidate) {
			return common.NewAPIError(409, "已存在相同规则")
		}
	}
	if excludeID == "" && len(rules)+1 > firewallMaxRules {
		return common.NewAPIError(422, "规则数量超过上限")
	}
	return nil
}

func riskyFirewallRule(r FirewallRule) bool {
	if r.Direction != "ingress" || r.Action != "accept" {
		return false
	}
	_, sensitive := sensitivePorts[r.Port]
	if !sensitive && r.PortEnd == r.Port {
		return false
	}
	if len(r.Addresses) == 0 {
		return true
	}
	for _, a := range r.Addresses {
		if a == "0.0.0.0/0" || a == "::/0" {
			return true
		}
	}
	return false
}

func checkSelfLock(rules []FirewallRule, adminPorts []int, common.ClientIP string, inputPolicy string) *common.ApiError {
	for _, port := range adminPorts {
		allowed := false
		for _, r := range sortedRules(rules) {
			if r.Direction != "ingress" || !r.Enabled || !portInRange(r, port) || !ruleMatchesAddress(r, common.ClientIP) {
				continue
			}
			if r.Action == "accept" {
				allowed = true
				continue
			}
			if r.Action == "drop" || r.Action == "reject" {
				return common.NewAPIError(409, fmt.Sprintf("规则将阻断管理端口 %d，已拒绝应用", port))
			}
		}
		if !allowed && inputPolicy == defaultInputDrop {
			return common.NewAPIError(409, fmt.Sprintf("缺少管理端口 %d 的放行规则，已拒绝应用", port))
		}
	}
	return nil
}

func buildNftScript(rules []FirewallRule, inputPolicy, outputPolicy string) string {
	var b strings.Builder
	b.WriteString("add table " + firewallTable + "\n")
	b.WriteString("flush table " + firewallTable + "\n")
	b.WriteString("add chain " + firewallTable + " input { type filter hook input priority 0; policy " + inputPolicy + "; }\n")
	b.WriteString("add chain " + firewallTable + " output { type filter hook output priority 0; policy " + outputPolicy + "; }\n")
	b.WriteString(fmt.Sprintf("add rule %s input iifname \"lo\" accept comment \"osfw:sys:lo\"\n", firewallTable))
	b.WriteString(fmt.Sprintf("add rule %s input ct state established,related accept comment \"osfw:sys:ct\"\n", firewallTable))
	b.WriteString(fmt.Sprintf("add rule %s output oifname \"lo\" accept comment \"osfw:sys:lo\"\n", firewallTable))
	b.WriteString(fmt.Sprintf("add rule %s output ct state established,related accept comment \"osfw:sys:ct\"\n", firewallTable))
	b.WriteString(nftRulesForDirection(rules, "ingress", "input", "saddr"))
	b.WriteString(nftRulesForDirection(rules, "egress", "output", "daddr"))
	return b.String()
}

func nftAction(action string) string {
	if action == "reject" {
		return "reject with icmpx type host-unreachable"
	}
	return action
}

func nftPortRange(r FirewallRule) string {
	if r.PortEnd == r.Port || r.PortEnd == 0 {
		return strconv.Itoa(r.Port)
	}
	return fmt.Sprintf("%d-%d", r.Port, r.PortEnd)
}

func nftRulesForDirection(rules []FirewallRule, direction, chain, addrField string) string {
	lines := []string{}
	for _, r := range sortedRules(rules) {
		if !r.Enabled || r.Direction != direction {
			continue
		}
		portExpr := fmt.Sprintf("%s dport %s", r.Protocol, nftPortRange(r))
		v4, v6 := splitAddressFamilies(r.Addresses)
		if len(r.Addresses) == 0 {
			lines = append(lines, fmt.Sprintf("add rule %s %s %s %s comment \"osfw:%s\"\n",
				firewallTable, chain, portExpr, nftAction(r.Action), r.ID))
			continue
		}
		if len(v4) > 0 {
			lines = append(lines, fmt.Sprintf("add rule %s %s %s ip %s { %s } %s comment \"osfw:%s#4\"\n",
				firewallTable, chain, portExpr, addrField, strings.Join(v4, ", "), nftAction(r.Action), r.ID))
		}
		if len(v6) > 0 {
			lines = append(lines, fmt.Sprintf("add rule %s %s %s ip6 %s { %s } %s comment \"osfw:%s#6\"\n",
				firewallTable, chain, portExpr, addrField, strings.Join(v6, ", "), nftAction(r.Action), r.ID))
		}
	}
	return strings.Join(lines, "")
}

func splitAddressFamilies(addrs []string) ([]string, []string) {
	v4, v6 := []string{}, []string{}
	for _, a := range addrs {
		if strings.Contains(a, ":") {
			v6 = append(v6, a)
		} else {
			v4 = append(v4, a)
		}
	}
	return v4, v6
}

func (s *FirewallService) statusLocked(ports []ListeningPort) FirewallStatus {
	return FirewallStatus{
		Mode:          s.provider.Name(),
		Host:          s.provider.Host(),
		DefaultInput:  s.inputPolicy,
		DefaultOutput: s.outputPolicy,
		RuleCount:     len(s.rules),
		PortCount:     len(ports),
		CanApply:      s.provider.Name() != "disabled",
		Version:       s.version,
		UpdatedAt:     s.updatedAt,
	}
}

func (s *FirewallService) wrap(_ string, fn common.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fn(w, r)
		if err != nil {
			status := http.StatusInternalServerError
			msg := err.Error()
			var ae *common.ApiError
			if errors.As(err, &ae) {
				status = ae.Status
				msg = ae.Msg
			} else if errors.Is(err, os.ErrNotExist) {
				status = http.StatusNotFound
			}
			common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
			return
		}
		common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: data})
	}
}

func (s *FirewallService) checkEngine() *common.ApiError {
	if s.provider.Name() == "disabled" {
		return common.NewAPIError(503, "防火墙引擎已禁用")
	}
	return nil
}

func (s *FirewallService) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/firewall/status", s.wrap("fw_status", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		ports, err := s.provider.Ports(s.rules)
		if err != nil {
			return nil, err
		}
		return s.statusLocked(ports), nil
	}))

	mux.HandleFunc("GET /api/firewall/rules", s.wrap("fw_rules", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return sortedRules(s.rules), nil
	}))

	mux.HandleFunc("GET /api/firewall/ports", s.wrap("fw_ports", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.provider.Ports(s.rules)
	}))

	mux.HandleFunc("GET /api/firewall/changes", s.wrap("fw_changes", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		rows, err := s.db.Query(`SELECT id, actor, action, target, status, error, created_at FROM firewall_changes ORDER BY id DESC LIMIT 50`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		changes := []FirewallChange{}
		for rows.Next() {
			var c FirewallChange
			if err := rows.Scan(&c.ID, &c.Actor, &c.Action, &c.Target, &c.Status, &c.Error, &c.CreatedAt); err != nil {
				return nil, err
			}
			changes = append(changes, c)
		}
		return changes, rows.Err()
	}))

	type writeBody struct {
		FirewallRule
		Confirm bool `json:"confirm"`
	}
	apply := func(w http.ResponseWriter, r *http.Request, action, target string, next []FirewallRule, confirm bool) (any, error) {
		if ae := s.checkEngine(); ae != nil {
			return nil, ae
		}
		if ok, _ := s.writeLimit.Allow(common.ClientIP(r)); !ok {
			return nil, common.NewAPIError(429, "操作过于频繁")
		}
		if err := checkSelfLock(next, s.adminPorts, common.ClientIP(r), s.inputPolicy); err != nil {
			return nil, err
		}
		if candidate := findRule(target, next); candidate != nil && riskyFirewallRule(*candidate) && !confirm {
			return nil, common.NewAPIError(422, "开放高危端口需确认")
		}
		before := append([]FirewallRule{}, s.rules...)
		if err := s.provider.Apply(next, s.inputPolicy, s.outputPolicy); err != nil {
			s.logChange(actorFromRequest(r), action, target, before, next, 500, err.Error())
			return nil, common.NewAPIError(502, "防火墙应用失败: "+err.Error())
		}
		if err := s.saveAllLocked(next, s.inputPolicy, s.outputPolicy); err != nil {
			return nil, err
		}
		s.logChange(actorFromRequest(r), action, target, before, next, 200, "")
		return map[string]any{"rule": findRule(target, next), "version": s.version, "updatedAt": s.updatedAt}, nil
	}

	mux.HandleFunc("POST /api/firewall/rules", s.wrap("fw_create", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body writeBody
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		if ae := validateFirewallRule(&body.FirewallRule); ae != nil {
			return nil, ae
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if ae := checkFirewallConflict(s.rules, body.FirewallRule, ""); ae != nil {
			return nil, ae
		}
		rule := body.FirewallRule
		rule.ID = newFirewallRuleID()
		rule.Priority = len(s.rules) + 1
		rule.UpdatedAt = firewallNow()
		next := append(append([]FirewallRule{}, s.rules...), rule)
		return apply(w, r, "fw_create", rule.ID, next, body.Confirm)
	}))

	mux.HandleFunc("PUT /api/firewall/rules/{id}", s.wrap("fw_update", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := r.PathValue("id")
		var body writeBody
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		if ae := validateFirewallRule(&body.FirewallRule); ae != nil {
			return nil, ae
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		old := findRule(id, s.rules)
		if old == nil {
			return nil, common.NewAPIError(404, "规则不存在")
		}
		if ae := checkFirewallConflict(s.rules, body.FirewallRule, id); ae != nil {
			return nil, ae
		}
		rule := body.FirewallRule
		rule.ID = id
		rule.Builtin = old.Builtin
		rule.Priority = old.Priority
		rule.UpdatedAt = firewallNow()
		next := replaceRule(s.rules, rule)
		return apply(w, r, "fw_update", id, next, body.Confirm)
	}))

	mux.HandleFunc("PATCH /api/firewall/rules/{id}", s.wrap("fw_toggle", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := r.PathValue("id")
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		old := findRule(id, s.rules)
		if old == nil {
			return nil, common.NewAPIError(404, "规则不存在")
		}
		rule := *old
		rule.Enabled = body.Enabled
		rule.UpdatedAt = firewallNow()
		return apply(w, r, "fw_toggle", id, replaceRule(s.rules, rule), true)
	}))

	mux.HandleFunc("DELETE /api/firewall/rules/{id}", s.wrap("fw_delete", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := r.PathValue("id")
		s.mu.Lock()
		defer s.mu.Unlock()
		if findRule(id, s.rules) == nil {
			return nil, common.NewAPIError(404, "规则不存在")
		}
		next := []FirewallRule{}
		for _, rule := range s.rules {
			if rule.ID != id {
				next = append(next, rule)
			}
		}
		return apply(w, r, "fw_delete", id, next, true)
	}))

	mux.HandleFunc("POST /api/firewall/policy", s.wrap("fw_policy", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Input  string `json:"input"`
			Output string `json:"output"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		if body.Input != defaultInputDrop && body.Input != defaultOutputPass {
			return nil, common.NewAPIError(400, "入站默认策略无效")
		}
		if body.Output != defaultInputDrop && body.Output != defaultOutputPass {
			return nil, common.NewAPIError(400, "出站默认策略无效")
		}
		if ae := s.checkEngine(); ae != nil {
			return nil, ae
		}
		if ok, _ := s.writeLimit.Allow(common.ClientIP(r)); !ok {
			return nil, common.NewAPIError(429, "操作过于频繁")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if ae := checkSelfLock(s.rules, s.adminPorts, common.ClientIP(r), body.Input); ae != nil {
			return nil, ae
		}
		if body.Input == s.inputPolicy && body.Output == s.outputPolicy {
			ports, _ := s.provider.Ports(s.rules)
			return s.statusLocked(ports), nil
		}
		before := append([]FirewallRule{}, s.rules...)
		if err := s.provider.Apply(s.rules, body.Input, body.Output); err != nil {
			s.logChange(actorFromRequest(r), "fw_policy", body.Input+"/"+body.Output, before, s.rules, 500, err.Error())
			return nil, common.NewAPIError(502, "防火墙应用失败: "+err.Error())
		}
		if err := s.saveAllLocked(s.rules, body.Input, body.Output); err != nil {
			return nil, err
		}
		s.logChange(actorFromRequest(r), "fw_policy", body.Input+"/"+body.Output, before, s.rules, 200, "")
		ports, _ := s.provider.Ports(s.rules)
		return s.statusLocked(ports), nil
	}))

	mux.HandleFunc("POST /api/firewall/rollback", s.wrap("fw_rollback", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ChangeID int64 `json:"changeId"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		if ae := s.checkEngine(); ae != nil {
			return nil, ae
		}
		if ok, _ := s.writeLimit.Allow(common.ClientIP(r)); !ok {
			return nil, common.NewAPIError(429, "操作过于频繁")
		}
		var beforeJSON string
		if body.ChangeID > 0 {
			if err := s.db.QueryRow(`SELECT before_json FROM firewall_changes WHERE id = ?`, body.ChangeID).Scan(&beforeJSON); err != nil {
				return nil, common.NewAPIError(404, "变更记录不存在")
			}
		} else {
			if err := s.db.QueryRow(`SELECT before_json FROM firewall_changes WHERE status = 200 ORDER BY id DESC LIMIT 1`).Scan(&beforeJSON); err != nil {
				return nil, common.NewAPIError(404, "没有可回滚的变更")
			}
		}
		var restored []FirewallRule
		if err := json.Unmarshal([]byte(beforeJSON), &restored); err != nil {
			return nil, common.NewAPIError(500, "快照解析失败")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if ae := checkSelfLock(restored, s.adminPorts, common.ClientIP(r), s.inputPolicy); ae != nil {
			return nil, ae
		}
		before := append([]FirewallRule{}, s.rules...)
		if err := s.provider.Apply(restored, s.inputPolicy, s.outputPolicy); err != nil {
			return nil, common.NewAPIError(502, "回滚失败: "+err.Error())
		}
		if err := s.saveAllLocked(restored, s.inputPolicy, s.outputPolicy); err != nil {
			return nil, err
		}
		s.logChange(actorFromRequest(r), "fw_rollback", strconv.FormatInt(body.ChangeID, 10), before, restored, 200, "")
		ports, _ := s.provider.Ports(restored)
		return s.statusLocked(ports), nil
	}))
}

func actorFromRequest(r *http.Request) string {
	if ctx, ok := common.ContextFromRequest(r); ok {
		return fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username)
	}
	return common.ClientIP(r)
}

func findRule(id string, rules []FirewallRule) *FirewallRule {
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}

func replaceRule(rules []FirewallRule, next FirewallRule) []FirewallRule {
	out := make([]FirewallRule, 0, len(rules))
	for _, r := range rules {
		if r.ID == next.ID {
			out = append(out, next)
		} else {
			out = append(out, r)
		}
	}
	return out
}

func newFirewallRuleID() string {
	return fmt.Sprintf("fw-%d-%d", time.Now().UnixNano(), time.Now().Nanosecond()%10000)
}

type disabledFirewallProvider struct{}

func (p *disabledFirewallProvider) Name() string { return "disabled" }
func (p *disabledFirewallProvider) Host() string { return "" }
func (p *disabledFirewallProvider) Close() error { return nil }
func (p *disabledFirewallProvider) Ports([]FirewallRule) ([]ListeningPort, error) {
	return []ListeningPort{}, nil
}
func (p *disabledFirewallProvider) Apply([]FirewallRule, string, string) error {
	return common.NewAPIError(503, "防火墙引擎已禁用")
}

type simulatedFirewallProvider struct {
	root string
}

func (p *simulatedFirewallProvider) Name() string { return "simulated" }
func (p *simulatedFirewallProvider) Host() string { return simHostname }
func (p *simulatedFirewallProvider) Close() error { return nil }

func (p *simulatedFirewallProvider) Apply(rules []FirewallRule, inputPolicy, outputPolicy string) error {
	dir := filepath.Join(p.root, "etc", "os-firewall")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(map[string]any{
		"defaultInput":  inputPolicy,
		"defaultOutput": outputPolicy,
		"rules":         rules,
		"updatedAt":     firewallNow(),
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), data, 0o640); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.root, "etc", "nftables.conf"), []byte(buildNftScript(rules, inputPolicy, outputPolicy)), 0o640)
}

func (p *simulatedFirewallProvider) Ports(rules []FirewallRule) ([]ListeningPort, error) {
	ports := []ListeningPort{
		{Port: 22, Protocol: "tcp", Address: "0.0.0.0", Process: "sshd", State: "LISTEN"},
		{Port: 80, Protocol: "tcp", Address: "0.0.0.0", Process: "nginx", State: "LISTEN"},
		{Port: 443, Protocol: "tcp", Address: "0.0.0.0", Process: "nginx", State: "LISTEN"},
		{Port: 47391, Protocol: "tcp", Address: "127.0.0.1", Process: "os-backend", State: "LISTEN"},
		{Port: 47392, Protocol: "tcp", Address: "0.0.0.0", Process: "node", State: "LISTEN"},
	}
	if data, err := os.ReadFile(filepath.Join(p.root, "etc", "os-firewall", "ports.json")); err == nil {
		var custom []ListeningPort
		if json.Unmarshal(data, &custom) == nil && len(custom) > 0 {
			ports = custom
		}
	}
	for i := range ports {
		ports[i].Exposed = isExposedPort(ports[i], rules)
	}
	return ports, nil
}

func isExposedPort(p ListeningPort, rules []FirewallRule) bool {
	if p.Address == "127.0.0.1" || p.Address == "::1" {
		return false
	}
	for _, r := range sortedRules(rules) {
		if r.Direction != "ingress" || !r.Enabled || !portInRange(r, p.Port) || r.Protocol != p.Protocol {
			continue
		}
		if r.Action == "accept" && len(r.Addresses) == 0 {
			return false
		}
	}
	return true
}

func parseSSListens(output string) []ListeningPort {
	seen := map[string]bool{}
	ports := []ListeningPort{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "LISTEN" {
			continue
		}
		addr := fields[3]
		idx := strings.LastIndex(addr, ":")
		if idx < 0 {
			continue
		}
		port, err := strconv.Atoi(strings.TrimSpace(addr[idx+1:]))
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		host := strings.Trim(addr[:idx], "[]")
		proto := "tcp"
		process := fields[len(fields)-1]
		if strings.HasPrefix(process, `users:(("`) {
			start := strings.Index(process, `("`)
			end := strings.Index(process, `",pid=`)
			if start >= 0 && end > start {
				process = process[start+2 : end]
			}
		}
		key := fmt.Sprintf("%s:%d:%s", host, port, proto)
		if seen[key] {
			continue
		}
		seen[key] = true
		ports = append(ports, ListeningPort{
			Port: port, Protocol: proto, Address: host, Process: process, State: "LISTEN",
		})
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Port < ports[j].Port })
	return ports
}
