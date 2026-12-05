package db

import (
	"context"
	"database/sql"
	"time"
)

// Probe 轻量探测 PostgreSQL 可达性,并返回已配置的 LLM profile 数量(供 doctor
// 部署预检用)。不走 Open 的 schema 迁移/seed:
//   - 连接或 ping 失败返回 error;
//   - 连得上但 llm_profiles 表尚不存在(库未初始化)返回 (-1, nil);
//   - 正常返回 (profile 数, nil)。
func Probe(dsn string) (int, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return -1, err
	}
	defer sqlDB.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return -1, err
	}
	var n int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM llm_profiles`).Scan(&n); err != nil {
		return -1, nil // 表不存在 = 库未初始化
	}
	return n, nil
}
