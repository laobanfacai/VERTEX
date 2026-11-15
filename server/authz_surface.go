package server

import (
	"net/http"
	"regexp"
	"sort"
	"strings"

	"wsartex/db"
)

// C3 越权攻击面（BOLA/BFLA 测试矩阵，离线）。
//
// 从任务的发现证据里抽取「带对象 id 的端点」（路径段或查询参数里的数字/uuid），产出一份
// 越权测试矩阵：对每个端点建议 横向越权(换他人 id) 与 纵向越权(降权账号访问) 的测试。只读，
// 不发包；真实验证由引擎/操作者在授权下进行。
//   GET /api/tasks/{id}/authz-surface

var reNumID = regexp.MustCompile(`/(\d{1,12})(?:/|\b)`)
var reParamID = regexp.MustCompile(`(?i)(\bid|user|uid|account|order|doc|file|pid|gid)=(\d{1,12}|[0-9a-f]{8,})`)
var reURLAny = regexp.MustCompile(`(?i)https?://[^\s"'<>）)，,]+`)

func (s *Server) authzSurfaceByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeJSON(w, 200, map[string]any{"endpoints": []any{}})
		return
	}
	findings, _, _ := s.m.pg.ListFindingsPage(db.FindingFilter{TaskID: id}, 1, 500)

	type ep struct {
		URL      string   `json:"url"`
		IDTokens []string `json:"id_tokens"`
		Tests    []string `json:"tests"`
		Source   string   `json:"source_finding"`
	}
	seen := map[string]bool{}
	eps := []ep{}
	consider := func(blob, source string) {
		for _, u := range reURLAny.FindAllString(blob, -1) {
			u = strings.TrimRight(u, ".,;)")
			tokens := []string{}
			for _, m := range reNumID.FindAllStringSubmatch(u, -1) {
				tokens = append(tokens, m[1])
			}
			for _, m := range reParamID.FindAllStringSubmatch(u, -1) {
				tokens = append(tokens, m[1]+"="+m[2])
			}
			if len(tokens) == 0 || seen[u] {
				continue
			}
			seen[u] = true
			eps = append(eps, ep{
				URL:      u,
				IDTokens: tokens,
				Source:   source,
				Tests: []string{
					"BOLA 横向：用低权账号请求，把对象 id 换成他人 id，看是否返回他人数据",
					"BFLA 纵向：用低权/匿名账号访问高权功能端点，看是否被拒",
					"id 遍历：对可预测数字 id 做小范围遍历，检测批量越权",
				},
			})
		}
	}
	for _, f := range findings {
		if f == nil {
			continue
		}
		nm := f.Name
		if nm == "" {
			nm = f.VulnClass
		}
		consider(f.Evidence+" "+f.Summary, nm)
	}
	sort.SliceStable(eps, func(i, j int) bool { return len(eps[i].IDTokens) > len(eps[j].IDTokens) })
	writeJSON(w, 200, map[string]any{
		"endpoints": eps,
		"count":     len(eps),
		"note":      "从证据中抽取带对象 id 的端点；逐个做横向/纵向越权测试，仅限授权目标。",
	})
}
