package auth

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"os-backend/internal/common"
)

type ipInfo struct {
	Country string   `json:"country"`
	City    string   `json:"city"`
	Lat     float64  `json:"lat"`
	Lon     float64  `json:"lon"`
	Tags    []string `json:"tags"`
}

type geoRule struct {
	network *net.IPNet
	info    ipInfo
}

type riskDecision struct {
	Level      string   `json:"level"`
	Action     string   `json:"action"`
	Score      int      `json:"score"`
	Reasons    []string `json:"reasons"`
	Info       ipInfo   `json:"info"`
	DistanceKm float64  `json:"distanceKm"`
	SpeedKmh   float64  `json:"speedKmh"`
}

type geoCacheEntry struct {
	info      ipInfo
	expiresAt time.Time
}

type RiskEngine struct {
	mu         sync.Mutex
	geoRules   []geoRule
	vpnCIDRs   []*net.IPNet
	dcCIDRs    []*net.IPNet
	geoURL     string
	geoToken   string
	cache      map[string]geoCacheEntry
	client     *http.Client
}

func loadCIDRList(envKey string) []*net.IPNet {
	raw := strings.TrimSpace(os.Getenv(envKey))
	if raw == "" {
		return nil
	}
	var out []*net.IPNet
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			if ip := net.ParseIP(entry); ip != nil {
				bits := 128
				if ip.To4() != nil {
					bits = 32
				}
				entry += "/" + strconv.Itoa(bits)
			}
		}
		if _, cidr, err := net.ParseCIDR(entry); err == nil {
			out = append(out, cidr)
		}
	}
	return out
}

func newRiskEngine() *RiskEngine {
	e := &RiskEngine{
		vpnCIDRs: loadCIDRList("OS_VPN_CIDRS"),
		dcCIDRs:  loadCIDRList("OS_DATACENTER_CIDRS"),
		geoURL:   strings.TrimSpace(os.Getenv("OS_GEOIP_URL")),
		geoToken: strings.TrimSpace(os.Getenv("OS_GEOIP_TOKEN")),
		cache:    make(map[string]geoCacheEntry),
		client:   &http.Client{Timeout: 800 * time.Millisecond},
	}
	if path := strings.TrimSpace(os.Getenv("OS_GEO_MAP")); path != "" {
		if f, err := os.Open(path); err == nil {
			r := csv.NewReader(f)
			r.FieldsPerRecord = -1
			rows, err := r.ReadAll()
			_ = f.Close()
			if err == nil {
				for _, row := range rows {
					if len(row) < 3 {
						continue
					}
					_, cidr, err := net.ParseCIDR(strings.TrimSpace(row[0]))
					if err != nil {
						continue
					}
					info := ipInfo{
						Country: strings.TrimSpace(row[1]),
						City:    strings.TrimSpace(row[2]),
					}
					if len(row) > 3 {
						info.Lat, _ = strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
					}
					if len(row) > 4 {
						info.Lon, _ = strconv.ParseFloat(strings.TrimSpace(row[4]), 64)
					}
					if len(row) > 5 {
						for _, tag := range strings.Split(row[5], "|") {
							if t := strings.TrimSpace(tag); t != "" {
								info.Tags = append(info.Tags, t)
							}
						}
					}
					e.geoRules = append(e.geoRules, geoRule{network: cidr, info: info})
				}
			}
		}
	}
	return e
}

func (e *RiskEngine) hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func (e *RiskEngine) resolve(ip string) ipInfo {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ipInfo{Country: "未知", City: "未知", Tags: []string{"unknown"}}
	}
	if common.IsPrivateIP(ip) {
		return ipInfo{Country: "内网", City: "内网", Tags: []string{"private"}}
	}
	info := ipInfo{Country: "未知", City: "未知", Tags: []string{"unknown"}}
	for _, rule := range e.geoRules {
		if rule.network.Contains(parsed) {
			info = rule.info
			info.Tags = append([]string(nil), rule.info.Tags...)
			break
		}
	}
	if info.Country == "未知" && e.geoURL != "" {
		if cached, ok := e.cache[ip]; ok && time.Now().Before(cached.expiresAt) {
			info = cached.info
		} else {
			url := strings.ReplaceAll(e.geoURL, "{ip}", ip)
			req, err := http.NewRequest(http.MethodGet, url, nil)
			if err == nil {
				if e.geoToken != "" {
					req.Header.Set("Authorization", "Bearer "+e.geoToken)
				}
				resp, err := e.client.Do(req)
				if err == nil {
					var body struct {
						Country     string  `json:"country"`
						CountryName string  `json:"country_name"`
						City        string  `json:"city"`
						Lat         float64 `json:"latitude"`
						Lon         float64 `json:"longitude"`
						IsProxy     bool    `json:"is_proxy"`
					}
					if json.NewDecoder(resp.Body).Decode(&body) == nil {
						country := body.CountryName
						if country == "" {
							country = body.Country
						}
						if country != "" {
							info = ipInfo{Country: country, City: body.City, Lat: body.Lat, Lon: body.Lon}
							if body.IsProxy {
								info.Tags = append(info.Tags, "proxy")
							}
							e.mu.Lock()
							if len(e.cache) > 5000 {
								e.cache = make(map[string]geoCacheEntry)
							}
							e.cache[ip] = geoCacheEntry{info: info, expiresAt: time.Now().Add(24 * time.Hour)}
							e.mu.Unlock()
						}
					}
					_ = resp.Body.Close()
				}
			}
		}
	}
	for _, cidr := range e.vpnCIDRs {
		if cidr.Contains(parsed) {
			info.Tags = append(info.Tags, "vpn")
			break
		}
	}
	for _, cidr := range e.dcCIDRs {
		if cidr.Contains(parsed) {
			info.Tags = append(info.Tags, "datacenter")
			break
		}
	}
	return info
}

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180)*math.Cos(lat2*math.Pi/180)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func appendUnique(list []string, value string, max int) []string {
	if value == "" {
		return list
	}
	for _, item := range list {
		if item == value {
			return list
		}
	}
	list = append(list, value)
	if len(list) > max {
		return list[len(list)-max:]
	}
	return list
}

type loginProfile struct {
	Country  string
	City     string
	Lat      float64
	Lon      float64
	Device   string
	IP       string
	LastAt   time.Time
	Regions  []string
	Devices  []string
}

func (a *AuthStore) loadProfile(userID int64) (loginProfile, bool) {
	var p loginProfile
	var lastAt, regionsJSON, devicesJSON string
	err := a.db.QueryRow(`SELECT country, city, lat, lon, device, ip, last_at, regions, devices
		FROM login_profiles WHERE user_id = ?`, userID).
		Scan(&p.Country, &p.City, &p.Lat, &p.Lon, &p.Device, &p.IP, &lastAt, &regionsJSON, &devicesJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false
	}
	if err != nil {
		return p, false
	}
	p.LastAt, _ = time.Parse(time.RFC3339, lastAt)
	_ = json.Unmarshal([]byte(regionsJSON), &p.Regions)
	_ = json.Unmarshal([]byte(devicesJSON), &p.Devices)
	return p, true
}

func (a *AuthStore) saveProfile(userID int64, p loginProfile) {
	regions, _ := json.Marshal(p.Regions)
	devices, _ := json.Marshal(p.Devices)
	_, _ = a.db.Exec(`INSERT INTO login_profiles(user_id, country, city, lat, lon, device, ip, last_at, regions, devices, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			country=excluded.country, city=excluded.city, lat=excluded.lat, lon=excluded.lon,
			device=excluded.device, ip=excluded.ip, last_at=excluded.last_at,
			regions=excluded.regions, devices=excluded.devices, updated_at=excluded.updated_at`,
		userID, p.Country, p.City, p.Lat, p.Lon, p.Device, p.IP, p.LastAt.Format(time.RFC3339),
		string(regions), string(devices), time.Now().UTC().Format(time.RFC3339))
}

func (a *AuthStore) evaluateRisk(userID int64, ip, device string) riskDecision {
	mode := common.EnvOrDefault("OS_RISK_MODE", "enforce")
	info := a.risk.resolve(ip)
	d := riskDecision{Action: "allow", Level: "low", Info: info}
	if mode == "off" {
		return d
	}
	region := info.Country + "/" + info.City
	p, ok := a.loadProfile(userID)
	now := time.Now().UTC()
	if !ok || len(p.Regions) == 0 {
		p = loginProfile{
			Country: info.Country, City: info.City, Lat: info.Lat, Lon: info.Lon,
			Device: device, IP: ip, LastAt: now,
			Regions: []string{region}, Devices: []string{device},
		}
		a.saveProfile(userID, p)
		d.Reasons = append(d.Reasons, "首次登录基线建立")
		common.NotifySecurity("login_baseline", "info", map[string]any{
			"user_id": userID, "ip": ip, "country": info.Country, "city": info.City, "device": device,
		})
		return d
	}

	hasRegion := false
	for _, r := range p.Regions {
		if r == region {
			hasRegion = true
			break
		}
	}
	if !hasRegion {
		d.Score += 40
		d.Reasons = append(d.Reasons, "新地区登录: "+region)
	}
	hasDevice := false
	for _, dev := range p.Devices {
		if dev == device {
			hasDevice = true
			break
		}
	}
	if !hasDevice {
		d.Score += 30
		d.Reasons = append(d.Reasons, "新设备登录")
	}
	if a.risk.hasTag(info.Tags, "vpn") || a.risk.hasTag(info.Tags, "proxy") || a.risk.hasTag(info.Tags, "datacenter") {
		d.Score += 35
		d.Reasons = append(d.Reasons, "代理或机房 IP")
	}
	if p.Lat != 0 || p.Lon != 0 {
		if info.Lat != 0 || info.Lon != 0 {
			km := haversineKm(p.Lat, p.Lon, info.Lat, info.Lon)
			d.DistanceKm = km
			hours := now.Sub(p.LastAt).Hours()
			if km > 50 && hours > 0 {
				d.SpeedKmh = km / hours
				if d.SpeedKmh > 900 {
					d.Score = 100
					d.Level = "critical"
					d.Action = "freeze"
					d.Reasons = append(d.Reasons, "不可能旅行")
				}
			}
		}
	}

	if d.Action != "freeze" {
		switch {
		case d.Score >= 80:
			d.Level = "high"
			d.Action = "deny"
		case d.Score >= 40:
			d.Level = "medium"
			d.Action = "challenge"
		}
	}
	if mode == "monitor" && d.Action != "allow" {
		d.Reasons = append(d.Reasons, "仅监测模式")
		d.Action = "allow"
	}
	if d.Action != "allow" {
		severity := "warning"
		if d.Action == "deny" || d.Action == "freeze" {
			severity = "critical"
		}
		common.NotifySecurity("login_risk_"+d.Action, severity, map[string]any{
			"user_id": userID, "ip": ip, "country": info.Country, "city": info.City,
			"device": device, "score": d.Score, "reasons": d.Reasons,
			"distance_km": d.DistanceKm, "speed_kmh": d.SpeedKmh,
		})
	} else if len(d.Reasons) > 0 {
		common.NotifySecurity("login_risk_notice", "warning", map[string]any{
			"user_id": userID, "ip": ip, "country": info.Country, "city": info.City,
			"device": device, "reasons": d.Reasons,
		})
	}

	p.Country, p.City, p.Lat, p.Lon, p.Device, p.IP, p.LastAt = info.Country, info.City, info.Lat, info.Lon, device, ip, now
	p.Regions = appendUnique(p.Regions, region, 20)
	p.Devices = appendUnique(p.Devices, device, 20)
	a.saveProfile(userID, p)
	return d
}
