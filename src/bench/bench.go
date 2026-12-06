// Package bench measures throughput, latency percentiles and determinism of the
// batch pricer on a seeded synthetic workload, and renders a Markdown report.
package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"yubi-bond/src/engine"
	"yubi-bond/src/gen"
)

// Row is the measurement at one worker count.
type Row struct {
	Workers       int
	Seconds       float64
	BondsPerSec   float64
	P50, P95, P99 time.Duration
	AllocMBPer1k  float64
	Errors        int
	OutputSHA256  string
}

// Report is a full benchmark run.
type Report struct {
	N          int
	Seed       uint64
	Rows       []Row
	Identical  bool
	GoVersion  string
	OSArch     string
	CPUModel   string
	NumCPU     int
	GOMAXPROCS int
	GenSeconds float64
}

func cpuModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "model name") {
			if i := strings.Index(line, ":"); i >= 0 {
				return strings.TrimSpace(line[i+1:])
			}
		}
	}
	return "unknown"
}

func hashResults(res []engine.Result) (string, int, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	errs := 0
	for i := range res {
		if res[i].Error != "" {
			errs++
		}
		if err := enc.Encode(&res[i]); err != nil {
			return "", 0, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), errs, nil
}

func pct(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	i := int(p * float64(len(sorted)-1))
	return sorted[i]
}

// Run prices n generated bonds at each worker count.
func Run(n int, seed uint64, workers []int) (Report, error) {
	t0 := time.Now()
	reqs := gen.Requests(n, seed)
	rep := Report{
		N: n, Seed: seed, GenSeconds: time.Since(t0).Seconds(),
		GoVersion: runtime.Version(), OSArch: runtime.GOOS + "/" + runtime.GOARCH,
		CPUModel: cpuModel(), NumCPU: runtime.NumCPU(), GOMAXPROCS: runtime.GOMAXPROCS(0),
		Identical: true,
	}
	engine.PriceBatch(reqs[:min(len(reqs), 2000)], 1) // warm-up
	for _, w := range workers {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		start := time.Now()
		res, lat := engine.PriceBatchTimed(reqs, w, true)
		el := time.Since(start)
		runtime.ReadMemStats(&m1)
		sum, errs, err := hashResults(res)
		if err != nil {
			return rep, err
		}
		sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
		row := Row{
			Workers: w, Seconds: el.Seconds(), BondsPerSec: float64(n) / el.Seconds(),
			P50: pct(lat, 0.50), P95: pct(lat, 0.95), P99: pct(lat, 0.99),
			AllocMBPer1k: float64(m1.TotalAlloc-m0.TotalAlloc) / 1e6 / (float64(n) / 1000),
			Errors:       errs, OutputSHA256: sum,
		}
		if len(rep.Rows) > 0 && rep.Rows[0].OutputSHA256 != sum {
			rep.Identical = false
		}
		rep.Rows = append(rep.Rows, row)
	}
	return rep, nil
}

// Markdown renders the report.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Benchmark results\n\n")
	fmt.Fprintf(&b, "## Environment\n\n")
	fmt.Fprintf(&b, "- CPU: %s\n- Logical CPUs: %d, GOMAXPROCS: %d\n- Go: %s on %s\n", r.CPUModel, r.NumCPU, r.GOMAXPROCS, r.GoVersion, r.OSArch)
	fmt.Fprintf(&b, "\n## Workload\n\n")
	fmt.Fprintf(&b, "- %d generated requests, seed %d (SplitMix64, reproducible), generation took %.2fs (not included below)\n", r.N, r.Seed, r.GenSeconds)
	fmt.Fprintf(&b, "- Mix: ~70%% yield->price, ~15%% clean price->yield, ~15%% curve + z-spread; coupon frequencies 0/1/2/4/12; all six day-count conventions; random calendars and business-day conventions; maturities 1-41y\n")
	fmt.Fprintf(&b, "- Timing includes schedule generation, pricing and risk for every bond (nothing is cached between bonds)\n")
	fmt.Fprintf(&b, "\n## Results\n\n")
	fmt.Fprintf(&b, "| Workers | Wall time (s) | Bonds/sec | p50 | p95 | p99 | Alloc MB / 1k bonds | Errors |\n|---|---|---|---|---|---|---|---|\n")
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "| %d | %.3f | %.0f | %s | %s | %s | %.2f | %d |\n", row.Workers, row.Seconds, row.BondsPerSec, row.P50, row.P95, row.P99, row.AllocMBPer1k, row.Errors)
	}
	fmt.Fprintf(&b, "\nLatency percentiles are per-bond wall-clock inside the worker (they include scheduling noise at higher worker counts).\n")
	fmt.Fprintf(&b, "\n## Determinism\n\n")
	if r.Identical {
		fmt.Fprintf(&b, "Output is byte-identical across all worker counts (SHA-256 `%s`).\n", r.Rows[0].OutputSHA256)
	} else {
		fmt.Fprintf(&b, "**MISMATCH**: output differed across worker counts.\n")
		for _, row := range r.Rows {
			fmt.Fprintf(&b, "- %d workers: `%s`\n", row.Workers, row.OutputSHA256)
		}
	}
	return b.String()
}
