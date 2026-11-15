package server

import (
	"encoding/json"
	"net/http"
	"sort"
)

// B3 反馈式 Fuzzing（离线聚类/异常排序）。
//
// payload-lab 做确定性变换；这里补上「反馈」：把一批已观测响应（状态码 + 长度 + 耗时）
// 按 (status, length 桶) 聚类，识别偏离主流的异常簇并排序——异常簇往往对应被触发的不同
// 代码路径（报错、绕过、注入生效）。纯离线统计，不发请求。

type fuzzSample struct {
	Payload string `json:"payload"`
	Status  int    `json:"status"`
	Length  int    `json:"length"`
	Millis  int    `json:"millis"`
}

func lengthBucket(n int) int {
	// coarse log-ish bucketing so near-equal lengths group together
	switch {
	case n < 256:
		return n / 32 * 32
	case n < 4096:
		return n / 256 * 256
	default:
		return n / 1024 * 1024
	}
}

func (s *Server) fuzzCluster(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Samples []fuzzSample `json:"samples"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if len(req.Samples) == 0 {
		writeErr(w, 400, "samples 为空")
		return
	}
	type cluster struct {
		Status     int      `json:"status"`
		LenBucket  int      `json:"len_bucket"`
		Count      int      `json:"count"`
		Samples    []string `json:"sample_payloads"`
		AvgMillis  int      `json:"avg_millis"`
		totalMs    int
		Anomaly    bool    `json:"anomaly"`
		Share      float64 `json:"share"`
	}
	key := func(st, lb int) string { return itoa(st) + ":" + itoa(lb) }
	cm := map[string]*cluster{}
	for _, s0 := range req.Samples {
		k := key(s0.Status, lengthBucket(s0.Length))
		c := cm[k]
		if c == nil {
			c = &cluster{Status: s0.Status, LenBucket: lengthBucket(s0.Length)}
			cm[k] = c
		}
		c.Count++
		c.totalMs += s0.Millis
		if len(c.Samples) < 3 {
			c.Samples = append(c.Samples, s0.Payload)
		}
	}
	total := len(req.Samples)
	out := make([]*cluster, 0, len(cm))
	for _, c := range cm {
		if c.Count > 0 {
			c.AvgMillis = c.totalMs / c.Count
		}
		c.Share = float64(c.Count) / float64(total)
		// anomaly: a minority cluster (< 25% share) or a conspicuously slow one.
		if c.Share < 0.25 || c.AvgMillis > 2000 {
			c.Anomaly = true
		}
		out = append(out, c)
	}
	// Anomalies first, then rarest first (rare = more interesting).
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Anomaly != out[j].Anomaly {
			return out[i].Anomaly
		}
		return out[i].Count < out[j].Count
	})
	writeJSON(w, 200, map[string]any{
		"total":    total,
		"clusters": out,
		"note":     "偏离主流的小簇/慢簇多对应被触发的不同代码路径，优先人工复核。",
	})
}
