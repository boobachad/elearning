package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
)

type materialFileSpec struct {
	filename    string
	contentType string
	content     []byte
}

type materialSectionSpec struct {
	name  string
	files []materialFileSpec
}

type sessionSeedSpec struct {
	title           string
	groupType       string
	subjectCode     string
	groupKeys       []string
	subBatchName    string
	instructorKey   string
	targetState     string // LIVE, ENDED, LOCKED
	startedHoursAgo int
	endedHoursAgo   int
	textBlocks      []string
	sections        []materialSectionSpec
}

type sessionSeedContext struct {
	people        map[string]person.PersonSummary
	groups        map[string]academic.AcademicGroup
	subBatches    map[string]map[string]academic.AcademicSubBatch
	specialGroups map[string]academic.SpecialGroup
	subjects      map[string]academic.Subject
}

func (d *seedDeps) ensureSessions(
	ctx context.Context,
	admin auth.SessionPrincipal,
	people map[string]person.PersonSummary,
	groups map[string]academic.AcademicGroup,
	subBatches map[string]map[string]academic.AcademicSubBatch,
	specialGroups map[string]academic.SpecialGroup,
	subjects map[string]academic.Subject,
) (int, error) {
	specs := buildSessionSeedSpecs()

	existingSessions, err := d.sessionSvc.ListSessions(ctx, admin, session.ListSessionsFilter{Limit: 200})
	if err != nil {
		return 0, fmt.Errorf("list existing sessions: %w", err)
	}
	existingByTitle := make(map[string]session.SessionSummary, len(existingSessions.Items))
	for _, s := range existingSessions.Items {
		existingByTitle[strings.ToLower(strings.TrimSpace(s.Title))] = s
	}

	seedCtx := sessionSeedContext{
		people:        people,
		groups:        groups,
		subBatches:    subBatches,
		specialGroups: specialGroups,
		subjects:      subjects,
	}

	// Seed and end historical (ENDED/LOCKED) sessions before creating LIVE sessions
	// so whole-cohort historical sessions are not blocked by GROUP_ALREADY_LIVE.
	for _, wantLive := range []bool{false, true} {
		for _, spec := range specs {
			if (spec.targetState == session.LifecycleLive) != wantLive {
				continue
			}
			if _, exists := existingByTitle[strings.ToLower(strings.TrimSpace(spec.title))]; exists {
				continue
			}
			if err := d.seedOneSession(ctx, spec, seedCtx); err != nil {
				return 0, err
			}
		}
	}

	return len(specs), nil
}

func buildSessionSeedSpecs() []sessionSeedSpec {
	liveAndEnded := buildLiveAndEndedSessionSpecs()
	locked := buildLockedSessionSpecs()
	out := make([]sessionSeedSpec, 0, len(liveAndEnded)+len(locked))
	out = append(out, liveAndEnded...)
	out = append(out, locked...)
	return out
}

func buildLiveAndEndedSessionSpecs() []sessionSeedSpec {
	return []sessionSeedSpec{
		// --- LIVE (6 sessions: parallel sub-batches, combined cohort, special groups) ---
		{
			title:           "Applied ML Lab B1: Calibration & ROC Curves",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			subBatchName:    "B1",
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lab B1 Live Checklist\n\n- Plot reliability diagrams using `calibration_curve(..., n_bins=10)`.\n- Compare Brier score before and after Platt scaling:\n\n$$\n\\text{BS} = \\frac{1}{N} \\sum_{i=1}^{N} (p_i - y_i)^2\n$$",
			},
		},
		{
			title:           "Applied ML Lab B2: Feature Permutation Drill",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			subBatchName:    "B2",
			instructorKey:   "guest_neha",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lab B2 Live Checklist\n\n- Compare permutation importance variance under correlated feature pairs.\n\n```python\nfrom sklearn.inspection import permutation_importance\nres = permutation_importance(model, X_val, y_val, n_repeats=20, random_state=42)\n```",
			},
		},
		{
			title:           "Trees, Heaps & Priority Queues — Combined Lecture 12",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a", "sci_cse_s4_a"},
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Lecture Agenda\n\n- Binary heap representation using zero-indexed arrays (`parent = (i - 1) / 2`)\n- Bottom-up `heapify` in $O(n)$ time vs repeated insertion in $O(n \\log n)$\n- Priority queue applications: Dijkstra shortest paths and K-way external merge\n\n| Operation | Binary Heap | Sorted Array | Unsorted List |\n| :--- | :--- | :--- | :--- |\n| `peek-min` | `O(1)` | `O(1)` | `O(n)` |\n| `insert` | `O(log n)` | `O(n)` | `O(1)` |\n| `extract-min` | `O(log n)` | `O(1)` | `O(n)` |",
				"### In-Class Walkthrough\n\n> Review `heap_lab_starter.c` in **Lab Exercises** below before starting the 20-minute pair trace.\n\n$$\nT(n) = \\sum_{h=0}^{\\lfloor \\log_2 n \\rfloor} \\frac{n}{2^{h+1}} \\cdot O(h) = O(n)\n$$",
			},
			sections: []materialSectionSpec{
				{
					name: "Lecture Slides",
					files: []materialFileSpec{
						{
							filename:    "lecture-12-heaps-priority-queues.pdf",
							contentType: "application/pdf",
							content: buildMultiPagePDF([]pdfPage{
								{title: "Lecture 12: Heaps & Priority Queues", subtitle: "ENG & SCI Combined CSE S4 | 203105201 DSA", lines: []string{"1. Zero-indexed binary heap invariants", "2. Bottom-up Floyd heapify proof", "3. K-way merge & Dijkstra priority queues"}},
								{title: "Page 2: Array Indexing & Sift-Down", subtitle: "Complete Binary Tree Layout", lines: []string{"parent(i) = floor((i - 1) / 2)", "left(i)   = 2*i + 1", "right(i)  = 2*i + 2", "Invariant: A[parent(i)] <= A[i]"}},
								{title: "Page 3: Complexity Comparison", subtitle: "Asymptotic Bounds", lines: []string{"peek-min:    O(1)", "insert:      O(log n)", "extract-min: O(log n)", "build-heap:  O(n)"}},
							}),
						},
						{
							filename:    "heap-array-layout.png",
							contentType: "image/png",
							content:     buildDiagramPNG(0x2d, 0x5a, 0x88),
						},
					},
				},
				{
					name: "Lab Exercises",
					files: []materialFileSpec{
						{
							filename:    "heap_lab_starter.c",
							contentType: "text/plain; charset=utf-8",
							content:     []byte("#include <stdio.h>\n\nvoid sift_down(int arr[], int n, int idx) {\n    int smallest = idx;\n    int left = 2 * idx + 1;\n    int right = 2 * idx + 2;\n    if (left < n && arr[left] < arr[smallest]) smallest = left;\n    if (right < n && arr[right] < arr[smallest]) smallest = right;\n    if (smallest != idx) {\n        int tmp = arr[idx];\n        arr[idx] = arr[smallest];\n        arr[smallest] = tmp;\n        sift_down(arr, n, smallest);\n    }\n}\n"),
						},
						{
							filename:    "practice-problems.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Heap Practice Problems\n\n1. Merge `k` sorted linked lists using a min-heap of size `k`.\n2. Find the running median of an integer stream in `O(log n)` per element.\n3. Verify why Floyd's bottom-up build runs in linear `O(n)` time.\n"),
						},
					},
				},
			},
		},
		{
			title:           "System Design Mock Interview & Linux Production Triage",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_tp_cell"},
			instructorKey:   "guest_rohan",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Production Incident Drill\n\n1. Diagnose high `iowait` and `pg_stat_activity` lock contention under burst writes.\n2. Design a bounded backpressure queue with idempotent retry keys.\n\n- [x] Pre-read: Linux `ss`, `pidstat`, and `EXPLAIN (ANALYZE, BUFFERS)` cheat sheet\n- [ ] Live whiteboard architecture review (groups of 3)",
			},
			sections: []materialSectionSpec{
				{
					name: "Case Studies",
					files: []materialFileSpec{
						{
							filename:    "triage-checklist.md",
							contentType: "text/markdown; charset=utf-8",
							content:     []byte("# Linux & PostgreSQL Triage Checklist\n\n- `uptime` and load average vs CPU core count\n- `vmstat 1` for run queue & context switches\n- `SELECT pid, state, wait_event_type, query FROM pg_stat_activity WHERE state <> 'idle';`\n"),
						},
					},
				},
			},
		},
		{
			title:           "Zero-Knowledge Proofs & TLS 1.3 Handshake",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105320",
			groupKeys:       []string{"eng_cs_s4_a"},
			subBatchName:    "CS1",
			instructorKey:   "fac_divya",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Live Protocol Trace\n\nInspect `KeyShare`, `EncryptedExtensions`, and `Finished` messages in `tshark`.\n\n```bash\ntshark -r tls13.pcap -Y 'tls.handshake.type == 1 || tls.handshake.type == 2'\n```\n\n- Verify forward secrecy via ephemeral X25519 key exchange.",
			},
			sections: []materialSectionSpec{
				{
					name: "Protocol Diagrams",
					files: []materialFileSpec{
						{
							filename:    "tls13-handshake.png",
							contentType: "image/png",
							content:     buildDiagramPNG(0x1f, 0x6f, 0x5c),
						},
					},
				},
			},
		},
		{
			title:           "ICPC Live Contest Editorial: Graphs & Bitmasks",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_cp_club"},
			instructorKey:   "dual_siddhi",
			targetState:     session.LifecycleLive,
			startedHoursAgo: 1,
			textBlocks: []string{
				"## Problem Walkthrough\n\n- Held-Karp TSP DP transition:\n\n$$\ndp[S][v] = \\min_{u \\in S \\setminus \\{v\\}} \\left( dp[S \\setminus \\{v\\}][u] + w(u, v) \\right)\n$$\n\n- Complexity: $O(n^2 \\cdot 2^n)$ time, $O(n \\cdot 2^n)$ memory.",
			},
		},
		// --- ENDED (<24h edit window, varied countdowns) ---
		{
			title:           "DSA Lab A1: Pointer & Heap Trace",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a"},
			subBatchName:    "A1",
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 7,
			endedHoursAgo:   5,
			textBlocks: []string{
				"## Lab A1 Notes\n\n- Verified pointer arithmetic and min-heap sift-down invariants on 16-element test vectors.\n- Note: Kabir Verma already moved to A2 before this session started.",
			},
		},
		{
			title:           "DSA Lab A2: Priority Queue Benchmarks",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a"},
			subBatchName:    "A2",
			instructorKey:   "guest_rohan",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 7,
			endedHoursAgo:   5,
			textBlocks: []string{
				"## Lab A2 Notes\n\n- Benchmarked binary heap vs 4-ary heap extract-min throughput across 100k keys.",
			},
		},
		{
			title:           "Gradient Boosting & Feature Attribution Lab",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 5,
			endedHoursAgo:   3,
			textBlocks: []string{
				"## Lab Summary\n\nCompared `HistGradientBoostingClassifier` against logistic regression baselines on calibrated validation splits.\n\n- Watch out for target leakage when computing out-of-fold encodings.\n- Inspect permutation importance before interpreting tree split counts.",
			},
			sections: []materialSectionSpec{
				{
					name: "Datasets & Scripts",
					files: []materialFileSpec{
						{filename: "baseline_metrics.csv", contentType: "text/csv; charset=utf-8", content: []byte("model,roc_auc,pr_auc,log_loss\nlogistic_l2,0.812,0.684,0.441\nrandom_forest,0.859,0.742,0.382\ngradient_boosting,0.887,0.791,0.334\n")},
						{filename: "evaluate_splits.py", contentType: "text/x-python; charset=utf-8", content: []byte("def stratified_summary(y_true, y_prob):\n    positives = sum(y_true)\n    return {\"count\": len(y_true), \"positives\": positives}\n")},
					},
				},
			},
		},
		{
			title:           "UPI Settlement Rails & Payment Risk Modeling",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "402101201",
			groupKeys:       []string{"biz_mba_s2_a"},
			instructorKey:   "fac_ananya",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 10,
			endedHoursAgo:   8,
			textBlocks: []string{
				"## Session Takeaways\n\n- Real-time NPCI settlement windows, reconciliation ledgers, and disputed transaction chargeback SLAs.\n- Quantifying false-positive friction cost vs fraud loss exposure.",
			},
			sections: []materialSectionSpec{
				{
					name: "Case Handouts",
					files: []materialFileSpec{
						{filename: "upi-settlement-flow.pdf", contentType: "application/pdf", content: buildMinimalPDF("UPI Settlement & Reconciliation Architecture", "BIZ MBA Finance (Fintech) S2 | 402101201")},
					},
				},
			},
		},
		{
			title:           "PostgreSQL MVCC, VACUUM & B-Tree Bloat Clinic",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105204",
			groupKeys:       []string{"eng_aiml_s4_a", "eng_ds_s4_a"},
			instructorKey:   "dual_fac_mgmt_meenakshi",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 17,
			endedHoursAgo:   15,
			textBlocks: []string{
				"## Query Inspection\n\n```sql\nEXPLAIN (ANALYZE, BUFFERS)\nSELECT id, created_at FROM audit_logs\nWHERE operation LIKE 'teaching_session.%'\nORDER BY created_at DESC LIMIT 50;\n```\n\n- Checked heap page visibility maps and dead tuple ratios before and after `VACUUM ANALYZE`.",
			},
		},
		{
			title:           "Fourier Transform & FIR Filter Design",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105215",
			groupKeys:       []string{"eng_ece_s4_a"},
			instructorKey:   "fac_nitin",
			targetState:     session.LifecycleEnded,
			startedHoursAgo: 23,
			endedHoursAgo:   21,
			textBlocks: []string{
				"## Closing Window Notice\n\nThis session is ~3 hours away from the 24-hour immutable lock boundary.\n\n$$\nX[k] = \\sum_{n=0}^{N-1} x[n] e^{-j 2\\pi k n / N}\n$$",
			},
		},
	}
}

func buildLockedSessionSpecs() []sessionSeedSpec {
	return []sessionSeedSpec{
		// Historical sub-batch sessions BEFORE stu_kabir (48h ago) & stu_tanvi (36h ago) switched
		{
			title:           "DSA Lab A1: Binary Search & Recursion (Prior Tenure)",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"eng_aiml_s4_a"},
			subBatchName:    "A1",
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 122,
			endedHoursAgo:   120,
			textBlocks: []string{
				"## Prior Tenure Verification\n\nRecorded while **Kabir Verma** was placed in sub-batch `A1` (before transferring to `A2` 48h ago). Verify strict `[started_at, ended_at)` visibility.",
			},
		},
		{
			title:           "Applied ML Lab B1: Feature Scaling Drill (Prior Tenure)",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105302",
			groupKeys:       []string{"eng_aiml_s4_b"},
			subBatchName:    "B1",
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 98,
			endedHoursAgo:   96,
			textBlocks: []string{
				"## Prior Tenure Verification\n\nRecorded while **Tanvi Chauhan** was in sub-batch `B1` (before transferring to `B2` 36h ago).",
			},
		},
		{
			title:           "Raft Consensus & Replicated State Machines",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105310",
			groupKeys:       []string{"eng_cse_s6_a"},
			instructorKey:   "fac_arjun",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 98,
			endedHoursAgo:   96,
			textBlocks: []string{
				"## Consensus Invariants\n\n1. **Election Safety:** At most one leader can be elected in a given term.\n2. **Log Matching:** If two logs contain an entry with the same index and term, all preceding entries match.\n3. **Leader Completeness:** Committed entries are present in all future leaders' logs.",
				"### Assigned Reading\n\nRead Sections 5.1–5.4 of the Raft paper and trace the split-vote recovery scenario in the notes PDF.",
			},
			sections: []materialSectionSpec{
				{
					name: "Lecture Notes",
					files: []materialFileSpec{
						{filename: "raft-consensus-notes.pdf", contentType: "application/pdf", content: buildMinimalPDF("Raft Consensus & Log Replication", "ENG B.Tech CSE S6 | 303105310 Distributed Systems")},
						{filename: "raft-state-transitions.md", contentType: "text/markdown; charset=utf-8", content: []byte("# Raft State Transitions\n\n- `Follower -> Candidate`: election timeout elapses without valid `AppendEntries` RPC.\n- `Candidate -> Leader`: receives votes from strict majority `(N / 2) + 1`.\n- `Any -> Follower`: observes higher `currentTerm`.\n")},
					},
				},
			},
		},
		{
			title:           "Algorithmic Fairness & Model Cards Workshop",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_nep_ethics"},
			instructorKey:   "guest_neha",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 242,
			endedHoursAgo:   240,
			textBlocks: []string{
				"## Workshop Deliverables\n\nEach interdisciplinary team drafted a 1-page Model Card documenting intended use cases, subgroup error rates, and out-of-scope deployments.",
			},
			sections: []materialSectionSpec{
				{
					name: "Templates",
					files: []materialFileSpec{
						{filename: "model-card-template.md", contentType: "text/markdown; charset=utf-8", content: []byte("# Institutional Model Card Template\n\n## Model Details\n- Owner & Version:\n- Intended Use:\n- Prohibited Uses:\n\n## Subgroup Evaluation\n- Calibration across cohorts:\n")},
					},
				},
			},
		},
		{
			title:           "Pharmacokinetics: First-Order Absorption & Bioavailability",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "501101202",
			groupKeys:       []string{"pharm_bpharm_s2_a"},
			instructorKey:   "fac_sanjay",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 338,
			endedHoursAgo:   336,
			textBlocks: []string{
				"## Key Equations\n\n- Area Under the Curve (`AUC_0_inf`) estimation via linear-up / log-down trapezoidal rule.\n- Oral bioavailability:\n\n$$\nF = \\frac{\\text{AUC}_{\\text{oral}} \\cdot D_{\\text{IV}}}{\\text{AUC}_{\\text{IV}} \\cdot D_{\\text{oral}}}\n$$",
			},
			sections: []materialSectionSpec{
				{
					name: "Lab Reference",
					files: []materialFileSpec{
						{filename: "pk-plasma-concentration.csv", contentType: "text/csv; charset=utf-8", content: []byte("time_hr,conc_mg_l\n0.0,0.00\n0.5,2.40\n1.0,4.85\n2.0,6.10\n4.0,4.20\n8.0,1.95\n12.0,0.88\n")},
					},
				},
			},
		},
		{
			title:           "Multi-Head Self-Attention & KV-Cache Sizing",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "303105315",
			groupKeys:       []string{"eng_mtech_ai_s2", "eng_phd_aiml"},
			instructorKey:   "fac_priya",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 168,
			endedHoursAgo:   166,
			textBlocks: []string{
				"## Attention Formulation\n\n$$\n\\text{Attention}(Q, K, V) = \\text{softmax}\\left(\\frac{QK^T}{\\sqrt{d_k}}\\right) V\n$$\n\n- Computed KV-cache VRAM growth for GQA vs MHA at 32k context length.",
			},
		},
		{
			title:           "Linux epoll, io_uring & Zero-Copy Networking",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105209",
			groupKeys:       []string{"eng_it_s2_a", "eng_it_s2_b"},
			instructorKey:   "guest_kiran",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 216,
			endedHoursAgo:   214,
			textBlocks: []string{
				"## Syscall Overhead Notes\n\n- Compared blocking read/write, edge-triggered `epoll`, and `io_uring` submission rings under 10k concurrent keep-alive sockets.",
			},
			sections: []materialSectionSpec{
				{
					name: "Benchmarks",
					files: []materialFileSpec{
						{filename: "echo_latency.csv", contentType: "text/csv; charset=utf-8", content: []byte("engine,p50_us,p99_us,rps\nblocking,420,2100,18500\nepoll,145,510,94200\nio_uring,112,340,128400\n")},
					},
				},
			},
		},
		{
			title:           "Virtual Memory, TLB Shootdowns & Huge Pages",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105209",
			groupKeys:       []string{"eng_aiml_s4_a"},
			instructorKey:   "fac_vikram",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 290,
			endedHoursAgo:   288,
			textBlocks: []string{
				"## Kernel Paging Walkthrough\n\n- 4-level page table walk latency and why 2 MiB transparent huge pages cut TLB misses on large matrix workloads.",
			},
		},
		{
			title:           "Bayesian Conjugate Priors & Credible Intervals",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105218",
			groupKeys:       []string{"eng_ds_s4_a"},
			instructorKey:   "dual_siddhi",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 384,
			endedHoursAgo:   382,
			textBlocks: []string{
				"## Beta-Binomial Update Rule\n\n$$\np \\mid k, n \\sim \\text{Beta}(\\alpha + k,\\; \\beta + n - k)\n$$\n\n- Contrasted 95% HDI credible intervals with frequentist Wald confidence intervals.",
			},
		},
		{
			title:           "Black-Scholes PDE & Delta Hedging Sensitivity",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "402101209",
			groupKeys:       []string{"biz_mba_s2_a"},
			instructorKey:   "fac_ananya",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 432,
			endedHoursAgo:   430,
			textBlocks: []string{
				"## Pricing Equation\n\n$$\n\\frac{\\partial V}{\\partial t} + \\frac{1}{2}\\sigma^2 S^2 \\frac{\\partial^2 V}{\\partial S^2} + r S \\frac{\\partial V}{\\partial S} - rV = 0\n$$\n\n- Rebalanced synthetic option books daily to measure gamma slippage.",
			},
		},
		{
			title:           "Attribution Modeling: Shapley vs Last-Click",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "402101205",
			groupKeys:       []string{"biz_mba_s2_b", "biz_bba_s4_a"},
			instructorKey:   "guest_shreya",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 480,
			endedHoursAgo:   478,
			textBlocks: []string{
				"## Channel Economics\n\n- Audited multi-touch conversion paths and incremental lift holdout experiments.",
			},
		},
		{
			title:           "Customer Discovery & Unit Economics Teardown",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_startup_lab"},
			instructorKey:   "dual_fac_mgmt_meenakshi",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 528,
			endedHoursAgo:   526,
			textBlocks: []string{
				"## Teardown Notes\n\n- Reviewed LTV/CAC payback windows, gross margin sensitivity, and pilot-to-paid conversion funnels for 4 student teams.",
			},
		},
		{
			title:           "Cytochrome P450 Enzyme Induction & Drug Interactions",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "501101304",
			groupKeys:       []string{"pharm_bpharm_s4_a", "pharm_mpharm_s2_a"},
			instructorKey:   "fac_sanjay",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 576,
			endedHoursAgo:   574,
			textBlocks: []string{
				"## Clinical Cases\n\n- Reviewed CYP3A4 substrate interactions and dose-adjustment guidelines for hepatic impairment.",
			},
		},
		{
			title:           "PostgreSQL Replication & Patroni Failover (Archived Bootcamp)",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_winter_bootcamp"},
			instructorKey:   "fac_vikram",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 696,
			endedHoursAgo:   694,
			textBlocks: []string{
				"## Archived Cohort Session\n\nHistorical session belonging to **Winter Cloud & Systems Bootcamp 2025** (`CLOSED`).",
			},
			sections: []materialSectionSpec{
				{
					name: "Runbooks",
					files: []materialFileSpec{
						{filename: "patroni-failover.md", contentType: "text/markdown; charset=utf-8", content: []byte("# Patroni Failover Runbook\n\n1. Verify etcd quorum health.\n2. Inspect `pg_stat_replication` lag.\n3. Run controlled switchover.\n")},
					},
				},
			},
		},
		{
			title:           "Lock-Free MPSC Queues & Memory Ordering in Rust (Archived Sprint)",
			groupType:       session.GroupTypeSpecial,
			groupKeys:       []string{"sg_summer_rust"},
			instructorKey:   "guest_farhan",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 768,
			endedHoursAgo:   766,
			textBlocks: []string{
				"## Archived Sprint Session\n\nHistorical session belonging to **Summer Rust & Systems Programming Sprint 2025** (`CLOSED`).\n\n- Compared `Acquire`/`Release` vs `SeqCst` atomic fences using Loom.",
			},
		},
		{
			title:           "C Pointers, Stack Frames & Struct Alignment",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105105",
			groupKeys:       []string{"eng_cse_s2_a"},
			instructorKey:   "dual_fac_mgmt_harish",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 840,
			endedHoursAgo:   838,
			textBlocks: []string{
				"## Struct Padding Lab\n\n```c\nstruct Record {\n    uint64_t id;   // offset 0\n    uint32_t code; // offset 8\n    uint8_t flag;  // offset 12 (3 bytes padding -> sizeof == 16)\n};\n```",
			},
		},
		{
			title:           "Graph Algorithms: Strongly Connected Components & Bridges",
			groupType:       session.GroupTypeAcademic,
			subjectCode:     "203105201",
			groupKeys:       []string{"sci_cse_s4_b"},
			instructorKey:   "dual_aditya",
			targetState:     session.LifecycleLocked,
			startedHoursAgo: 912,
			endedHoursAgo:   910,
			textBlocks: []string{
				"## Tarjan Low-Link Algorithm\n\n- Track discovery time `tin[v]` and lowest reachable ancestor `low[v]` in a single $O(V + E)$ DFS pass.",
			},
		},
	}
}

func (d *seedDeps) seedOneSession(ctx context.Context, spec sessionSeedSpec, sc sessionSeedContext) error {
	actor, err := instructorPrincipalForSeed(sc.people[spec.instructorKey])
	if err != nil {
		return err
	}

	input := buildCreateSessionInput(spec, sc)
	created, err := d.sessionSvc.CreateSession(ctx, actor, input)
	if err != nil {
		return fmt.Errorf("create session %q: %w", spec.title, err)
	}

	if err := d.seedSessionContent(ctx, actor, created.ID, created.Slug, spec); err != nil {
		return err
	}
	return d.applySeedSessionLifecycle(ctx, actor, created.ID, created.Slug, spec)
}

func instructorPrincipalForSeed(inst person.PersonSummary) (auth.SessionPrincipal, error) {
	var instRole auth.Role
	switch {
	case slices.Contains(inst.Roles, auth.RoleFaculty):
		instRole = auth.RoleFaculty
	case slices.Contains(inst.Roles, auth.RoleGuestInstructor):
		instRole = auth.RoleGuestInstructor
	default:
		return auth.SessionPrincipal{}, fmt.Errorf("seeded instructor %s lacks FACULTY or GUEST_INSTRUCTOR role", inst.Email)
	}
	return auth.SessionPrincipal{
		PersonID:   inst.ID,
		Name:       inst.Name,
		Email:      inst.Email,
		ActiveRole: instRole,
	}, nil
}

func buildCreateSessionInput(spec sessionSeedSpec, sc sessionSeedContext) session.CreateSessionInput {
	input := session.CreateSessionInput{
		Title:     spec.title,
		GroupType: spec.groupType,
	}
	if spec.groupType != session.GroupTypeAcademic {
		for _, gk := range spec.groupKeys {
			input.SpecialGroupIDs = append(input.SpecialGroupIDs, sc.specialGroups[gk].ID)
		}
		return input
	}

	subj := sc.subjects[spec.subjectCode]
	input.SubjectID = &subj.ID
	for _, gk := range spec.groupKeys {
		aud := session.AcademicAudienceInput{
			AcademicGroupID: sc.groups[gk].ID,
		}
		if spec.subBatchName != "" && len(spec.groupKeys) == 1 {
			sb := sc.subBatches[gk][spec.subBatchName]
			sbID := sb.ID
			aud.SubBatchID = &sbID
		}
		input.Audiences = append(input.Audiences, aud)
	}
	return input
}

func (d *seedDeps) seedSessionContent(ctx context.Context, actor auth.SessionPrincipal, sessionID uuid.UUID, slug string, spec sessionSeedSpec) error {
	for _, block := range spec.textBlocks {
		if _, err := d.sessionSvc.CreateTextBlock(ctx, actor, slug, block); err != nil {
			return fmt.Errorf("create text block on %q: %w", spec.title, err)
		}
	}
	for _, secSpec := range spec.sections {
		sec, err := d.sessionSvc.CreateMaterialSection(ctx, actor, slug, secSpec.name)
		if err != nil {
			return fmt.Errorf("create material section %q on %q: %w", secSpec.name, spec.title, err)
		}
		for _, fSpec := range secSpec.files {
			if err := d.uploadMaterialFile(ctx, actor, sessionID, sec.ID, fSpec); err != nil {
				return fmt.Errorf("upload %q on %q: %w", fSpec.filename, spec.title, err)
			}
		}
	}
	return nil
}

func (d *seedDeps) applySeedSessionLifecycle(ctx context.Context, actor auth.SessionPrincipal, sessionID uuid.UUID, slug string, spec sessionSeedSpec) error {
	if spec.targetState == session.LifecycleEnded || spec.targetState == session.LifecycleLocked {
		if _, err := d.sessionSvc.EndSession(ctx, actor, slug); err != nil {
			return fmt.Errorf("end session %q: %w", spec.title, err)
		}
		startedAt := time.Now().UTC().Add(-time.Duration(spec.startedHoursAgo) * time.Hour)
		endedAt := time.Now().UTC().Add(-time.Duration(spec.endedHoursAgo) * time.Hour)
		if _, err := d.pool.Exec(ctx,
			`UPDATE teaching_sessions SET started_at = $2, ended_at = $3, updated_at = $3 WHERE id = $1`,
			pgutil.UUID(sessionID),
			pgtype.Timestamptz{Time: startedAt, Valid: true},
			pgtype.Timestamptz{Time: endedAt, Valid: true},
		); err != nil {
			return fmt.Errorf("backdate session timestamps %q: %w", spec.title, err)
		}
		return nil
	}

	if spec.startedHoursAgo > 0 {
		startedAt := time.Now().UTC().Add(-time.Duration(spec.startedHoursAgo) * time.Hour)
		if _, err := d.pool.Exec(ctx,
			`UPDATE teaching_sessions SET started_at = $2 WHERE id = $1`,
			pgutil.UUID(sessionID),
			pgtype.Timestamptz{Time: startedAt, Valid: true},
		); err != nil {
			return fmt.Errorf("adjust live session started_at %q: %w", spec.title, err)
		}
	}
	return nil
}

func (d *seedDeps) uploadMaterialFile(ctx context.Context, actor auth.SessionPrincipal, sessionID, sectionID uuid.UUID, spec materialFileSpec) error {
	sum := sha256.Sum256(spec.content)
	shaHex := hex.EncodeToString(sum[:])

	presigned, err := d.storageSvc.PresignUpload(ctx, actor, storage.PresignUploadInput{
		SessionID:         sessionID,
		MaterialSectionID: &sectionID,
		Filename:          spec.filename,
		ContentType:       spec.contentType,
		SizeBytes:         int64(len(spec.content)),
		SHA256Hex:         shaHex,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, presigned.UploadURL, bytes.NewReader(spec.content))
	if err != nil {
		return fmt.Errorf("build s3 put request: %w", err)
	}
	req.ContentLength = int64(len(spec.content))
	req.Header.Set("Content-Type", spec.contentType)

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("put object to s3: %w", err)
	}
	_, copyErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	if copyErr != nil {
		return fmt.Errorf("drain s3 put response: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close s3 put response: %w", closeErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("s3 put returned unexpected status %d", resp.StatusCode)
	}

	if _, err := d.storageSvc.CompleteUpload(ctx, actor, presigned.FileID); err != nil {
		return fmt.Errorf("complete upload: %w", err)
	}
	return nil
}

type pdfPage struct {
	title    string
	subtitle string
	lines    []string
}

func buildMinimalPDF(title, subtitle string) []byte {
	return buildMultiPagePDF([]pdfPage{{title: title, subtitle: subtitle}})
}

func buildMultiPagePDF(pages []pdfPage) []byte {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, "(", `\(`)
		s = strings.ReplaceAll(s, ")", `\)`)
		return s
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 0, 3+len(pages)*2)
	writeObj := func(obj string) {
		offsets = append(offsets, buf.Len())
		buf.WriteString(obj)
	}

	// Object 1: Catalog, Object 2: Pages, Object 3: Font
	fontObjNum := 3
	kidRefs := make([]string, 0, len(pages))
	for i := range pages {
		kidRefs = append(kidRefs, fmt.Sprintf("%d 0 R", 4+i*2))
	}

	writeObj("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	writeObj(fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kidRefs, " "), len(pages)))
	writeObj(fmt.Sprintf("%d 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n", fontObjNum))

	for i, pg := range pages {
		pageObjNum := 4 + i*2
		contentObjNum := pageObjNum + 1
		var stream strings.Builder
		fmt.Fprintf(&stream, "BT\n/F1 18 Tf\n72 720 Td\n(%s) Tj\n0 -28 Td\n/F1 11 Tf\n(%s) Tj\n", esc(pg.title), esc(pg.subtitle))
		for j, line := range pg.lines {
			dy := -20
			if j == 0 {
				dy = -34
			}
			fmt.Fprintf(&stream, "0 %d Td\n(%s) Tj\n", dy, esc(line))
		}
		stream.WriteString("ET\n")
		body := stream.String()

		writeObj(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>\nendobj\n", pageObjNum, contentObjNum, fontObjNum))
		writeObj(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", contentObjNum, len(body), body))
	}

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(offsets)+1)
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefOffset)
	return buf.Bytes()
}

// buildDiagramPNG generates a crisp, deterministic 640x360 institutional diagram PNG
// using Go's standard library image/png so inline image preview drawers work locally.
func buildDiagramPNG(accentR, accentG, accentB uint8) []byte {
	const w, h = 640, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 250, G: 249, B: 246, A: 255}
	grid := color.RGBA{R: 232, G: 230, B: 224, A: 255}
	border := color.RGBA{R: 205, G: 202, B: 194, A: 255}
	accent := color.RGBA{R: accentR, G: accentG, B: accentB, A: 255}
	accentSoft := color.RGBA{R: 232, G: 240, B: 248, A: 255}
	ink := color.RGBA{R: 32, G: 36, B: 42, A: 255}

	for y := range h {
		for x := range w {
			if x%32 == 0 || y%32 == 0 {
				img.SetRGBA(x, y, grid)
			} else {
				img.SetRGBA(x, y, bg)
			}
		}
	}

	fillRect := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	strokeRect := func(x0, y0, x1, y1 int, c color.RGBA) {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y0, c)
			img.SetRGBA(x, y1-1, c)
		}
		for y := y0; y < y1; y++ {
			img.SetRGBA(x0, y, c)
			img.SetRGBA(x1-1, y, c)
		}
	}

	// Header banner + 3 connected architecture/node boxes
	fillRect(32, 28, 608, 76, accent)
	boxes := [][4]int{
		{56, 124, 212, 216},
		{242, 124, 398, 216},
		{428, 124, 584, 216},
	}
	for _, b := range boxes {
		fillRect(b[0], b[1], b[2], b[3], accentSoft)
		strokeRect(b[0], b[1], b[2], b[3], accent)
		fillRect(b[0]+16, b[1]+20, b[2]-16, b[1]+34, ink)
		fillRect(b[0]+16, b[1]+48, b[2]-40, b[1]+58, accent)
	}
	// Connectors
	fillRect(212, 168, 242, 172, ink)
	fillRect(398, 168, 428, 172, ink)
	// Bottom array / timeline strip
	for i := range 8 {
		x0 := 56 + i*66
		fillRect(x0, 256, x0+58, 312, bg)
		strokeRect(x0, 256, x0+58, 312, border)
		fillRect(x0+10, 274, x0+48, 294, accentSoft)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
