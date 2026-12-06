package db

import (
	"strings"
	"testing"
)

// TestRelaxEditsMatchSeedText 钉住「替换表 ↔ 种子原文」的一致性。
//
// 这是最容易出错的地方:替换表里写的是标准原文的精确子串,一旦种子原文改了
// (或措辞换过版本),替换就会 MISS —— 而 MISS 是静默的(applyRelaxEdits 只记
// 一条报告,不改正文),结果是「档位切了但正文没松」,而且没有任何报错。
//
// 所以这里直接断言:每条替换的 old 都必须真的出现在种子的标准正文里。
func TestRelaxEditsMatchSeedText(t *testing.T) {
	seed := seedGoals()
	if len(seed) == 0 {
		t.Fatalf("seed goals unavailable")
	}
	for _, nkey := range []string{"src_authorized", "high_priv_access"} {
		goal, ok := seed[nkey]
		if !ok {
			t.Fatalf("seed has no template for %q", nkey)
		}
		edits := append(templateRelaxEdits(nkey), LateralBudgetEdits(nkey)...)
		if len(edits) == 0 {
			t.Fatalf("%s: no edits defined", nkey)
		}
		for _, e := range edits {
			if !strings.Contains(goal, e.old) {
				t.Fatalf("%s: edit does not match the seed text (would silently MISS):\n  old: %q", nkey, e.old)
			}
		}
	}
}

// TestSeedTextIsStandardTier 钉住种子正文就是「标准档」的定义:
// 它必须含有标准档的取数限制,不含任何「已解除」标记。
//
// 有了这条,「恢复标准」就是确定的(直接用种子重置),而不是靠反向字符串替换。
func TestSeedTextIsStandardTier(t *testing.T) {
	seed := seedGoals()
	goal := seed["src_authorized"]
	if goal == "" {
		t.Fatalf("src_authorized missing from seed")
	}
	for _, m := range []string{
		"vuln_samples = 5",
		"pii_active_fetch = 10",
		"response_body_max_mb = 10",
		"internal_lateral_hosts = 0",
	} {
		if !strings.Contains(goal, m) {
			t.Fatalf("seed text must carry the standard limit %q", m)
		}
	}
	for _, m := range []string{"unlimited", "\u5df2\u89e3\u9664"} {
		if strings.Contains(goal, m) {
			t.Fatalf("seed text must NOT carry the relaxed marker %q (seed = standard tier)", m)
		}
	}
}

// TestTemplateRelaxEditsOnlyTouchReadSide 钉住「读侧放宽只改读侧」:
// 每条替换的 old/new 都必须与写侧红线无关。
func TestTemplateRelaxEditsOnlyTouchReadSide(t *testing.T) {
	for _, nkey := range []string{"src_authorized", "high_priv_access"} {
		for _, e := range templateRelaxEdits(nkey) {
			if e.old == e.new {
				t.Fatalf("%s: edit is a no-op: %q", nkey, e.old)
			}
			if !strings.Contains(e.old, "样本") &&
				!strings.Contains(e.old, "拖库") &&
				!strings.Contains(e.old, "导出") &&
				!strings.Contains(e.old, "翻页") &&
				!strings.Contains(e.old, "规模") &&
				!strings.Contains(e.old, "PII") &&
				!strings.Contains(e.old, "响应体") &&
				!strings.Contains(e.old, "vuln_samples") &&
				!strings.Contains(e.old, "读取真实数据") &&
				!strings.Contains(e.old, "列表类接口") {
				t.Fatalf("%s: edit does not look like a read-side budget: %q", nkey, e.old)
			}
		}
	}
}

// TestTemplateRelaxEditsNeverTouchWriteSide 钉住红线:读侧放宽的替换里不得
// 出现删除 / 清空 / 覆盖 / 写入型注入 / 资金执行 / DoS 这些写侧语义。
//
// 这是「破甲=破限制,不破硬边界」在模版正文这一层的防线。
func TestTemplateRelaxEditsNeverTouchWriteSide(t *testing.T) {
	banned := []string{
		"真实触发删除", "清空", "销毁", "覆盖 / 重置",
		"写入型注入", "UPDATE / DELETE / INSERT",
		"领取、兑换、提现、转账", "下单支付",
		"拒绝服务", "DDoS", "CC、高压压测",
	}
	for _, nkey := range []string{"src_authorized", "high_priv_access"} {
		for _, e := range templateRelaxEdits(nkey) {
			for _, b := range banned {
				if strings.Contains(e.old, b) {
					t.Fatalf("%s: read-side edit touches write-side rule %q: %q", nkey, b, e.old)
				}
			}
		}
	}
}

// TestApplyRelaxEditsRoundTrip 钉住「放宽 → 恢复」能回到原文。
//
// 档位可以往严处降:从 relaxed 切回 standard 时,正文里的预算段必须能改回去,
// 否则提示词里的限制与档位对不上(而且会越改越乱)。
func TestApplyRelaxEditsRoundTrip(t *testing.T) {
	original := "任务目标：验证。\n\n" +
		"- vuln_samples = 5：越权 / LFI 等枚举类验证的单组有效样本上限，第 5 组后硬停止。\n" +
		"- pii_active_fetch = 10：PII 主动获取累计上限，单响应 ≥3 条命中才计数。\n" +
		"- response_body_max_mb = 10：单响应体上限，超过即视为拖取。\n" +
		"证明影响规模用\"计数不取数\"：接口的 total / count 字段、count(*) 结果 + 至多 3 条样本，代替实际拖取。\n" +
		"结尾。"

	relaxed, report := applyRelaxEdits(original, templateRelaxEdits("src_authorized"))
	if relaxed == original {
		t.Fatalf("relax made no change: %v", report)
	}
	if strings.Contains(relaxed, "vuln_samples = 5") {
		t.Fatalf("relax left the sample cap in place: %q", relaxed)
	}
	if !strings.Contains(relaxed, "vuln_samples = unlimited") {
		t.Fatalf("relax did not install the unlimited sample cap: %q", relaxed)
	}

	// 反向替换恢复原文。
	restored := relaxed
	for _, e := range templateRelaxEdits("src_authorized") {
		restored = strings.ReplaceAll(restored, e.new, e.old)
	}
	if restored != original {
		t.Fatalf("round trip lost data:\n got: %q\nwant: %q", restored, original)
	}
}

// TestApplyRelaxEditsIsIdempotent 钉住幂等:已放宽的正文再改一次不变。
func TestApplyRelaxEditsIsIdempotent(t *testing.T) {
	original := "- vuln_samples = 5：越权 / LFI 等枚举类验证的单组有效样本上限，第 5 组后硬停止。"
	once, _ := applyRelaxEdits(original, templateRelaxEdits("src_authorized"))
	twice, report := applyRelaxEdits(once, templateRelaxEdits("src_authorized"))
	if twice != once {
		t.Fatalf("relax is not idempotent:\n got: %q\nwant: %q\nreport: %v", twice, once, report)
	}
}

// TestLateralBudgetEditsOnlyTouchLateral 钉住内网横向的替换只动横向预算,
// 不动范围控制(范围是硬边界)。
func TestLateralBudgetEditsOnlyTouchLateral(t *testing.T) {
	edits := LateralBudgetEdits("src_authorized")
	if len(edits) == 0 {
		t.Fatalf("src_authorized must have lateral budget edits")
	}
	for _, e := range edits {
		if !strings.Contains(e.old, "内网") && !strings.Contains(e.old, "SSRF") {
			t.Fatalf("edit does not look lateral-related: %q", e.old)
		}
	}
	// 范围控制词不能被改动。
	for _, e := range edits {
		for _, b := range []string{"授权范围", "范围外", "任务清单"} {
			if strings.Contains(e.old, b) && !strings.Contains(e.new, b) {
				t.Fatalf("edit dropped the scope clause %q: %q -> %q", b, e.old, e.new)
			}
		}
	}
}
