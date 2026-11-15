package server

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// DNS 带外（OOB over DNS）。
//
// HTTP 带外（oob.go）开箱即用；DNS 带外需要一个权威 DNS 落点，这超出单进程默认能力，
// 因此这里给出三条互补的路径，默认不监听任何端口、不改动防火墙：
//
//  1. 内置 DNS 捕获器（可选，默认关闭）：当操作者把一个自有 DNS 区委派到本机，并在设置里
//     打开 oob.dns_enabled + 指定 oob.dns_listen（如 ":5353" 或 ":53"，端口需自行放通）时，
//     本进程起一个极简 UDP DNS 服务，解析查询名、按子域提取令牌、记成一条 proto=dns 的交互，
//     并对 A 查询回一个可配置 IP（oob.dns_answer_ip）。
//  2. 外部转发摄取：任何第三方 DNS 日志器（自建 NS / interactsh 风格）可把命中 POST/GET 到
//     公开端点 /api/public/oob-dns/{token}，同样记成 proto=dns 交互。免 JWT。
//  3. Payload 生成：配置了 oob.dns_zone 后，令牌视图会多出 dns 域名型 payload（<token>.<zone>），
//     可直接拼进盲 SSRF / 盲注 / XXE 的 DNS 回连。
//
// 这样 DNS 带外的「生成 payload → 捕获命中 → 轮询确认」全链路可用，实际捕获依赖操作者选的落点。

type oobDNSConfig struct {
	Enabled  bool   `json:"enabled"`
	Zone     string `json:"zone"`      // 例如 oob.example.com
	Listen   string `json:"listen"`    // 例如 :5353（默认空=不监听）
	AnswerIP string `json:"answer_ip"` // A 记录回应 IP（可选）
}

func (s *Server) loadOOBDNSConfig() oobDNSConfig {
	cfg := oobDNSConfig{}
	cfg.Enabled = s.m.pg.GetBool("oob.dns_enabled", false)
	if v, ok, _ := s.m.pg.GetSetting("oob.dns_zone"); ok {
		cfg.Zone = strings.TrimSpace(strings.ToLower(v))
	}
	if v, ok, _ := s.m.pg.GetSetting("oob.dns_listen"); ok {
		cfg.Listen = strings.TrimSpace(v)
	}
	if v, ok, _ := s.m.pg.GetSetting("oob.dns_answer_ip"); ok {
		cfg.AnswerIP = strings.TrimSpace(v)
	}
	return cfg
}

// oobDNSConfigGet / oobDNSConfigSet expose the config to the UI.
func (s *Server) oobDNSConfigGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.loadOOBDNSConfig())
}

func (s *Server) oobDNSConfigSet(w http.ResponseWriter, r *http.Request) {
	var req oobDNSConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	_ = s.m.pg.SetBool("oob.dns_enabled", req.Enabled)
	_ = s.m.pg.SetSetting("oob.dns_zone", strings.TrimSpace(strings.ToLower(req.Zone)))
	_ = s.m.pg.SetSetting("oob.dns_listen", strings.TrimSpace(req.Listen))
	_ = s.m.pg.SetSetting("oob.dns_answer_ip", strings.TrimSpace(req.AnswerIP))
	// 尝试按新配置（重新）启动捕获器；失败只记日志，不阻塞保存。
	s.startDNSCatcher()
	writeJSON(w, 200, s.loadOOBDNSConfig())
}

// oobDNSIngest is the PUBLIC forwarder sink (no JWT): a third-party DNS logger can
// forward a hit here as GET/POST /api/public/oob-dns/{token}?qname=&qtype=&ip=.
func (s *Server) oobDNSIngest(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	q := r.URL.Query()
	qname := strings.TrimSpace(q.Get("qname"))
	if qname == "" {
		qname = tok
	}
	it := oobInteraction{
		ID:       randHex(6),
		Token:    tok,
		At:       time.Now().UnixMilli(),
		Proto:    "dns",
		Method:   firstNonEmpty(strings.ToUpper(q.Get("qtype")), "A"),
		Path:     qname,
		RemoteIP: firstNonEmpty(q.Get("ip"), oobClientIP(r)),
		UA:       "dns-forward",
		Query:    r.URL.RawQuery,
	}
	if !s.oob.record(tok, it) {
		writeErr(w, 404, "未知令牌")
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ok"))
}

// --- 内置 UDP DNS 捕获器（可选） ---

// startDNSCatcher (re)starts the UDP listener per the saved config. Safe to call
// repeatedly; it closes any prior listener first. A bind failure (port in use,
// permission) is logged and never crashes the server.
func (s *Server) startDNSCatcher() {
	cfg := s.loadOOBDNSConfig()
	s.dnsMu.Lock()
	defer s.dnsMu.Unlock()
	if s.dnsConn != nil {
		_ = s.dnsConn.Close()
		s.dnsConn = nil
	}
	if !cfg.Enabled || strings.TrimSpace(cfg.Listen) == "" {
		return
	}
	addr, err := net.ResolveUDPAddr("udp", cfg.Listen)
	if err != nil {
		log.Printf("[oob-dns] 无效监听地址 %q: %v", cfg.Listen, err)
		return
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Printf("[oob-dns] 无法监听 %s（端口占用或权限不足，DNS 带外改用外部转发）: %v", cfg.Listen, err)
		return
	}
	s.dnsConn = conn
	log.Printf("[oob-dns] UDP DNS 捕获器已启动于 %s，区=%s", cfg.Listen, cfg.Zone)
	go s.serveDNS(conn, cfg)
}

func (s *Server) serveDNS(conn *net.UDPConn, cfg oobDNSConfig) {
	buf := make([]byte, 512)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			return // listener closed
		}
		qname, qtype, ok := parseDNSQuestion(buf[:n])
		if !ok {
			continue
		}
		tok := dnsTokenFor(qname, cfg.Zone, s.oob)
		if tok != "" {
			s.oob.record(tok, oobInteraction{
				ID:       randHex(6),
				Token:    tok,
				At:       time.Now().UnixMilli(),
				Proto:    "dns",
				Method:   dnsTypeName(qtype),
				Path:     qname,
				RemoteIP: remote.IP.String(),
				UA:       "dns-udp",
			})
		}
		if resp, rok := buildDNSResponse(buf[:n], qname, qtype, cfg.AnswerIP); rok {
			_, _ = conn.WriteToUDP(resp, remote)
		}
	}
}

// dnsTokenFor extracts the correlation token from a query name. If a zone is set,
// the label immediately left of the zone is the token; otherwise the first label
// that matches a registered token wins.
func dnsTokenFor(qname, zone string, store *oobStore) string {
	qn := strings.TrimSuffix(strings.ToLower(qname), ".")
	labels := strings.Split(qn, ".")
	if zone != "" {
		z := strings.TrimSuffix(strings.ToLower(zone), ".")
		if strings.HasSuffix(qn, "."+z) || qn == z {
			head := strings.TrimSuffix(strings.TrimSuffix(qn, z), ".")
			hl := strings.Split(head, ".")
			if len(hl) > 0 && hl[len(hl)-1] != "" {
				cand := hl[len(hl)-1]
				if _, ok := store.get(cand); ok {
					return cand
				}
				return cand // 记为该子域，即便令牌未注册也便于排查
			}
		}
	}
	for _, l := range labels {
		if _, ok := store.get(l); ok {
			return l
		}
	}
	return ""
}

// parseDNSQuestion extracts the first question's QNAME (dotted) and QTYPE.
func parseDNSQuestion(msg []byte) (string, uint16, bool) {
	if len(msg) < 12 {
		return "", 0, false
	}
	qd := int(msg[4])<<8 | int(msg[5])
	if qd < 1 {
		return "", 0, false
	}
	pos := 12
	var labels []string
	for pos < len(msg) {
		l := int(msg[pos])
		if l == 0 {
			pos++
			break
		}
		if l&0xc0 != 0 { // compression pointer: unexpected in a question
			return "", 0, false
		}
		pos++
		if pos+l > len(msg) {
			return "", 0, false
		}
		labels = append(labels, string(msg[pos:pos+l]))
		pos += l
	}
	if pos+4 > len(msg) {
		return strings.Join(labels, "."), 1, len(labels) > 0
	}
	qtype := uint16(msg[pos])<<8 | uint16(msg[pos+1])
	return strings.Join(labels, "."), qtype, len(labels) > 0
}

// buildDNSResponse builds a minimal answer: an A record when an answer IP is set
// and the query is A; otherwise an authoritative no-answer (header only).
func buildDNSResponse(query []byte, qname string, qtype uint16, answerIP string) ([]byte, bool) {
	if len(query) < 12 {
		return nil, false
	}
	// Question section length to copy verbatim.
	pos := 12
	for pos < len(query) {
		l := int(query[pos])
		if l == 0 {
			pos++
			break
		}
		if l&0xc0 != 0 {
			return nil, false
		}
		pos += l + 1
	}
	pos += 4 // QTYPE + QCLASS
	if pos > len(query) {
		return nil, false
	}
	resp := make([]byte, 0, len(query)+16)
	resp = append(resp, query[:pos]...)
	// Header flags: QR=1, AA=1, RD copied, RA=0.
	resp[2] = 0x84 | (query[2] & 0x01)
	resp[3] = 0x00
	resp[6], resp[7] = 0x00, 0x00 // ANCOUNT (set below)
	resp[8], resp[9] = 0x00, 0x00
	resp[10], resp[11] = 0x00, 0x00

	ip := net.ParseIP(strings.TrimSpace(answerIP)).To4()
	if qtype == 1 && ip != nil { // A record answer
		ans := []byte{0xc0, 0x0c, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x3c, 0x00, 0x04}
		ans = append(ans, ip...)
		resp = append(resp, ans...)
		resp[6], resp[7] = 0x00, 0x01 // ANCOUNT=1
	}
	return resp, true
}

func dnsTypeName(t uint16) string {
	switch t {
	case 1:
		return "A"
	case 28:
		return "AAAA"
	case 16:
		return "TXT"
	case 2:
		return "NS"
	case 5:
		return "CNAME"
	default:
		return "TYPE" + itoa(int(t))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
