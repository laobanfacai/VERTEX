package db

import "encoding/json"

// task_gates.go —— 任务级「安全闸门」开关。
//
// 每个任务在创建时可以声明「关闭哪几道闸」(tasks.disabled_gates text[])。默认空数组
// = 所有闸门照常生效。只有创建者显式勾掉的闸才进这个集合。闸门是跨子系统的，所以
// 这里只定义「哪几道闸存在、键名叫什么」，各闸的实际绕过逻辑在各自落点：
//   - GateIntercept  : guard.Guard（拦截/审批闸，applyIntercept）
//   - GateShellProof : agent prove_goal 的 shell 落地校验（guardShellGoal）
//   - GateRepeat     : engine steerHooks 的重复调用护栏
//
// 未知键一律忽略（向前兼容：旧二进制读到新键不报错，新二进制读到废弃键也不炸）。
const (
	GateIntercept  = "intercept"   // 拦截/审批闸：deny/ask 拦工具调用、等人工审批
	GateShellProof = "shell_proof" // prove_goal 落地校验：没真落马不许标「已拿 shell」
	GateRepeat     = "repeat"      // 重复调用护栏：同工具同参连续 3 次拦下
)

// knownGates 是允许写入 disabled_gates 的键集合。
var knownGates = map[string]bool{
	GateIntercept:  true,
	GateShellProof: true,
	GateRepeat:     true,
}

// NormalizeDisabledGates 去空白、去未知键、去重，返回稳定可入库的集合。
// nil/空 → 空切片（所有闸门生效）。
func NormalizeDisabledGates(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		g := trimGate(raw)
		if g == "" || !knownGates[g] || seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, g)
	}
	return out
}

func trimGate(s string) string {
	// 极简 trim，避免为一个工具函数再引包。
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

// GateDisabled 报告某任务是否关闭了指定闸门。disabledGates 一般来自 Task.DisabledGates。
func GateDisabled(disabledGates []string, gate string) bool {
	for _, g := range disabledGates {
		if g == gate {
			return true
		}
	}
	return false
}

// DisabledGatesForExploration 读取某 exploration 对应任务关闭了哪些闸。
// 查不动/无行 → 返回 nil（fail-safe：出错时所有闸门照常生效，宁紧勿松）。
func (d *DB) DisabledGatesForExploration(explorationID int64) []string {
	if d == nil || explorationID <= 0 {
		return nil
	}
	var raw string
	if err := d.QueryRow(
		`SELECT COALESCE(array_to_json(disabled_gates)::text,'[]') FROM tasks WHERE exploration_id=$1`,
		explorationID,
	).Scan(&raw); err != nil {
		return nil
	}
	return decodeGateJSON(raw)
}

// decodeGateJSON 解析 array_to_json(disabled_gates)::text 读回来的 JSON 数组串。
func decodeGateJSON(raw string) []string {
	if raw == "" {
		return nil
	}
	var gates []string
	if err := json.Unmarshal([]byte(raw), &gates); err != nil {
		return nil
	}
	return NormalizeDisabledGates(gates)
}
