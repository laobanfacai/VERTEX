package agent

import (
	"context"

	"wsartex/db"
	"wsartex/listener"
)

// FindingRecorder is injected by the host; agents never synthesize or copy
// evidence bodies themselves. Its implementation owns the atomic write.
type FindingRecorder interface {
	Record(context.Context, db.RecordFindingInput, []db.TrafficRef) (*db.RecordedFinding, error)
}

// Tool-use guidance is appended without replacing the user's editable prompt.
// It does not require capture or claim that unavailable traffic tools exist.
const findingTrafficGuidance = "\n\n**漏洞流量证据（可选）**：调用 report_finding 上报漏洞时，如有已查看并确认支持漏洞结论的 HTTP 请求/响应，可用 traffic_refs 按复现顺序绑定真实 ID；域名和时间只作候选筛选，不推定关联。TCP 等非 HTTP 漏洞、未采集或无确切匹配时省略或传 []，在 evidence 保留命令输出、日志等其他可验证证据，建议说明未绑定原因。不要猜测 ID，也不要仅为补包重复探测。"

func (t *ToolSet) SetFindingRecorder(r FindingRecorder) {
	t.findingRecorder = r
	t.artifactRecorder, _ = r.(ArtifactRecorder)
}
func (t *ToolSet) SetListenerManager(m *listener.Manager)    { t.listenerManager = m }
func (w *Worker) SetFindingRecorder(r FindingRecorder)       { w.findingRecorder = r }
func (p *Planner) SetFindingRecorder(r FindingRecorder)      { p.findingRecorder = r }
func (m *MainAgent) SetFindingRecorder(r FindingRecorder)    { m.findingRecorder = r }
func (w *Worker) SetListenerManager(m *listener.Manager)     { w.listenerManager = m }
func (p *Planner) SetListenerManager(m *listener.Manager)    { p.listenerManager = m }
func (m *MainAgent) SetListenerManager(lm *listener.Manager) { m.listenerManager = lm }
