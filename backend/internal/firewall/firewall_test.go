package firewall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateFirewallRule(t *testing.T) {
	cases := []struct {
		name    string
		rule    FirewallRule
		wantErr bool
	}{
		{
			name: "single port",
			rule: FirewallRule{Direction: "ingress", Port: 8080, Protocol: "tcp", Action: "accept", Addresses: []string{"10.0.0.0/8"}, Comment: "web-1.0"},
		},
		{
			name: "port range",
			rule: FirewallRule{Direction: "egress", Port: 8000, PortEnd: 8100, Protocol: "udp", Action: "drop", Addresses: []string{"192.168.1.1"}},
		},
		{
			name:    "port zero",
			rule:    FirewallRule{Direction: "ingress", Port: 0, Protocol: "tcp", Action: "accept"},
			wantErr: true,
		},
		{
			name:    "invalid range",
			rule:    FirewallRule{Direction: "ingress", Port: 9000, PortEnd: 8000, Protocol: "tcp", Action: "accept"},
			wantErr: true,
		},
		{
			name:    "invalid cidr",
			rule:    FirewallRule{Direction: "ingress", Port: 80, Protocol: "tcp", Action: "accept", Addresses: []string{"10.0.0.1/99"}},
			wantErr: true,
		},
		{
			name:    "command injection in comment",
			rule:    FirewallRule{Direction: "ingress", Port: 80, Protocol: "tcp", Action: "accept", Comment: "a; rm -rf /"},
			wantErr: true,
		},
		{
			name:    "invalid protocol",
			rule:    FirewallRule{Direction: "ingress", Port: 80, Protocol: "icmp", Action: "accept"},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := validateFirewallRule(&tc.rule)
			if (got != nil) != tc.wantErr {
				t.Fatalf("wantErr=%v, got=%v", tc.wantErr, got)
			}
		})
	}
}

func TestFirewallConflictAndSelfLock(t *testing.T) {
	rules := defaultFirewallRules([]int{22, 47391})
	dup := FirewallRule{ID: "new", Direction: "ingress", Port: 22, PortEnd: 22, Protocol: "tcp", Action: "accept"}
	if checkFirewallConflict(rules, dup, "") == nil {
		t.Fatal("expected duplicate conflict")
	}
	if checkFirewallConflict(rules, dup, dup.ID) == nil {
		t.Fatal("expected duplicate conflict for different id")
	}

	blocked := append([]FirewallRule{}, rules...)
	blocked = append(blocked, FirewallRule{ID: "block", Direction: "ingress", Port: 20, PortEnd: 30, Protocol: "tcp", Action: "drop", Enabled: true})
	if checkSelfLock(blocked, []int{22}, "192.168.1.10", defaultInputDrop) == nil {
		t.Fatal("expected self-lock rejection")
	}
	if checkSelfLock(rules, []int{22}, "192.168.1.10", defaultInputDrop) != nil {
		t.Fatal("expected admin port reachable")
	}
}

func TestBuildNftScript(t *testing.T) {
	rules := []FirewallRule{
		{ID: "r1", Direction: "ingress", Port: 8000, PortEnd: 8100, Protocol: "tcp", Action: "accept", Addresses: []string{"10.0.0.0/8", "2001:db8::/32"}, Enabled: true, Priority: 1},
		{ID: "r2", Direction: "egress", Port: 443, PortEnd: 443, Protocol: "tcp", Action: "reject", Enabled: true, Priority: 2},
		{ID: "r3", Direction: "ingress", Port: 9999, PortEnd: 9999, Protocol: "udp", Action: "drop", Enabled: false, Priority: 3},
	}
	script := buildNftScript(rules, "drop", "accept")
	for _, want := range []string{
		"flush table inet os_firewall",
		"policy drop",
		"tcp dport 8000-8100 ip saddr { 10.0.0.0/8 } accept comment \"osfw:r1#4\"",
		"tcp dport 8000-8100 ip6 saddr { 2001:db8::/32 } accept comment \"osfw:r1#6\"",
		"tcp dport 443 reject with icmpx type host-unreachable comment \"osfw:r2\"",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("missing %q in script:\n%s", want, script)
		}
	}
	if strings.Contains(script, "osfw:r3") {
		t.Fatal("disabled rule should not be emitted")
	}
}

func TestParseSSListens(t *testing.T) {
	out := `State Recv-Q Send-Q Local Address:Port Peer Address:Port Process
LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=123,fd=6))
LISTEN 0      128    127.0.0.1:47391      0.0.0.0:*    users:(("os-backend",pid=9,fd=3))`
	ports := parseSSListens(out)
	if len(ports) != 2 || ports[0].Port != 80 || ports[0].Process != "nginx" || ports[1].Process != "os-backend" {
		t.Fatalf("unexpected ports: %+v", ports)
	}
}

func TestSimulatedProviderPersists(t *testing.T) {
	root := t.TempDir()
	p := &simulatedFirewallProvider{root: root}
	rules := defaultFirewallRules([]int{22})
	if err := p.Apply(rules, "drop", "accept"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "os-firewall", "rules.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "nftables.conf")); err != nil {
		t.Fatal(err)
	}
	ports, err := p.Ports(rules)
	if err != nil || len(ports) == 0 {
		t.Fatalf("unexpected ports: %+v, err=%v", ports, err)
	}
}
