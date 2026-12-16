"use client";

import * as React from "react";

import { AlignLeft, Eraser, FileText, Pause, Play, Search, WrapText } from "lucide-react";

import { StudioCover } from "@/components/studio/cover";
import { sseUrl } from "@/lib/api";
import { MOCK } from "@/lib/mock/enabled";
import type { LogLine } from "@/lib/types";

// Mock demo：无后端 SSE，塞几行示例日志。
const MOCK_LOGS: LogLine[] = [
  {
    seq: 1,
    ts: "2026-07-26T03:55:00Z",
    level: "info",
    tag: "engine",
    text: "WSARTEX v0.1.0 backend listening on :8787 (workers=3)",
  },
  {
    seq: 2,
    ts: "2026-07-26T03:55:01Z",
    level: "info",
    tag: "config",
    text: "LLM configured from DB: anthropic / claude-opus-4-8",
  },
  {
    seq: 3,
    ts: "2026-07-26T03:56:10Z",
    level: "info",
    tag: "planner",
    text: "task t-acme-web: 第 3 轮规划，生成意图 i-4",
  },
  {
    seq: 4,
    ts: "2026-07-26T03:57:00Z",
    level: "warn",
    tag: "guard",
    text: "block bash: 目标越界 out.evil.example 不在 scope 内",
  },
  {
    seq: 5,
    ts: "2026-07-26T03:57:30Z",
    level: "info",
    tag: "work#1",
    text: "report_finding: Default Credentials (high) 已落库",
  },
  {
    seq: 6,
    ts: "2026-07-26T03:58:20Z",
    level: "error",
    tag: "work#3",
    text: "intercept: mysqldump 命中破坏性规则，等待人工审批",
  },
];

function fmtTime(ts: string) {
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

export default function LogsPage() {
  const [lines, setLines] = React.useState<LogLine[]>([]);
  const [q, setQ] = React.useState("");
  const [level, setLevel] = React.useState<"all" | LogLine["level"]>("all");
  const [paused, setPaused] = React.useState(false);
  const [wrap, setWrap] = React.useState(true);
  const [loadingHistory, setLoadingHistory] = React.useState(false);
  const [hasMore, setHasMore] = React.useState(false);
  const logPane = React.useRef<HTMLDivElement>(null);
  const stick = React.useRef(true);
  const pausedRef = React.useRef(false);
  pausedRef.current = paused;

  // Minimum db_id seen — used as the cursor for loading older history.
  const minDbId = React.useMemo(() => {
    let min = 0;
    for (const l of lines) {
      if (l.db_id && (min === 0 || l.db_id < min)) min = l.db_id;
    }
    return min;
  }, [lines]);

  // Live tail via SSE. on connect, replays whatever is in the ring (includes
  // DB-restored history from the last 100 rows written before restart).
  React.useEffect(() => {
    if (MOCK) {
      setLines(MOCK_LOGS);
      return;
    }
    const es = new EventSource(sseUrl("/api/logs/stream?since=0"));
    es.onmessage = (e) => {
      if (pausedRef.current) return;
      try {
        const l = JSON.parse(e.data) as LogLine;
        setLines((prev) => (prev.some((x) => x.seq === l.seq) ? prev : [...prev, l].slice(-3000)));
      } catch {
        /* ignore malformed frame */
      }
    };
    return () => es.close();
  }, []);

  // Mark "has more" once we have any db_id in view.
  React.useEffect(() => {
    if (minDbId > 1) setHasMore(true);
  }, [minDbId]);

  async function loadOlderHistory() {
    if (loadingHistory) return;
    setLoadingHistory(true);
    try {
      const params = minDbId > 0 ? `?before=${minDbId}&limit=200` : `?limit=200`;
      const res = await fetch(`/api/logs/history${params}`);
      if (!res.ok) return;
      const data = (await res.json()) as { items: LogLine[]; has_more: boolean };
      if (data.items?.length) {
        // Assign synthetic seq numbers below current minimum to keep dedup working.
        setLines((prev) => {
          const minSeq = prev.reduce((m, l) => Math.min(m, l.seq ?? 0), 0);
          const older = data.items.map((l, i) => ({
            ...l,
            seq: minSeq - data.items.length + i,
          }));
          // Prepend, dedup by db_id, cap at 5000.
          const merged = [...older, ...prev];
          const seen = new Set<number>();
          const deduped = merged.filter((l) => {
            if (!l.db_id) return true;
            if (seen.has(l.db_id)) return false;
            seen.add(l.db_id);
            return true;
          });
          return deduped.slice(-5000);
        });
      }
      setHasMore(data.has_more ?? false);
    } finally {
      setLoadingHistory(false);
    }
  }

  const filtered = React.useMemo(() => {
    const needle = q.trim().toLowerCase();
    return lines.filter(
      (l) =>
        (level === "all" || l.level === level) &&
        (!needle || l.text.toLowerCase().includes(needle) || l.tag.toLowerCase().includes(needle)),
    );
  }, [lines, q, level]);

  React.useEffect(() => {
    const pane = logPane.current;
    if (pane && stick.current && !paused && filtered.length) pane.scrollTop = pane.scrollHeight;
  }, [filtered, paused]);

  const counts = React.useMemo(() => {
    let warn = 0,
      error = 0;
    for (const l of lines) {
      if (l.level === "warn") warn++;
      else if (l.level === "error") error++;
    }
    return { warn, error, total: lines.length };
  }, [lines]);

  return (
    <div className="vx-logbook vx-spread">
      <StudioCover kind="logs" title="系统日志">
        <dl className="vx-logbook__totals">
          <div>
            <dt>总行数</dt>
            <dd>{counts.total}</dd>
          </div>
          <div>
            <dt>警告</dt>
            <dd>{counts.warn}</dd>
          </div>
          <div>
            <dt>错误</dt>
            <dd>{counts.error}</dd>
          </div>
        </dl>
      </StudioCover>

      <div className="vx-paper">
        <header className="vx-logbook__heading">
          <div>
            <h2>日志流</h2>
            <p>来自 planner、worker、数据库和流量等后端服务。</p>
          </div>
          <div className="vx-logbook__actions">
            <button
              type="button"
              aria-pressed={wrap}
              aria-label="自动折行"
              title={wrap ? "切换为原样显示" : "切换为自动折行"}
              onClick={() => setWrap((value) => !value)}
            >
              {wrap ? <WrapText aria-hidden="true" /> : <AlignLeft aria-hidden="true" />}
              {wrap ? "自动折行" : "原样显示"}
            </button>
            <button
              type="button"
              title={paused ? "继续接收日志" : "暂停接收日志"}
              aria-pressed={paused}
              onClick={() => setPaused((p) => !p)}
            >
              {paused ? <Play aria-hidden="true" /> : <Pause aria-hidden="true" />}
              {paused ? "继续" : "暂停"}
            </button>
            <button type="button" onClick={() => setLines([])}>
              <Eraser aria-hidden="true" />
              清空
            </button>
          </div>
        </header>

        <div className="vx-logbook__toolbar">
          <label className="vx-logbook__query">
            <Search size={18} aria-hidden="true" />
            <input
              type="search"
              aria-label="过滤日志文本或标签"
              placeholder="过滤文本或标签"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
          </label>
          <fieldset className="vx-logbook__levels">
            <legend className="sr-only">按级别筛选</legend>
            {(["all", "info", "warn", "error"] as const).map((lv) => (
              <button key={lv} type="button" aria-pressed={level === lv} onClick={() => setLevel(lv)}>
                {lv === "all" ? "全部" : lv}
              </button>
            ))}
          </fieldset>
        </div>

        <div
          ref={logPane}
          onScroll={(e) => {
            const el = e.currentTarget;
            stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
          }}
          className="vx-logbook__scroll"
          data-wrap={wrap}
        >
          {hasMore && (
            <div className="vx-logbook__history">
              <button type="button" disabled={loadingHistory} onClick={loadOlderHistory}>
                {loadingHistory ? "加载中…" : "加载更早日志"}
              </button>
            </div>
          )}
          {filtered.length === 0 ? (
            <div className="vx-logbook__empty">
              <FileText size={36} strokeWidth={1.2} aria-hidden="true" />
              <p>{lines.length ? "没有匹配的日志" : "暂无日志"}</p>
              <span>{lines.length ? "请检查筛选条件。" : "日志记录将在此处显示。"}</span>
            </div>
          ) : (
            <div className="vx-logbook__rows">
              {filtered.map((l) => {
                const body =
                  l.tag && l.text.startsWith(`[${l.tag}]`) ? l.text.slice(l.tag.length + 2).trimStart() : l.text;
                const stamp = fmtTime(l.ts);
                return (
                  <div key={l.seq} className="vx-logbook__line" data-level={l.level}>
                    <time dateTime={l.ts}>
                      <span>{stamp.slice(11)}</span>
                      <small>{stamp.slice(0, 10)}</small>
                    </time>
                    <div className="vx-logbook__entry">
                      <div className="vx-logbook__meta">
                        <span className="vx-logbook__level">{l.level}</span>
                        <span className="vx-logbook__tag">{l.tag}</span>
                      </div>
                      <div className="vx-logbook__body">{body}</div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
        <footer className="vx-logbook__footer">
          <span data-paused={paused}>{paused ? "已暂停" : "实时日志"}</span>
          <span>本地时间</span>
        </footer>
      </div>
    </div>
  );
}
