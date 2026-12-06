package db

import (
	"fmt"
	"testing"
	"time"
)

// TestHoneypotDispositionRoundTrip 锁住蜜罐处置决定的存取与校验:
// 合法档能写入并读回;非法档被拒(不静默忽略);没命中静态签名的资产不允许
// 写处置(避免给普通资产制造噪声);处置决定随资产 SELECT 一起下发。
func TestHoneypotDispositionRoundTrip(t *testing.T) {
	pg := openTestDB(t)
	mark := fmt.Sprintf("hpd%d", time.Now().UnixNano()%100000)

	// 没有蜜罐信号的普通资产:写处置应被拒。
	plain, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:       "http://" + mark + ".plain.test",
		IP:        "203.0.113.88",
		PageTitle: "ordinary",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService(plain): %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{plain}) //nolint:errcheck
	if err := pg.Assets().SetHoneypotDisposition(plain, HoneypotDispositionBlock); err == nil {
		t.Fatal("SetHoneypotDisposition on a non-honeypot asset should fail")
	}

	// 命中静态签名的资产:处置可写可读。
	id, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:       "http://" + mark + ".honeypot.test",
		IP:        "203.0.113.89",
		PageTitle: "Cowrie",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService: %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{id}) //nolint:errcheck
	if err := pg.Assets().SetHoneypotScore(id, 0.95, []string{"cowrie_default_ssh_banner(Cowrie, 0.99)"}); err != nil {
		t.Fatalf("SetHoneypotScore: %v", err)
	}

	if err := pg.Assets().SetHoneypotDisposition(id, "not-a-real-disposition"); err == nil {
		t.Fatal("SetHoneypotDisposition with an invalid value should fail")
	}

	for _, want := range []string{
		HoneypotDispositionWatch,
		HoneypotDispositionBlock,
		HoneypotDispositionFalsePositive,
		HoneypotDispositionNone,
	} {
		if err := pg.Assets().SetHoneypotDisposition(id, want); err != nil {
			t.Fatalf("SetHoneypotDisposition(%q): %v", want, err)
		}
		assets, err := pg.Assets().GetByIDs([]int64{id})
		if err != nil {
			t.Fatalf("GetByIDs: %v", err)
		}
		if len(assets) != 1 {
			t.Fatalf("expected 1 asset, got %d", len(assets))
		}
		if assets[0].HoneypotDisposition != want {
			t.Fatalf("disposition = %q, want %q", assets[0].HoneypotDisposition, want)
		}
	}
}

// TestHoneypotFlaggedAssetsCarryDisposition 锁住处置决定会随虚标列表下发
// (UI 的处置面板靠这个字段显示当前状态)。
func TestHoneypotFlaggedAssetsCarryDisposition(t *testing.T) {
	pg := openTestDB(t)
	mark := fmt.Sprintf("hpl%d", time.Now().UnixNano()%100000)
	id, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:       "http://" + mark + ".honeypot.test",
		IP:        "203.0.113.90",
		PageTitle: "Cowrie",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService: %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{id}) //nolint:errcheck
	if err := pg.Assets().SetHoneypotScore(id, 0.95, []string{"cowrie_default_ssh_banner(Cowrie, 0.99)"}); err != nil {
		t.Fatalf("SetHoneypotScore: %v", err)
	}
	if err := pg.Assets().SetHoneypotDisposition(id, HoneypotDispositionBlock); err != nil {
		t.Fatalf("SetHoneypotDisposition: %v", err)
	}
	items, err := pg.Assets().HoneypotFlaggedAssets(0, 0, 0)
	if err != nil {
		t.Fatalf("HoneypotFlaggedAssets: %v", err)
	}
	found := false
	for _, it := range items {
		if it.ID == id {
			found = true
			if it.Disposition != HoneypotDispositionBlock {
				t.Fatalf("disposition = %q, want %q", it.Disposition, HoneypotDispositionBlock)
			}
		}
	}
	if !found {
		t.Fatalf("asset %d not present in flagged list", id)
	}
}

// TestHoneypotScoreSerialization pins the wire shape of the honeypot virtual
// label: honeypot_score must survive the asset SELECT list (it used to be
// dropped because the column was never scanned), and honeypot_evidence must
// arrive as a JSON array.
func TestHoneypotScoreSerialization(t *testing.T) {
	pg := openTestDB(t)
	mark := fmt.Sprintf("hp%d", time.Now().UnixNano()%100000)
	host := mark + ".honeypot.test"

	id, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:          "http://" + host,
		IP:           "203.0.113.77",
		PageTitle:    "Cowrie",
		Technologies: []string{"SSH"},
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService: %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{id}) //nolint:errcheck

	if err := pg.Assets().SetHoneypotScore(id, 0.95, []string{"cowrie_default_ssh_banner(Cowrie, 0.99)"}); err != nil {
		t.Fatalf("SetHoneypotScore: %v", err)
	}

	assets, err := pg.Assets().GetByIDs([]int64{id})
	if err != nil {
		t.Fatalf("GetByIDs: %v", err)
	}
	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	got := assets[0]
	if got.HoneypotScore < 0.94 || got.HoneypotScore > 0.96 {
		t.Fatalf("honeypot_score not serialized: got %v want ~0.95", got.HoneypotScore)
	}
	if len(got.HoneypotEvidence) != 1 || got.HoneypotEvidence[0] != "cowrie_default_ssh_banner(Cowrie, 0.99)" {
		t.Fatalf("honeypot_evidence not serialized: got %v", got.HoneypotEvidence)
	}

	// A second, lower score must not downgrade the label (取更高分).
	if err := pg.Assets().SetHoneypotScore(id, 0.3, []string{"weak_signal"}); err != nil {
		t.Fatalf("SetHoneypotScore(lower): %v", err)
	}
	assets, err = pg.Assets().GetByIDs([]int64{id})
	if err != nil {
		t.Fatalf("GetByIDs(2): %v", err)
	}
	if assets[0].HoneypotScore < 0.94 {
		t.Fatalf("score downgraded: got %v want >=0.95", assets[0].HoneypotScore)
	}
	if len(assets[0].HoneypotEvidence) != 2 {
		t.Fatalf("evidence not merged: got %v", assets[0].HoneypotEvidence)
	}

	// The DSL layer must be able to filter on the score (operator queries
	// "疑似蜜罐" assets without paging through every row).
	dsl := fmt.Sprintf("honeypot_score>=0.9 AND domain=%s", host)
	hits, err := pg.Assets().QueryDSL(dsl, "service", 0, 50, 0)
	if err != nil {
		t.Fatalf("QueryDSL: %v", err)
	}
	found := false
	for _, h := range hits {
		if h.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("honeypot_score DSL filter did not match the flagged asset")
	}
}

// TestHoneypotFlaggedAssets pins the read-only virtual-label projection.
func TestHoneypotFlaggedAssets(t *testing.T) {
	pg := openTestDB(t)
	mark := fmt.Sprintf("hpfa%d", time.Now().UnixNano()%100000)
	host := mark + ".honeypot.test"

	id, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL: "http://" + host,
		IP:  "203.0.113.88",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService: %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{id}) //nolint:errcheck
	if err := pg.Assets().SetHoneypotScore(id, 0.88, []string{"dionaea_ftp_banner"}); err != nil {
		t.Fatalf("SetHoneypotScore: %v", err)
	}

	all, err := pg.Assets().HoneypotFlaggedAssets(0, 0, 500)
	if err != nil {
		t.Fatalf("HoneypotFlaggedAssets: %v", err)
	}
	found := false
	for _, h := range all {
		if h.ID == id {
			found = true
			if h.Label == "" {
				t.Fatalf("flagged asset has empty label")
			}
			if h.Score < 0.87 || h.Score > 0.89 {
				t.Fatalf("flagged asset score = %v want ~0.88", h.Score)
			}
		}
	}
	if !found {
		t.Fatalf("flagged asset not present in HoneypotFlaggedAssets")
	}

	// minScore filter
	high, err := pg.Assets().HoneypotFlaggedAssets(0, 0.9, 500)
	if err != nil {
		t.Fatalf("HoneypotFlaggedAssets(min): %v", err)
	}
	for _, h := range high {
		if h.ID == id {
			t.Fatalf("asset with score 0.88 leaked into min_score=0.9 result")
		}
	}
}

// TestCountHoneypotFlagged 锁住蜜罐计数:用于前端标签页徽章,页面加载就得有
// 数字(不能等用户点开蜜罐标签页才从懒挂载的面板回传)。
//
// 计数口径与 HoneypotFlaggedAssets 一致:honeypot_score > 0。
func TestCountHoneypotFlagged(t *testing.T) {
	pg := openTestDB(t)
	mark := fmt.Sprintf("hpc%d", time.Now().UnixNano()%100000)

	before, err := pg.Assets().CountHoneypotFlagged(0)
	if err != nil {
		t.Fatalf("CountHoneypotFlagged(before): %v", err)
	}

	// 普通资产不计入。
	plain, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:       "http://" + mark + ".plain.test",
		IP:        "203.0.113.91",
		PageTitle: "ordinary",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService(plain): %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{plain}) //nolint:errcheck
	mid, err := pg.Assets().CountHoneypotFlagged(0)
	if err != nil {
		t.Fatalf("CountHoneypotFlagged(mid): %v", err)
	}
	if mid != before {
		t.Fatalf("plain asset changed honeypot count: %d -> %d", before, mid)
	}

	// 命中静态签名后计入 +1。
	id, err := pg.Assets().UpsertHTTPService(UpsertHTTPServiceReq{
		URL:       "http://" + mark + ".honeypot.test",
		IP:        "203.0.113.92",
		PageTitle: "Cowrie",
	})
	if err != nil {
		t.Fatalf("UpsertHTTPService: %v", err)
	}
	defer pg.Assets().DeleteByIDs([]int64{id}) //nolint:errcheck
	if err := pg.Assets().SetHoneypotScore(id, 0.9, []string{"cowrie_default_ssh_banner(Cowrie, 0.99)"}); err != nil {
		t.Fatalf("SetHoneypotScore: %v", err)
	}
	after, err := pg.Assets().CountHoneypotFlagged(0)
	if err != nil {
		t.Fatalf("CountHoneypotFlagged(after): %v", err)
	}
	if after != before+1 {
		t.Fatalf("honeypot count = %d, want %d", after, before+1)
	}
}
