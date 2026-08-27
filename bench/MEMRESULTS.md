# Memory & vector scale benchmarks

*Measured: 2026-08 · `go run ./bench/membench` · go1.26 windows/amd64 · dim=64 cosine*

First published memory-scale numbers for ernest — previously marked
"unmeasured" in COMPARISON.md's honest-lag list.

## In-memory vector store (exact cosine scan)

| Corpus | Upsert | Query p50 | Query p95 |
|---|---|---|---|
| 1k vectors | <1 ms | ~1.0 ms | ~2.0 ms |
| 10k vectors | ~3 ms | ~10 ms | ~21 ms |
| 50k vectors | ~32 ms | ~69 ms | ~106 ms |

- Upsert is batched and effectively free at every scale tested.
- Search is an O(N) exact scan: comfortable to ~10–20k points per
  collection; beyond that use the built-in **Qdrant adapter**
  (`store.type: qdrant`) for ANN indexes.
- **Recall@5 = 5/5** vs brute force on an isolated 2k collection —
  the store returns exactly what exhaustive search would (it *is*
  exhaustive; no approximation error, ever).

## Knowledge base (the user path: AddText → Query)

- 400 docs (~1 KB each) chunked + embedded via the deterministic mock
  embedder: **800 chunks ingested in ~15 ms**.
- Query p50 ≈ 0–1 ms at that corpus size (embedding is local-hash;
  real embedders add network RTT on top — retrieval itself is not the
  bottleneck).

## Session stores (1000 sessions × 20 messages each)

| Operation | in-memory | sqlite |
|---|---|---|
| Save all | ~4–37 ms | ~6.1–7.9 s (~6–8 ms/session) |
| Get by id, p50 | <0.001 ms | <0.01 ms |
| Get by id, p95 | <0.001 ms | ~1.0–1.3 ms |
| List by agent (1000) | ~4–5 ms | ~61–156 ms |

Reads are instant everywhere. The sqlite **write path** (~6–8 ms per
session save of 20 messages) is the one number worth optimizing
(single transaction per save; batching or WAL tuning are follow-ups).
Variance across two full runs was ±25% on this box (OneDrive-synced
disk) — treat single-digit-ms figures as order-of-magnitude.

## Method notes

- Recall compared against re-computed brute force over the same
  isolated collection (an earlier version searched a mixed pool —
  methodological bug caught and fixed before publishing).
- Numbers measure ernest's *built-in* stores only; Postgres sessions
  and Qdrant scale beyond these but need live servers.
