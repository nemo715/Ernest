"use client";

// Run detail — the W5 showcase. Header stats, then three tabs:
//   Trace    – span waterfall (llm / tool / approval / step), expandable rows
//   Context  – exactly what the model saw: assembled system prompt, retrieved
//              knowledge chunks, history window. Lock it in with
//              expect.contextContains in your eval suite.
//   JSON     – the raw run trace

import { useEffect, useMemo, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { Shell } from "@/components/Shell";
import {
  Badge,
  Button,
  Card,
  CodeBlock,
  CopyButton,
  Notice,
  PageHead,
  SkeletonRows,
  StatusBadge,
  Tabs,
} from "@/components/ui";
import { getFeedback, getRunTrace, postFeedback } from "@/lib/api";
import type { RunFeedback, RunTrace, TraceSpan } from "@/lib/types";
import { fmtClock, fmtCost, fmtDuration, fmtNum, fmtTime } from "@/lib/format";

const KIND_TONE: Record<string, string> = {
  llm: "accent",
  tool: "warn",
  approval: "ok",
  step: "muted",
};

export default function RunDetailPage() {
  const params = useParams<{ id: string }>();
  // Static export: deep links (/runs/<id>) are served via the "_"
  // catchall page, whose params can't carry the real id — read it from
  // the URL path instead (client navigation passes params as usual).
  const [runId, setRunId] = useState<string>(params.id);

  useEffect(() => {
    const seg = window.location.pathname.split("/").filter(Boolean).pop();
    setRunId(seg && seg !== "_" ? seg : params.id);
  }, [params.id]);

  const [trace, setTrace] = useState<RunTrace | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState("trace");
  const [open, setOpen] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<RunFeedback[] | null>(null);
  const [fbRating, setFbRating] = useState(0);
  const [fbComment, setFbComment] = useState("");
  const [fbBusy, setFbBusy] = useState(false);
  const [fbError, setFbError] = useState<string | null>(null);
  const [shareURL, setShareURL] = useState<string>("");

  useEffect(() => {
    setShareURL(window.location.href);
  }, []);

  useEffect(() => {
    if (!runId || runId === "_") return; // placeholder id: wait for the real one
    setError(null);
    getRunTrace(runId)
      .then(setTrace)
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)));
    getFeedback(runId)
      .then((r) => setFeedback(r.feedback))
      .catch(() => setFeedback([]));
  }, [runId]);

  async function submitFeedback() {
    if (fbRating < 1 || fbBusy) return;
    setFbBusy(true);
    setFbError(null);
    try {
      await postFeedback(runId, fbRating, fbComment.trim() || undefined);
      const r = await getFeedback(runId);
      setFeedback(r.feedback);
      setFbRating(0);
      setFbComment("");
    } catch (e: unknown) {
      setFbError(e instanceof Error ? e.message : String(e));
    } finally {
      setFbBusy(false);
    }
  }

  const wf = useMemo(() => (trace ? buildWaterfall(trace.spans) : null), [trace]);

  if (error) {
    return (
      <Shell>
        <PageHead title="Run not found" />
        <div className="notice danger">{error}</div>
        <p className="muted small" style={{ marginTop: 12 }}>
          <Link href="/runs" style={{ color: "var(--accent)" }}>← back to runs</Link>
        </p>
      </Shell>
    );
  }

  if (!trace || !wf) {
    return (
      <Shell>
        <PageHead title="Run trace" />
        <SkeletonRows rows={6} />
      </Shell>
    );
  }

  const m = trace.metrics;
  const usage = m?.tokens;

  return (
    <Shell>
      <PageHead
        title={<span className="mono">{runId}</span>}
        desc={
          <span className="row wrap" style={{ marginTop: 6 }}>
           <StatusBadge status={m?.status ?? (trace.spans.length > 0 ? "completed" : "running")} />
            {trace.agent && <Badge tone="accent">{trace.agent}</Badge>}
            <Badge tone="muted">{trace.source || "internal"}</Badge>
            {trace.startedAt && <span className="faint">{fmtClock(trace.startedAt)}</span>}
          </span>
        }
        actions={
          <span className="row">
            {shareURL && <CopyButton text={shareURL} label="copy shareable link" />}
            <CopyButton text={runId} label="copy id" />
          </span>
        }
      />

      <div className="stat-grid" style={{ marginBottom: 16 }}>
        <div className="stat">
          <div className="stat-label">Duration</div>
          <div className="stat-value">{fmtDuration(m?.durationMs)}</div>
        </div>
        <div className="stat">
          <div className="stat-label">Spans</div>
          <div className="stat-value">{trace.spans.length}</div>
        </div>
        <div className="stat">
          <div className="stat-label">Iterations</div>
          <div className="stat-value">{m ? fmtNum(m.iterations) : "—"}</div>
        </div>
        <div className="stat">
          <div className="stat-label">Tokens</div>
          <div className="stat-value">
            {usage ? `${fmtNum(usage.inputTokens)} → ${fmtNum(usage.outputTokens)}` : "—"}
          </div>
        </div>
        <div className="stat">
          <div className="stat-label">Cost</div>
          <div className="stat-value">{fmtCost(m?.costCents)}</div>
        </div>
      </div>

      {m?.status === "failed" && m && (
        <div className="notice danger" style={{ marginBottom: 16 }}>
          Run failed. Inspect the failing span below (red bars), then open the{" "}
          <Link href="/failures" style={{ color: "inherit", textDecoration: "underline" }}>
            failures feed
          </Link>{" "}
          for the recorded reproduction data.
        </div>
      )}

      <FeedbackCard
        feedback={feedback}
        rating={fbRating}
        comment={fbComment}
        busy={fbBusy}
        error={fbError}
        onRating={setFbRating}
        onComment={setFbComment}
        onSubmit={submitFeedback}
      />

      <Card>
        <Tabs
          tabs={[
            { id: "trace", label: "Trace" },
            { id: "context", label: "Context" },
            { id: "receipt", label: "Receipt" },
            { id: "json", label: "JSON" },
          ]}
          active={tab}
          onChange={setTab}
        />
        <div style={{ marginTop: 14 }}>
          {tab === "trace" && (
            <div className="waterfall">
              <div className="wf-row" style={{ borderBottom: "1px solid var(--border-strong)" }}>
                <span className="faint small">span</span>
                <span className="faint small">timeline</span>
                <span className="faint small" style={{ textAlign: "right" }}>duration</span>
              </div>
              {wf.sorted.map((s) => {
                const t = +new Date(s.startedAt);
                const left = isFinite(t) ? ((t - wf.min) / wf.total) * 100 : 0;
                const width = Math.max((s.durationMs / wf.total) * 100, 0.4);
                const isOpen = open === s.id;
                return (
                  <div key={s.id}>
                    <button
                      className="wf-row wf-btn"
                      onClick={() => setOpen(isOpen ? null : s.id)}
                      aria-expanded={isOpen}
                    >
                      <span
                        className="wf-name"
                        style={{ paddingLeft: Math.min(wf.depthOf(s), 4) * 14 }}
                      >
                        <span className="wf-kind" style={{ color: "var(--text-secondary)" }}>
                          {s.kind}
                        </span>
                        <span style={{ opacity: wf.depthOf(s) > 0 ? 0.85 : 1 }}>{s.name}</span>
                      </span>
                      <span className="wf-track">
                        <span
                          className={`wf-bar ${s.status === "ok" ? "ok" : s.status === "error" ? "error" : s.status === "blocked" ? "blocked" : ""}`}
                          style={{ left: `${left}%`, width: `${Math.min(width, 100 - left)}%` }}
                        />
                      </span>
                      <span className="wf-dur">{fmtDuration(s.durationMs)}</span>
                    </button>
                    {isOpen && (
                      <div className="wf-detail">
                        {(s.input != null || s.output != null) && (
                          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 12 }}>
                            {s.input != null && (
                              <div>
                                <div className="faint small" style={{ marginBottom: 4 }}>input</div>
                                <CodeBlock value={s.input} />
                              </div>
                            )}
                            {s.output != null && (
                              <div>
                                <div className="faint small" style={{ marginBottom: 4 }}>output</div>
                                <CodeBlock value={s.output} />
                              </div>
                            )}
                          </div>
                        )}
                        {s.tokens && (
                          <div className="faint small" style={{ marginTop: 8 }}>
                            {fmtNum(s.tokens.inputTokens)} in → {fmtNum(s.tokens.outputTokens)} out
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                );
              })}
              {trace.spans.length === 0 && (
                <div className="faint small" style={{ padding: "14px 2px" }}>
                  No spans recorded for this run.
                </div>
              )}
            </div>
          )}

          {tab === "context" && <ContextPanel context={trace.context} />}

          {tab === "receipt" && <ReceiptPanel receipt={trace.receipt} />}

          {tab === "json" && <CodeBlock value={trace} />}
        </div>
      </Card>
    </Shell>
  );
}

// ---------------------------------------------------------------------------
// Feedback card (collaboration: rate + comment a shareable run)
// ---------------------------------------------------------------------------

function FeedbackCard({
  feedback,
  rating,
  comment,
  busy,
  error,
  onRating,
  onComment,
  onSubmit,
}: {
  feedback: RunFeedback[] | null;
  rating: number;
  comment: string;
  busy: boolean;
  error: string | null;
  onRating: (n: number) => void;
  onComment: (s: string) => void;
  onSubmit: () => void;
}) {
  return (
    <Card
      title="Feedback"
      desc="Rate this run and leave a note — the trace JSON carries it, so shared links keep the context."
    >
      <div className="row wrap" style={{ gap: 10, alignItems: "center" }}>
        <div className="row" style={{ gap: 4 }} role="radiogroup" aria-label="Rating">
          {[1, 2, 3, 4, 5].map((n) => (
            <button
              key={n}
              role="radio"
              aria-checked={rating === n}
              aria-label={`${n} star${n === 1 ? "" : "s"}`}
              className="star-btn"
              style={{ opacity: rating >= n ? 1 : 0.35 }}
              onClick={() => onRating(n)}
            >
              ★
            </button>
          ))}
        </div>
        <input
          className="input mono"
          style={{ flex: 1, minWidth: 220 }}
          placeholder="optional comment…"
          value={comment}
          onChange={(e) => onComment(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") onSubmit();
          }}
        />
        <Button variant="primary" size="sm" disabled={rating < 1 || busy} onClick={onSubmit}>
          {busy ? "saving…" : "save"}
        </Button>
      </div>
      {error && <div className="notice danger" style={{ marginTop: 10 }}>{error}</div>}
      {feedback && feedback.length > 0 && (
        <ul className="fb-list" style={{ marginTop: 12 }}>
          {feedback.map((f, i) => (
            <li key={i} className="row wrap" style={{ gap: 8, marginBottom: 6 }}>
              <span className="badge accent">{"★".repeat(f.rating)}<span className="faint">{"☆".repeat(5 - f.rating)}</span></span>
              {f.comment && <span>{f.comment}</span>}
              <span className="faint small grow">{fmtTime(f.createdAt)}</span>
            </li>
          ))}
        </ul>
      )}
      {feedback && feedback.length === 0 && (
        <div className="faint small" style={{ marginTop: 10 }}>
          No feedback yet — be the first to rate this run.
        </div>
      )}
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Context tab
// ---------------------------------------------------------------------------

function ContextPanel({ context }: { context: RunTrace["context"] }) {
  if (!context) {
    return (
      <Notice tone="info">
        No context captured for this run. Context is persisted for runs executed by this runtime
        (v0.1.7+); ingested traces and older runs don&apos;t carry it.
      </Notice>
    );
  }

  const knowledge = context.knowledge ?? [];
  const sysChars = context.systemPrompt?.length ?? 0;

  return (
    <div>
      <div className="context-stats">
        <span className="context-stat">
          History <b>{context.historySent} / {context.historyTotal}</b> messages sent
        </span>
        <span className="context-stat">
          Knowledge <b>{knowledge.length}</b> chunk{knowledge.length === 1 ? "" : "s"} retrieved
        </span>
        <span className="context-stat">
          System prompt <b>{fmtNum(sysChars)}</b> chars
        </span>
      </div>

      {sysChars === 0 ? (
        <Notice tone="info">
          This agent has no instructions or knowledge configured — the model saw a bare chat
          prompt. Add <span className="mono small">instructions</span> and{" "}
          <span className="mono small">knowledge</span> to the agent in ernest.json.
        </Notice>
      ) : (
        <>
          <div className="faint small" style={{ marginBottom: 6 }}>
            Assembled system prompt — exactly what the model saw
          </div>
          <pre className="code-block" style={{ whiteSpace: "pre-wrap" }}>{context.systemPrompt}</pre>
        </>
      )}

      {knowledge.length > 0 && (
        <div style={{ marginTop: 16 }}>
          <div className="faint small" style={{ marginBottom: 6 }}>
            Retrieved knowledge chunks (in prompt order)
          </div>
          {knowledge.map((chunk, i) => (
            <pre key={i} className="code-block" style={{ whiteSpace: "pre-wrap", marginBottom: 8 }}>
              <span className="faint">{String(i + 1).padStart(2, "0")} ·</span> {chunk}
            </pre>
          ))}
        </div>
      )}

      <div className="faint small" style={{ marginTop: 16 }}>
        Lock this in:{" "}
        <span className="mono">
          expect.contextContains: ["instructions…", "knowledge…"]
        </span>{" "}
        in your eval suite fails the run if instructions/knowledge never reached the model.
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Waterfall geometry
// ---------------------------------------------------------------------------

function buildWaterfall(spans: TraceSpan[]) {
  const byId = new Map(spans.map((s) => [s.id, s]));
  const depths = new Map<string, number>();
  const depthOf = (s: TraceSpan): number => {
    const cached = depths.get(s.id);
    if (cached !== undefined) return cached;
    const d = s.parent && byId.has(s.parent) ? depthOf(byId.get(s.parent)!) + 1 : 0;
    depths.set(s.id, d);
    return d;
  };
  const sorted = [...spans].sort((a, b) => +new Date(a.startedAt) - +new Date(b.startedAt));
  let min = Infinity;
  let max = 0;
  for (const s of sorted) {
    const t = +new Date(s.startedAt);
    if (!isFinite(t)) continue;
    min = Math.min(min, t);
    max = Math.max(max, t + s.durationMs);
  }
  if (!isFinite(min)) min = 0;
  return { sorted, depthOf, min, total: Math.max(max - min, 1) };
}

// ---------------------------------------------------------------------------
// Receipt — the run's machine-checked guarantees
// ---------------------------------------------------------------------------

function ReceiptPanel({ receipt }: { receipt?: RunTrace["receipt"] }) {
  if (!receipt) {
    return (
      <div className="faint small" style={{ padding: "8px 0" }}>
        No receipt captured for this run. Receipts attach to runs executed by this runtime
        (v0.2.1+); ingested traces from other frameworks do not carry one.
      </div>
    );
  }
  const checks = Object.entries(receipt.checks ?? {});
  const held = checks.every(([, ok]) => ok);
  return (
    <div style={{ padding: "4px 0" }}>
      <div className="row wrap" style={{ marginBottom: 10 }}>
        {held ? (
          <Badge tone="ok" dot>all guarantees held</Badge>
        ) : (
          <Badge tone="danger" dot>guarantee violation</Badge>
        )}
        <span className="mono small">{receipt.hash.slice(0, 19)}…</span>
      </div>

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(190px, 1fr))", gap: 8 }}>
        {checks.map(([name, ok]) => (
          <div key={name} className={`badge ${ok ? "ok" : "danger"}`} style={{ justifyContent: "flex-start" }}>
            {ok ? "✓" : "✗"} {name}
          </div>
        ))}
      </div>

      {(receipt.violations?.length ?? 0) > 0 && (
        <div style={{ marginTop: 10 }}>
          {receipt.violations!.map((v, i) => (
            <div key={i} className="notice danger" style={{ marginBottom: 6 }}>{v}</div>
          ))}
        </div>
      )}

      {(receipt.toolUsage || receipt.contextTrimmed || receipt.tokensIn) && (
        <div className="faint small" style={{ marginTop: 12 }}>
          {receipt.toolUsage && Object.keys(receipt.toolUsage).length > 0 && (
            <div>tool usage: {Object.entries(receipt.toolUsage).map(([t, n]) => `${t}×${n}`).join(" · ")}</div>
          )}
          {receipt.contextTrimmed ? <div>context trimmed: {receipt.contextTrimmed} messages</div> : null}
          {(receipt.tokensIn || receipt.tokensOut) && (
            <div>tokens {receipt.tokensIn ?? 0}+{receipt.tokensOut ?? 0}</div>
          )}
        </div>
      )}

      {receipt.calls && receipt.calls.length > 0 && (
        <div style={{ marginTop: 14 }}>
          <div className="faint small" style={{ marginBottom: 6 }}>Recorded tool-call facts</div>
          {receipt.calls.map((c, i) => (
            <div key={i} className="mono small" style={{ marginBottom: 4 }}>
              {c.blocked ? <span style={{ color: "var(--danger)" }}>blocked</span> : <span style={{ color: "var(--ok)" }}>ran</span>}
              {" "}{c.name}
              {c.reason ? <span className="faint"> · {c.reason}</span> : null}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
