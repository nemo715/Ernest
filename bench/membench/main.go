// membench measures ernest's memory layers at scale: the in-memory
// vector store (insert + query + recall), the knowledge-base user path
// (AddText/Query with the deterministic mock embedder), and session
// stores (in-memory vs sqlite) under many sessions/messages.
//
// Run: go run ./bench/membench
package main

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/knowledge"
	"github.com/nemo715/Ernest/internal/llm"
	"github.com/nemo715/Ernest/internal/storage"
	"github.com/nemo715/Ernest/internal/vector"
)

const dim = 64

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func benchVector(ctx context.Context) {
	fmt.Println("== vector.InMemoryStore (dim=64, cosine, exact scan) ==")
	store := vector.NewInMemoryStore()
	name := "membench"
	_ = store.EnsureCollection(ctx, name, dim)

	for _, n := range []int{1000, 10000, 50000} {
		batch := make([]vector.Point, 0, n)
		for i := 0; i < n; i++ {
			v := make([]float32, dim)
			for d := range v {
				v[d] = rand.Float32() - 0.5
			}
			batch = append(batch, vector.Point{ID: fmt.Sprintf("p_%d_%d", n, i), Vector: vector.Normalize(v)})
		}
		t0 := time.Now()
		_ = store.Upsert(ctx, name, batch)
		upsertMS := float64(time.Since(t0).Microseconds()) / 1000

		queries := make([][]float32, 200)
		for q := range queries {
			v := make([]float32, dim)
			for d := range v {
				v[d] = rand.Float32() - 0.5
			}
			queries[q] = vector.Normalize(v)
		}
		var lat []float64
		var top1 []float64
		start := time.Now()
		for _, qv := range queries {
			t1 := time.Now()
			res, err := store.Search(ctx, name, qv, 5, nil)
			ms := float64(time.Since(t1).Microseconds()) / 1000
			if err == nil && len(res) > 0 {
				lat = append(lat, ms)
				top1 = append(top1, res[0].Score)
			}
		}
		total := float64(time.Since(start).Milliseconds())
		sort.Float64s(lat)
		fmt.Printf("  N=%-6d upsert %8.1f ms | search p50 %6.3f ms  p95 %6.3f ms | 200 queries in %.0f ms | maxScore %.4f\n",
			n, upsertMS, percentile(lat, 50), percentile(lat, 95), total, top1[len(top1)/2])
	}

	count, _ := store.Count(ctx, name)
	fmt.Printf("  count after inserts: %d\n", count)

	// Recall@5 vs brute force on an ISOLATED collection (so top-5
	// global == top-5 of this corpus).
	n := 2000
	rcName := "membench_recall"
	_ = store.EnsureCollection(ctx, rcName, dim)
	pts := make([]vector.Point, n)
	for i := range pts {
		v := make([]float32, dim)
		for d := range v {
			v[d] = rand.Float32() - 0.5
		}
		pts[i] = vector.Point{ID: fmt.Sprintf("r_%d", i), Vector: vector.Normalize(v)}
	}
	_ = store.Upsert(ctx, rcName, pts)
	qv := vector.Normalize(func() []float32 {
		v := make([]float32, dim)
		for d := range v {
			v[d] = rand.Float32() - 0.5
		}
		return v
	}())
	hits, _ := store.Search(ctx, rcName, qv, 5, nil)
	got := map[string]bool{}
	for _, h := range hits {
		got[h.ID] = true
	}
	type pair struct {
		id string
		s  float64
	}
	brute := make([]pair, 0, n)
	for _, p := range pts {
		brute = append(brute, pair{p.ID, vector.Cosine(qv, p.Vector)})
	}
	sort.Slice(brute, func(i, j int) bool { return brute[i].s > brute[j].s })
	match := 0
	for _, b := range brute[:5] {
		if got[b.id] {
			match++
		}
	}
	fmt.Printf("  recall@5 on isolated N=%d (vs brute force): %d/5\n\n", n, match)
}

func benchKnowledge(ctx context.Context) {
	fmt.Println("== knowledge.KnowledgeBase (user path: AddText -> Query, mock embedder) ==")
	kb := knowledge.New(vector.NewInMemoryStore(), llm.NewMock(llm.MockConfig{EmbedDim: dim}), knowledge.ChunkOptions{})
	kb.SetCollection("kb_bench")
	const docs = 400
	text := "ernest is a single-binary multi-agent runtime. "
	builder := ""
	for i := 0; i < 25; i++ { // ~1KB per doc => realistic chunking
		builder += text
	}
	t0 := time.Now()
	for i := 0; i < docs; i++ {
		_, err := kb.AddText(ctx, fmt.Sprintf("doc%d %s", i, builder), map[string]any{"doc": i})
		if err != nil {
			fmt.Println("  AddText error:", err)
			return
		}
	}
	addMS := float64(time.Since(t0).Milliseconds())
	cnt, _ := kb.Count(ctx)
	var lat []float64
	for q := 0; q < 100; q++ {
		t1 := time.Now()
		_, err := kb.Query(ctx, fmt.Sprintf("query %d about multi-agent runtimes", q), 4)
		if err != nil {
			fmt.Println("  Query error:", err)
			return
		}
		lat = append(lat, float64(time.Since(t1).Microseconds())/1000)
	}
	sort.Float64s(lat)
	fmt.Printf("  ingested %d docs (%d chunks) in %.0f ms | query p50 %.2f ms  p95 %.2f ms\n\n",
		docs, cnt, addMS, percentile(lat, 50), percentile(lat, 95))
}

func benchSessions(ctx context.Context) {
	fmt.Println("== session stores: 1000 sessions x 20 messages ==")
	msg := core.NewUserMessage("benchmark message payload with some realistic length for storage sizing.")

	build := func(agentName string, i int) *storage.Session {
		s := storage.NewSession(fmt.Sprintf("sess-%s-%06d", agentName, i), agentName, "user-bench")
		for m := 0; m < 20; m++ {
			if m%2 == 0 {
				s.Messages = append(s.Messages, msg)
			} else {
				s.Messages = append(s.Messages, core.NewAssistantMessage("The assistant replies with a helpful answer of comparable length.", nil))
			}
		}
		return s
	}

	inmem := storage.NewInMemoryStore()
	t0 := time.Now()
	for i := 0; i < 1000; i++ {
		_ = inmem.Save(ctx, build("agent-inmem", i))
	}
	saveInmem := float64(time.Since(t0).Milliseconds())

	dir, _ := os.MkdirTemp("", "membench-sqlite")
	defer os.RemoveAll(dir)
	sqlite, err := storage.NewSQLiteStore(filepath.Join(dir, "bench.db"))
	if err != nil {
		fmt.Println("  sqlite open error:", err)
		return
	}
	defer sqlite.Close()
	t0 = time.Now()
	for i := 0; i < 1000; i++ {
		_ = sqlite.Save(ctx, build("agent-sqlite", i))
	}
	saveSQLite := float64(time.Since(t0).Milliseconds())

	getLat := func(st storage.SessionStore) []float64 {
		var lat []float64
		for i := 0; i < 500; i++ {
			id := fmt.Sprintf("sess-x-%06d", rand.Intn(1000))
			switch st.(type) {
			case *storage.InMemoryStore:
				id = fmt.Sprintf("sess-agent-inmem-%06d", rand.Intn(1000))
			default:
				id = fmt.Sprintf("sess-agent-sqlite-%06d", rand.Intn(1000))
			}
			t1 := time.Now()
			if _, err := st.Get(ctx, id); err == nil {
				lat = append(lat, float64(time.Since(t1).Microseconds())/1000)
			}
		}
		sort.Float64s(lat)
		return lat
	}
	mem := getLat(inmem)
	sql := getLat(sqlite)

	t0 = time.Now()
	mlist, _ := inmem.List(ctx, "agent-inmem")
	listInmem := float64(time.Since(t0).Milliseconds())
	t0 = time.Now()
	slist, _ := sqlite.List(ctx, "agent-sqlite")
	listSQLite := float64(time.Since(t0).Milliseconds())

	fmt.Printf("  save 1000 sessions : inmem %6.0f ms | sqlite %6.0f ms\n", saveInmem, saveSQLite)
	fmt.Printf("  get by id    p50/p95: inmem %.3f/%.3f ms | sqlite %.3f/%.3f ms\n",
		percentile(mem, 50), percentile(mem, 95), percentile(sql, 50), percentile(sql, 95))
	fmt.Printf("  list by agent      : inmem %6.0f ms (%d rows) | sqlite %6.0f ms (%d rows)\n",
		listInmem, len(mlist), listSQLite, len(slist))
}

func main() {
	ctx := context.Background()
	rand.Seed(42)
	benchVector(ctx)
	benchKnowledge(ctx)
	benchSessions(ctx)
}
