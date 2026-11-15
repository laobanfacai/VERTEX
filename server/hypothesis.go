package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// A3 攻击假设引擎 API。
//   GET    /api/tasks/{id}/hypotheses             列出（已按 价值/成本 排序）
//   POST   /api/tasks/{id}/hypotheses             新增一条（manual）
//   POST   /api/tasks/{id}/hypotheses/generate    从该任务 findings 确定性派生候选假设
//   PATCH  /api/hypotheses/{hid}                  更新状态/证据
//   DELETE /api/hypotheses/{hid}                  删除

func (s *Server) taskHypotheses(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			Statement, Rationale string
			ValueScore, CostScore int
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "请求格式错误")
			return
		}
		if strings.TrimSpace(req.Statement) == "" {
			writeErr(w, 400, "缺少 statement")
			return
		}
		if req.ValueScore == 0 {
			req.ValueScore = 3
		}
		if req.CostScore == 0 {
			req.CostScore = 3
		}
		nid, err := s.m.pg.AddHypothesis(&db.Hypothesis{
			TaskID: id, Statement: req.Statement, Rationale: req.Rationale,
			ValueScore: req.ValueScore, CostScore: req.CostScore, Source: "manual",
		})
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": nid})
		return
	}
	items, err := s.m.pg.ListHypotheses(id, atoiDefault(r.URL.Query().Get("limit"), 200))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// hypoTemplate maps a vuln class to a next-step hypothesis with value/cost priors.
type hypoTemplate struct {
	match     []string
	statement string
	rationale string
	value     int
	cost      int
}

var hypoTemplates = []hypoTemplate{
	{[]string{"sql", "注入", "sqli"}, "该 SQL 注入可升级到读取数据库全量数据或写文件/命令", "注入点确认后，通常可指纹数据库并经 information_schema 扩面，部分引擎可 INTO OUTFILE/xp_cmdshell", 5, 2},
	{[]string{"ssrf"}, "该 SSRF 可访问云元数据服务换取临时云凭据", "SSRF 落点若能到 169.254.169.254/metadata，常可取 IAM 凭据横向进云账户", 5, 2},
	{[]string{"rce", "命令注入", "command"}, "该命令执行可拿到稳定 shell 并就地提权", "一旦可执行命令，通常可落地回连 shell，再按主机枚举匹配提权向量", 5, 2},
	{[]string{"idor", "越权", "访问控制", "bola"}, "该越权可横向枚举其它用户/租户对象实现批量数据越权", "对象级越权常可遍历可预测 id，扩成全量 BOLA", 4, 2},
	{[]string{"xxe"}, "该 XXE 可读取本地文件并带外外联形成 SSRF", "XXE 外部实体常可 file:// 读敏感文件或经 DTD 带外", 4, 3},
	{[]string{"上传", "upload", "文件上传"}, "该任意文件上传可落地 webshell 取得代码执行", "可控扩展名/路径/内容的上传常可写入可解析脚本", 5, 3},
	{[]string{"ssti", "模板注入"}, "该模板注入可升级为服务端代码执行", "SSTI 在多数引擎可逃逸沙箱到 RCE", 5, 2},
	{[]string{"jwt", "token"}, "该 JWT 缺陷可伪造任意用户身份", "弱签名/alg=none/泄漏密钥可重签任意 claim", 4, 2},
	{[]string{"xss"}, "该 XSS 可窃取会话或在受害者上下文执行越权操作", "存储型/反射型 XSS 可配合 CSRF/会话窃取放大影响", 3, 2},
	{[]string{"泄露", "disclosure", "secret", "密钥"}, "泄露的密钥/配置可直接用于认证或接管外部服务", "泄漏的凭据常可直接登录或调用云/三方 API", 4, 1},
}

func (s *Server) hypothesesGenerate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	findings, _, err := s.m.pg.ListFindingsPage(db.FindingFilter{TaskID: id}, 1, 500)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	seenClass := map[string]bool{}
	added := 0
	for _, f := range findings {
		if f == nil {
			continue
		}
		key := strings.ToLower(f.VulnClass + " " + f.Name)
		for _, t := range hypoTemplates {
			hit := false
			for _, m := range t.match {
				if strings.Contains(key, m) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			// one hypothesis per (template, vulnclass) to avoid flooding.
			dedupKey := t.statement + "|" + strings.ToLower(f.VulnClass)
			if seenClass[dedupKey] {
				continue
			}
			seenClass[dedupKey] = true
			nm := f.Name
			if nm == "" {
				nm = f.VulnClass
			}
			_, created, _ := s.m.pg.AddHypothesisDedup(&db.Hypothesis{
				TaskID:     id,
				Statement:  t.statement,
				Rationale:  t.rationale + "（源自漏洞：" + nm + "）",
				Status:     "open",
				ValueScore: t.value,
				CostScore:  t.cost,
				Source:     "generated",
			})
			if created {
				added++
			}
		}
	}
	items, _ := s.m.pg.ListHypotheses(id, 200)
	writeJSON(w, 200, map[string]any{"added": added, "items": items})
}

func (s *Server) hypothesisMut(w http.ResponseWriter, r *http.Request) {
	hid, err := strconv.ParseInt(r.PathValue("hid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.m.pg.DeleteHypothesis(hid); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	var req struct{ Status, Evidence string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if err := s.m.pg.UpdateHypothesis(hid, req.Status, req.Evidence); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
