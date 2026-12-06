package tests

import (
	"testing"

	"yubi-bond/src/engine"
	"yubi-bond/src/gen"
)

// go test ./tests -run '^$' -bench . -benchmem [-cpuprofile cpu.out]
func BenchmarkPriceBatch10k(b *testing.B) {
	reqs := gen.Requests(10000, 42)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		engine.PriceBatch(reqs, 1)
	}
	b.ReportMetric(float64(len(reqs))*float64(b.N)/b.Elapsed().Seconds(), "bonds/s")
}
