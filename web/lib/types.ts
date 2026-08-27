// TypeScript mirror of the ernest wire format (see internal/core/events.go
// and internal/core/types.go). The Go server is the single source of truth;
// keep these in sync when the Go JSON tags change.

export type EventType =
  | "run.start"
  | "message.delta"
  | "message.complete"
  | "tool.call"
  | "tool.result"
  | "approval.requested"
  | "approval.resolved"
  | "delegate.start"
  | "delegate.end"
  | "step.start"
  | "step.end"
  | "trace.span"
  | "run.metrics"
  | "run.complete"
  | "run.error";

export type Role = "system" | "user" | "assistant" | "tool";

export interface ToolCall {
  id: string;
  name: string;
  /** Raw JSON object of the call arguments. */
  arguments: unknown;
}

export interface ToolResult {
  id: string;
  name: string;
  /** JSON-encoded result payload. */
  content?: unknown;
  error?: string;
  approvalRequired?: boolean;
}

export interface ContentPart {
  type: string; // "text" | "tool_call" | "tool_result"
  text?: string;
  toolCall?: ToolCall;
  toolResult?: ToolResult;
}

export interface Message {
  role: Role;
  content?: string;
  parts?: ContentPart[];
  toolCalls?: ToolCall[];
  /** Tool name for role === "tool". */
  name?: string;
  /** Tool call id for role === "tool". */
  toolCallID?: string;
  createdAt: string;
}

export interface ApprovalRequest {
  id: string;
  runId: string;
  agentName: string;
  action: string;
  summary: string;
  context?: Record<string, unknown>;
  status: "pending" | "approved" | "rejected";
  note?: string;
  createdAt: string;
  resolvedAt?: string | null;
  /** Blast-radius tier from the tool name: critical | high | medium | low. */
  risk?: "critical" | "high" | "medium" | "low" | string;
}

export interface Usage {
  inputTokens: number;
  outputTokens: number;
}

export interface TraceSpan {
  id: string;
  runId: string;
  parent?: string;
  /** e.g. llm, tool:send_email, approval, step:research */
  name: string;
  /** llm | tool | approval | step */
  kind: string;
  /** ok | error | blocked | cancelled */
  status: string;
  startedAt: string;
  durationMs: number;
  input?: unknown;
  output?: unknown;
  tokens?: Usage;
}

export interface RunMetrics {
  iterations: number;
  tokens?: Usage;
  costCents: number;
  durationMs: number;
  status: string;
}

export interface RunResult {
  runId: string;
  status: string; // completed | failed | interrupted | awaiting_approval
  output: string;
  messages: Message[];
  approvals?: ApprovalRequest[];
  usage?: Usage;
  error?: string;
  durationMs: number;
  context?: RunContext;
  metadata?: Record<string, unknown>;
}

/** What the model actually saw for a run: assembled system prompt,
 * retrieved knowledge chunks and how much history was sent. Persisted
 * in the run trace; asserted in evals via expect.contextContains. */
export interface RunContext {
  systemPrompt?: string;
  knowledge?: string[];
  historySent: number;
  historyTotal: number;
}

export interface RunEvent {
  type: EventType;
  runId: string;
  agent?: string;
  delta?: string; // message.delta
  message?: Message; // message.complete
  toolCall?: ToolCall; // tool.call
  toolResult?: ToolResult; // tool.result
  approval?: ApprovalRequest; // approval.requested / approval.resolved
  step?: string; // step.start / step.end
  span?: TraceSpan; // trace.span
  metrics?: RunMetrics; // run.metrics
  result?: RunResult; // run.complete
  error?: string; // run.error
  data?: unknown;
}

// ---------------------------------------------------------------------------
// WebSocket transport (GET /ws/chat, internal/server/ws.go)
// ---------------------------------------------------------------------------

/** Client → server message on the /ws/chat connection. */
export type WSClientMessage =
  | { type: "chat"; agent: string; input: string; sessionId?: string; userId?: string }
  | { type: "steer"; input: string }
  | { type: "interrupt" }
  | { type: "approve"; agent: string; approvalId: string; approved: boolean; note?: string }
  | { type: "ping" };

/** Server → client control frame (RunEvents arrive as plain events). */
export type WSServerFrame =
  | { type: "ready"; agents: string[] }
  | { type: "pong" }
  | { type: "ack"; action: string }
  | { type: "error"; error: string };

// ---------------------------------------------------------------------------
// HTTP API (internal/server/server.go)
// ---------------------------------------------------------------------------

export interface AgentInfo {
  name: string;
  description: string;
  model: string;
  provider: string;
  tools: string[];
}

export interface ChatRequest {
  agent: string;
  input: string;
  sessionId?: string;
  userId?: string;
  temperature?: number;
  maxIterations?: number;
  skipMemory?: boolean;
}

export interface ApproveRequest {
  agent: string;
  approvalId: string;
  approved: boolean;
  note?: string;
}

export interface SessionInfo {
  id: string;
  agentName: string;
  userId?: string;
  messages: number;
  pendingApprovals: number;
  updatedAt: string;
}

export interface ApprovalDecision {
  approvalId: string;
  approved: boolean;
  note?: string;
}

export interface Session {
  id: string;
  agentName: string;
  userId?: string;
  messages: Message[];
  metadata?: Record<string, string>;
  pendingApprovals?: ApprovalRequest[];
  resolvedApprovals?: Record<string, ApprovalDecision>;
  pendingCalls?: { approvalId: string; call: ToolCall }[];
  toolCache?: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
}

// ---------------------------------------------------------------------------
// dev console (runs, traces, failures feed, audit)
// ---------------------------------------------------------------------------

export interface RunSummary {
  runId: string;
  agent?: string;
  status: string; // completed | failed | interrupted | awaiting_approval | running
  startedAt?: string;
  durationMs?: number;
  source?: string; // internal | ingested
  spanCount: number;
  /** Human feedback summary (0 = none). */
  feedbackCount?: number;
  /** Latest rating 1..5. */
  rating?: number;
  /** Receipt badge: true = every guarantee check held; false = violation; absent = no receipt. */
  guaranteed?: boolean;
}

/** One human rating/comment on a run (collaboration layer). */
export interface RunFeedback {
  runId: string;
  rating: number; // 1..5
  comment?: string;
  createdAt: string;
}

export interface RunReceipt {
  runId: string;
  agent: string;
  status: string;
  checks: Record<string, boolean>;
  violations?: string[];
  calls?: { name: string; args?: unknown; blocked?: boolean; reason?: string }[];
  tokensIn?: number;
  tokensOut?: number;
  costCents?: number;
  durationMs?: number;
  contextTrimmed?: number;
  toolUsage?: Record<string, number>;
  hash: string;
}

export interface RunTrace {
  runId: string;
  spans: TraceSpan[];
  metrics?: RunMetrics;
  source?: string;
  agent?: string;
  startedAt?: string;
  context?: RunContext;
  feedback?: RunFeedback[];
  receipt?: RunReceipt;
}

export interface FailureRecord {
  runId?: string;
  agent?: string;
  input: string;
  output?: string;
  status?: string;
  error?: string;
  toolCalls: ToolCall[];
  toolResults: ToolResult[];
  at: string;
}

export interface AuditEntry {
  id: string;
  time: string;
  kind: string; // tool.call | approval.decided | run.complete | run.failed | run.interrupted
  agent: string;
  runId?: string;
  detail?: unknown;
}

export interface ScenarioExpectation {
  status?: string;
  outputContains?: string[];
  contextContains?: string[];
  toolCalls?: { name: string; argsContains?: Record<string, unknown> }[];
  toolResults?: {
    name: string;
    errorContains?: string;
    shape?: { requiredFields?: string[] };
  }[];
}

export interface Scenario {
  name: string;
  input: string;
  expect: ScenarioExpectation;
  judge?: { rubric: string; minScore?: number; model?: string };
}
