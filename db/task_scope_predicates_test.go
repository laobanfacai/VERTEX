package db

import (
	"strings"
	"testing"
)

// taskScopePredicates 是本包所有「task_scope → assets」匹配 SQL 的集合。
// 每加一个 kind，这几段都要一起改；漏掉一处不会报错，只会让那一处的范围静默失效。
// 上次就是这样：kind='collection' 在 task_scope.go（覆盖面统计）里能用，
// 但 task_assets_context.go 的三段 SQL 没有它，于是合集范围的任务能显示覆盖率、
// 交给 agent 的目标清单却是空的。
var taskScopePredicates = map[string]string{
	"contextCoverageCTE": contextCoverageCTE,
	"scopeTargetCTE":     scopeTargetCTE,
	"hostsByTaskCTE":     hostsByTaskCTE,
	"covTargetCTE":       covTargetCTE,
}

// TestTaskScopePredicatesCoverEveryKind 要求每段 SQL 都覆盖 task_scope 的全部 kind。
// kind 白名单来自 schema.sql 的 CHECK 约束，所以新增 kind 时这里会一起失败。
func TestTaskScopePredicatesCoverEveryKind(t *testing.T) {
	kinds := []string{"company", "root_domain", "subdomain", "ip", "cidr", "icp", "collection"}
	for name, sql := range taskScopePredicates {
		if !strings.Contains(sql, "task_scope ts") {
			t.Fatalf("%s 里没有 task_scope 匹配条件，测试需要重新对准实现", name)
		}
		for _, k := range kinds {
			// ts.kind='x' 与 ts.kind IN ('ip','cidr') 两种写法都算覆盖
			if !strings.Contains(sql, "'"+k+"'") {
				t.Fatalf("%s 缺少 kind=%s 的匹配分支", name, k)
			}
		}
	}
}

// TestTaskScopePredicatesResolveCollectionMembers 单独盯合集这一条：它不像域名/IP
// 那样有独立列可比，必须走 asset_collection_members 关联，最容易被写成永远为假的比较。
func TestTaskScopePredicatesResolveCollectionMembers(t *testing.T) {
	for name, sql := range taskScopePredicates {
		if !strings.Contains(sql, "asset_collection_members") {
			t.Fatalf("%s 的 collection 分支没有关联 asset_collection_members", name)
		}
		if !strings.Contains(sql, "collection_id = ts.collection_id") {
			t.Fatalf("%s 没有按 ts.collection_id 取合集成员", name)
		}
	}
}
